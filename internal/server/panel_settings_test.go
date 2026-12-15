package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/crypto"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/reconciler"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

// fakeGitHub answers the manifest conversion and records every webhook URL sent with
// PATCH /app/hook/config; refuse makes GitHub refuse the PATCH.
type fakeGitHub struct {
	mu       sync.Mutex
	hookURLs []string
	refuse   bool
}

func (f *fakeGitHub) urls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.hookURLs...)
}

func withFakeGitHub(t *testing.T, srv *Server) (*fakeGitHub, []byte) {
	t.Helper()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	f := &fakeGitHub{}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/app-manifests/valid-code/conversions":
			_ = json.NewEncoder(w).Encode(github.ManifestConversion{ID: 1001, Slug: "dermaga-fake", Name: "Dermaga Fake",
				HTMLURL: "https://github.com/apps/dermaga-fake", PEM: string(pemBytes), ClientID: "Iv1.123", ClientSecret: "s"})
		case r.Method == http.MethodPatch && r.URL.Path == "/app/hook/config":
			var body struct {
				URL string `json:"url"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.hookURLs = append(f.hookURLs, body.URL)
			refuse := f.refuse
			f.mu.Unlock()
			if refuse {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = io.WriteString(w, `{"message":"url is not reachable"}`)
				return
			}
			_, _ = io.WriteString(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gh.Close)
	srv.cfg.GitHub = &github.Client{APIBaseURL: gh.URL, WebBaseURL: "https://github.com", HTTPClient: gh.Client()}
	return f, pemBytes
}

// publicReq sends a request the way it arrives on panel.sock through Traefik.
func publicReq(srv *Server, method, host, path, token string, body any) *httptest.ResponseRecorder {
	var buf strings.Builder
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(buf.String()))
	if method != http.MethodGet {
		req.Header.Set("Origin", "https://"+host)
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.SecureSessionCookieName, Value: token})
	}
	rr := httptest.NewRecorder()
	srv.publicMiddleware(srv.mux).ServeHTTP(rr, req)
	return rr
}

// GHA-9, M12 exit criterion: on a fresh install (panel domain, no hook domain) Connect GitHub
// works from the panel domain, and the App gets the panel domain for every URL.
func TestGitHubConnectOnPanelDomainWithoutHookDomain_GHA9(t *testing.T) {
	srv, s, _, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = s.DeleteSetting(ctx, auth.SettingHookDomain)
	gh, _ := withFakeGitHub(t, srv)

	// through the tunnel GitHub could not send the browser back to this session
	rr := doAPIReq(srv, http.MethodPost, "/api/settings/github/manifest", token, nil)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "https://panel.example.com") {
		t.Fatalf("manifest through the tunnel: %d %s", rr.Code, rr.Body.String())
	}

	rr = publicReq(srv, http.MethodPost, "panel.example.com", "/api/settings/github/manifest", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("manifest on the panel domain: %d %s", rr.Code, rr.Body.String())
	}
	var start GitHubManifestStartResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &start)
	var m github.Manifest
	_ = json.Unmarshal([]byte(start.ManifestJSON), &m)
	if m.URL != "https://panel.example.com" || m.HookAttributes.URL != "https://panel.example.com/hooks/github-app" ||
		m.RedirectURL != "https://panel.example.com/settings/github/callback" || m.SetupURL != "https://panel.example.com/settings/github/install-callback" {
		t.Fatalf("manifest URLs: %+v", m)
	}
	u, _ := url.Parse(start.ActionURL)
	rr = publicReq(srv, http.MethodPost, "panel.example.com", "/api/settings/github/callback", token,
		GitHubCallbackRequest{Code: "valid-code", State: u.Query().Get("state")})
	if rr.Code != http.StatusOK {
		t.Fatalf("callback: %d %s", rr.Code, rr.Body.String())
	}
	if got := gh.urls(); len(got) != 1 || got[0] != "https://panel.example.com/hooks/github-app" {
		t.Fatalf("webhook URLs sent to GitHub: %v", got)
	}

	rr = publicReq(srv, http.MethodGet, "panel.example.com", "/api/settings/github", token, nil)
	var st GitHubStatusResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	if !st.Connected || st.WebhookURL != "https://panel.example.com/hooks/github-app" || !st.OnPanelDomain || st.URLNotice != nil {
		t.Fatalf("status: %+v", st)
	}
}

// seedRC6GitHub stores a GitHub App connected by rc.6: webhook on the hook domain, localhost URLs.
func seedRC6GitHub(t *testing.T, srv *Server, s *store.Store, pemBytes []byte) {
	t.Helper()
	ctx := context.Background()
	pemEnc, _ := crypto.Encrypt(srv.cfg.MasterKey, settingGitHubAppPEMEnc, pemBytes)
	secEnc, _ := crypto.Encrypt(srv.cfg.MasterKey, settingGitHubWebhookSecEnc, []byte("whsec"))
	for k, v := range map[string]string{settingGitHubAppID: "1001", settingGitHubAppSlug: "dermaga-old",
		settingGitHubAppPEMEnc: pemEnc, settingGitHubWebhookSecEnc: secEnc} {
		if err := s.SetSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
}

func withReconciler(t *testing.T, srv *Server, fh *host.FakeHost) string {
	t.Helper()
	dyn := srv.cfg.Deploy.RouteDir()
	srv.cfg.Reconciler = reconciler.New(fh, srv.cfg.Store, reconciler.Config{TraefikDynamicDir: dyn})
	return dyn
}

// GHA-9, INST-13: an rc.6 server picks its panel domain in Settings → Panel (the hook domain is
// suggested). The panel route is proven first; then GitHub gets the new webhook URL; only after
// GitHub accepts it is the hook domain's route removed. A refusal by GitHub keeps the old route.
func TestSettingsPanel_MovesWebhookFromHookDomain_GHA9(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = s.DeleteSetting(ctx, access.SettingPanelDomain)
	_ = s.SetSetting(ctx, auth.SettingHookDomain, "ok.hooks.example.com")
	gh, pemBytes := withFakeGitHub(t, srv)
	seedRC6GitHub(t, srv, s, pemBytes)
	dyn := withReconciler(t, srv, fh)
	if err := srv.cfg.Reconciler.EnsureHookDomain(ctx, "ok.hooks.example.com"); err != nil {
		t.Fatal(err)
	}
	hookRoute := filepath.Join(dyn, traefik.HookDomainFileName)

	rr := doAPIReq(srv, http.MethodGet, "/api/settings/panel", token, nil)
	var ps PanelSettingsResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &ps)
	if rr.Code != http.StatusOK || ps.PanelDomain != "" || ps.Suggested != "ok.hooks.example.com" || ps.WebhookURL != "https://ok.hooks.example.com/hooks/github-app" {
		t.Fatalf("GET panel settings: %d %s", rr.Code, rr.Body.String())
	}

	// GitHub refuses: the panel answers on the new domain, the webhook and its route stay
	gh.mu.Lock()
	gh.refuse = true
	gh.mu.Unlock()
	rr = doAPIReq(srv, http.MethodPut, "/api/settings/panel", token, PanelSettingsRequest{Domain: "ok.panel.example.com"})
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "GitHub did not accept") {
		t.Fatalf("PUT with GitHub refusing: %d %s", rr.Code, rr.Body.String())
	}
	if d, _ := s.GetSetting(ctx, access.SettingPanelDomain); d != "ok.panel.example.com" {
		t.Fatalf("proven panel domain not saved: %q", d)
	}
	if _, err := fh.ReadFile(filepath.Join(dyn, traefik.PanelFileName)); err != nil {
		t.Fatalf("panel route: %v", err)
	}
	if _, err := fh.ReadFile(hookRoute); err != nil {
		t.Fatal("hook route removed before GitHub accepted the new URL")
	}

	// again, GitHub accepts: the hook domain and its route go
	gh.mu.Lock()
	gh.refuse = false
	gh.mu.Unlock()
	rr = doAPIReq(srv, http.MethodPut, "/api/settings/panel", token, PanelSettingsRequest{Domain: "ok.panel.example.com"})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rr.Code, rr.Body.String())
	}
	if got := gh.urls(); len(got) != 2 || got[1] != "https://ok.panel.example.com/hooks/github-app" {
		t.Fatalf("webhook URLs: %v", got)
	}
	if _, err := fh.ReadFile(hookRoute); err == nil {
		t.Fatal("hook route kept after GitHub accepted")
	}
	if h, _ := s.GetSetting(ctx, auth.SettingHookDomain); h != "" {
		t.Fatalf("hook domain kept: %q", h)
	}

	// the App still has localhost URLs: a notice with the exact URLs, until dismissed
	rr = doAPIReq(srv, http.MethodGet, "/api/settings/github", token, nil)
	var st GitHubStatusResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	n := st.URLNotice
	if n == nil || n.SettingsURL != "https://github.com/settings/apps/dermaga-old" || n.HomepageURL != "https://ok.panel.example.com" ||
		n.CallbackURL != "https://ok.panel.example.com/settings/github/callback" || n.SetupURL != "https://ok.panel.example.com/settings/github/install-callback" {
		t.Fatalf("URL notice: %+v", n)
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/settings/github/url-notice/dismiss", token, nil); rr.Code != http.StatusOK {
		t.Fatalf("dismiss: %d", rr.Code)
	}
	rr = doAPIReq(srv, http.MethodGet, "/api/settings/github", token, nil)
	st = GitHubStatusResponse{}
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	if st.URLNotice != nil {
		t.Fatalf("notice after dismiss: %+v", st.URLNotice)
	}
}

// INST-13, PNL-1: a new panel domain needs DNS pointing here, must not serve an app, and is saved
// only once Traefik loaded its route; the certificate retry starts over for it.
func TestSettingsPanel_ChecksProofAndResetsCertificateRetry_INST13(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	withReconciler(t, srv, fh)
	_ = s.SetSetting(ctx, "panel_cert_requested_at", "2026-12-01T00:00:00Z")
	_ = s.SetSetting(ctx, "panel_cert_attempt", "3")
	_ = s.CreateApp(ctx, &store.App{ID: "app_x", Name: "x", RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"})
	_ = s.CreateDomain(ctx, &store.Domain{ID: "dom_x", AppID: "app_x", Domain: "ok.shop.example.com", IsPrimary: true})

	for domain, want := range map[string]string{
		"elsewhere.example.com": "A record",
		"ok.shop.example.com":   "serves the app x",
		"203.0.113.10":          "domain",
	} {
		rr := doAPIReq(srv, http.MethodPut, "/api/settings/panel", token, PanelSettingsRequest{Domain: domain})
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), want) {
			t.Errorf("%s: %d %s", domain, rr.Code, rr.Body.String())
		}
	}
	failVerify.Store(true)
	rr := doAPIReq(srv, http.MethodPut, "/api/settings/panel", token, PanelSettingsRequest{Domain: "ok.new.example.com"})
	failVerify.Store(false)
	if rr.Code != http.StatusBadGateway || !strings.Contains(rr.Body.String(), "Traefik did not load") {
		t.Fatalf("unproven route: %d %s", rr.Code, rr.Body.String())
	}
	if d, _ := s.GetSetting(ctx, access.SettingPanelDomain); d != "panel.example.com" {
		t.Fatalf("unproven domain saved: %q", d)
	}

	rr = doAPIReq(srv, http.MethodPut, "/api/settings/panel", token, PanelSettingsRequest{Domain: "OK.New.Example.com"})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rr.Code, rr.Body.String())
	}
	if d, _ := s.GetSetting(ctx, access.SettingPanelDomain); d != "ok.new.example.com" {
		t.Fatalf("panel domain: %q", d)
	}
	if r, _ := s.GetSetting(ctx, "panel_cert_requested_at"); r == "2026-12-01T00:00:00Z" {
		t.Fatal("certificate retry not reset for the new domain")
	}
}

// GHA-9: taking the suggested hook domain as panel domain keeps the URL GitHub already has: no call
// to GitHub, and the hook route goes once the panel route (same host, same path) is proven.
func TestSettingsPanel_HookDomainBecomesPanelDomain_GHA9(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	ctx := context.Background()
	_ = s.DeleteSetting(ctx, access.SettingPanelDomain)
	_ = s.SetSetting(ctx, auth.SettingHookDomain, "ok.hooks.example.com")
	gh, pemBytes := withFakeGitHub(t, srv)
	seedRC6GitHub(t, srv, s, pemBytes)
	dyn := withReconciler(t, srv, fh)
	_ = srv.cfg.Reconciler.EnsureHookDomain(ctx, "ok.hooks.example.com")

	rr := doAPIReq(srv, http.MethodPut, "/api/settings/panel", token, PanelSettingsRequest{Domain: "ok.hooks.example.com"})
	var ps PanelSettingsResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &ps)
	if rr.Code != http.StatusOK || ps.WebhookURL != "https://ok.hooks.example.com/hooks/github-app" {
		t.Fatalf("PUT: %d %s", rr.Code, rr.Body.String())
	}
	if got := gh.urls(); len(got) != 0 {
		t.Fatalf("GitHub called for an unchanged URL: %v", got)
	}
	if _, err := fh.ReadFile(filepath.Join(dyn, traefik.HookDomainFileName)); err == nil {
		t.Fatal("hook route kept")
	}
}

// PNL-1: Traefik reaches the panel through hook-relay. A server without GitHub has no relay, so
// saving its first panel domain must install and start it (found on dermaga-vm in M12b).
func TestSettingsPanel_StartsRelayWithoutGitHub_PNL1(t *testing.T) {
	srv, s, fh, token := setupAppsTestServer(t)
	_ = s.DeleteSetting(context.Background(), access.SettingPanelDomain)
	quadletDir := "/home/server/.config/containers/systemd"
	srv.cfg.Reconciler = reconciler.New(fh, s, reconciler.Config{
		TraefikDynamicDir:  srv.cfg.Deploy.RouteDir(),
		QuadletDir:         quadletDir,
		HookRelayRootfsDir: "/home/server/.local/share/dermaga/hook-relay-rootfs",
		BinaryPath:         "/home/server/.local/bin/dermaga",
		SocketDir:          "/run/user/1001/dermaga",
	})

	rr := doAPIReq(srv, http.MethodPut, "/api/settings/panel", token, PanelSettingsRequest{Domain: "ok.panel.example.com"})
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rr.Code, rr.Body.String())
	}
	if _, err := fh.ReadFile(filepath.Join(quadletDir, "hook-relay.container")); err != nil {
		t.Fatalf("no hook-relay unit: %v", err)
	}
	started := false
	for _, c := range fh.Commands {
		if c.Name == "systemctl" && slices.Contains(c.Args, "hook-relay.service") {
			started = true
		}
	}
	if !started {
		t.Fatalf("hook-relay not started: %v", fh.Commands)
	}
}
