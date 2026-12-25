package server

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDistHandler_CacheControl(t *testing.T) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		t.Fatal(err)
	}
	var immutablePath string
	_ = fs.WalkDir(sub, "_app/immutable", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".js") && immutablePath == "" {
			immutablePath = "/" + p
		}
		return nil
	})
	if immutablePath == "" {
		t.Fatal("no immutable js asset found in distFS")
	}

	h := DistHandler()
	tests := []struct {
		path   string
		status int
		want   string
	}{
		{path: immutablePath, status: http.StatusOK, want: "public, max-age=31536000, immutable"},
		{path: "/", status: http.StatusOK, want: "no-cache"},
		{path: "/index.html", status: http.StatusMovedPermanently, want: "no-cache"},
		{path: "/login", status: http.StatusOK, want: "no-cache"},
		{path: "/logo.svg", status: http.StatusOK, want: "no-cache"},
	}

	for _, tc := range tests {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != tc.status {
			t.Errorf("GET %s: status = %d, want %d", tc.path, rr.Code, tc.status)
		}
		if got := rr.Header().Get("Cache-Control"); got != tc.want {
			t.Errorf("GET %s: Cache-Control = %q, want %q", tc.path, got, tc.want)
		}
	}
}
