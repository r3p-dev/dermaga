package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testAppPEM(t *testing.T) []byte {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
}

func newFakeGitHub(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/access_tokens") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "inst-tok", "expires_at": "2099-01-01T00:00:00Z"})
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	c := NewClient()
	c.APIBaseURL = srv.URL
	return c
}

func TestReadEnvExample_AllCases(t *testing.T) {
	pemBytes := testAppPEM(t)
	ctx := context.Background()

	t.Run("subfolder found", func(t *testing.T) {
		content := "API_URL=https://example.com\n"
		c := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/acme/web/contents/apps/web/.env.example" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"type": "file", "size": len(content), "encoding": "base64",
					"content": base64.StdEncoding.EncodeToString([]byte(content)),
				})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		})
		got, err := c.ReadEnvExample(ctx, 1, pemBytes, 42, "acme", "web", "main", "apps/web")
		if err != nil || !got.Found || got.Path != "apps/web/.env.example" || got.Content != content {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})

	t.Run("subfolder missing falls back to root", func(t *testing.T) {
		content := "ROOT=1\n"
		c := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/acme/web/contents/.env.example" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"type": "file", "size": len(content), "encoding": "base64",
					"content": base64.StdEncoding.EncodeToString([]byte(content)),
				})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		})
		got, err := c.ReadEnvExample(ctx, 1, pemBytes, 42, "acme", "web", "main", "apps/web")
		if err != nil || !got.Found || got.Path != ".env.example" || got.Content != content {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})

	t.Run("file missing with readable branch returns found false", func(t *testing.T) {
		c := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/acme/web/branches/main" {
				_ = json.NewEncoder(w).Encode(map[string]any{"name": "main"})
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Not Found"})
		})
		got, err := c.ReadEnvExample(ctx, 1, pemBytes, 42, "acme", "web", "main", ".")
		if err != nil || got.Found {
			t.Fatalf("expected Found:false err:nil, got=%+v err=%v", got, err)
		}
	})

	t.Run("branch missing returns error not found false", func(t *testing.T) {
		c := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Branch not found"})
		})
		got, err := c.ReadEnvExample(ctx, 1, pemBytes, 42, "acme", "web", "gone", "")
		if err == nil || got.Found {
			t.Fatalf("expected error for missing branch, got=%+v err=%v", got, err)
		}
	})

	t.Run("repo access removed returns error", func(t *testing.T) {
		c := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Not Found"})
		})
		if _, err := c.ReadEnvExample(ctx, 1, pemBytes, 42, "acme", "revoked", "main", ""); err == nil {
			t.Fatalf("expected error when repo access is removed")
		}
	})

	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			c := newFakeGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "boom"})
			})
			_, err := c.ReadEnvExample(ctx, 1, pemBytes, 42, "acme", "web", "main", "")
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != status {
				t.Fatalf("expected APIError status %d, got %v", status, err)
			}
		})
	}

	t.Run("timeout returns error", func(t *testing.T) {
		c := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		})
		tctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		if _, err := c.ReadEnvExample(tctx, 1, pemBytes, 42, "acme", "web", "main", ""); err == nil {
			t.Fatalf("expected timeout error")
		}
	})

	t.Run("folder symlink and too large refused", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			body any
			want error
		}{
			{"folder array", []any{map[string]any{"name": "a"}}, ErrEnvExampleNotFile},
			{"symlink", map[string]any{"type": "symlink", "size": 10, "encoding": "base64", "content": ""}, ErrEnvExampleNotFile},
			{"submodule", map[string]any{"type": "submodule", "size": 10, "encoding": "base64", "content": ""}, ErrEnvExampleNotFile},
			{"over 64 KiB", map[string]any{"type": "file", "size": MaxEnvExampleBytes + 1, "encoding": "base64", "content": ""}, ErrEnvExampleTooLarge},
			{"non-base64 large file", map[string]any{"type": "file", "size": 100, "encoding": "none", "content": ""}, ErrEnvExampleTooLarge},
		} {
			t.Run(tc.name, func(t *testing.T) {
				c := newFakeGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
					_ = json.NewEncoder(w).Encode(tc.body)
				})
				_, err := c.ReadEnvExample(ctx, 1, pemBytes, 42, "acme", "web", "main", "")
				if !errors.Is(err, tc.want) {
					t.Fatalf("got err=%v, want %v", err, tc.want)
				}
			})
		}
	})

	t.Run("invalid build context rejected", func(t *testing.T) {
		c := newFakeGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
			t.Fatal("should not hit GitHub for invalid context")
		})
		for _, bad := range []string{"/etc", "../secret", "apps/../../etc", `a\b`} {
			if _, err := c.ReadEnvExample(ctx, 1, pemBytes, 42, "acme", "web", "main", bad); !errors.Is(err, ErrInvalidBuildContext) {
				t.Fatalf("context %q: got %v, want ErrInvalidBuildContext", bad, err)
			}
		}
	})
}
