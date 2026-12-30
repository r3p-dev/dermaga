package deploy

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"dermaga/internal/name"
	"dermaga/internal/store"
)

// Changing a database's password (DB-13).
//
// PostgreSQL knows one password per user, so there is no moment at which both work. The order is:
//  1. note the new password next to the old one,
//  2. give it to PostgreSQL and check that it opens the database over the network,
//  3. make it the stored password, together with every env version that carries the old one,
//  4. start a fresh copy of each app that still runs with the old one,
//  5. forget the old one.
//
// Any failure, and a daemon that stopped halfway, goes back to the old password everywhere.

const (
	// credNew is a password PostgreSQL may already have, but nothing else (steps 1 and 2).
	credNew = "new_password"
	// credOld is the password that apps may still have (steps 3 and 4).
	credOld = "old_password"

	minDatabasePassword = 12
	maxDatabasePassword = 128
	// passwordAppsTimeout bounds how long all connected apps together may take.
	passwordAppsTimeout = 15 * time.Minute
)

// ErrPasswordRefused is a password change that cannot start; its text says why.
var ErrPasswordRefused = errors.New("not changed")

// ValidateDatabasePassword accepts what reads the same alone and inside a connection string, so that one
// replacement finds the password in every variable.
func ValidateDatabasePassword(pw string) error {
	if len(pw) < minDatabasePassword || len(pw) > maxDatabasePassword {
		return fmt.Errorf("use %d to %d characters", minDatabasePassword, maxDatabasePassword)
	}
	for _, r := range pw {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("-._~", r) {
			return errors.New("use only letters, digits and - . _ ~")
		}
	}
	return nil
}

// scramVerifier is what PostgreSQL stores for a password (RFC 5803), so the password itself is in no
// statement, argument or log.
func scramVerifier(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	const rounds = 4096 // PostgreSQL's own default
	salted, err := pbkdf2.Key(sha256.New, password, salt, rounds, sha256.Size)
	if err != nil {
		return "", err
	}
	mac := func(msg string) []byte {
		h := hmac.New(sha256.New, salted)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	stored := sha256.Sum256(mac("Client Key"))
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", rounds, b64(salt), b64(stored[:]), b64(mac("Server Key"))), nil
}

// setServerPassword gives PostgreSQL the password in cred and proves it over the network: on
// 127.0.0.1 the image lets anyone in.
func (e *Engine) setServerPassword(ctx context.Context, db *store.Database, cred DatabaseCredentials) error {
	verifier, err := scramVerifier(cred.Password)
	if err != nil {
		return err
	}
	if err := e.databaseSQL(ctx, db, fmt.Sprintf("ALTER ROLE \"%s\" PASSWORD '%s';\n", cred.Username, verifier)); err != nil {
		return fmt.Errorf("PostgreSQL refused the password: %w", err)
	}
	container := name.DatabaseContainerName(db.UnitName)
	if _, err := e.host.RunCommandWithEnv(ctx, []string{"PGPASSWORD=" + cred.Password}, "podman", "exec", "--env", "PGPASSWORD", container,
		"psql", "-X", "-w", "-h", container, "-U", cred.Username, "-d", cred.Database, "-qAtc", "SELECT 1"); err != nil {
		return errors.New("PostgreSQL took the password but does not let anyone in with it")
	}
	return nil
}

// ChangeDatabasePassword starts the change in the background. It refuses at once when an app has the
// password typed into its own variables: dermaga does not edit those, so they would keep the old one.
func (e *Engine) ChangeDatabasePassword(ctx context.Context, id, password string) error {
	if err := ValidateDatabasePassword(password); err != nil {
		return fmt.Errorf("%w: %w", ErrPasswordRefused, err)
	}
	db, err := e.store.GetDatabase(ctx, id)
	if err != nil {
		return err
	}
	if db.DesiredState != store.DatabaseRunning {
		return ErrDatabaseNotRunning
	}
	return e.beginDatabaseWork(ctx, id, LockDBSecret, "database_password", func(ctx context.Context, db *store.Database) error {
		if err := e.settlePassword(ctx, db); err != nil { // an earlier change that did not finish
			return err
		}
		was, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
		if err != nil {
			return err
		}
		if was.Password == password {
			return nil
		}
		if where, err := e.typedPassword(ctx, was.Password); err != nil {
			return err
		} else if where != "" {
			return fmt.Errorf("%w: %s has this password typed in. Use the variable from %s there instead, then change the password", ErrPasswordRefused, where, db.Name)
		}
		now := was
		now.Password = password
		if err := e.saveCredentials(ctx, db, was, credNew, password, nil); err != nil {
			return err
		}
		err = e.setServerPassword(ctx, db, now)
		if err == nil {
			err = e.moveToPassword(ctx, db, was, now, credOld)
		}
		if err == nil {
			err = e.copyAppsWith(ctx, db, was.Password)
		}
		if err == nil {
			return e.saveCredentials(ctx, db, now, "", "", nil)
		}
		if undoErr := e.undoPassword(context.WithoutCancel(ctx), db, was, now); undoErr != nil {
			return fmt.Errorf("%w. Going back to the old password also failed: %v. dermaga tries again when %s or dermaga starts", err, undoErr, db.Name)
		}
		return fmt.Errorf("%w. The old password is back, in %s and in the apps", err, db.Name)
	})
}

// saveCredentials stores cred with, when key is set, the other password of an unfinished change.
func (e *Engine) saveCredentials(ctx context.Context, db *store.Database, cred DatabaseCredentials, key, other string, envs map[string]string) error {
	m := map[string]string{"username": cred.Username, "password": cred.Password, "database": cred.Database}
	if key != "" {
		m[key] = other
	}
	sealed, err := SealEnvMap(e.cfg.MasterKey, databaseCredentialsColumn, m)
	if err != nil {
		return err
	}
	if err := e.store.SetDatabaseCredentials(ctx, db.ID, sealed, envs); err != nil {
		return err
	}
	db.CredentialsEncrypted = sealed
	return nil
}

// moveToPassword makes `to` the stored password and rewrites every env version that carries `from`, in
// one transaction. A version that was online before then also works again after "Go back". When it returns,
// nothing starts with `from` any more.
func (e *Engine) moveToPassword(ctx context.Context, db *store.Database, from, to DatabaseCredentials, key string) error {
	if err := e.storePassword(ctx, db, from, to, key); err != nil {
		return err
	}
	return e.awaitStarts(ctx)
}

// awaitStarts waits for every release that is starting now: it read its variables before this moment, and
// is online or gone when its app's lock is free.
func (e *Engine) awaitStarts(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, passwordAppsTimeout)
	defer cancel()
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return err
	}
	for _, a := range apps {
		if err := e.lockAppWait(ctx, a.ID, LockState); err != nil {
			return fmt.Errorf("%s was still starting: %w", a.Name, err)
		}
		e.unlockApp(a.ID)
	}
	return nil
}

func (e *Engine) storePassword(ctx context.Context, db *store.Database, from, to DatabaseCredentials, key string) error {
	e.envMu.Lock()
	defer e.envMu.Unlock()
	versions, err := e.store.ListEnvVersions(ctx)
	if err != nil {
		return err
	}
	envs := map[string]string{}
	for _, v := range versions {
		vars, err := OpenEnvMap(e.cfg.MasterKey, "env_encrypted", v.EnvEncrypted)
		if err != nil {
			return err
		}
		changed := false
		for k, val := range vars {
			if strings.Contains(val, from.Password) {
				vars[k], changed = strings.ReplaceAll(val, from.Password, to.Password), true
			}
		}
		if !changed {
			continue
		}
		if envs[v.ID], err = SealEnvMap(e.cfg.MasterKey, "env_encrypted", vars); err != nil {
			return err
		}
	}
	if err := e.saveCredentials(ctx, db, to, key, from.Password, envs); err != nil {
		return err
	}
	return CreateDatabaseSecret(ctx, e.host, e.cfg.MasterKey, db)
}

// typedPassword names the first variable its owner typed the password into, "" when there is none.
func (e *Engine) typedPassword(ctx context.Context, password string) (string, error) {
	find := func(column, sealed string) (string, error) {
		vars, err := OpenEnvMap(e.cfg.MasterKey, column, sealed)
		if err != nil {
			return "", err
		}
		for k, v := range vars {
			if strings.Contains(v, password) {
				return k, nil
			}
		}
		return "", nil
	}
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return "", err
	}
	projects := map[string]string{}
	for _, a := range apps {
		projects[a.ProjectID] = a.ProjectName
		for column, sealed := range map[string]string{"env_encrypted": a.EnvEncrypted, "build_env_encrypted": a.BuildEnvEncrypted} {
			if k, err := find(column, sealed); err != nil || k != "" {
				return fmt.Sprintf("variable %s of app %s", k, a.Name), err
			}
		}
	}
	for id, project := range projects {
		pv, err := e.loadProjectEnvVersion(ctx, id)
		if err != nil {
			return "", err
		}
		if pv == nil {
			continue
		}
		for column, sealed := range map[string]string{"project_env_encrypted": pv.EnvEncrypted, "project_build_env_encrypted": pv.BuildEnvEncrypted} {
			if k, err := find(column, sealed); err != nil || k != "" {
				return fmt.Sprintf("shared variable %s of project %s", k, project), err
			}
		}
	}
	return "", nil
}

// appsWith returns the running apps whose container was started with the password. The container itself
// is asked: files on the server may already say something newer.
func (e *Engine) appsWith(ctx context.Context, password string) ([]store.App, error) {
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.App
	for _, a := range apps {
		if a.Stopped() || a.ActiveReleaseID == nil || *a.ActiveReleaseID == "" {
			continue
		}
		live, err := e.store.GetDeployment(ctx, *a.ActiveReleaseID)
		if err != nil {
			return nil, err
		}
		var env []string
		raw, err := e.host.RunCommand(ctx, "podman", "inspect", "--format", "{{json .Config.Env}}", name.AppContainerName(a.UnitName, live.ReleaseNumber))
		if err != nil || json.Unmarshal(raw, &env) != nil {
			// no container now: systemd starts the next one from this file
			data, _ := e.host.ReadFile(EnvFilePath(e.cfg.EnvDir, a.UnitName, live.ReleaseNumber))
			env = []string{string(data)}
		}
		for _, v := range env {
			if strings.Contains(v, password) {
				out = append(out, a)
				break
			}
		}
	}
	return out, nil
}

// copyAppsWith starts a fresh copy of every app that runs with an old password and waits until each is
// online. It looks again afterwards: a version that was being built may have come online meanwhile.
func (e *Engine) copyAppsWith(ctx context.Context, db *store.Database, old string) error {
	ctx, cancel := context.WithTimeout(ctx, passwordAppsTimeout)
	defer cancel()
	for {
		apps, err := e.appsWith(ctx, old)
		if err != nil || len(apps) == 0 {
			return err
		}
		for _, a := range apps {
			dep, err := e.FreshCopy(ctx, a.ID, "admin")
			if errors.Is(err, ErrBuildRunning) || errors.Is(err, ErrAppBusy) {
				continue // looked at again in the next round
			}
			if err == nil {
				err = e.waitDeployment(ctx, dep.ID)
			}
			if err != nil {
				return fmt.Errorf("%s did not come online with the new password: %w", a.Name, err)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the apps that use %s were not ready within %s", db.Name, passwordAppsTimeout)
		case <-time.After(e.cfg.ProbeInterval):
		}
	}
}

func (e *Engine) waitDeployment(ctx context.Context, id string) error {
	for {
		dep, err := e.store.GetDeployment(ctx, id)
		if err != nil {
			return err
		}
		if dep.FinishedAt != nil {
			// "inactive" and "rolled_back" were online: something newer replaced them already
			if dep.Status == "active" || dep.Status == "inactive" || dep.Status == "rolled_back" {
				return nil
			}
			return errors.New(dep.ErrorMessage)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(e.cfg.ProbeInterval):
		}
	}
}

// undoPassword puts the old password back everywhere. It can run again after any failure. An app that
// already moved restarts in place: its version is the one that ran with the old password before.
func (e *Engine) undoPassword(ctx context.Context, db *store.Database, was, now DatabaseCredentials) error {
	if err := e.setServerPassword(ctx, db, was); err != nil {
		return err
	}
	if err := e.moveToPassword(ctx, db, now, was, credNew); err != nil {
		return err
	}
	apps, err := e.appsWith(ctx, now.Password)
	if err != nil {
		return err
	}
	var failed []error
	for _, a := range apps {
		if err := e.restartWithStoredEnv(ctx, a.ID); err != nil {
			failed = append(failed, fmt.Errorf("%s still has the new password: %w", a.Name, err))
		}
	}
	if len(failed) > 0 {
		return errors.Join(failed...)
	}
	return e.saveCredentials(ctx, db, was, "", "", nil)
}

func (e *Engine) restartWithStoredEnv(ctx context.Context, appID string) error {
	ctx, cancel := context.WithTimeout(ctx, passwordAppsTimeout)
	defer cancel()
	if err := e.lockAppWait(ctx, appID, LockState); err != nil {
		return err
	}
	defer e.unlockApp(appID)
	app, live, err := e.liveRelease(ctx, appID)
	if err != nil {
		return err
	}
	rc, err := ReleaseRuntimeConfig(app, live)
	if err != nil {
		return err
	}
	env, err := e.releaseEnv(ctx, live)
	if err != nil {
		return err
	}
	if _, err := e.writeReleaseUnit(ctx, app, live, live.ImageRef, rc, env); err != nil {
		return err
	}
	_, err = e.host.RunCommand(ctx, "systemctl", "--user", "restart", name.AppServiceName(app.UnitName, live.ReleaseNumber))
	return err
}

// settlePassword finishes a password change that was cut off by going back to the old password.
func (e *Engine) settlePassword(ctx context.Context, db *store.Database) error {
	m, err := OpenEnvMap(e.cfg.MasterKey, databaseCredentialsColumn, db.CredentialsEncrypted)
	if err != nil {
		return err
	}
	was, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if err != nil {
		return err
	}
	now := was
	switch {
	case m[credNew] != "":
		now.Password = m[credNew]
	case m[credOld] != "":
		was.Password = m[credOld]
	default:
		return nil
	}
	if err := e.undoPassword(ctx, db, was, now); err != nil {
		return fmt.Errorf("an earlier password change did not finish, and going back failed: %w", err)
	}
	e.auditDatabase(ctx, db, "database_password", fmt.Sprintf("Put the old password of database %s back: the change was interrupted", db.Name), map[string]any{"outcome": "undone"})
	return nil
}

// settleDatabases runs once when the daemon starts: it finishes what a stop cut off, and makes databases
// from before v0.18 log their slow queries.
func (e *Engine) settleDatabases(ctx context.Context) {
	dbs, err := e.store.ListDatabases(ctx)
	if err != nil {
		return
	}
	for _, db := range dbs { // a stop while old data was being put back: nothing changed, keep the old copy
		kept := e.PreRestoreDumpPath(db.ID)
		_ = os.Rename(kept+putBackSuffix, kept)
	}
	for i := range dbs {
		db := &dbs[i]
		if db.DesiredState != store.DatabaseRunning || e.tryLockApp(db.ID, LockDBSecret) != nil {
			continue
		}
		func() {
			defer e.unlockApp(db.ID)
			if err := e.waitDatabaseReady(ctx, db.UnitName); err != nil {
				return // Start or Restart settles it
			}
			if err := e.settlePassword(ctx, db); err != nil {
				_ = e.store.SetDatabaseError(ctx, db.ID, err.Error())
				fmt.Fprintf(os.Stderr, "Warning: database %s: %v\n", db.Name, err)
			}
			e.logSlowQueries(ctx, db)
		}()
	}
}
