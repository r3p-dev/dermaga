package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"dermaga/internal/config"
	"dermaga/internal/server"
	"dermaga/internal/volextract"
)

// runVolumeExtract unpacks an uploaded file into a volume (VOL-9). The daemon runs it inside
// `podman unshare`, where the volume's files belong to their container user, and reads the JSON result
// from its last output line.
func runVolumeExtract(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("volume-extract", flag.ContinueOnError)
	volume := fs.String("volume", "", "the volume's folder on the host")
	src := fs.String("src", "", "the uploaded file")
	format := fs.String("format", "", "tar, tar.gz or file")
	fileName := fs.String("name", "", "the file's name (format file)")
	folder := fs.String("folder", "", "folder inside the volume")
	keep := fs.Bool("keep", false, "keep files that exist")
	minFree := fs.Int64("min-free", 0, "stop when the disk has this many free bytes or fewer")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *volume == "" || *src == "" {
		return errors.New("usage: dermaga volume-extract --volume DIR --src FILE --format tar|tar.gz|file [--name N] [--folder F] [--keep] [--min-free BYTES]")
	}
	res, err := volextract.Extract(*volume, func() (io.ReadCloser, error) { return os.Open(*src) },
		volextract.Options{Format: *format, Name: *fileName, Folder: *folder, Keep: *keep, MinFree: *minFree})
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(res)
}

// runJob implements `dermaga job run <id>`, which a job's systemd timer starts (JOB-6): the daemon
// records and runs it.
func runJob(args []string) error {
	if len(args) != 2 || args[0] != "run" {
		return errors.New("usage: dermaga job run <job-id>")
	}
	resp, err := callDaemon(config.ResolvePaths().DaemonSock, server.RecoveryRequest{Action: "job-run", JobID: args[1]})
	if err != nil {
		return fmt.Errorf("the dermaga daemon is not reachable, so the run is lost: %w", err)
	}
	if !resp.Success {
		return errors.New(resp.Message)
	}
	fmt.Println(resp.Message)
	return nil
}

// runBackup implements `dermaga backup run <database-id>`, started by a database's backup systemd timer.
// During boot catch-up (`Persistent=true`), the timer may fire before daemon.sock is listening, so it
// retries briefly before giving up.
func runBackup(args []string) error {
	if len(args) != 2 || args[0] != "run" {
		return errors.New("usage: dermaga backup run <database-id>")
	}
	sock := config.ResolvePaths().DaemonSock
	var resp *server.RecoveryResponse
	var err error
	for attempt := 0; attempt < 15; attempt++ {
		resp, err = callDaemon(sock, server.RecoveryRequest{Action: "backup-run", DatabaseID: args[1]})
		if err == nil {
			break
		}
		if attempt < 14 {
			time.Sleep(2 * time.Second)
		}
	}
	if err != nil {
		return fmt.Errorf("the dermaga daemon is not reachable, so the backup run is lost: %w", err)
	}
	if !resp.Success {
		return errors.New(resp.Message)
	}
	fmt.Println(resp.Message)
	return nil
}
