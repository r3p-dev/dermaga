package volextract

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name, body, link string
	typ              byte
	mode             int64
}

func makeTar(t *testing.T, gz bool, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	var w io.Writer = &buf
	var zw *gzip.Writer
	if gz {
		zw = gzip.NewWriter(&buf)
		w = zw
	}
	tw := tar.NewWriter(w)
	for _, e := range entries {
		typ, mode := e.typ, e.mode
		if typ == 0 {
			typ = tar.TypeReg
		}
		if mode == 0 {
			mode = 0644
		}
		h := &tar.Header{Name: e.name, Typeflag: typ, Mode: mode, Size: int64(len(e.body)), Linkname: e.link}
		if typ != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			_, _ = tw.Write([]byte(e.body))
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if zw != nil {
		_ = zw.Close()
	}
	return buf.Bytes()
}

func source(b []byte) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }
}

func listFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if p != dir {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

// VOL-9: an archive is unpacked into the target folder, gzip while streaming; set-user-ID and
// set-group-ID bits are cleared; Keep leaves existing files alone, Replace swaps them in.
func TestExtractTarAndGzip_VOL9(t *testing.T) {
	for _, gz := range []bool{false, true} {
		vol := t.TempDir()
		if err := os.WriteFile(filepath.Join(vol, "keep.txt"), []byte("old"), 0644); err != nil {
			t.Fatal(err)
		}
		arc := makeTar(t, gz,
			entry{name: "tiles/", typ: tar.TypeDir, mode: 0755},
			entry{name: "tiles/0/0/0.png", body: "png"},
			entry{name: "./bin/run", body: "#!/bin/sh", mode: 06755},
			entry{name: "tiles/latest", typ: tar.TypeSymlink, link: "0/0/0.png"},
			entry{name: "tiles/copy.png", typ: tar.TypeLink, link: "tiles/0/0/0.png"},
		)
		format := "tar"
		if gz {
			format = "tar.gz"
		}
		res, err := Extract(vol, source(arc), Options{Format: format, Folder: "data"})
		if err != nil {
			t.Fatalf("gz=%v: %v", gz, err)
		}
		if res.Files != 4 || res.Bytes != int64(len("png")+len("#!/bin/sh")) {
			t.Errorf("gz=%v: result %+v", gz, res)
		}
		if b, _ := os.ReadFile(filepath.Join(vol, "data/tiles/latest")); string(b) != "png" {
			t.Errorf("gz=%v: symlink reads %q", gz, b)
		}
		if b, _ := os.ReadFile(filepath.Join(vol, "data/tiles/copy.png")); string(b) != "png" {
			t.Errorf("gz=%v: hard link reads %q", gz, b)
		}
		if fi, err := os.Stat(filepath.Join(vol, "data/bin/run")); err != nil || fi.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 || fi.Mode().Perm() != 0755 {
			t.Errorf("gz=%v: mode %v %v", gz, fi.Mode(), err)
		}
		for _, f := range listFiles(t, vol) {
			if strings.Contains(f, ".dg-upload-") {
				t.Errorf("gz=%v: temporary file left: %s", gz, f)
			}
		}
	}

	vol := t.TempDir()
	_ = os.WriteFile(filepath.Join(vol, "a.txt"), []byte("old"), 0644)
	arc := makeTar(t, false, entry{name: "a.txt", body: "new"}, entry{name: "b.txt", body: "b"})
	if _, err := Extract(vol, source(arc), Options{Format: "tar", Keep: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(vol, "a.txt")); string(b) != "old" {
		t.Errorf("keep replaced the file: %q", b)
	}
	if _, err := Extract(vol, source(arc), Options{Format: "tar"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(vol, "a.txt")); string(b) != "new" {
		t.Errorf("replace kept the old file: %q", b)
	}
}

// VOL-9: a refused entry anywhere in the archive means nothing is written, not even the entries before it.
func TestExtractRefusesEscapes_VOL9(t *testing.T) {
	cases := map[string]entry{
		"absolute":              {name: "/etc/passwd", body: "x"},
		"dot-dot":               {name: "a/../../x", body: "x"},
		"symlink absolute":      {name: "l", typ: tar.TypeSymlink, link: "/etc"},
		"symlink leaves":        {name: "a/l", typ: tar.TypeSymlink, link: "../../x"},
		"symlink leaves folder": {name: "l", typ: tar.TypeSymlink, link: "../other"},
		"hard link outside":     {name: "h", typ: tar.TypeLink, link: "../outside"},
		"hard link unknown":     {name: "h", typ: tar.TypeLink, link: "not-in-archive"},
		"device":                {name: "dev", typ: tar.TypeChar},
		"block device":          {name: "blk", typ: tar.TypeBlock},
		"fifo":                  {name: "fifo", typ: tar.TypeFifo},
	}
	for name, bad := range cases {
		vol := t.TempDir()
		arc := makeTar(t, false, entry{name: "first.txt", body: "first"}, bad)
		_, err := Extract(vol, source(arc), Options{Format: "tar", Folder: "data"})
		if err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("%s: %v", name, err)
		}
		if files := listFiles(t, vol); len(files) != 0 {
			t.Errorf("%s: written despite the refusal: %v", name, files)
		}
	}
	// a link inside the archive to a folder, then a file through it, cannot leave the volume either
	vol := t.TempDir()
	outside := t.TempDir()
	arc := makeTar(t, false, entry{name: "d", typ: tar.TypeSymlink, link: "."}, entry{name: "d/x", body: "x"})
	if _, err := Extract(vol, source(arc), Options{Format: "tar"}); err != nil {
		t.Fatalf("a link to its own folder is allowed: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(vol, "out")); err != nil {
		t.Fatal(err)
	}
	arc = makeTar(t, false, entry{name: "out/x", body: "x"})
	if _, err := Extract(vol, source(arc), Options{Format: "tar"}); err == nil {
		t.Error("a link already in the volume led out of it")
	}
	if files := listFiles(t, outside); len(files) != 0 {
		t.Errorf("written outside the volume: %v", files)
	}
}

// VOL-9: single files keep their name; a name with a path is refused; the free-space floor stops the write.
func TestExtractSingleFileAndDiskFloor_VOL9(t *testing.T) {
	vol := t.TempDir()
	if _, err := Extract(vol, source([]byte("dump")), Options{Format: "file", Name: "osm_schema.sql", Folder: "sql"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(vol, "sql/osm_schema.sql")); string(b) != "dump" {
		t.Fatalf("file reads %q", b)
	}
	for _, bad := range []string{"../x", "a/b", "..", "", "."} {
		if _, err := Extract(vol, source([]byte("x")), Options{Format: "file", Name: bad}); err == nil {
			t.Errorf("file name %q accepted", bad)
		}
	}
	for _, bad := range []string{"/abs", "../up", "a/../../b"} {
		if _, err := Extract(vol, source([]byte("x")), Options{Format: "file", Name: "f", Folder: bad}); err == nil {
			t.Errorf("folder %q accepted", bad)
		}
	}
	_, err := Extract(t.TempDir(), source([]byte("x")), Options{Format: "file", Name: "f", MinFree: 1 << 62})
	if err == nil || !strings.Contains(err.Error(), "free") {
		t.Fatalf("disk floor: %v", err)
	}
}
