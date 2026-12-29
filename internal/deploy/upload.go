package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
	"dermaga/internal/volextract"
)

// ---- resumable uploads into a volume (VOL-9) or for a restore (DB-10) ----

// UploadPartMax bounds one part; the browser sends smaller parts when the proxy's 60 s read limit
// cuts one off, down to 1 MiB (VOL-9).
const UploadPartMax = 10 << 20

// UploadStaleAfter removes an upload nobody touched for this long (VOL-9).
const UploadStaleAfter = 24 * time.Hour

var (
	// ErrNotEnoughDisk refuses an upload, a part or a restore that would eat into the DISK reserve.
	ErrNotEnoughDisk = errors.New("not enough free disk space")
	// ErrUploadState is returned for a part or Complete of an upload that is not receiving.
	ErrUploadState = errors.New("the upload is not receiving parts")
	// ErrUploadInvalid wraps a refused upload request: the message says why.
	ErrUploadInvalid = errors.New("upload refused")
)

// UploadOffsetError answers a part that does not start where the received bytes end.
type UploadOffsetError struct{ Received int64 }

func (e *UploadOffsetError) Error() string {
	return fmt.Sprintf("the upload continues at byte %d", e.Received)
}

// UploadOptions is stored with an upload as JSON.
type UploadOptions struct {
	AppID   string `json:"app_id,omitempty"` // volume: the app the volume is attached to
	Format  string `json:"format"`           // tar, tar.gz, file; dump, sql, sql.gz for a restore
	Folder  string `json:"folder,omitempty"`
	Keep    bool   `json:"keep,omitempty"`
	Restart bool   `json:"restart,omitempty"`
	Schema  string `json:"schema,omitempty"` // restore of a custom-format dump: only this schema
	Clean   bool   `json:"clean,omitempty"`  // restore: --clean --if-exists
}

// NewUpload is a request to start or resume an upload.
type NewUpload struct {
	TargetKind string
	TargetID   string
	FileName   string
	FileSize   int64
	FileMtime  string
	Options    UploadOptions
}

func uploadInvalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrUploadInvalid, fmt.Sprintf(format, a...))
}

// diskReserve returns the free bytes and the DISK reserve: new builds stop at 95 % used, so 5 % stays free.
func (e *Engine) diskReserve(ctx context.Context) (avail, reserve int64, err error) {
	total, _, avail, _, err := e.dfStatsErr(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("measuring free disk space: %w", err)
	}
	return avail, total / 20, nil
}

// UsableDiskBytes is what may still be written before the reserve is touched; 0 when it is unknown.
func (e *Engine) UsableDiskBytes(ctx context.Context) int64 {
	avail, reserve, err := e.diskReserve(ctx)
	if err != nil {
		return 0
	}
	return max(0, avail-reserve)
}

// needDisk refuses n more bytes when they would leave less than the reserve free.
func (e *Engine) needDisk(ctx context.Context, n int64) error {
	avail, reserve, err := e.diskReserve(ctx)
	if err != nil {
		return err
	}
	if avail-n <= reserve {
		return fmt.Errorf("%w: %d bytes needed, %d free, %d must stay free", ErrNotEnoughDisk, n, avail, reserve)
	}
	return nil
}

// UploadPath is where an upload's received bytes are kept until it ends (VOL-9).
func (e *Engine) UploadPath(id string) string { return filepath.Join(e.cfg.UploadsDir, id+".part") }

func uploadFormat(kind, fileName, format string) (string, error) {
	if kind == store.UploadRestore {
		switch {
		case strings.HasSuffix(fileName, ".dump"):
			return "dump", nil
		case strings.HasSuffix(fileName, ".sql.gz"):
			return "sql.gz", nil
		case strings.HasSuffix(fileName, ".sql"):
			return "sql", nil
		}
		return "", uploadInvalid("a restore takes a .dump, .sql or .sql.gz file")
	}
	switch format {
	case "tar", "tar.gz", "file":
		return format, nil
	}
	return "", uploadInvalid("format must be tar, tar.gz or file")
}

// StartUpload starts an upload, or returns the target's active one when it is the same file (same name,
// size and modification time), so the browser continues where it stopped.
func (e *Engine) StartUpload(ctx context.Context, req NewUpload) (*store.Upload, bool, error) {
	if e.cfg.UploadsDir == "" {
		return nil, false, errors.New("uploads are not configured")
	}
	if req.FileSize <= 0 || req.FileName == "" || len(req.FileName) > 255 || strings.ContainsAny(req.FileName, "/\x00") || req.FileMtime == "" {
		return nil, false, uploadInvalid("file name, size and modification time are required")
	}
	if active, err := e.store.ActiveUpload(ctx, req.TargetKind, req.TargetID); err == nil {
		if active.FileName == req.FileName && active.FileSize == req.FileSize && active.FileMtime == req.FileMtime && active.Status == store.UploadReceiving {
			return active, true, nil
		}
		return nil, false, fmt.Errorf("%w: %s, %d of %d bytes", store.ErrUploadActive, active.FileName, active.Received, active.FileSize)
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, false, err
	}

	o := req.Options
	format, err := uploadFormat(req.TargetKind, req.FileName, o.Format)
	if err != nil {
		return nil, false, err
	}
	o.Format = format
	audit := ""
	var auditApp *string
	switch req.TargetKind {
	case store.UploadVolume:
		if _, err := volextract.CleanRelative(o.Folder); err != nil {
			return nil, false, uploadInvalid("%v", err)
		}
		app, vol, err := e.appVolume(ctx, o.AppID, req.TargetID)
		if err != nil {
			return nil, false, err
		}
		if kind := e.lockHolder(app.ID); kind != "" {
			return nil, false, &AppBusyError{Kind: kind}
		}
		if _, err := e.volumeMountpoint(ctx, vol.VolumeName); err != nil {
			return nil, false, err
		}
		o.Schema, o.Clean = "", false
		auditApp = &app.ID
		audit = fmt.Sprintf("Started uploading %s (%d bytes) into volume %s of %s", req.FileName, req.FileSize, vol.VolumeName, app.Name)
	case store.UploadRestore:
		db, err := e.store.GetDatabase(ctx, req.TargetID)
		if err != nil {
			return nil, false, err
		}
		if o.Schema != "" {
			if format != "dump" {
				return nil, false, uploadInvalid("only a custom-format .dump can be restored into one schema")
			}
			if err := quadlet.ValidateDatabaseIdent(o.Schema); err != nil {
				return nil, false, uploadInvalid("schema %v", err)
			}
		}
		if o.Clean && format != "dump" {
			return nil, false, uploadInvalid("Replace objects that already exist needs a custom-format .dump")
		}
		o.AppID, o.Folder, o.Keep, o.Restart = "", "", false, false
		audit = fmt.Sprintf("Started uploading %s (%d bytes) to restore into database %s", req.FileName, req.FileSize, db.Name)
	default:
		return nil, false, uploadInvalid("unknown target %q", req.TargetKind)
	}
	if err := e.needDisk(ctx, req.FileSize); err != nil {
		return nil, false, err
	}
	opts, _ := json.Marshal(o)
	u := &store.Upload{TargetKind: req.TargetKind, TargetID: req.TargetID, FileName: req.FileName, FileSize: req.FileSize, FileMtime: req.FileMtime, Options: string(opts)}
	if err := os.MkdirAll(e.cfg.UploadsDir, 0o700); err != nil {
		return nil, false, err
	}
	if err := e.store.CreateUpload(ctx, u); err != nil {
		return nil, false, err
	}
	if err := os.WriteFile(e.UploadPath(u.ID), nil, 0o600); err != nil {
		_ = e.store.FinishUpload(ctx, u.ID, store.UploadFailed, err.Error())
		return nil, false, err
	}
	_ = e.store.RecordAudit(context.WithoutCancel(ctx), "panel", "admin", "upload", audit, auditApp,
		map[string]any{"upload_id": u.ID, "outcome": "started", "file_name": u.FileName, "bytes": u.FileSize, "folder": o.Folder})
	return u, false, nil
}

// appVolume returns the app and its attachment of volumeID; a database's volume is never attached.
func (e *Engine) appVolume(ctx context.Context, appID, volumeID string) (*store.App, *store.AppVolume, error) {
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return nil, nil, err
	}
	vols, err := e.store.ListAppVolumes(ctx, app.ID)
	if err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(vols, func(v store.AppVolume) bool { return v.VolumeID == volumeID })
	if i < 0 {
		return nil, nil, fmt.Errorf("%w: the volume is not attached to %s", store.ErrNotFound, app.Name)
	}
	return app, &vols[i], nil
}

// lockHolder returns the kind of work holding the app's (or database's) lock, "" when free.
func (e *Engine) lockHolder(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lockHolders[id]
}

func uploadOptions(u *store.Upload) UploadOptions {
	var o UploadOptions
	_ = json.Unmarshal([]byte(u.Options), &o)
	return o
}

// WriteUploadPart stores one part of n bytes at offset, checked against its SHA-256 (hex). It returns
// the bytes received so far. A part that fails the check leaves the received bytes as they were.
func (e *Engine) WriteUploadPart(ctx context.Context, id string, offset, n int64, sum string, body io.Reader) (int64, error) {
	u, err := e.store.GetUpload(ctx, id)
	if err != nil {
		return 0, err
	}
	if u.Status != store.UploadReceiving {
		return u.Received, ErrUploadState
	}
	if offset != u.Received {
		return u.Received, &UploadOffsetError{Received: u.Received}
	}
	if n <= 0 || n > UploadPartMax || offset+n > u.FileSize {
		return u.Received, uploadInvalid("a part has 1 to %d bytes and ends at the file's size", UploadPartMax)
	}
	want, err := hex.DecodeString(sum)
	if err != nil || len(want) != sha256.Size {
		return u.Received, uploadInvalid("the part's SHA-256 is missing")
	}
	if u.TargetKind == store.UploadVolume {
		if kind := e.lockHolder(uploadOptions(u).AppID); kind != "" {
			return u.Received, &AppBusyError{Kind: kind}
		}
	}
	e.mu.Lock()
	if e.uploadWriting[id] {
		e.mu.Unlock()
		return u.Received, &UploadOffsetError{Received: u.Received}
	}
	e.uploadWriting[id] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.uploadWriting, id)
		e.mu.Unlock()
	}()
	if err := e.needDisk(ctx, n); err != nil {
		return u.Received, err
	}

	f, err := os.OpenFile(e.UploadPath(id), os.O_WRONLY, 0o600)
	if err != nil {
		return u.Received, fmt.Errorf("the received bytes are gone: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	written, err := io.Copy(io.NewOffsetWriter(f, offset), io.TeeReader(io.LimitReader(body, n), h))
	if err == nil && written != n {
		err = uploadInvalid("the part ended after %d of %d bytes", written, n)
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != hex.EncodeToString(want) {
		err = uploadInvalid("the part's SHA-256 does not match; send it again")
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		_ = f.Truncate(offset)
		return u.Received, err
	}
	if ok, err := e.store.AdvanceUpload(ctx, id, offset, offset+n); err != nil || !ok {
		_ = f.Truncate(offset)
		if err == nil {
			err = ErrUploadState
		}
		return u.Received, err
	}
	return offset + n, nil
}

// CompleteUpload starts unpacking (VOL-9) or the restore (DB-10) of a fully received upload. It runs
// in the background; the upload's status says when it ends.
func (e *Engine) CompleteUpload(ctx context.Context, id string) (*store.Upload, error) {
	ok, err := e.store.SetUploadProcessing(ctx, id)
	if err != nil {
		return nil, err
	}
	u, err := e.store.GetUpload(ctx, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		if u.Status == store.UploadReceiving {
			return u, uploadInvalid("%d of %d bytes received", u.Received, u.FileSize)
		}
		return u, ErrUploadState
	}
	if sum, err := fileSHA256(e.UploadPath(u.ID)); err == nil {
		if err := e.store.SetUploadSHA256(ctx, u.ID, sum); err == nil {
			u.SHA256 = sum
		}
	}
	bg := context.WithoutCancel(e.baseCtx)
	if u.TargetKind == store.UploadRestore {
		rctx, cancel := context.WithCancel(bg)
		e.mu.Lock()
		e.restoreCancel[u.ID] = cancel
		e.mu.Unlock()
		go func() {
			defer cancel()
			e.restoreUpload(rctx, u)
		}()
		return u, nil
	}
	go e.unpackUpload(bg, u)
	return u, nil
}

// endUpload records the outcome, removes the received bytes and audits.
func (e *Engine) endUpload(ctx context.Context, u *store.Upload, status, reason, msg string, appID *string, details map[string]any) {
	ctx = context.WithoutCancel(ctx)
	_ = os.Remove(e.UploadPath(u.ID))
	_ = e.store.FinishUpload(ctx, u.ID, status, reason)
	details["upload_id"] = u.ID
	details["outcome"] = status
	details["file_name"] = u.FileName
	_ = e.store.RecordAudit(ctx, "panel", "admin", "upload", msg, appID, details)
}

// unpackUpload unpacks a volume upload under the app's lock, so no deploy, deletion or detach runs
// meanwhile, then restarts the app once if asked (VOL-9).
func (e *Engine) unpackUpload(ctx context.Context, u *store.Upload) {
	o := uploadOptions(u)
	appID := o.AppID
	fail := func(err error) {
		e.endUpload(ctx, u, store.UploadFailed, err.Error(), fmt.Sprintf("Upload of %s failed: %v", u.FileName, err), &appID, map[string]any{})
	}
	if err := e.tryLockApp(appID, LockUpload); err != nil {
		fail(err)
		return
	}
	app, vol, err := e.appVolume(ctx, appID, u.TargetID)
	if err != nil {
		e.unlockApp(appID)
		fail(err)
		return
	}
	res, err := e.extractInto(ctx, vol.VolumeName, u, o)
	e.unlockApp(appID)
	if err != nil {
		fail(err)
		return
	}
	e.endUpload(ctx, u, store.UploadDone, "",
		fmt.Sprintf("Uploaded %s into volume %s of %s: %d files, %d bytes", u.FileName, vol.VolumeName, app.Name, res.Files, res.Bytes),
		&appID, map[string]any{"files": res.Files, "bytes": res.Bytes, "folder": o.Folder, "volume": vol.VolumeName})
	if o.Restart && app.ActiveReleaseID != nil && !app.Stopped() {
		if err := e.RestartApp(ctx, app.ID); err != nil {
			_ = e.store.RecordAudit(context.WithoutCancel(ctx), "panel", "admin", "restart",
				fmt.Sprintf("Restart of %s after the upload failed: %v", app.Name, err), &appID, map[string]any{"outcome": "failed"})
		}
	}
}

// volumeMountpoint returns the host path of a Podman volume, or ErrUploadState when it has not been
// created yet.
func (e *Engine) volumeMountpoint(ctx context.Context, volName string) (string, error) {
	out, err := e.host.RunCommand(ctx, "podman", "volume", "inspect", name.VolumePodmanName(volName), "--format", "{{.Mountpoint}}")
	mp := strings.TrimSpace(string(out))
	if err != nil || mp == "" {
		reason := mp
		if err != nil {
			reason = err.Error()
		} else {
			reason = "volume mountpoint is empty"
		}
		return "", fmt.Errorf("%w: volume not created yet: %s", ErrUploadState, reason)
	}
	return mp, nil
}

// VolumeReady reports whether the Podman volume exists on the host and can accept uploads.
func (e *Engine) VolumeReady(ctx context.Context, volName string) (bool, string) {
	_, err := e.volumeMountpoint(ctx, volName)
	if err == nil {
		return true, ""
	}
	msg := strings.TrimPrefix(err.Error(), ErrUploadState.Error()+": ")
	return false, msg
}

// extractInto runs `dermaga volume-extract` in Podman's user namespace, where the volume's files belong
// to their container user, and returns what it wrote.
func (e *Engine) extractInto(ctx context.Context, volName string, u *store.Upload, o UploadOptions) (volextract.Result, error) {
	mp, err := e.volumeMountpoint(ctx, volName)
	if err != nil {
		return volextract.Result{}, err
	}
	_, reserve, err := e.diskReserve(ctx)
	if err != nil {
		return volextract.Result{}, err
	}
	args := []string{"unshare", e.cfg.BinaryPath, "volume-extract", "--volume", mp, "--src", e.UploadPath(u.ID),
		"--format", o.Format, "--name", u.FileName, "--folder", o.Folder, "--min-free", strconv.FormatInt(reserve, 10)}
	if o.Keep {
		args = append(args, "--keep")
	}
	out, err := e.host.RunCommand(ctx, "podman", args...)
	if err != nil {
		return volextract.Result{}, fmt.Errorf("unpacking: %s", lastLine(string(out)))
	}
	var res volextract.Result
	if err := json.Unmarshal([]byte(lastLine(string(out))), &res); err != nil {
		return volextract.Result{}, fmt.Errorf("unpacking: unexpected output %q", lastLine(string(out)))
	}
	return res, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CancelUpload stops an upload that is receiving, or a restore that is running; unpacking an archive
// cannot be cancelled, because the files written so far would stay.
func (e *Engine) CancelUpload(ctx context.Context, id string) error {
	u, err := e.store.GetUpload(ctx, id)
	if err != nil {
		return err
	}
	switch u.Status {
	case store.UploadReceiving:
		var appID *string
		if u.TargetKind == store.UploadVolume {
			a := uploadOptions(u).AppID
			appID = &a
		}
		e.endUpload(ctx, u, store.UploadCancelled, "cancelled", fmt.Sprintf("Cancelled the upload of %s after %d of %d bytes", u.FileName, u.Received, u.FileSize),
			appID, map[string]any{"bytes": u.Received})
		return nil
	case store.UploadProcessing:
		e.mu.Lock()
		cancel := e.restoreCancel[id]
		e.mu.Unlock()
		if cancel == nil {
			return fmt.Errorf("%w: the files are being unpacked and cannot be cancelled now", ErrUploadState)
		}
		cancel()
		return nil
	}
	return ErrUploadState
}

// SweepUploads removes uploads untouched for UploadStaleAfter and received bytes no upload owns.
func (e *Engine) SweepUploads(ctx context.Context) {
	if e.cfg.UploadsDir == "" {
		return
	}
	stale, _ := e.store.ListStaleUploads(ctx, e.now().Add(-UploadStaleAfter))
	for i := range stale {
		u := &stale[i]
		e.endUpload(ctx, u, store.UploadCancelled, "untouched for 24 hours",
			fmt.Sprintf("Removed the upload of %s after 24 hours without a new part (%d of %d bytes)", u.FileName, u.Received, u.FileSize),
			nil, map[string]any{"bytes": u.Received})
	}
	active, err := e.store.ListActiveUploads(ctx)
	if err != nil {
		return
	}
	entries, _ := os.ReadDir(e.cfg.UploadsDir)
	for _, ent := range entries {
		id := strings.TrimSuffix(ent.Name(), ".part")
		if !slices.ContainsFunc(active, func(u store.Upload) bool { return u.ID == id }) {
			_ = os.Remove(filepath.Join(e.cfg.UploadsDir, ent.Name()))
		}
	}
}

// uploadSweepLoop runs SweepUploads every hour.
func (e *Engine) uploadSweepLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.stopCh:
			return
		case <-ticker.C:
			e.SweepUploads(ctx)
		}
	}
}
