package host_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/host"
)

func TestRealHost_WriteFileAtomic(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "sub", "test.txt")

	h := host.NewRealHost()
	content := []byte("hello atomic world")
	perm := os.FileMode(0600)

	if err := h.WriteFileAtomic(filePath, content, perm); err != nil {
		t.Fatalf("WriteFileAtomic failed: %v", err)
	}

	read, err := h.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(read) != string(content) {
		t.Errorf("read %q, want %q", string(read), string(content))
	}

	info, err := h.Stat(filePath)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if info.Mode().Perm() != perm {
		t.Errorf("got mode %o, want %o", info.Mode().Perm(), perm)
	}
}

func TestRealHost_RunCommand(t *testing.T) {
	h := host.NewRealHost()
	ctx := context.Background()

	out, err := h.RunCommand(ctx, "echo", "dermaga")
	if err != nil {
		t.Fatalf("RunCommand failed: %v", err)
	}
	if string(out) != "dermaga\n" {
		t.Errorf("got output %q, want %q", string(out), "dermaga\n")
	}
}

func TestFakeHost(t *testing.T) {
	fh := host.NewFakeHost()
	ctx := context.Background()

	_ = fh.WriteFileAtomic("/etc/test.conf", []byte("conf-data"), 0644)
	data, err := fh.ReadFile("/etc/test.conf")
	if err != nil || string(data) != "conf-data" {
		t.Errorf("expected conf-data, got %s (err %v)", string(data), err)
	}

	_, err = fh.RunCommand(ctx, "systemctl", "--user", "status", "test")
	if err != nil {
		t.Fatalf("RunCommand failed: %v", err)
	}
	if len(fh.Commands) != 1 || fh.Commands[0].Name != "systemctl" {
		t.Errorf("command not recorded properly")
	}

	// Test FakeHost ReadDir
	_ = fh.WriteFileAtomic("/etc/foo.conf", []byte("foo"), 0644)
	_ = fh.WriteFileAtomic("/etc/bar.conf", []byte("bar"), 0644)
	_ = fh.WriteFileAtomic("/var/other.conf", []byte("other"), 0644)

	entries, err := fh.ReadDir("/etc")
	if err != nil {
		t.Fatalf("FakeHost ReadDir failed: %v", err)
	}
	if len(entries) != 3 { // test.conf, foo.conf, bar.conf
		t.Fatalf("expected 3 entries in /etc, got %d", len(entries))
	}
	if entries[0].Name() != "bar.conf" || entries[1].Name() != "foo.conf" || entries[2].Name() != "test.conf" {
		t.Errorf("unexpected entry names or order: %v, %v, %v", entries[0].Name(), entries[1].Name(), entries[2].Name())
	}
}

func TestRealHost_ReadDir(t *testing.T) {
	tmpDir := t.TempDir()
	h := host.NewRealHost()

	if err := h.WriteFileAtomic(filepath.Join(tmpDir, "b.txt"), []byte("b"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := h.WriteFileAtomic(filepath.Join(tmpDir, "a.txt"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}

	entries, err := h.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 2 || entries[0].Name() != "a.txt" || entries[1].Name() != "b.txt" {
		t.Errorf("unexpected ReadDir result: %v", entries)
	}
}

// failAfter fails every write once n bytes were accepted, like a closed browser connection.
type failAfter struct{ n int }

func (f *failAfter) Write(p []byte) (int, error) {
	if f.n -= len(p); f.n < 0 {
		return 0, errors.New("connection closed")
	}
	return len(p), nil
}

func TestRealHost_StreamOutput_DB7(t *testing.T) {
	h := host.NewRealHost()
	var out bytes.Buffer
	if err := h.StreamOutput(context.Background(), &out, "printf", `a\000\nb`); err != nil || out.String() != "a\x00\nb" {
		t.Fatalf("raw output = %q, err = %v", out.String(), err)
	}

	out.Reset()
	err := h.StreamOutput(context.Background(), &out, "sh", "-c", "printf partial; echo reason >&2; exit 3")
	if err == nil || !strings.Contains(err.Error(), "reason") || out.String() != "partial" {
		t.Fatalf("stderr must be in the error only: out=%q err=%v", out.String(), err)
	}

	// both endless commands must end, with their children
	start := time.Now()
	if err := h.StreamOutput(context.Background(), &failAfter{n: 1 << 16}, "sh", "-c", "yes; true"); err == nil || !strings.Contains(err.Error(), "connection closed") {
		t.Fatalf("a failed write must stop the command: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := h.StreamOutput(ctx, io.Discard, "sh", "-c", "sleep 60; true"); err == nil {
		t.Fatal("a cancelled command must return an error")
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("stopping took %s", d)
	}
}

// JOB-3, DB-10: a time limit or Cancel ends the command with SIGTERM, which `podman exec` passes into the
// container (SIGKILL would stop only the podman client and leave the command running there).
func TestRealHost_RunInterruptible_JOB3(t *testing.T) {
	h := host.NewRealHost()
	var out bytes.Buffer
	err := h.RunInterruptible(context.Background(), strings.NewReader("from stdin\n"), &out, "sh", "-c", "cat; echo err >&2; exit 3")
	if !strings.Contains(out.String(), "from stdin") || !strings.Contains(out.String(), "err") {
		t.Fatalf("output %q", out.String())
	}
	if code, ok := host.ExitCode(err); !ok || code != 3 {
		t.Fatalf("exit code %d %v: %v", code, ok, err)
	}

	out.Reset()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = h.RunInterruptible(ctx, nil, &out, "sh", "-c", `trap 'echo got-term; kill $! 2>/dev/null; exit 143' TERM; echo started; sleep 30 & wait`)
	if err == nil || !strings.Contains(out.String(), "got-term") {
		t.Fatalf("not ended by SIGTERM: %v %q", err, out.String())
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
}
