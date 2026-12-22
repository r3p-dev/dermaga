package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// Traefik reuses its connections to the relay, so a byte limit per connection cut uploads off after
// about 25 MiB however small each request was. The relay now passes everything; each daemon route
// bounds its own body (SEC-15).
func TestRelayPassesManyPartsOverOneKeepAliveConnection(t *testing.T) {
	dir, err := os.MkdirTemp("", "relay") // short: Unix socket paths are limited to 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "p.sock")

	ul, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, n)
	})}
	go func() { _ = backend.Serve(ul) }()
	t.Cleanup(func() { _ = backend.Close() })

	tl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = serveRelay(tl, sock) }()
	t.Cleanup(func() { _ = tl.Close() })

	client := &http.Client{Transport: &http.Transport{MaxConnsPerHost: 1, MaxIdleConnsPerHost: 1}}
	part := bytes.Repeat([]byte("x"), 10<<20)
	url := "http://" + tl.Addr().String() + "/upload"
	for i := 1; i <= 3; i++ {
		reused := false
		trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused }}
		req, _ := http.NewRequest(http.MethodPut, url, bytes.NewReader(part))
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("part %d: %v", i, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != strconv.Itoa(len(part)) {
			t.Fatalf("part %d: status %d, backend read %q bytes, want %d", i, resp.StatusCode, body, len(part))
		}
		if i > 1 && !reused {
			t.Fatalf("part %d did not reuse the keep-alive connection, so the test proves nothing", i)
		}
	}
}
