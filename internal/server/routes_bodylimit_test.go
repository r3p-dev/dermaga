package server

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"dermaga/internal/access"
	"dermaga/internal/deploy"
	"dermaga/internal/webhook"
)

// raisedBodyLimits names every path whose body may exceed defaultBodyBytes, with its limit (SEC-15). A new
// path that needs more must be added here and in bodyLimit, with its reason. Nothing else needs more than
// 1 MiB today: the largest JSON a handler reads is 256 KiB (create app with its variables, Variables save
// and bulk paste, database variables); there is no settings import, and the GitHub manifest callback reads
// at most 64 KiB.
var raisedBodyLimits = map[string]int64{
	"/hooks/github-app": webhook.MaxBodyBytes, // GitHub sends payloads up to 25 MiB (GHA-8), on panel.sock
	// one part of a resumable upload, into a volume or for a restore (VOL-9, DB-10)
	"/api/uploads/x/parts": deploy.UploadPartMax,
}

// registeredRoutes reads every mux pattern registered by this package's (non-test) source, so a route
// added later is checked without anyone listing it here.
func registeredRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
				return true
			}
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				p, _ := strconv.Unquote(lit.Value)
				out = append(out, p)
			}
			return true
		})
	}
	return out
}

var pathParam = regexp.MustCompile(`\{[^}]*\}`)

// SEC-15: every route the daemon serves has a body limit: 1 MiB, or a larger one named in raisedBodyLimits.
// A body one byte over the route's limit is refused with 413 on the loopback and on the panel socket.
func TestEveryRouteHasABodyLimit_SEC15(t *testing.T) {
	srv, st, _, _ := setupAppsTestServer(t)
	_ = st.SetSetting(context.Background(), access.SettingPanelDomain, "panel.example.com")

	routes := registeredRoutes(t)
	if len(routes) < 80 {
		t.Fatalf("found only %d routes; the source scan is broken", len(routes))
	}
	routes = append(routes, "POST /hooks/github-app") // mounted by the panel handler itself (panel.go), not on the mux
	for path := range raisedBodyLimits {
		if bodyLimit(path) != raisedBodyLimits[path] {
			t.Errorf("bodyLimit(%s) = %d, want %d", path, bodyLimit(path), raisedBodyLimits[path])
		}
	}

	t.Logf("%d routes checked on the loopback and the panel socket", len(routes))
	big := make([]byte, webhook.MaxBodyBytes+1)
	for _, pattern := range routes {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			method, path = http.MethodPost, pattern
		}
		path = pathParam.ReplaceAllString(path, "x")
		limit, raised := raisedBodyLimits[path]
		if !raised {
			limit = defaultBodyBytes
		}
		if got := bodyLimit(path); got != limit {
			t.Errorf("%s: limit %d, want %d (a larger limit must be named in raisedBodyLimits)", pattern, got, limit)
		}
		for _, side := range []struct {
			name, host, origin string
			h                  http.Handler
		}{
			{"loopback", "127.0.0.1:7070", "http://127.0.0.1:7070", srv.Handler()},
			{"panel", "panel.example.com", "https://panel.example.com", srv.PanelHandler()},
		} {
			req := httptest.NewRequest(method, path, bytes.NewReader(big[:limit+1]))
			req.Host, req.RemoteAddr = side.host, "127.0.0.1:12345"
			req.Header.Set("Origin", side.origin)
			rec := httptest.NewRecorder()
			side.h.ServeHTTP(rec, req)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("%s on %s: %d bytes answered %d, want 413", pattern, side.name, limit+1, rec.Code)
			}
		}
	}
}
