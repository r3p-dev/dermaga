package picture

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"dermaga/internal/notify"
)

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// website answers as Traefik does for app.example.com.
func website(t *testing.T, h http.HandlerFunc) *Fetcher {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	f := NewFetcher(srv.Listener.Addr().String())
	f.timeout = 2 * time.Second
	return f
}

func names(ref string) string { return `<html><head><meta property="og:image" content="` + ref + `">` }

func TestFetch_OwnPictureComesThroughTraefik(t *testing.T) {
	var hosts []string
	f := website(t, func(w http.ResponseWriter, r *http.Request) {
		hosts = append(hosts, r.Host+r.URL.Path)
		if r.URL.Path == "/shop/share.png" {
			_, _ = w.Write(pngOf(t, 1920, 1000, color.NRGBA{200, 10, 10, 255}))
			return
		}
		_, _ = w.Write([]byte(names("share.png")))
	})
	got, err := f.Fetch(context.Background(), "app.example.com", "/shop/")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(hosts, " ") != "app.example.com/shop/ app.example.com/shop/share.png" {
		t.Fatalf("asked %v", hosts)
	}
	img, err := jpeg.Decode(bytes.NewReader(got))
	if err != nil || img.Bounds().Dx() != 960 || img.Bounds().Dy() != 500 {
		t.Fatalf("%v %v", err, img)
	}
	if r, g, _, _ := img.At(400, 200).RGBA(); r>>8 < 190 || g>>8 > 25 {
		t.Fatalf("the colour changed: %d %d", r>>8, g>>8)
	}
}

// The addresses a website may not send the daemon to. Nothing may even connect.
func TestFetch_RefusesInsideAddresses(t *testing.T) {
	var hits atomic.Int32
	answer := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(pngOf(t, 10, 10, color.White))
	})
	inside, plain := httptest.NewTLSServer(answer), httptest.NewServer(answer)
	defer inside.Close()
	defer plain.Close()
	_, port, _ := net.SplitHostPort(inside.Listener.Addr().String())
	roots := x509.NewCertPool()
	roots.AddCert(inside.Certificate())

	for _, ref := range []string{
		"https://127.0.0.1:" + port + "/a.png",
		"https://[::ffff:127.0.0.1]:" + port + "/a.png",
		"https://localhost:" + port + "/a.png",
		"https://name.example.net:" + port + "/a.png", // points to 127.0.0.1
		"https://10.0.0.5/a.png",
		"https://192.168.1.1/a.png",
		"https://169.254.169.254/latest/meta-data",
		plain.URL + "/a.png", // http
		"https://user:pass@pictures.example.net/a.png",
		"file:///etc/passwd",
		"data:image/png;base64,AAAA",
	} {
		for _, how := range []string{"named by the page", "after a redirect"} {
			f := website(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/go":
					w.Header().Set("Location", ref)
					w.WriteHeader(http.StatusFound)
				case how == "after a redirect":
					_, _ = w.Write([]byte(names("/go")))
				default:
					_, _ = w.Write([]byte(names(ref)))
				}
			})
			f.roots = roots
			f.dialer.Resolver = resolver(t, func() string { return "127.0.0.1" })
			if _, err := f.Fetch(context.Background(), "app.example.com", ""); err == nil {
				t.Errorf("%s, %s: fetched", ref, how)
			}
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("%d requests reached the inside server", n)
	}
}

// A name that is fine for the first request and points inside for the second one.
func TestFetch_ChecksTheAddressOnEveryConnection(t *testing.T) {
	var outside, inside atomic.Int32
	serve := func(ip string, h http.HandlerFunc) *httptest.Server {
		srv := httptest.NewUnstartedServer(h)
		_ = srv.Listener.Close()
		l, err := net.Listen("tcp", ip)
		if err != nil {
			t.Skip(err)
		}
		srv.Listener = l
		srv.StartTLS()
		t.Cleanup(srv.Close)
		return srv
	}
	picture := pngOf(t, 10, 10, color.White)
	good := serve("127.0.0.2:0", func(w http.ResponseWriter, r *http.Request) {
		outside.Add(1)
		w.Header().Set("Connection", "close")
		if r.URL.Path == "/again" {
			http.Redirect(w, r, "/a.png", http.StatusFound)
			return
		}
		_, _ = w.Write(picture)
	})
	_, port, _ := net.SplitHostPort(good.Listener.Addr().String())
	serve("127.0.0.1:"+port, func(w http.ResponseWriter, _ *http.Request) {
		inside.Add(1)
		_, _ = w.Write(picture)
	})

	fetch := func(path string, answers ...string) error {
		// The certificate of httptest is for example.com.
		f := website(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(names("https://example.com:" + port + path)))
		})
		f.roots = x509.NewCertPool()
		f.roots.AddCert(good.Certificate())
		f.dialer.Resolver = resolver(t, func() string {
			next := answers[0]
			if len(answers) > 1 {
				answers = answers[1:]
			}
			return next
		})
		// 127.0.0.2 plays a public address; the real rule judges all others.
		rule := f.dialer.Control
		f.dialer.Control = func(network, address string, c syscall.RawConn) error {
			return rule(network, strings.Replace(address, "127.0.0.2:", "203.0.113.9:", 1), c)
		}
		_, err := f.Fetch(context.Background(), "app.example.com", "")
		return err
	}
	if err := fetch("/again", "127.0.0.2"); err != nil || outside.Load() != 2 {
		t.Fatalf("a name that stays: %v, %d requests", err, outside.Load())
	}
	if err := fetch("/again", "127.0.0.2", "127.0.0.1"); err == nil || !strings.Contains(err.Error(), notify.ErrWebhookBlockedAddress.Error()) {
		t.Fatalf("a name that moved inside: %v", err)
	}
	if outside.Load() != 3 || inside.Load() != 0 {
		t.Fatalf("outside %d, inside %d", outside.Load(), inside.Load())
	}
}

func TestFetch_GivesUp(t *testing.T) {
	bomb := pngOf(t, 1, 1, color.White)
	binary.BigEndian.PutUint32(bomb[16:], 60000) // width in the header
	binary.BigEndian.PutUint32(bomb[20:], 60000)
	mayPass := []string{"password", "error page", "slow", "slow picture", "picture with trouble", "redirects"}
	for name, h := range map[string]http.HandlerFunc{
		"slow picture": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/a.png" {
				<-r.Context().Done()
			}
			_, _ = w.Write([]byte(names("/a.png")))
		},
		"picture with trouble": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/a.png" {
				w.WriteHeader(http.StatusBadGateway)
			}
			_, _ = w.Write([]byte(names("/a.png")))
		},
		"picture is gone": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/a.png" {
				w.WriteHeader(http.StatusNotFound)
			}
			_, _ = w.Write([]byte(names("/a.png")))
		},
		"picture inside": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(names("https://127.0.0.1/a.png")))
		},
		"no picture": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html><head>")) },
		"password":   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
		"error page": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(500)
			_, _ = w.Write([]byte(names("/a.png")))
		},
		"SVG":            picturePage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)),
		"HTML as a PNG":  picturePage([]byte("<html>")),
		"GIF":            picturePage([]byte("GIF89a\x01\x00\x01\x00")),
		"too many bytes": picturePage(append(pngOf(t, 5, 5, color.White), make([]byte, maxPicture)...)),
		"too many dots":  picturePage(bomb),
		"slow":           func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"redirects":      func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, r.URL.Path+"x", http.StatusFound) },
	} {
		t.Run(name, func(t *testing.T) {
			f := website(t, h)
			f.timeout = 300 * time.Millisecond
			start := time.Now()
			if got, err := f.Fetch(context.Background(), "app.example.com", ""); err == nil {
				t.Fatalf("got %d bytes", len(got))
			} else if errors.Is(err, ErrNone) == slices.Contains(mayPass, name) {
				t.Fatalf("whether it can pass by itself is wrong: %v", err)
			}
			if d := time.Since(start); d > 2*time.Second {
				t.Fatalf("took %s", d)
			}
		})
	}
}

func picturePage(data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(data)
			return
		}
		_, _ = w.Write([]byte(names("/a.png")))
	}
}

func TestFetch_ThreeRedirectsAreFine(t *testing.T) {
	for hops, want := range map[int]bool{3: true, 4: false} {
		f := website(t, func(w http.ResponseWriter, r *http.Request) {
			switch n := len(r.URL.Path) - 1; {
			case r.URL.Path == "/a.png":
				_, _ = w.Write(pngOf(t, 5, 5, color.White))
			case n < hops:
				http.Redirect(w, r, r.URL.Path+"x", http.StatusFound)
			default:
				_, _ = w.Write([]byte(names("/a.png")))
			}
		})
		if _, err := f.Fetch(context.Background(), "app.example.com", ""); (err == nil) != want {
			t.Errorf("%d redirects: %v", hops, err)
		}
	}
}

func TestShrink_Kinds(t *testing.T) {
	see := pngOf(t, 40, 20, color.NRGBA{0, 0, 200, 100})
	if got, err := shrink(see); err != nil || Kind(got) != "image/png" {
		t.Errorf("a see-through picture: %v %q", err, Kind(got))
	}
	if got, err := shrink(pngOf(t, 40, 20, color.White)); err != nil || Kind(got) != "image/jpeg" {
		t.Errorf("a picture without transparency: %v %q", err, Kind(got))
	}
	webp, _ := base64.StdEncoding.DecodeString("UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA=") // 1 by 1
	if got, err := shrink(webp); err != nil || !bytes.Equal(got, webp) {
		t.Errorf("a WebP stays as it is: %v", err)
	}
	big := bytes.Clone(webp)
	binary.LittleEndian.PutUint16(big[26:], 16000)
	binary.LittleEndian.PutUint16(big[28:], 16000)
	if _, err := shrink(big); err != errLarge {
		t.Errorf("a WebP with too many dots: %v", err)
	}
}

func TestFindPicture(t *testing.T) {
	for page, want := range map[string]string{
		`<meta property="og:image" content="/a.png">`:                                                    "/a.png",
		`<META content='/a.png?x=1&amp;y=2' property='og:image' />`:                                      "/a.png?x=1&y=2",
		`<meta name=og:image content=/a.png>`:                                                            "/a.png",
		`<!-- <meta property="og:image" content="/old.png"> --><meta property="og:image" content="/n">`:  "/n",
		`<meta property="og:title" content="a > b"><meta property="og:image:url" content="/a.png">`:      "/a.png",
		`<meta property="og:image" content=""><meta property="og:image:secure_url" content="https://b">`: "https://b",
		`<meta property="og:image:width" content="1200">`:                                                "",
	} {
		if got := findPicture(page); got != want {
			t.Errorf("%s: %q, want %q", page, got, want)
		}
	}
}

// resolver answers every name with the address that answer gives, over a real DNS exchange.
func resolver(t *testing.T, answer func() string) *net.Resolver {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q := buf[12:n]
			end := bytes.IndexByte(q, 0) + 5 // the name, its type and its class
			msg := append([]byte{buf[0], buf[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[:end]...)
			if q[end-3] == 1 { // an A question
				msg[7] = 1
				msg = append(msg, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
				msg = append(msg, net.ParseIP(answer()).To4()...)
			}
			_, _ = pc.WriteTo(msg, from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", pc.LocalAddr().String())
	}}
}
