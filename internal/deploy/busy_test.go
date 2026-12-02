package deploy

import (
	"strings"
	"testing"
)

func TestBusyNamesWhatRunsUPD2(t *testing.T) {
	e := NewEngine(nil, nil, nil, nil, Config{})
	if got := e.Busy(); got != "" {
		t.Fatalf("idle engine: %q", got)
	}

	e.pending["app1"] = "dep1"
	if got := e.Busy(); !strings.Contains(got, "queued") {
		t.Fatalf("queued deployment: %q", got)
	}
	delete(e.pending, "app1")

	e.activeDepID = "dep2"
	if got := e.Busy(); !strings.Contains(got, "building") {
		t.Fatalf("active deployment: %q", got)
	}
	e.activeDepID = ""

	for kind, word := range map[string]string{LockRelease: "release", LockRollback: "rollback", LockRoute: "route", LockWatcher: "route"} {
		if err := e.tryLockApp("app1", kind); err != nil {
			t.Fatal(err)
		}
		if got := e.Busy(); !strings.Contains(got, word) {
			t.Errorf("lock %s: %q", kind, got)
		}
		e.unlockApp("app1")
	}
	if got := e.Busy(); got != "" {
		t.Fatalf("after unlocking: %q", got)
	}
}
