// Package volextract unpacks an uploaded archive or file into a volume (VOL-9). dermaga runs it as
// `dermaga volume-extract` inside `podman unshare`, where the volume's files belong to their container
// user; every path goes through os.Root, so nothing is written outside the volume, also through a symlink.
package volextract

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
)

// Options says what to unpack and where.
type Options struct {
	Format  string // "tar", "tar.gz" or "file"
	Name    string // the file's name, for Format "file"
	Folder  string // relative folder inside the volume; "" is its top
	Keep    bool   // keep files that exist instead of replacing them
	MinFree int64  // stop when the volume's file system has this many free bytes or fewer
}

// Result counts what was written.
type Result struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

const checkEvery = 8 << 20 // bytes written between two free-space checks

// Extract unpacks what open returns into volume/Folder. An archive is read twice: first every entry is
// checked, and a refused entry means nothing is written; then it is written. Each file is written under
// a temporary name and renamed into place. New files get the owner of the volume's top folder.
func Extract(volume string, open func() (io.ReadCloser, error), o Options) (Result, error) {
	folder, err := CleanRelative(o.Folder)
	if err != nil {
		return Result{}, err
	}
	root, err := os.OpenRoot(volume)
	if err != nil {
		return Result{}, err
	}
	defer root.Close()
	w := &writer{volume: volume, keep: o.Keep, minFree: o.MinFree, uid: -1, gid: -1}
	if fi, err := root.Stat("."); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			w.uid, w.gid = int(st.Uid), int(st.Gid)
		}
	}
	if err := w.checkFree(); err != nil {
		return Result{}, err
	}

	switch o.Format {
	case "file":
		if o.Name == "" || o.Name == "." || o.Name == ".." || strings.ContainsAny(o.Name, "/\x00") {
			return Result{}, fmt.Errorf("file name %q refused: it must be a plain name", o.Name)
		}
	case "tar", "tar.gz":
		if err := walk(open, o.Format, func(h *tar.Header, _ io.Reader) error { return w.check(h) }); err != nil {
			return Result{}, err
		}
	default:
		return Result{}, fmt.Errorf("unknown format %q", o.Format)
	}

	if folder != "." {
		if err := w.mkdirs(root, folder); err != nil {
			return Result{}, err
		}
	}
	w.root, err = root.OpenRoot(folder)
	if err != nil {
		return Result{}, err
	}
	defer w.root.Close()

	if o.Format == "file" {
		rc, err := open()
		if err != nil {
			return Result{}, err
		}
		defer rc.Close()
		return w.res, w.file(o.Name, 0644, rc)
	}
	err = walk(open, o.Format, w.write)
	return w.res, err
}

// walk calls fn for each entry of the archive.
func walk(open func() (io.ReadCloser, error), format string, fn func(*tar.Header, io.Reader) error) error {
	rc, err := open()
	if err != nil {
		return err
	}
	defer rc.Close()
	var r io.Reader = rc
	if format == "tar.gz" {
		zr, err := gzip.NewReader(rc)
		if err != nil {
			return fmt.Errorf("not a gzip file: %w", err)
		}
		defer zr.Close()
		r = zr
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading the archive: %w", err)
		}
		if err := fn(h, tr); err != nil {
			return err
		}
	}
}

// CleanRelative returns a relative path that stays below its start, or an error.
func CleanRelative(p string) (string, error) {
	if strings.HasPrefix(p, "/") || strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("path %q refused: it is absolute", p)
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return "", fmt.Errorf("path %q refused: it has a %q part", p, "..")
		}
	}
	return path.Clean("./" + p), nil
}

type writer struct {
	volume  string
	root    *os.Root // the target folder
	keep    bool
	minFree int64
	uid     int
	gid     int
	files   map[string]bool // regular files seen so far, the only targets a hard link may have
	res     Result
	written int64
}

func (w *writer) check(h *tar.Header) error {
	name, err := CleanRelative(h.Name)
	if err != nil {
		return fmt.Errorf("entry %q refused: %v", h.Name, err)
	}
	if w.files == nil {
		w.files = map[string]bool{}
	}
	switch h.Typeflag {
	case tar.TypeReg, tar.TypeDir:
	case tar.TypeSymlink:
		if strings.HasPrefix(h.Linkname, "/") {
			return fmt.Errorf("entry %q refused: symlink to the absolute path %q", h.Name, h.Linkname)
		}
		if to := path.Join(path.Dir(name), h.Linkname); to == ".." || strings.HasPrefix(to, "../") {
			return fmt.Errorf("entry %q refused: symlink %q leaves the target folder", h.Name, h.Linkname)
		}
	case tar.TypeLink:
		target, err := CleanRelative(h.Linkname)
		if err != nil || !w.files[target] {
			return fmt.Errorf("entry %q refused: hard link to %q, which is not a file earlier in the archive", h.Name, h.Linkname)
		}
	default:
		return fmt.Errorf("entry %q refused: devices, FIFOs, sockets and other special files are not unpacked", h.Name)
	}
	if h.Typeflag == tar.TypeReg {
		w.files[name] = true
	}
	return nil
}

func (w *writer) write(h *tar.Header, r io.Reader) error {
	name, _ := CleanRelative(h.Name)
	if name == "." {
		return nil
	}
	perm := fs.FileMode(h.Mode).Perm() // clears set-user-ID, set-group-ID and sticky bits
	switch h.Typeflag {
	case tar.TypeDir:
		return w.mkdirs(w.root, name)
	case tar.TypeReg:
		return w.file(name, perm, r)
	case tar.TypeSymlink, tar.TypeLink:
	default:
		return fmt.Errorf("entry %q refused: special file", h.Name)
	}
	if err := w.mkdirs(w.root, path.Dir(name)); err != nil {
		return err
	}
	if _, err := w.root.Lstat(name); err == nil {
		if w.keep {
			return nil
		}
		if err := w.root.Remove(name); err != nil {
			return fmt.Errorf("replacing %s: %w", name, err)
		}
	}
	var err error
	if h.Typeflag == tar.TypeSymlink {
		err = w.root.Symlink(h.Linkname, name)
	} else {
		target, _ := CleanRelative(h.Linkname)
		err = w.root.Link(target, name)
	}
	if err != nil {
		return fmt.Errorf("writing %s: %w", name, err)
	}
	if h.Typeflag == tar.TypeSymlink {
		w.chown(name)
	}
	w.res.Files++
	return nil
}

func (w *writer) file(name string, perm fs.FileMode, r io.Reader) error {
	if err := w.mkdirs(w.root, path.Dir(name)); err != nil {
		return err
	}
	if w.keep {
		if _, err := w.root.Lstat(name); err == nil {
			return nil
		}
	}
	if err := w.checkFree(); err != nil {
		return err
	}
	tmp := path.Join(path.Dir(name), ".dg-upload-"+path.Base(name))
	f, err := w.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("writing %s: %w", name, err)
	}
	n, err := io.Copy(f, &freeChecker{r: r, w: w})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = w.root.Chmod(tmp, perm) // OpenFile applies the umask
	}
	if err == nil {
		w.chown(tmp)
		err = w.root.Rename(tmp, name)
	}
	if err != nil {
		_ = w.root.Remove(tmp)
		return fmt.Errorf("writing %s: %w", name, err)
	}
	w.res.Files++
	w.res.Bytes += n
	return nil
}

// mkdirs creates each missing folder of dir below root and gives it the volume's owner.
func (w *writer) mkdirs(root *os.Root, dir string) error {
	cur := ""
	for _, part := range strings.Split(path.Clean(dir), "/") {
		if part == "." || part == "" {
			continue
		}
		cur = path.Join(cur, part)
		err := root.Mkdir(cur, 0755)
		if err == nil {
			if w.uid >= 0 {
				_ = root.Lchown(cur, w.uid, w.gid)
			}
			continue
		}
		if !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("creating folder %s: %w", cur, err)
		}
		if fi, err := root.Stat(cur); err != nil || !fi.IsDir() {
			return fmt.Errorf("creating folder %s: a file of that name is in the way", cur)
		}
	}
	return nil
}

func (w *writer) chown(name string) {
	if w.uid >= 0 {
		_ = w.root.Lchown(name, w.uid, w.gid)
	}
}

func (w *writer) checkFree() error {
	if w.minFree <= 0 {
		return nil
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(w.volume, &st); err != nil {
		return err
	}
	if free := int64(st.Bavail) * int64(st.Bsize); free <= w.minFree {
		return fmt.Errorf("stopped: %d bytes free on the disk, %d must stay free (DISK)", free, w.minFree)
	}
	return nil
}

// freeChecker checks the free space every checkEvery bytes while a file is written.
type freeChecker struct {
	r io.Reader
	w *writer
}

func (c *freeChecker) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	before := c.w.written
	c.w.written += int64(n)
	if before/checkEvery != c.w.written/checkEvery {
		if ferr := c.w.checkFree(); ferr != nil {
			return n, ferr
		}
	}
	return n, err
}
