package deploy

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

// scramAccepts checks a password against what PostgreSQL stores, independently of scramVerifier.
func scramAccepts(verifier, password string) bool {
	rest, ok := strings.CutPrefix(verifier, "SCRAM-SHA-256$4096:")
	saltText, keys, ok2 := strings.Cut(rest, "$")
	storedText, _, ok3 := strings.Cut(keys, ":")
	salt, err := base64.StdEncoding.DecodeString(saltText)
	stored, err2 := base64.StdEncoding.DecodeString(storedText)
	if !ok || !ok2 || !ok3 || err != nil || err2 != nil {
		return false
	}
	salted, _ := pbkdf2.Key(sha256.New, password, salt, 4096, 32)
	h := hmac.New(sha256.New, salted)
	h.Write([]byte("Client Key"))
	want := sha256.Sum256(h.Sum(nil))
	return hmac.Equal(want[:], stored)
}

// RFC 7677 §3 gives the stored key for password "pencil": the check itself is checked first.
func TestScramVerifier_DB13(t *testing.T) {
	const rfc = "SCRAM-SHA-256$4096:W22ZaJ0SNY7soEsUEjb6gQ==$WG5d8oPm3OtcPnkdi4Uo7BkeZkBFzpcXkuLmtbsT4qY=:wfPLwcE6nTWhTAmQ7tl2KeoiWGPlZqQxSrmfPwDl2dU="
	if !scramAccepts(rfc, "pencil") || scramAccepts(rfc, "pencil2") {
		t.Fatal("the test's own check is wrong")
	}
	v, err := scramVerifier("pencil-case-42")
	if err != nil || !scramAccepts(v, "pencil-case-42") || scramAccepts(v, "pencil") {
		t.Fatalf("verifier %q: %v", v, err)
	}
}

// passwordWorld is a PostgreSQL that checks passwords and app containers that keep the environment they
// were started with. All fields are read and written under the FakeHost's own calls.
type passwordWorld struct {
	s        *store.Store
	e        *Engine
	fh       *host.FakeHost
	verifier string
	apps     map[string]string // container → the env file it started with
	refuse   func(line string) bool
	onAlter  func() error
}

func setupPasswordWorld(t *testing.T, appNames ...string) (*passwordWorld, *store.Database) {
	t.Helper()
	s, fh, e, key, ctx := startedEngine(t)
	e.cfg.DatabaseReadyTimeout = 50 * time.Millisecond
	w := &passwordWorld{s: s, e: e, fh: fh, apps: map[string]string{}}
	f := &fakeDBHost{volumes: map[string]bool{}}
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) { // holds fh's lock
		line := cmd + " " + strings.Join(args, " ")
		if w.refuse != nil && w.refuse(line) {
			return []byte("refused"), errors.New("exit status 1")
		}
		if cmd == "systemctl" && len(args) == 3 && (args[1] == "start" || args[1] == "restart") && strings.HasPrefix(args[2], "app-") {
			c := strings.TrimSuffix(args[2], ".service")
			unit, release, _ := strings.Cut(strings.TrimPrefix(c, "app-"), "-r")
			for path, data := range fh.Files {
				if strings.HasPrefix(path, e.cfg.EnvDir) && strings.Contains(path, unit) && strings.Contains(filepath.Base(path), release) {
					w.apps[c] = string(data)
				}
			}
		}
		if strings.HasPrefix(line, "podman inspect --format {{json .Config.Env}} ") {
			return json.Marshal(strings.Split(w.apps[args[3]], "\n"))
		}
		if strings.HasSuffix(line, "-qAtc SELECT 1") && strings.Contains(line, "--env PGPASSWORD") {
			env := fh.Commands[len(fh.Commands)-1].Env
			if len(env) != 1 || !scramAccepts(w.verifier, strings.TrimPrefix(env[0], "PGPASSWORD=")) {
				return []byte("password authentication failed"), errors.New("exit status 2")
			}
		}
		return f.run(cmd, args...)
	}
	fh.InterruptibleMock = func(_ context.Context, stdin io.Reader, _ io.Writer, _ string, _ ...string) error {
		b, _ := io.ReadAll(stdin)
		_, rest, ok := strings.Cut(string(b), `ALTER ROLE "dermaga" PASSWORD '`)
		if !ok {
			return nil
		}
		w.verifier, _, _ = strings.Cut(rest, "'")
		if w.onAlter != nil {
			return w.onAlter()
		}
		return nil
	}
	db := createDatabase(t, s, e, "main")
	w.verifier, _ = scramVerifier(w.password(t, db.ID))
	for _, n := range appNames {
		app := newTestApp(t, s, key, n, map[string]string{"APP": n})
		if err := e.LinkDatabase(ctx, app.ID, db.ID); err != nil {
			t.Fatal(err)
		}
		deployAndWait(t, s, e, app.ID, "c1", "active")
	}
	return w, db
}

func (w *passwordWorld) password(t *testing.T, id string) string {
	t.Helper()
	db, err := w.s.GetDatabase(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	cred, err := OpenDatabaseCredentials(w.e.cfg.MasterKey, db)
	if err != nil {
		t.Fatal(err)
	}
	return cred.Password
}

// agree fails unless PostgreSQL, dermaga, every live container and every stored version have want.
func (w *passwordWorld) agree(t *testing.T, id, want, not string) {
	t.Helper()
	if got := w.password(t, id); got != want {
		t.Errorf("dermaga stores another password")
	}
	if !scramAccepts(w.verifier, want) {
		t.Errorf("PostgreSQL has another password")
	}
	db, _ := w.s.GetDatabase(context.Background(), id)
	m, _ := OpenEnvMap(w.e.cfg.MasterKey, databaseCredentialsColumn, db.CredentialsEncrypted)
	if len(m) != 3 {
		t.Errorf("the change is still marked as unfinished")
	}
	if still, err := w.e.appsWith(context.Background(), not); err != nil || len(still) != 0 {
		t.Errorf("%d apps run with the other password (%v)", len(still), err)
	}
	versions, _ := w.s.ListEnvVersions(context.Background())
	with := 0
	for _, v := range versions {
		vars, _ := OpenEnvMap(w.e.cfg.MasterKey, "env_encrypted", v.EnvEncrypted)
		for k, val := range vars {
			if strings.Contains(val, not) {
				t.Errorf("a stored version has the other password in %s", k)
			}
		}
		if vars["PGPASSWORD"] == want && strings.Contains(vars["DATABASE_URL"], ":"+want+"@") {
			with++
		}
	}
	apps, _ := w.s.ListApps(context.Background())
	if with < len(apps) {
		t.Errorf("%d stored versions have the password, want at least %d", with, len(apps))
	}
}

const newPassword = "a-new.password_42~"

func TestChangePassword_DB13(t *testing.T) {
	w, db := setupPasswordWorld(t, "shop", "blog")
	old := w.password(t, db.ID)
	if err := w.e.ChangeDatabasePassword(context.Background(), db.ID, newPassword); err != nil {
		t.Fatal(err)
	}
	if got := waitDatabaseIdle(t, w.s, w.e, db.ID); got.LastError != "" {
		t.Fatal(got.LastError)
	}
	w.agree(t, db.ID, newPassword, old)
	for _, c := range w.fh.Calls() {
		if line := strings.Join(c.Args, " "); strings.Contains(line, newPassword) || strings.Contains(line, old) {
			t.Errorf("a password is in the arguments of %s", c.Name)
		}
	}
	logs, _ := w.s.ListAuditLogs(context.Background(), store.AuditFilter{Limit: 100})
	for _, l := range logs {
		if strings.Contains(l.Description, newPassword) {
			t.Error("the password is in Activity")
		}
	}
}

// Whatever fails, the database and every app end with the same, old password.
func TestChangePasswordUndone_DB13(t *testing.T) {
	for what, arrange := range map[string]func(w *passwordWorld){
		"PostgreSQL refuses": func(w *passwordWorld) {
			first := true
			w.onAlter = func() error {
				if first {
					first = false
					return errors.New("ERROR: the connection was closed")
				}
				return nil
			}
		},
		"the new password opens nothing": func(w *passwordWorld) {
			first := true
			w.refuse = func(line string) bool {
				bad := first && strings.HasSuffix(line, "-qAtc SELECT 1") && strings.Contains(line, "--env PGPASSWORD")
				if bad {
					first = false
				}
				return bad
			}
		},
		"the second app does not start": func(w *passwordWorld) {
			w.refuse = func(line string) bool { return line == "systemctl --user is-active app-blog-r2.service" }
		},
	} {
		t.Run(what, func(t *testing.T) {
			w, db := setupPasswordWorld(t, "shop", "blog")
			old := w.password(t, db.ID)
			arrange(w)
			if err := w.e.ChangeDatabasePassword(context.Background(), db.ID, newPassword); err != nil {
				t.Fatal(err)
			}
			got := waitDatabaseIdle(t, w.s, w.e, db.ID)
			if !strings.Contains(got.LastError, "The old password is back") {
				t.Errorf("reason: %q", got.LastError)
			}
			w.agree(t, db.ID, old, newPassword)
		})
	}
}

// A daemon that stopped in the middle goes back to the old password when it starts again, from each step.
func TestChangePasswordAfterStop_DB13(t *testing.T) {
	for _, step := range []string{"PostgreSQL has it", "stored", "one app has it"} {
		t.Run(step, func(t *testing.T) {
			w, db := setupPasswordWorld(t, "shop", "blog")
			ctx := context.Background()
			db, _ = w.s.GetDatabase(ctx, db.ID)
			was, _ := OpenDatabaseCredentials(w.e.cfg.MasterKey, db)
			now := was
			now.Password = newPassword
			if err := w.e.saveCredentials(ctx, db, was, credNew, newPassword, nil); err != nil {
				t.Fatal(err)
			}
			if err := w.e.setServerPassword(ctx, db, now); err != nil {
				t.Fatal(err)
			}
			if step != "PostgreSQL has it" {
				if err := w.e.moveToPassword(ctx, db, was, now, credOld); err != nil {
					t.Fatal(err)
				}
			}
			if step == "one app has it" {
				dep, err := w.e.FreshCopy(ctx, "app_shop", "admin")
				if err != nil {
					t.Fatal(err)
				}
				waitForStatus(t, w.s, dep.ID, "active")
				waitIdle(t, w.e, "app_shop")
				if moved, _ := w.e.appsWith(ctx, newPassword); len(moved) != 1 {
					t.Fatalf("%d apps moved, want 1", len(moved))
				}
			}
			w.e.settleDatabases(ctx)
			w.agree(t, db.ID, was.Password, newPassword)
		})
	}
}

// A version that is on its way while the password changes goes online with the new one, wherever it was.
func TestChangePasswordWhileDeploying_DB13(t *testing.T) {
	change := func(t *testing.T, w *passwordWorld, id string) {
		if err := w.e.ChangeDatabasePassword(context.Background(), id, newPassword); err != nil {
			t.Error(err)
		}
	}
	finish := func(t *testing.T, w *passwordWorld, db *store.Database, old string, dep *store.Deployment) {
		t.Helper()
		if got := waitDatabaseIdle(t, w.s, w.e, db.ID); got.LastError != "" {
			t.Fatal(got.LastError)
		}
		waitForStatus(t, w.s, dep.ID, "active", "inactive")
		waitIdle(t, w.e, dep.AppID)
		w.agree(t, db.ID, newPassword, old)
	}

	t.Run("its variables were read and not yet stored", func(t *testing.T) {
		w, db := setupPasswordWorld(t, "shop")
		old := w.password(t, db.ID)
		w.e.envResolved = func() { // the change goes as far as it can before the version is stored
			w.e.envResolved = nil
			change(t, w, db.ID)
			for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end) && w.password(t, db.ID) == old; {
				time.Sleep(5 * time.Millisecond)
			}
			time.Sleep(20 * time.Millisecond)
		}
		dep, err := w.e.Enqueue(context.Background(), "app_shop", "manual", "c2", "", "")
		if err != nil {
			t.Fatal(err)
		}
		finish(t, w, db, old, dep)
	})

	// Neither app is online with the old password, so nothing but the version itself can show it.
	for _, at := range []string{"it was building", "it was starting"} {
		t.Run(at, func(t *testing.T) {
			w, db := setupPasswordWorld(t)
			old := w.password(t, db.ID)
			app := newTestApp(t, w.s, w.e.cfg.MasterKey, "shop", nil)
			if err := w.e.LinkDatabase(context.Background(), app.ID, db.ID); err != nil {
				t.Fatal(err)
			}
			reached, goOn := make(chan struct{}), make(chan struct{})
			if at == "it was building" {
				w.fh.StreamMock = func(_ context.Context, _ []string, _ func(string), _ string, args ...string) error {
					if len(args) > 0 && args[0] == "build" {
						close(reached)
						<-goOn
					}
					return nil
				}
			} else {
				w.e.cfg.StabilityWindow = 200 * time.Millisecond
				close(goOn)
			}
			dep, err := w.e.Enqueue(context.Background(), app.ID, "manual", "c1", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if at == "it was building" {
				<-reached
			} else {
				waitForStatus(t, w.s, dep.ID, "probing")
			}
			change(t, w, db.ID)
			if at == "it was building" {
				waitDatabaseIdle(t, w.s, w.e, db.ID)
				close(goOn)
			}
			finish(t, w, db, old, dep)
		})
	}
}

func TestChangePasswordRefused_DB13(t *testing.T) {
	w, db := setupPasswordWorld(t, "shop")
	ctx := context.Background()
	for _, bad := range []string{"short", "has space in it", "has/slash:in@it", strings.Repeat("a", 129), "quote'quote'quote"} {
		if err := w.e.ChangeDatabasePassword(ctx, db.ID, bad); !errors.Is(err, ErrPasswordRefused) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	old := w.password(t, db.ID)
	sealed, _ := SealEnvMap(w.e.cfg.MasterKey, "env_encrypted", map[string]string{"MY_DB": "postgres://dermaga:" + old + "@main/app"})
	if err := w.s.CreateApp(ctx, &store.App{ID: "app_byhand", Name: "byhand", Port: 80, HealthType: "none", EnvEncrypted: sealed}); err != nil {
		t.Fatal(err)
	}
	if err := w.e.ChangeDatabasePassword(ctx, db.ID, newPassword); err != nil {
		t.Fatal(err)
	}
	got := waitDatabaseIdle(t, w.s, w.e, db.ID)
	if !strings.Contains(got.LastError, "variable MY_DB of app byhand") || strings.Contains(got.LastError, old) {
		t.Errorf("reason: %q", got.LastError)
	}
	if !scramAccepts(w.verifier, old) || w.password(t, db.ID) != old {
		t.Error("the refused change did something")
	}
}

func TestDatabaseSettings_DB5_DB12(t *testing.T) {
	s, fh, e, f := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "main")
	unit := func() string {
		b, _ := fh.ReadFile(filepath.Join(e.cfg.QuadletDir, "db-main.container"))
		return string(b)
	}
	if strings.Contains(unit(), "PublishPort") || strings.Contains(unit(), "Exec=") {
		t.Fatalf("a new database is open, or not PostgreSQL's default:\n%s", unit())
	}
	set := DatabaseSettings{MemoryLimit: "1g", CPULimit: "2.0", PidsLimit: 300, CacheMemory: "256m", MaxConnections: 50, LocalAccess: true}
	change := func(want string) *store.Database {
		t.Helper()
		if err := e.ChangeDatabaseSettings(ctx, db.ID, set); err != nil {
			t.Fatal(err)
		}
		got := waitDatabaseIdle(t, s, e, db.ID)
		if (want == "") != (got.LastError == "") || !strings.Contains(got.LastError, want) {
			t.Fatalf("last error %q, want %q", got.LastError, want)
		}
		return got
	}
	got := change("")
	if got.LocalPort < firstLocalPort || got.CacheMemory != "256m" {
		t.Fatalf("stored: %+v", got)
	}
	for _, line := range []string{"PublishPort=127.0.0.1:", ":5432\n", "Exec=postgres -c shared_buffers=262144kB -c max_connections=50\n", "--memory=1g"} {
		if !strings.Contains(unit(), line) {
			t.Errorf("no %q in\n%s", line, unit())
		}
	}
	good, port := unit(), got.LocalPort

	// a second database gets another port
	other := createDatabase(t, s, e, "other")
	if err := e.ChangeDatabaseSettings(ctx, other.ID, set); err != nil {
		t.Fatal(err)
	}
	if o := waitDatabaseIdle(t, s, e, other.ID); o.LocalPort == port || o.LocalPort == 0 {
		t.Errorf("the second database got port %d, the first has %d", o.LocalPort, port)
	}

	// settings that PostgreSQL does not start with are put back, in the unit and in the row
	f.set(func(line string) bool {
		return strings.Contains(line, "pg_isready") && strings.Contains(unitImageUnlocked(fh, e), "max_connections=60")
	})
	set.MaxConnections = 60
	if got = change("the previous one is running again"); got.MaxConnections != 50 || unit() != good {
		t.Errorf("not put back: %d\n%s", got.MaxConnections, unit())
	}
	f.set(nil)

	set.MaxConnections, set.LocalAccess = 50, false
	if got = change(""); got.LocalPort != 0 || strings.Contains(unit(), "PublishPort") {
		t.Errorf("still open: %d\n%s", got.LocalPort, unit())
	}
	logs, _ := s.ListAuditLogs(ctx, store.AuditFilter{Limit: 100})
	var said []string
	for _, l := range logs {
		if l.Event == "database_local_access" {
			said = append(said, l.Description)
		}
	}
	if len(said) != 3 || !strings.HasPrefix(said[0], "Closed database main") {
		t.Errorf("Activity: %q", said)
	}

	// an image that cannot read this data is refused before anything stops
	img := &PostgresImage{ImageRef: "docker.io/library/postgres:18-alpine", Digest: digestOf("c"), MajorVersion: 18, MountPath: db.MountPath}
	set.Image = img
	if err := e.ChangeDatabaseSettings(ctx, db.ID, set); !errors.Is(err, ErrImageUnfit) {
		t.Errorf("alpine: %v", err)
	}
	img.ImageRef, img.MajorVersion = "docker.io/postgis/postgis:19", 19
	if err := e.ChangeDatabaseSettings(ctx, db.ID, set); !errors.Is(err, ErrMajorVersion) {
		t.Errorf("another version: %v", err)
	}

	// a stopped database stays stopped
	if err := e.StopDatabase(ctx, db.ID); err != nil {
		t.Fatal(err)
	}
	waitDatabaseIdle(t, s, e, db.ID)
	set.Image, set.MemoryLimit = nil, "2g"
	if got = change(""); got.DesiredState != store.DatabaseStopped || got.MemoryLimit != "2g" || strings.Contains(unit(), "[Install]") || !strings.Contains(unit(), "--memory=2g") {
		t.Errorf("stopped: %+v\n%s", got, unit())
	}
}

func TestDatabaseTuning_DB5(t *testing.T) {
	for _, c := range []struct {
		memory, cache string
		conn, pids    int
		ok            bool
	}{
		{"1g", "", 0, 256, true}, {"1g", "512m", 100, 256, true}, {"1g", "513m", 0, 256, false}, {"1g", "nonsense", 0, 256, false},
		{"1g", "", 5, 256, false}, {"1g", "", 1001, 4096, false}, {"1g", "", 250, 256, false},
	} {
		if err := ValidateDatabaseTuning(c.memory, c.cache, c.conn, c.pids); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestRawFiles_DB(t *testing.T) {
	s, fh, e, _ := setupDatabaseEngine(t)
	db := createDatabase(t, s, e, "main")
	for _, fail := range []bool{false, true} {
		before := len(fh.Calls())
		fh.OutputMock = func(_ context.Context, w io.Writer, _ string, _ ...string) error {
			_, _ = io.WriteString(w, "files")
			if fail {
				return errors.New("tar: read error")
			}
			return nil
		}
		path, err := e.CopyRawFiles(context.Background(), db.ID)
		if (err != nil) != fail {
			t.Fatalf("copy: %v", err)
		}
		if !fail {
			if b, _ := os.ReadFile(path); string(b) != "files" {
				t.Errorf("file %q", b)
			}
		} else if left, _ := filepath.Glob(filepath.Join(e.cfg.BuildsDir, "raw-*")); len(left) != 1 {
			t.Errorf("the failed copy stays: %v", left)
		}
		var order []string
		for _, c := range fh.Calls()[before:] {
			line := c.Name + " " + strings.Join(c.Args, " ")
			for _, part := range []string{"stop db-main", " tar ", "restart db-main", "start db-main"} {
				if strings.Contains(line, part) {
					order = append(order, part)
					break
				}
			}
		}
		if len(order) < 3 || order[0] != "stop db-main" || order[1] != " tar " || !strings.HasSuffix(order[len(order)-1], "start db-main") {
			t.Errorf("order %q", order)
		}
		if e.DatabaseOperation(db.ID) != "" {
			t.Error("still locked")
		}
	}
}

// The data that is replaced becomes the next old copy; a failure keeps the old copy (DB-10).
func TestPutOldDataBack_DB10(t *testing.T) {
	s, fh, e, _ := setupDatabaseEngine(t)
	ctx := context.Background()
	e.cfg.PreRestoreDir = filepath.Join(t.TempDir(), "pre")
	db := createDatabase(t, s, e, "main")
	if _, err := e.PutOldDataBack(ctx, db.ID); err == nil {
		t.Fatal("put back without a copy")
	}
	_ = os.MkdirAll(e.cfg.PreRestoreDir, 0o700)
	kept := e.PreRestoreDumpPath(db.ID)
	_ = os.WriteFile(kept, []byte("old"), 0o600)
	fh.OutputMock = func(_ context.Context, w io.Writer, _ string, _ ...string) error {
		_, err := io.WriteString(w, "current")
		return err
	}
	var restored string
	var fail error
	fh.InterruptibleMock = func(_ context.Context, stdin io.Reader, _ io.Writer, _ string, _ ...string) error {
		b, _ := io.ReadAll(stdin)
		restored = string(b)
		return fail
	}
	fail = errors.New("exit status 1")
	if _, err := e.PutOldDataBack(ctx, db.ID); err == nil {
		t.Fatal("a failure was hidden")
	}
	if b, _ := os.ReadFile(kept); string(b) != "old" {
		t.Fatalf("after a failure the copy is %q", b)
	}
	fail = nil
	rec, err := e.PutOldDataBack(ctx, db.ID)
	if err != nil || rec.Status != store.RestoreSucceeded || restored != "old" {
		t.Fatalf("%v %+v restored %q", err, rec, restored)
	}
	if b, _ := os.ReadFile(kept); string(b) != "current" {
		t.Errorf("the replaced data is not kept: %q", b)
	}
	if left, _ := filepath.Glob(kept + putBackSuffix); len(left) != 0 {
		t.Errorf("left over: %v", left)
	}
	// a stop in the middle: the old copy is there again after the next start
	_ = os.Rename(kept, kept+putBackSuffix)
	e.settleDatabases(ctx)
	if b, _ := os.ReadFile(kept); string(b) != "current" {
		t.Errorf("after a stop: %q", b)
	}
}
