package store

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

// A transaction that reads before it writes must wait for a concurrent writer (busy_timeout),
// not fail with SQLITE_BUSY: CI saw "creating deployment: database is locked (5)" when an app
// was created while the daemon wrote audit rows (run 50230644699).
func TestConcurrentWriteTransactionsWaitInsteadOfBusy(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	const apps, perApp = 8, 15
	for i := range apps {
		if err := st.CreateApp(ctx, testApp(fmt.Sprintf("busy%d", i))); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	errs := make(chan error, apps*perApp*2)
	for i := range apps {
		wg.Add(2)
		go func() { // read-then-write transactions, like Enqueue
			defer wg.Done()
			for j := range perApp {
				dep := &Deployment{ID: fmt.Sprintf("dep_%d_%d", i, j), AppID: fmt.Sprintf("app_busy%d", i), Status: "queued", Trigger: "manual"}
				if err := st.CreateDeploymentWithNextRelease(ctx, dep); err != nil {
					errs <- fmt.Errorf("deployment %s: %w", dep.ID, err)
				}
			}
		}()
		go func() { // plain writes from elsewhere in the daemon
			defer wg.Done()
			for j := range perApp {
				if err := st.RecordAudit(ctx, "daemon", "test", "busy_probe", fmt.Sprintf("write %d/%d", i, j), nil, nil); err != nil {
					errs <- fmt.Errorf("audit %d/%d: %w", i, j, err)
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	n := 0
	for err := range errs {
		if n < 3 {
			t.Error(err)
		}
		n++
	}
	if n > 0 {
		t.Fatalf("%d of %d writes failed", n, apps*perApp*2)
	}
}
