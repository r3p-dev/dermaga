// Package host abstracts interactions with the host operating system, including
// command execution without shell interpolation and atomic file operations.
package host

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Host abstracts host-level interactions for dependency injection and testability.
type Host interface {
	RunCommand(ctx context.Context, name string, args ...string) ([]byte, error)
	RunCommandWithEnv(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
	StreamCommandWithEnv(ctx context.Context, env []string, onLine func(string), name string, args ...string) error
	StreamOutput(ctx context.Context, w io.Writer, name string, args ...string) error
	RunInterruptible(ctx context.Context, stdin io.Reader, out io.Writer, name string, args ...string) error
	WriteFileAtomic(path string, data []byte, perm os.FileMode) error
	ReadFile(path string) ([]byte, error)
	Stat(path string) (os.FileInfo, error)
	Remove(path string) error
	RemoveAll(path string) error
	MkdirAll(path string, perm os.FileMode) error
	ReadDir(path string) ([]os.DirEntry, error)
}

// RealHost implements Host using real OS system calls.
type RealHost struct{}

// NewRealHost returns a Host implementation backed by the actual host OS.
func NewRealHost() *RealHost {
	return &RealHost{}
}

// RunCommand executes a command using an argument slice without shell interpolation (SEC-16).
func (h *RealHost) RunCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	return h.RunCommandWithEnv(ctx, nil, name, args...)
}

// RunCommandWithEnv executes a command with specified environment variables without shell interpolation (SEC-16).
// It returns standard output alone, because callers parse it and Podman also writes warnings to standard error
// when it succeeds. When the command fails, standard error follows, for the message.
func (h *RealHost) RunCommandWithEnv(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		out := append(stdout.Bytes(), stderr.Bytes()...)
		return out, fmt.Errorf("command %s %v failed: %w: %s", name, args, err, string(out))
	}
	return stdout.Bytes(), nil
}

// StreamCommandWithEnv runs a command in its own process group without shell interpolation (SEC-16),
// streaming combined stdout/stderr line by line and killing the process group on ctx cancellation (DEP-6).
func (h *RealHost) StreamCommandWithEnv(ctx context.Context, env []string, onLine func(string), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	killGroupOnCancel(cmd)
	pr, pw, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("creating output pipe: %w", err)
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return fmt.Errorf("starting %s: %w", name, err)
	}
	_ = pw.Close()

	scanner := bufio.NewScanner(pr)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for scanner.Scan() {
		if onLine != nil {
			onLine(scanner.Text())
		}
	}
	scanErr := scanner.Err()
	_ = pr.Close()

	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("command %s %v failed: %w", name, args, err)
	}
	return scanErr
}

func killGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
}

// StreamOutput runs a command without shell interpolation (SEC-16) and copies its raw standard output
// to w as it arrives; standard error only ends up in the returned error. It stops the process group
// when ctx ends or w fails.
func (h *RealHost) StreamOutput(ctx context.Context, w io.Writer, name string, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	killGroupOnCancel(cmd)
	cmd.WaitDelay = 5 * time.Second
	stderr := &tailBuffer{max: 4096}
	out := &cancelOnError{w: w, cancel: cancel}
	cmd.Stdout, cmd.Stderr = out, stderr
	err := cmd.Run()
	if out.err != nil {
		return fmt.Errorf("writing the output of %s: %w", name, out.err)
	}
	if err != nil {
		return fmt.Errorf("command %s failed: %w: %s", name, err, strings.TrimSpace(string(stderr.b)))
	}
	return nil
}

// InterruptGrace is how long RunInterruptible waits after SIGTERM before it kills the command.
const InterruptGrace = 10 * time.Second

// execStopScript finds the process group leader created for a `podman exec` session by its
// DERMAGA_EXEC_TOKEN environment entry and signals that whole group (TERM or KILL). It runs inside
// `podman unshare` so rootless subuid-mapped non-root container processes can be signalled.
// No dynamic values are interpolated into the script; token and signal arrive in $1 and $2.
const execStopScript = `
tok="$1"; sig="$2"
[ -n "$tok" ] || exit 1
case "$sig" in TERM|KILL) ;; *) exit 1 ;; esac
found=0
for p in /proc/[0-9]*; do
  pid=${p#/proc/}
  [ -r "$p/environ" ] || continue
  [ -r "$p/stat" ] || continue
  stat=$(cat "$p/stat" 2>/dev/null) || continue
  rest=${stat##*) }
  set -- $rest
  pgid=${3:-}
  [ "$pgid" = "$pid" ] || continue
  if { tr '\0' '\n' <"$p/environ" | grep -qxF "DERMAGA_EXEC_TOKEN=$tok"; } 2>/dev/null; then
    kill "-$sig" "-$pgid" 2>/dev/null || true
    found=1
  fi
done
[ "$found" = 1 ]
`

func newExecToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func signalPodmanExec(podmanBin, token, sig string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, podmanBin, "unshare", "--", "sh", "-c", execStopScript, "dermaga-exec-stop", token, sig).Run()
}

// RunInterruptible runs a command without shell interpolation (SEC-16), reading stdin (nil: none) and
// copying standard output and error to out. When ctx ends it sends SIGTERM and kills the command
// InterruptGrace later. For `podman exec`, Podman 5.4.2 (Debian 13) does not forward SIGTERM from the
// client into the container, so we tag the session with DERMAGA_EXEC_TOKEN and signal its host
// process group from `podman unshare` (TERM, then KILL after InterruptGrace).
func (h *RealHost) RunInterruptible(ctx context.Context, stdin io.Reader, out io.Writer, name string, args ...string) error {
	var execToken string
	if filepath.Base(name) == "podman" && len(args) >= 2 && args[0] == "exec" {
		execToken = newExecToken()
		tagged := make([]string, 0, len(args)+2)
		tagged = append(tagged, args[0], "-e", "DERMAGA_EXEC_TOKEN="+execToken)
		tagged = append(tagged, args[1:]...)
		args = tagged
	}

	done := make(chan struct{})
	defer close(done)

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error {
		err := cmd.Process.Signal(syscall.SIGTERM)
		if execToken != "" {
			signalPodmanExec(name, execToken, "TERM")
			go func() {
				timer := time.NewTimer(InterruptGrace)
				defer timer.Stop()
				select {
				case <-done:
				case <-timer.C:
					signalPodmanExec(name, execToken, "KILL")
				}
			}()
		}
		return err
	}
	cmd.WaitDelay = InterruptGrace
	if execToken != "" {
		// Leave room for the KILL escalation to run inside podman unshare before Go kills the client.
		cmd.WaitDelay = InterruptGrace + 2*time.Second
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, out, out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("command %s failed: %w", name, err)
	}
	return nil
}

// ExitCode returns the exit code of a command that ran and failed.
func ExitCode(err error) (int, bool) {
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() >= 0 {
		return ee.ExitCode(), true
	}
	return 0, false
}

type cancelOnError struct {
	w      io.Writer
	cancel context.CancelFunc
	err    error
}

func (c *cancelOnError) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if err != nil {
		c.err = err
		c.cancel()
	}
	return n, err
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	b   []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[len(t.b)-t.max:]
	}
	return len(p), nil
}

// WriteFileAtomic writes data to a temporary file in the same directory, fsyncs it,
// renames it to the target path, and fsyncs the parent directory.
func (h *RealHost) WriteFileAtomic(targetPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("creating parent directory %q: %w", dir, err)
	}

	tmpFile, err := os.CreateTemp(dir, ".dermaga-atomic-*")
	if err != nil {
		return fmt.Errorf("creating temp file in %q: %w", dir, err)
	}
	tmpPath := tmpFile.Name()

	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	if err := tmpFile.Chmod(perm); err != nil {
		return fmt.Errorf("setting permissions on %q: %w", tmpPath, err)
	}

	if _, err := tmpFile.Write(data); err != nil {
		return fmt.Errorf("writing data to %q: %w", tmpPath, err)
	}

	if err := tmpFile.Sync(); err != nil {
		return fmt.Errorf("fsyncing file %q: %w", tmpPath, err)
	}

	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("closing temp file %q: %w", tmpPath, err)
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("renaming %q to %q: %w", tmpPath, targetPath, err)
	}

	// Fsync parent directory
	dirFile, err := os.Open(dir)
	if err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}

	return nil
}

// ReadFile reads the named file and returns the contents.
func (h *RealHost) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// Stat returns a FileInfo describing the named file.
func (h *RealHost) Stat(path string) (os.FileInfo, error) {
	return os.Stat(path)
}

// Remove removes the named file or empty directory.
func (h *RealHost) Remove(path string) error {
	return os.Remove(path)
}

// RemoveAll removes path and any children it contains.
func (h *RealHost) RemoveAll(path string) error {
	return os.RemoveAll(path)
}

// MkdirAll creates a directory named path, along with any necessary parents.
func (h *RealHost) MkdirAll(path string, perm os.FileMode) error {
	return os.MkdirAll(path, perm)
}

// ReadDir reads the named directory, returning all its directory entries sorted by filename.
func (h *RealHost) ReadDir(path string) ([]os.DirEntry, error) {
	return os.ReadDir(path)
}
