package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// registryWait bounds all registry requests of one panel request.
const registryWait = 45 * time.Second

// registryContext lets a request outlast the panel's 15 s limits (SEC-15) while a slow registry answers.
// Call it after the body is read.
func registryContext(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(registryWait + 15*time.Second))
	_ = rc.SetReadDeadline(time.Time{})
	return context.WithTimeout(r.Context(), registryWait)
}

func (s *Server) handleInspectImage(w http.ResponseWriter, r *http.Request) {
	var req InspectImageRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	rctx, cancel := registryContext(w, r)
	defer cancel()
	res, err := s.cfg.Registry.InspectImage(rctx, req.ImageRef)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, InspectImageResponse{
		ImageRef:      res.ImageRef,
		Digest:        res.Digest,
		PinnedRef:     res.PinnedRef,
		SuggestedPort: res.SuggestedPort,
	})
}

func (s *Server) handleCheckImageDigest(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	if app.SourceType != store.SourceTypeImage {
		writeError(w, http.StatusBadRequest, "digest checks apply only to image-based apps")
		return
	}
	rctx, cancel := registryContext(w, r)
	defer cancel()
	res, err := s.cfg.Registry.InspectImage(rctx, app.ImageRef)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	hasUpdate := res.Digest != app.ImageDigest
	if hasUpdate {
		app.ImageRef = res.ImageRef
		app.ImageDigest = res.Digest
		if err := s.cfg.Store.UpdateAppSettings(r.Context(), app); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save updated digest")
			return
		}
		_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "image_digest_check",
			fmt.Sprintf("Updated pinned digest for %s (%s)", app.Name, res.Digest), &app.ID, nil)
	}
	writeJSON(w, http.StatusOK, CheckDigestResponse{
		ImageRef:      res.ImageRef,
		CurrentDigest: app.ImageDigest,
		LatestDigest:  res.Digest,
		HasUpdate:     hasUpdate,
	})
}

func (s *Server) handleListVolumes(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	vols, total, err := s.cfg.Store.ListVolumesPage(r.Context(), page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list volumes")
		return
	}
	out := make([]VolumeInfo, 0, len(vols))
	for _, v := range vols {
		var sz int64
		if s.cfg.Deploy != nil {
			sz = s.cfg.Deploy.VolumeSizeBytes(r.Context(), v.Name)
		}
		out = append(out, VolumeInfo{
			ID:        v.ID,
			Name:      v.Name,
			CreatedAt: v.CreatedAt,
			AppID:     v.AppID,
			AppName:   v.AppName,
			MountPath: v.MountPath,
			SizeBytes: sz,

			DatabaseName: v.DatabaseName,
			Description:  v.Description,
		})
	}
	writeJSON(w, http.StatusOK, VolumesListResponse{
		Volumes: out,
		Total:   total,
		Limit:   page.Limit,
		Offset:  page.Offset,
	})
}

func (s *Server) handleCreateVolume(w http.ResponseWriter, r *http.Request) {
	var req CreateVolumeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	volName := strings.TrimSpace(req.Name)
	if err := name.Validate(volName); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  "validation failed",
			"fields": map[string]string{"name": err.Error()},
		})
		return
	}
	if _, err := s.cfg.Store.GetVolumeByName(r.Context(), volName); err == nil {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":  "validation failed",
			"fields": map[string]string{"name": fmt.Sprintf("volume %q already exists", volName)},
		})
		return
	}
	vol := &store.Volume{
		ID:   "vol_" + newRandomHex(12),
		Name: volName,
	}
	if err := s.cfg.Store.CreateVolume(r.Context(), vol); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create volume")
		return
	}
	if err := s.ensureVolumeUnitOnHost(vol.Name); err != nil {
		_ = s.cfg.Store.DeleteVolume(r.Context(), vol.ID)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "volume_create",
		fmt.Sprintf("Created volume %s", vol.Name), nil, nil)
	writeJSON(w, http.StatusCreated, VolumeInfo{
		ID:        vol.ID,
		Name:      vol.Name,
		CreatedAt: vol.CreatedAt,
	})
}

func (s *Server) handleDeleteVolume(w http.ResponseWriter, r *http.Request) {
	vol, err := s.cfg.Store.GetVolume(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "volume not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load volume")
		return
	}
	if vol.AppName != nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("volume %q is attached to %s; detach it first", vol.Name, *vol.AppName))
		return
	}
	if vol.DatabaseName != nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("volume %q holds the data of database %s; delete the database first", vol.Name, *vol.DatabaseName))
		return
	}
	var req DeleteVolumeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ConfirmName != vol.Name {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("type %q to confirm deletion", vol.Name))
		return
	}
	if s.cfg.Deploy != nil {
		err = s.cfg.Deploy.DeleteVolume(r.Context(), vol.ID)
	} else {
		err = s.cfg.Store.DeleteVolume(r.Context(), vol.ID)
	}
	if errors.Is(err, store.ErrVolumeAttached) || errors.Is(err, store.ErrVolumeOfDatabase) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete volume")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "volume_delete",
		fmt.Sprintf("Deleted volume %s", vol.Name), nil, nil)
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleListAppVolumes(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	vols, err := s.cfg.Store.ListAppVolumes(r.Context(), app.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list app volumes")
		return
	}
	out := make([]AppVolumeInfo, 0, len(vols))
	for _, v := range vols {
		var sz int64
		ready := true
		readyErr := ""
		if s.cfg.Deploy != nil {
			sz = s.cfg.Deploy.VolumeSizeBytes(r.Context(), v.VolumeName)
			ready, readyErr = s.cfg.Deploy.VolumeReady(r.Context(), v.VolumeName)
		}
		out = append(out, AppVolumeInfo{
			ID:          v.ID,
			AppID:       v.AppID,
			VolumeID:    v.VolumeID,
			VolumeName:  v.VolumeName,
			MountPath:   v.MountPath,
			ReadOnly:    v.ReadOnly,
			SizeBytes:   sz,
			Ready:       ready,
			ReadyError:  readyErr,
			Description: v.Description,
			CreatedAt:   v.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"volumes": out})
}

func (s *Server) handleAttachAppVolume(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	var req AttachVolumeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	mountPath := strings.TrimSpace(req.MountPath)
	if err := quadlet.ValidateMountPath(mountPath); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  "validation failed",
			"fields": map[string]string{"mount_path": err.Error()},
		})
		return
	}

	desc, descMsg := checkDescription(req.Description)
	if descMsg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": map[string]string{"description": descMsg}})
		return
	}

	volID := strings.TrimSpace(req.VolumeID)
	if volID == "" {
		volName := strings.TrimSpace(req.Name)
		if err := name.Validate(volName); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":  "validation failed",
				"fields": map[string]string{"name": err.Error()},
			})
			return
		}
		if existing, err := s.cfg.Store.GetVolumeByName(r.Context(), volName); err == nil {
			volID = existing.ID
		} else {
			vol := &store.Volume{ID: "vol_" + newRandomHex(12), Name: volName, Description: desc}
			if err := s.cfg.Store.CreateVolume(r.Context(), vol); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to create volume")
				return
			}
			_ = s.ensureVolumeUnitOnHost(vol.Name)
			volID = vol.ID
		}
	}

	av := &store.AppVolume{
		ID:        "av_" + newRandomHex(12),
		AppID:     app.ID,
		VolumeID:  volID,
		MountPath: mountPath,
		ReadOnly:  req.ReadOnly,
	}
	err = s.cfg.Store.AttachVolume(r.Context(), av)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "volume not found")
		return
	}
	if errors.Is(err, store.ErrVolumeAlreadyAttached) || errors.Is(err, store.ErrMountPathInUse) || errors.Is(err, store.ErrVolumeOfDatabase) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to attach volume")
		return
	}
	ready := true
	readyErr := ""
	if s.cfg.Deploy != nil {
		if err := s.cfg.Deploy.EnsureVolumeReady(r.Context(), av.VolumeName); err != nil {
			// Best-effort when no user systemd bus is running (e.g. headless e2e tests);
			// deploy also ensures the volume unit and service before starting the app.
			slog.Warn("failed to prepare volume unit on host after attach", "volume", av.VolumeName, "app", app.Name, "err", err)
			ready = false
			readyErr = err.Error()
		}
	}
	mode := ""
	if av.ReadOnly {
		mode = " (read-only)"
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "volume_attach",
		fmt.Sprintf("Attached volume %s at %s on %s%s", av.VolumeName, av.MountPath, app.Name, mode), &app.ID, nil)
	writeJSON(w, http.StatusCreated, AppVolumeInfo{
		ID:          av.ID,
		AppID:       av.AppID,
		VolumeID:    av.VolumeID,
		VolumeName:  av.VolumeName,
		MountPath:   av.MountPath,
		ReadOnly:    av.ReadOnly,
		Ready:       ready,
		ReadyError:  readyErr,
		Description: av.Description,
		CreatedAt:   av.CreatedAt,
	})
}

func (s *Server) handleDetachAppVolume(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load app")
		return
	}
	volID := r.PathValue("volumeId")
	err = s.cfg.Store.DetachVolume(r.Context(), app.ID, volID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "volume attachment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to detach volume")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "volume_detach",
		fmt.Sprintf("Detached volume %s from %s", volID, app.Name), &app.ID, nil)
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) ensureVolumeUnitOnHost(volName string) error {
	if s.cfg.Host == nil {
		return nil
	}
	quadletDir := ""
	if s.cfg.Deploy != nil {
		// Deploy engine ensures units at deploy time too; write when QuadletDir is known via reconciler/home.
		return nil
	}
	_ = filepath.Join(quadletDir, name.VolumeQuadletFilename(volName))
	return nil
}
