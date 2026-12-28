package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dermaga/internal/crypto"
	"dermaga/internal/deploy"
	"dermaga/internal/github"
	"dermaga/internal/store"
)

func TestEnvExample_RepoAndAppRoutes(t *testing.T) {
	srv, st, ghSrv, token := setupEnvExampleTestServer(t)
	ctx := context.Background()
	_ = ghSrv

	// Repo outside connected GitHub App -> 404.
	rr := doAPIReq(srv, http.MethodGet, "/api/github/repos/stranger/secret/env-example?branch=main", token, nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("repo outside installation: got %d %s, want 404", rr.Code, rr.Body.String())
	}

	// Invalid context -> 400.
	rr = doAPIReq(srv, http.MethodGet, "/api/github/repos/octo/web/env-example?branch=main&context=../etc", token, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid context: got %d %s, want 400", rr.Code, rr.Body.String())
	}

	// Repo endpoint returns found=true, already_set=false, invalid/skipped lines, Cache-Control: no-store.
	rr = doAPIReq(srv, http.MethodGet, "/api/github/repos/octo/web/env-example?branch=main&context=apps/web", token, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("repo env-example: %d %s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing Cache-Control: no-store, got %q", rr.Header().Get("Cache-Control"))
	}
	var repoResp EnvExampleResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &repoResp)
	if !repoResp.Found || repoResp.Path != "apps/web/.env.example" || len(repoResp.Entries) != 3 || len(repoResp.Invalid) != 1 || len(repoResp.Skipped) != 1 {
		t.Fatalf("unexpected repoResp: %+v", repoResp)
	}
	for _, e := range repoResp.Entries {
		if e.AlreadySet {
			t.Fatalf("repo endpoint must return already_set=false: %+v", e)
		}
	}
	if strings.Contains(rr.Body.String(), "TOP_SECRET_BAD_LINE") {
		t.Fatalf("invalid line leaked raw secret text: %s", rr.Body.String())
	}

	// Image-based app -> 400.
	imgApp := &store.App{
		ID: "app_img_ee", Name: "img-ee", SourceType: store.SourceTypeImage,
		ImageRef: "docker.io/library/nginx:1.27", Port: 80, HealthType: "none",
		MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
	}
	if err := st.CreateApp(ctx, imgApp); err != nil {
		t.Fatal(err)
	}
	rr = doAPIReq(srv, http.MethodGet, "/api/apps/"+imgApp.ID+"/env-example", token, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("image app env-example: got %d %s, want 400", rr.Code, rr.Body.String())
	}

	// GitHub app: already_set is true for keys owned in runtime, build_time, OR reference.
	rtSealed, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "env_encrypted", map[string]string{"APP_RT": "1"})
	btSealed, _ := deploy.SealEnvMap(srv.cfg.MasterKey, "build_env_encrypted", map[string]string{"APP_BT": "2"})
	ghApp := &store.App{
		ID: "app_gh_ee", Name: "gh-ee", SourceType: store.SourceTypeGitHub,
		RepoOwner: "octo", RepoName: "web", Branch: "main", BuildContext: "apps/web",
		Port: 3000, HealthType: "none", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 128,
		EnvEncrypted: rtSealed, BuildEnvEncrypted: btSealed,
	}
	if err := st.CreateApp(ctx, ghApp); err != nil {
		t.Fatal(err)
	}
	// Reference APP_REF to another app so it is owned via reference.
	_, err := st.SaveAppEnvTx(ctx, ghApp.ID, nil, func(rt, bt string, _ []store.EnvReference) (string, string, []store.EnvReference, error) {
		return rt, bt, []store.EnvReference{{VarName: "APP_REF", TargetKind: store.RefTargetApp, TargetID: imgApp.ID, Field: "address"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	rr = doAPIReq(srv, http.MethodGet, "/api/apps/"+ghApp.ID+"/env-example", token, nil)
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("app env-example: %d cc=%q %s", rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String())
	}
	var appResp EnvExampleResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &appResp)
	for _, e := range appResp.Entries {
		if !e.AlreadySet {
			t.Fatalf("expected %s to be marked already_set=true: %+v", e.Key, appResp.Entries)
		}
	}
}

func setupEnvExampleTestServer(t *testing.T) (*Server, *store.Store, *httptest.Server, string) {
	t.Helper()
	srv, st, _, token := setupAppsTestServer(t)

	content := strings.Join([]string{
		"APP_RT=first",
		"APP_RT=from-example",
		"APP_BT=build-val",
		"APP_REF=ref-val",
		"TOP_SECRET_BAD_LINE",
	}, "\n")
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/access_tokens") {
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "inst-tok", "expires_at": "2099-01-01T00:00:00Z"})
			return
		}
		if r.URL.Path == "/repos/octo/web/contents/apps/web/.env.example" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"type":     "file",
				"size":     len(content),
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString([]byte(content)),
			})
			return
		}
		if r.URL.Path == "/repos/octo/web/branches/main" {
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "main"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"message": "Not Found"})
	}))
	t.Cleanup(ghSrv.Close)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rsaKey)})
	pemSealed, err := crypto.Encrypt(srv.cfg.MasterKey, "github_app_pem_encrypted", pemBytes)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.SetSetting(context.Background(), "github_app_id", "123")
	_ = st.SetSetting(context.Background(), "github_app_pem_encrypted", pemSealed)

	ghClient := github.NewClient()
	ghClient.APIBaseURL = ghSrv.URL
	srv.cfg.GitHub = ghClient
	_ = st.ReplaceGitHubInstallationsAndRepos(context.Background(),
		[]store.GitHubInstallation{{ID: 42, AccountLogin: "octo", AccountType: "Organization", RepositorySelection: "selected"}},
		[]store.GitHubRepository{{ID: 100, InstallationID: 42, FullName: "octo/web", Owner: "octo", Name: "web", Private: true, DefaultBranch: "main"}},
	)
	return srv, st, ghSrv, token
}
