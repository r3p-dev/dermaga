package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dermaga/internal/config"
	"dermaga/internal/server"
)

// JOB-3: a timer that fires before the daemon listens waits for it, and never asks twice.
func TestTimerRunWaitsForTheDaemon_JOB3(t *testing.T) {
	daemonRetry = 20 * time.Millisecond
	defer func() { daemonRetry = 2 * time.Second }()
	for _, cmd := range []struct {
		name, lost string
		run        func([]string) error
		want       server.RecoveryRequest
	}{
		{"job", "so the run is lost", runJob, server.RecoveryRequest{Action: "job-run", JobID: "x1"}},
		{"backup", "so the backup run is lost", runBackup, server.RecoveryRequest{Action: "backup-run", DatabaseID: "x1"}},
	} {
		for _, tc := range []struct {
			name           string
			listen, answer bool
			wantErr        string
		}{
			{"the socket appears later", true, true, ""},
			{"no answer", true, false, "did not answer"},
			{"no socket", false, false, cmd.lost},
		} {
			t.Run(cmd.name+"/"+tc.name, func(t *testing.T) {
				run, err := os.MkdirTemp("", "dg") // short: a socket path has at most 107 bytes
				if err != nil {
					t.Fatal(err)
				}
				defer os.RemoveAll(run)
				t.Setenv("HOME", run)
				t.Setenv("XDG_RUNTIME_DIR", run)
				var asked atomic.Int32
				if tc.listen {
					sock := config.ResolvePaths().DaemonSock
					if err := os.MkdirAll(filepath.Dir(sock), 0700); err != nil {
						t.Fatal(err)
					}
					ready := make(chan net.Listener, 1)
					go func() {
						time.Sleep(60 * time.Millisecond)
						l, err := net.Listen("unix", sock)
						ready <- l
						if err != nil {
							return
						}
						for {
							c, err := l.Accept()
							if err != nil {
								return
							}
							asked.Add(1)
							var req server.RecoveryRequest
							if err := json.NewDecoder(c).Decode(&req); err != nil || req != cmd.want {
								t.Errorf("request = %+v, %v", req, err)
							}
							if tc.answer {
								_ = json.NewEncoder(c).Encode(server.RecoveryResponse{Success: true, Message: "ok"})
							}
							_ = c.Close()
						}
					}()
					defer func() {
						if l := <-ready; l != nil {
							_ = l.Close()
						}
					}()
				}
				err = cmd.run([]string{"run", "x1"})
				if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
					t.Errorf("error = %v, want %q", err, tc.wantErr)
				}
				time.Sleep(3 * daemonRetry) // a second request would come now
				if n := asked.Load(); tc.listen && n != 1 {
					t.Errorf("asked %d times, want once", n)
				}
			})
		}
	}
}
