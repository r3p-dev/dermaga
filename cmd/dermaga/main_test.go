package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/config"
	"dermaga/internal/reconciler"
	"dermaga/internal/store"
)

func TestCLIAdminSetPassword_DirectFallback(t *testing.T) {
	tmpDir := t.TempDir()

	t.Setenv("HOME", tmpDir)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmpDir, "run"))

	paths := config.ResolvePaths()

	// Pre-create database
	st, err := store.Open(paths.DBPath)
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	_ = st.Close()

	// Run admin set-password reading from piped stdin
	stdin := strings.NewReader("cli-test-password-123\n")
	err = runAdmin([]string{"set-password"}, stdin)
	if err != nil {
		t.Fatalf("runAdmin set-password failed: %v", err)
	}

	// Verify in database
	st, err = store.Open(paths.DBPath)
	if err != nil {
		t.Fatalf("re-opening database failed: %v", err)
	}
	defer st.Close()

	hash, err := st.GetSetting(context.Background(), auth.SettingAdminPassword)
	if err != nil {
		t.Fatalf("GetSetting failed: %v", err)
	}

	valid, err := auth.VerifyPassword("cli-test-password-123", hash)
	if err != nil || !valid {
		t.Errorf("stored password verification failed")
	}

	// Run admin totp disable without daemon running (triggers direct fallback)
	err = runAdmin([]string{"totp", "disable"}, strings.NewReader(""))
	if err != nil {
		t.Fatalf("runAdmin totp disable failed: %v", err)
	}

	totp, err := st.GetSetting(context.Background(), auth.SettingTOTPEnabled)
	if err != nil || totp != "false" {
		t.Errorf("expected totp to be 'false', got %q", totp)
	}
}

func TestCLIAdminSetPassword_EmptyInputRejected(t *testing.T) {
	// Empty line should be rejected
	stdin := strings.NewReader("\n")
	err := runAdmin([]string{"set-password"}, stdin)
	if err == nil {
		t.Fatalf("expected error on empty password, got nil")
	}
	if !strings.Contains(err.Error(), "password cannot be empty") {
		t.Errorf("expected 'password cannot be empty' error, got %v", err)
	}

	// EOF / no input should be rejected
	stdinEmpty := strings.NewReader("")
	err = runAdmin([]string{"set-password"}, stdinEmpty)
	if err == nil {
		t.Fatalf("expected error on EOF password input, got nil")
	}
}

func TestCLIAdminSetPassword_ShortPasswordRejected(t *testing.T) {
	// ADM-1: at least 12 characters; 11 is refused.
	stdin := strings.NewReader("elevenchars\n")
	err := runAdmin([]string{"set-password"}, stdin)
	if err == nil {
		t.Fatalf("expected error on short password, got nil")
	}
	if !strings.Contains(err.Error(), "at least 12 characters") {
		t.Errorf("expected 'at least 12 characters' error, got %v", err)
	}
}

func TestCLIAdminSetPassword_UnexpectedArgs(t *testing.T) {
	// Extra arguments like --password must be rejected
	stdin := strings.NewReader("somepassword123\n")
	err := runAdmin([]string{"set-password", "--password", "somepassword123"}, stdin)
	if err == nil {
		t.Fatalf("expected error when extra arguments are passed, got nil")
	}
	if !strings.Contains(err.Error(), "set-password takes no arguments") {
		t.Errorf("expected 'set-password takes no arguments' error, got %v", err)
	}
}

func TestCLIPanel_InactiveDaemon(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmpDir, "run"))

	// Calling runPanel when daemon is not running should fail with a clear message (never write SQLite directly).
	err := runPanel(nil)
	if err == nil || !strings.Contains(err.Error(), "not reachable") {
		t.Errorf("expected runPanel to fail with not-reachable error, got: %v", err)
	}
}

// INST-6 / INST-12: what the installer records is what `dermaga panel` prints.
func TestCLIInstallSettingsFeedsLaptopCommand(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmpDir, "run"))

	fp := "SHA256:V+KZKBpZYT+xiu/DXAsTjf2LTerWPN+DYUlih/Z1U9A"
	if err := runInstallSettings([]string{"--ssh-address", "192.168.122.217", "--ssh-port", "4222", "--login-key-fingerprint", fp}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(config.ResolvePaths().DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tg, err := accessTarget(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	if tg.Address != "192.168.122.217" || tg.Port != 4222 || tg.KeyFingerprint != fp {
		t.Errorf("stored target = %+v", tg)
	}

	// INST-13: the panel domain (lower case) and the optional ACME e-mail.
	if err := runInstallSettings([]string{"--ssh-address", "192.168.122.217", "--ssh-port", "4222", "--login-key-fingerprint", fp,
		"--panel-domain", "Panel.Example.com", "--acme-email", "ops@example.com"}); err != nil {
		t.Fatal(err)
	}
	if d, _ := st.GetSetting(context.Background(), access.SettingPanelDomain); d != "panel.example.com" {
		t.Errorf("panel domain = %q", d)
	}
	if e, _ := st.GetSetting(context.Background(), access.SettingACMEEmail); e != "ops@example.com" {
		t.Errorf("acme e-mail = %q", e)
	}

	// APP-2: a domain that already serves an app cannot become the panel domain.
	_ = st.CreateApp(context.Background(), &store.App{ID: "app_shop", Name: "shop", RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"})
	_ = st.CreateDomain(context.Background(), &store.Domain{ID: "dom_shop", AppID: "app_shop", Domain: "shop.example.com", IsPrimary: true})
	err = runInstallSettings([]string{"--ssh-address", "192.168.122.217", "--ssh-port", "4222", "--panel-domain", "Shop.Example.com"})
	if err == nil || !strings.Contains(err.Error(), "serves the app shop") {
		t.Errorf("panel domain owned by an app: %v", err)
	}
	if d, _ := st.GetSetting(context.Background(), access.SettingPanelDomain); d != "panel.example.com" {
		t.Errorf("refused panel domain saved: %q", d)
	}

	for _, bad := range [][]string{
		{"--ssh-address", "1.2.3.4'; id", "--ssh-port", "4222"},
		{"--ssh-address", "1.2.3.4", "--ssh-port", "0"},
		{"--ssh-address", "1.2.3.4", "--ssh-port", "22", "--login-key-fingerprint", "MD5:x"},
		{"--ssh-address", "1.2.3.4", "--ssh-port", "22", "--panel-domain", "localhost"},
		{"--ssh-address", "1.2.3.4", "--ssh-port", "22", "--panel-domain", "203.0.113.10"},
		{"--ssh-address", "1.2.3.4", "--ssh-port", "22", "--acme-email", "not an e-mail"},
	} {
		if err := runInstallSettings(bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

// Found on dermaga-vm (M10b spike): next to vps-setup.sh the startup line never named the foreign
// files dermaga leaves alone, so nothing told the operator that Traefik was not dermaga's.
func TestReconcileSummaryNamesForeignFiles(t *testing.T) {
	lines := reconcileSummary(&reconciler.Report{ForeignFilesReported: []string{"traefik.container", "traefik-http.socket"}})
	if len(lines) != 1 || !strings.Contains(lines[0], "traefik.container, traefik-http.socket") || !strings.Contains(lines[0], "left alone") {
		t.Errorf("lines = %q", lines)
	}
	lines = reconcileSummary(&reconciler.Report{RoutesRefused: []string{"app-blog.yml"}})
	if len(lines) != 1 || !strings.Contains(lines[0], "app-blog.yml") || !strings.Contains(lines[0], "panel domain") {
		t.Errorf("refused routes: %q", lines)
	}
	if lines := reconcileSummary(&reconciler.Report{}); len(lines) != 0 {
		t.Errorf("nothing to say, got %q", lines)
	}
	lines = reconcileSummary(&reconciler.Report{FilesReRendered: []string{"web.network"}})
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "Startup reconciliation complete: 0 orphan(s) removed [], 1 file(s) re-rendered") {
		t.Errorf("lines = %q", lines)
	}
}

// INST-13, INST-14: install-state reads, without migrating or writing, whether an admin password
// exists and which panel domain is stored, so a re-run asks for neither.
func TestCLIInstallState_INST14(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmpDir, "run"))
	var out strings.Builder
	if err := runInstallState(&out, nil); err != nil || out.String() != "admin_password=no\n" {
		t.Fatalf("no database: %q %v", out.String(), err)
	}
	if _, err := os.Stat(config.ResolvePaths().DBPath); !os.IsNotExist(err) {
		t.Fatal("install-state created the database")
	}
	st, err := store.Open(config.ResolvePaths().DBPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = auth.SetAdminPassword(context.Background(), st, "server_command", "correct-password-123")
	_ = st.SetSetting(context.Background(), access.SettingPanelDomain, "panel.example.com")
	_ = st.Close()
	out.Reset()
	if err := runInstallState(&out, nil); err != nil || out.String() != "admin_password=yes\npanel_domain=panel.example.com\n" {
		t.Fatalf("with both: %q %v", out.String(), err)
	}
	// --domain: the app that serves it, so the installer refuses before any change (INST-13, PNL-1)
	st, _ = store.Open(config.ResolvePaths().DBPath)
	_ = st.CreateApp(context.Background(), &store.App{ID: "app_s", Name: "shop", RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"})
	_ = st.CreateDomain(context.Background(), &store.Domain{ID: "dom_s", AppID: "app_s", Domain: "shop.example.com", IsPrimary: true})
	_ = st.Close()
	out.Reset()
	if err := runInstallState(&out, []string{"--domain", "Shop.Example.com"}); err != nil || !strings.HasSuffix(out.String(), "domain_owner=shop\n") {
		t.Fatalf("owned domain: %q %v", out.String(), err)
	}
	out.Reset()
	if err := runInstallState(&out, []string{"--domain", "free.example.com"}); err != nil || strings.Contains(out.String(), "domain_owner") {
		t.Fatalf("free domain: %q %v", out.String(), err)
	}
}

// INST-13: check-domain exits non-zero with the exact record to create.
func TestCLICheckDomain_INST13(t *testing.T) {
	lookup := func(_ context.Context, network, _ string) ([]net.IP, error) {
		if network == "ip4" {
			return []net.IP{net.ParseIP("198.51.100.1")}, nil
		}
		return nil, errors.New("no such host")
	}
	var out strings.Builder
	err := checkDomain(&out, []string{"--domain", "panel.example.com", "--address", "203.0.113.10"}, lookup)
	if err == nil || !strings.Contains(out.String(), "203.0.113.10") || !strings.Contains(out.String(), "run the same command again") {
		t.Fatalf("wrong A record: err=%v\n%s", err, out.String())
	}
	out.Reset()
	ok := func(_ context.Context, network, _ string) ([]net.IP, error) {
		if network == "ip4" {
			return []net.IP{net.ParseIP("203.0.113.10")}, nil
		}
		return nil, errors.New("no such host")
	}
	if err := checkDomain(&out, []string{"--domain", "panel.example.com", "--address", "203.0.113.10"}, ok); err != nil {
		t.Fatalf("matching A record: %v\n%s", err, out.String())
	}
	if err := checkDomain(&out, []string{"--domain", "localhost", "--address", "203.0.113.10"}, ok); err == nil {
		t.Fatal("invalid domain accepted")
	}
}
