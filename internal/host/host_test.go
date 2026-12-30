package host_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

// Podman writes warnings to standard error also when it succeeds; what callers parse must not have them.
func TestRealHost_RunCommand_StderrIsNotOutput(t *testing.T) {
	h := host.NewRealHost()
	ctx := context.Background()
	const both = `echo 'level=warning msg="old setting"' >&2; echo '[{"Id":"a"}]'; echo later >&2; exit "$1"`

	out, err := h.RunCommand(ctx, "sh", "-c", both, "sh", "0")
	if err != nil || string(out) != "[{\"Id\":\"a\"}]\n" {
		t.Errorf("a command that succeeds: got %q, %v; want its standard output alone", out, err)
	}
	out, err = h.RunCommand(ctx, "sh", "-c", both, "sh", "3")
	if want := "[{\"Id\":\"a\"}]\nlevel=warning msg=\"old setting\"\nlater\n"; string(out) != want {
		t.Errorf("a command that fails: got %q, want standard output and then the messages", out)
	}
	if err == nil || !strings.Contains(err.Error(), "old setting") {
		t.Errorf("the error does not have the messages: %v", err)
	}
	if code, ok := host.ExitCode(err); !ok || code != 3 {
		t.Errorf("exit code %d, %v", code, ok)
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

// JOB-3, DB-10: on Podman 5.4.2 (Debian 13), SIGTERM to the `podman exec` client is not forwarded into
// the container. RunInterruptible must find the exec session by DERMAGA_EXEC_TOKEN via `podman unshare`
// and signal its process group (TERM, then KILL after grace).
func TestRealHost_RunInterruptible_PodmanExecStopsGroup(t *testing.T) {
	binDir := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	childReady := filepath.Join(t.TempDir(), "child.ready")
	unshareLog := filepath.Join(t.TempDir(), "unshare.log")
	podmanPath := filepath.Join(binDir, "podman")

	// Fake podman:
	// - "exec": ignores SIGTERM on the client (like Podman 5.4.2) and spawns a detached session
	//   inheriting -e DERMAGA_EXEC_TOKEN=<tok>, plus a background sleep child in the same group.
	// - "unshare": logs the invocation and signals the process group matching DERMAGA_EXEC_TOKEN.
	fakePodman := `#!/bin/sh
sub="$1"; shift
case "$sub" in
  exec)
    tok=""
    while [ $# -gt 0 ]; do
      case "$1" in
        -e)
          case "$2" in
            DERMAGA_EXEC_TOKEN=*) tok="${2#DERMAGA_EXEC_TOKEN=}" ;;
          esac
          shift 2
          ;;
        -i) shift ;;
        *) break ;;
      esac
    done
    # Launch a new session leader whose pgid is its own pid, mimicking crun+conmon exec.
    DERMAGA_EXEC_TOKEN="$tok" setsid sh -c '
      echo $$ > "` + pidFile + `"
      sleep 60 &
      echo "$!" >> "` + pidFile + `"
      : > "` + childReady + `"
      wait
    ' &
    child=$!
    # Ignore TERM only on the fake podman client (after spawning child), like Podman 5.4.2.
    trap '' TERM
    wait "$child"
    ;;
  unshare)
    echo "$@" >> "` + unshareLog + `"
    if [ "${1:-}" = "--" ]; then shift; fi
    exec "$@"
    ;;
esac
`
	if err := os.WriteFile(podmanPath, []byte(fakePodman), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	h := host.NewRealHost()
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- h.RunInterruptible(ctx, nil, &out, "podman", "exec", "fake-container", "sh", "-c", "sleep 60")
	}()

	// Wait until the detached exec session and its background child are running.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(childReady); err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("fake exec session did not start in time")
		}
		time.Sleep(25 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected error from cancelled podman exec")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("RunInterruptible did not finish after cancel")
	}

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Fields(string(raw)) {
		var pid int
		if _, err := fmt.Sscanf(line, "%d", &pid); err != nil {
			continue
		}
		// Give the kernel a brief moment to finish terminating and reaping siblings in the group.
		deadline := time.Now().Add(2 * time.Second)
		for {
			if err := syscall.Kill(pid, 0); err != nil {
				break
			}
			if stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
				if idx := strings.LastIndex(string(stat), ") "); idx >= 0 && len(stat) > idx+2 && stat[idx+2] == 'Z' {
					break
				}
			}
			if time.Now().After(deadline) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Fatalf("exec process %d is still alive after RunInterruptible returned", pid)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
}
