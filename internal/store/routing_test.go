package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dermaga/internal/store"
)

// TestStoreMigration0006To0007_DEC43 upgrades a 0006 database: an existing app gets the defaults
// (server headers, compression on, server rate limit), as the owner decided for M8.
func TestStoreMigration0006To0007_DEC43(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v6.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0001_init.sql", "0002_sessions_metadata.sql", "0003_github.sql", "0004_m6_apps_deploy.sql", "0005_m7_releases.sql", "0006_m8_domains.sql"} {
		b, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rawDB.Exec(string(b)); err != nil {
			t.Fatalf("exec %s: %v", name, err)
		}
	}
	for _, q := range []string{
		`INSERT INTO schema_migrations (version) VALUES (1), (2), (3), (4), (5), (6)`,
		`INSERT INTO apps (id, name, repo_owner, repo_name, port, health_type) VALUES ('app_1', 'web', 'octo', 'web', 8080, 'http')`,
	} {
		if _, err := rawDB.Exec(q); err != nil {
			t.Fatalf("seeding v6: %v\n%s", err, q)
		}
	}
	_ = rawDB.Close()

	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("upgrade 0006->0007: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	if ver, err := s.CurrentVersion(ctx); err != nil || ver != 10 {
		t.Fatalf("expected version 10, got %d (err=%v)", ver, err)
	}
	app, err := s.GetApp(ctx, "app_1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(app.Routing, store.DefaultRouting()) || !app.Routing.Compress || app.Routing.RateLimit != store.RateLimitDefault {
		t.Fatalf("existing app must get the defaults, got %+v", app.Routing)
	}
}

// TestSetAppRouting_APP4: routing round-trips, and the hashes never appear in the app's JSON.
func TestSetAppRouting_APP4(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	app := &store.App{ID: "app_r", Name: "routed", RepoOwner: "o", RepoName: "r", Port: 8080, HealthType: "none"}
	if err := s.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	want := store.AppRouting{
		OwnHeaders: true, Headers: []store.Header{{Name: "Content-Security-Policy", Value: "default-src 'self'"}, {Name: "Server", Value: ""}},
		RateLimit: store.RateLimitCustom, RateAverage: 10, RateBurst: 20,
		BasicAuth:   []store.BasicAuthUser{{Username: "alice", Hash: "$2a$05$secrethashvalue"}},
		IPAllowList: []string{"10.0.0.0/8"}, MaxBodyMB: 8,
	}
	if err := s.SetAppRouting(ctx, app.ID, want); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetApp(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Routing, want) {
		t.Fatalf("routing round trip:\n got %+v\nwant %+v", got.Routing, want)
	}
	out, _ := json.Marshal(got)
	if strings.Contains(string(out), "secrethash") || strings.Contains(string(out), "alice") {
		t.Fatalf("app JSON leaks routing: %s", out)
	}
	if err := s.SetAppRouting(ctx, "missing", want); err != store.ErrNotFound {
		t.Fatalf("unknown app: %v", err)
	}
}

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
