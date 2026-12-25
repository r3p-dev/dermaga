package server

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io/fs"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// DistHandler returns an http.Handler serving the embedded SPA assets with fallback to index.html.
func DistHandler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}

	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}

		// Check if file exists in embedded assets (static assets like /_app/*, /logo.svg, /favicon*)
		f, err := sub.Open(path)
		if err == nil {
			info, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !info.IsDir() {
				if strings.HasPrefix(path, "_app/immutable/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		// Fallback to index.html for SPA client-side routes
		indexFile, err := sub.Open("index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer indexFile.Close()

		stat, err := indexFile.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "index.html", stat.ModTime(), indexFile.(interface {
			Read([]byte) (int, error)
			Seek(int64, int) (int64, error)
		}))
	})
}

var inlineScriptRegex = regexp.MustCompile(`(?s)<script(\s[^>]*)?>(.*?)</script>`)

// PanelCSP is the public panel's Content-Security-Policy (PNL-2): scripts only from the panel itself
// plus the SvelteKit start-up scripts inlined in the embedded pages, allowed by their SHA-256, so it
// always matches this build. Forms may post to GitHub (the App manifest flow, GHA-1).
func PanelCSP() string {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	var hashes []string
	_ = fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
			return nil
		}
		data, err := fs.ReadFile(sub, path)
		if err != nil {
			return nil
		}
		for _, m := range inlineScriptRegex.FindAllSubmatch(data, -1) {
			if strings.Contains(string(m[1]), "src=") {
				continue
			}
			sum := sha256.Sum256(m[2])
			h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
			if !slices.Contains(hashes, h) {
				hashes = append(hashes, h)
			}
		}
		return nil
	})
	slices.Sort(hashes)
	return strings.Join([]string{
		"default-src 'self'",
		strings.Join(append([]string{"script-src 'self'"}, hashes...), " "),
		"style-src 'self' 'unsafe-inline'", // Svelte transitions and attributes set inline styles
		"img-src 'self' data:",
		"connect-src 'self'",
		"object-src 'none'",
		"base-uri 'none'",
		"frame-ancestors 'none'",
		"form-action 'self' https://github.com",
	}, "; ")
}
