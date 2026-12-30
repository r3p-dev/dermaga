package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dermaga/internal/store"
)

func TestEnqueue_RefusesAbove95Percent_DISK3(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	ctx := context.Background()
	app := newTestApp(t, s, key, "shop", nil)

	usedPct := "96%"
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return []byte("1000000000 960000000 40000000 " + usedPct + "\n"), nil
		}
		return nil, nil
	}

	if _, err := eng.Enqueue(ctx, app.ID, "manual", "abc1234", "init", ""); err == nil || !strings.Contains(err.Error(), "95%") {
		t.Fatalf("expected >95%% disk refusal, got %v", err)
	}

	// Negative control: 94% succeeds.
	usedPct = "94%"
	if dep, err := eng.Enqueue(ctx, app.ID, "manual", "abc1234", "init", ""); err != nil || dep == nil {
		t.Fatalf("expected 94%% disk to allow Enqueue, got dep=%v err=%v", dep, err)
	}
}

// R7: Enqueue fails closed when disk usage cannot be read, explaining why and what to check.
func TestEnqueue_FailsClosedWhenDiskCheckFails_DISK3(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	ctx := context.Background()
	app := newTestApp(t, s, key, "shopfail", nil)

	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return nil, errors.New("df: permission denied")
		}
		return nil, nil
	}

	_, err := eng.Enqueue(ctx, app.ID, "manual", "abc1234", "init", "")
	if err == nil {
		t.Fatalf("expected Enqueue to fail closed when df fails")
	}
	if !strings.Contains(err.Error(), "disk") || !strings.Contains(err.Error(), "check") {
		t.Fatalf("error should explain why and what to check, got: %v", err)
	}
}

func TestDiskBreakdown_FiveCategories_DISK3(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	ctx := context.Background()
	_ = newTestApp(t, s, key, "shop", nil)

	_ = os.MkdirAll(filepath.Join(eng.cfg.MirrorsDir, "shop.git"), 0700)
	_ = os.WriteFile(filepath.Join(eng.cfg.MirrorsDir, "shop.git", "pack"), make([]byte, 1024), 0600)

	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return []byte("10000000 6000000 4000000 60%\n"), nil
		}
		if name == "podman" && len(args) >= 2 && args[0] == "system" && args[1] == "df" { // Podman 5.4.2
			return []byte(`[{"Type":"Images","RawSize":2000000},{"Type":"Containers","RawSize":500000},{"Type":"Local Volumes","RawSize":300000}]`), nil
		}
		return nil, nil
	}

	rep := eng.DiskBreakdown(ctx)
	if rep.TotalBytes != 10000000 || rep.UsedBytes != 6000000 || rep.UsedPercent != 60 {
		t.Fatalf("unexpected fs totals: %+v", rep)
	}
	if len(rep.Categories) != 5 {
		t.Fatalf("expected 5 categories, got %d", len(rep.Categories))
	}
	if rep.Categories[0].SizeBytes != 2500000 || rep.Categories[2].SizeBytes < 300000 || rep.Categories[3].SizeBytes != 1024 {
		t.Fatalf("sizes: %+v", rep.Categories)
	}
	var sum int64
	for _, c := range rep.Categories {
		sum += c.SizeBytes
	}
	if sum != rep.UsedBytes {
		t.Fatalf("category sum %d != used %d", sum, rep.UsedBytes)
	}
}

// What the clean-up dialog promises: versions outside retention and images without a name, by their own
// size, never one that is kept or in use.
func TestCleanupEstimate_CountsOnlyWhatGoes_DISK3(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	ctx := context.Background()
	app := newTestApp(t, s, key, "shop", nil)
	for i := 1; i <= 8; i++ {
		status := "inactive"
		if i == 8 {
			status = "active"
		}
		if err := s.CreateDeployment(ctx, &store.Deployment{ID: fmt.Sprintf("dep_%d", i), AppID: app.ID, ReleaseNumber: i, Status: status,
			Trigger: "manual", CommitHash: "c", CommitMessage: "m", EnvSnapshotEncrypted: "e", ImageRef: fmt.Sprintf("localhost/dermaga/shop:r%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = s.DB().ExecContext(ctx, `UPDATE apps SET active_release_id = 'dep_8' WHERE id = ?`, app.ID)
	_ = os.MkdirAll(filepath.Join(eng.cfg.BuildsDir, "left"), 0700)
	_ = os.WriteFile(filepath.Join(eng.cfg.BuildsDir, "left", "f"), make([]byte, 500), 0600)

	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		switch cmd := name + " " + strings.Join(args, " "); cmd {
		case "podman images --format json":
			return []byte(`[{"Id":"aaaaaaaaaaaa11","Names":["localhost/dermaga/shop:r1"]},
				{"Id":"bbbbbbbbbbbb11","Names":["localhost/dermaga/shop:r8"],"Containers":1},
				{"Id":"cccccccccccc11"},
				{"Id":"dddddddddddd11","Containers":1},
				{"Id":"eeeeeeeeeeee11","Names":["docker.io/library/other:1"]}]`), nil
		case "podman system df -v":
			return []byte("Images space usage:\n\nREPOSITORY TAG IMAGE ID CREATED SIZE SHARED SIZE UNIQUE SIZE CONTAINERS\n" +
				"localhost/dermaga/shop r1 aaaaaaaaaaaa 3 months 400MB 300MB 100MB 0\n" +
				"localhost/dermaga/shop r8 bbbbbbbbbbbb 3 months 400MB 300MB 101MB 1\n" +
				"<none> <none> cccccccccccc 2 weeks 20MB 10MB 1.5kB 0\n" +
				"<none> <none> dddddddddddd 2 weeks 20MB 10MB 3MB 1\n" +
				"docker.io/library/other 1 eeeeeeeeeeee 2 weeks 20MB 0B 20MB 0\n" +
				"\nContainers space usage:\n\nCONTAINER ID IMAGE COMMAND LOCAL VOLUMES SIZE CREATED STATUS NAMES\n" +
				"ffffffffffff bbbbbbbbbbbb aaaaaaaaaaaa 0 1GB 3 months running app-shop-r8\n" + // never an image, whatever its columns say
				"x y aaaaaaaaaaaa 3 months 400MB 300MB 100MB 0\n" +
				"\nLocal Volumes space usage:\n\nVOLUME NAME LINKS SIZE\ndg-vol-shop 1 5GB\n"), nil
		}
		return nil, nil
	}
	got, err := eng.CleanupEstimate(ctx)
	if err != nil || got != 100_000_000+1500+500 {
		t.Fatalf("estimate = %d, %v", got, err)
	}
}

// Podman 5.4.2 prints every image, then crashes on a container without an image (hook-relay). The file is
// that output from a real server. A list that ends too early gives no number.
func TestCleanupEstimate_PodmanCrashAfterTheImages_DISK3(t *testing.T) {
	_, fh, eng, _ := setupTestEngine(t)
	crash, err := os.ReadFile("testdata/podman-5.4.2-system-df-crash.txt")
	if err != nil {
		t.Fatal(err)
	}
	before, _, _ := strings.Cut(string(crash), "\nContainers space usage:")
	exit125 := errors.New("exit status 125")
	for _, tc := range []struct {
		name, out string
		err       error
		want      int64
	}{
		{"crash after the images", string(crash), exit125, 10_080_000 + 145},
		{"crash inside the images", before[:len(before)/2], exit125, -1},
		{"half a list without an error", before, nil, -1},
	} {
		fh.CommandMock = func(name string, args ...string) ([]byte, error) {
			switch name + " " + strings.Join(args, " ") {
			case "podman images --format json": // socat, and umimaclean r2, without a name
				return []byte(`[{"Id":"ec77a442f81600"},{"Id":"b5a1e29498d000"},{"Id":"211663f24f8e00","Containers":1}]`), nil
			case "podman system df -v":
				return []byte(tc.out), tc.err
			}
			return nil, nil
		}
		got, err := eng.CleanupEstimate(context.Background())
		if tc.want < 0 && err == nil {
			t.Errorf("%s: %d, want an error", tc.name, got)
		}
		if tc.want >= 0 && (err != nil || got != tc.want) {
			t.Errorf("%s: %d, %v; want %d", tc.name, got, err, tc.want)
		}
	}
}

func TestRunCleanup_KeepsLiveAndRollback_DISK1_DISK2(t *testing.T) {
	s, fh, eng, key := setupTestEngine(t)
	ctx := context.Background()
	app := newTestApp(t, s, key, "shop", nil)

	// Create 25 deployments; only newest 20 should keep build_logs after cleanup.
	for i := 1; i <= 25; i++ {
		dep := &store.Deployment{
			ID:                   fmt.Sprintf("dep_%02d", i),
			AppID:                app.ID,
			ReleaseNumber:        i,
			Status:               "inactive",
			Trigger:              "manual",
			CommitHash:           fmt.Sprintf("c%02d", i),
			CommitMessage:        "msg",
			EnvSnapshotEncrypted: "e",
			BuildLogs:            "some build log line",
			ImageRef:             fmt.Sprintf("localhost/dermaga/shop:r%d", i),
		}
		if i == 25 {
			dep.Status = "active"
		}
		if err := s.CreateDeployment(ctx, dep); err != nil {
			t.Fatalf("CreateDeployment %d: %v", i, err)
		}
	}
	_, _ = s.DB().ExecContext(ctx, `UPDATE apps SET active_release_id = ? WHERE id = ?`, "dep_25", app.ID)

	// Create an orphan mirror for a removed app and an active mirror for shop.
	_ = os.MkdirAll(filepath.Join(eng.cfg.MirrorsDir, "shop.git"), 0700)
	_ = os.MkdirAll(filepath.Join(eng.cfg.MirrorsDir, "removed-app.git"), 0700)

	var prunedImage, prunedBuilder bool
	var removedImgs []string
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return []byte("10000000 5000000 5000000 50%\n"), nil
		}
		if name == "podman" && len(args) >= 2 && args[0] == "image" && args[1] == "prune" {
			prunedImage = true
		}
		if name == "podman" && len(args) >= 2 && args[0] == "builder" && args[1] == "prune" {
			prunedBuilder = true
		}
		if name == "podman" && len(args) >= 3 && args[0] == "rmi" {
			removedImgs = append(removedImgs, args[2])
		}
		return nil, nil
	}

	if _, err := eng.RunCleanup(ctx, "panel"); err != nil {
		t.Fatalf("RunCleanup: %v", err)
	}
	if !prunedImage || !prunedBuilder {
		t.Fatalf("expected podman image prune and builder prune, got img=%v builder=%v", prunedImage, prunedBuilder)
	}
	// Live (r25) and last 5 rollback releases (r20..r24) must NEVER be removed.
	for _, img := range removedImgs {
		for keep := 20; keep <= 25; keep++ {
			if img == fmt.Sprintf("localhost/dermaga/shop:r%d", keep) {
				t.Fatalf("cleanup removed retained image %s", img)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(eng.cfg.MirrorsDir, "removed-app.git")); !os.IsNotExist(err) {
		t.Fatalf("expected orphan mirror removed-app.git to be deleted")
	}
	if _, err := os.Stat(filepath.Join(eng.cfg.MirrorsDir, "shop.git")); err != nil {
		t.Fatalf("expected active mirror shop.git to be kept: %v", err)
	}

	// Build logs: r1..r5 cleared, r6..r25 kept.
	d1, _ := s.GetDeployment(ctx, "dep_01")
	d6, _ := s.GetDeployment(ctx, "dep_06")
	if d1.BuildLogs != "" {
		t.Fatalf("expected old build_logs dep_01 to be pruned, got %q", d1.BuildLogs)
	}
	if d6.BuildLogs == "" {
		t.Fatalf("expected recent build_logs dep_06 to be kept")
	}
}

func TestDiskStats_FallsBackToNearestExistingParent(t *testing.T) {
	_, fh, eng, _ := setupTestEngine(t)
	existing := t.TempDir()
	eng.cfg.MirrorsDir = filepath.Join(existing, "cache", "dermaga", "mirrors")

	var gotPath string
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" && len(args) > 0 {
			gotPath = args[len(args)-1]
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		}
		return nil, nil
	}

	pct, ok := eng.DiskUsedPercent(context.Background())
	if !ok || pct != 10 {
		t.Fatalf("DiskUsedPercent = (%d, %v), want (10, true)", pct, ok)
	}
	if gotPath != existing {
		t.Fatalf("df target = %q, want nearest existing parent %q", gotPath, existing)
	}
}
