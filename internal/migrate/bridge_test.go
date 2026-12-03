package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"dermaga/internal/host"
)

// Labels as vps-setup.sh 1.2.5 writes them (dermaga-vm, M10b spike): Kapturae with its own
// Permissions-Policy, and an app with vps.redirect (vps-setup.sh's label code).
var kapturaeLabels = map[string]string{
	"traefik.enable":         "true",
	"traefik.docker.network": "web",
	"traefik.http.middlewares.kapturae-web-headers.headers.customresponseheaders.Permissions-Policy": "camera=(self), microphone=(), geolocation=(), payment=(), usb=()",
	"traefik.http.routers.kapturae-web.entrypoints":                                                  "websecure",
	"traefik.http.routers.kapturae-web.middlewares":                                                  "kapturae-web-headers",
	"traefik.http.routers.kapturae-web.rule":                                                         "Host(`kapturae.example.com`)",
	"traefik.http.routers.kapturae-web.service":                                                      "kapturae-web",
	"traefik.http.routers.kapturae-web.tls.certresolver":                                             "le",
	"traefik.http.services.kapturae-web.loadbalancer.server.port":                                    "4173",
	"io.containers.autoupdate":                                                                       "registry",
	"PODMAN_SYSTEMD_UNIT":                                                                            "kapturae-web.service",
	"traefik.http.routers.kapturae-web-redirect.rule":                                                "Host(`www.kapturae.example.com`)",
	"traefik.http.routers.kapturae-web-redirect.entrypoints":                                         "websecure",
	"traefik.http.routers.kapturae-web-redirect.tls.certresolver":                                    "le",
	"traefik.http.routers.kapturae-web-redirect.service":                                             "kapturae-web",
	"traefik.http.routers.kapturae-web-redirect.middlewares":                                         "kapturae-web-redirect",
	"traefik.http.middlewares.kapturae-web-redirect.redirectregex.regex":                             "^https?://[^/]+(.*)$",
	"traefik.http.middlewares.kapturae-web-redirect.redirectregex.replacement":                       "https://kapturae.example.com${1}",
	"traefik.http.middlewares.kapturae-web-redirect.redirectregex.permanent":                         "true",
}

type doc struct {
	HTTP struct {
		Routers     map[string]map[string]any `json:"routers"`
		Middlewares map[string]map[string]any `json:"middlewares"`
		Services    map[string]map[string]any `json:"services"`
	} `json:"http"`
}

func parse(t *testing.T, data []byte) doc {
	t.Helper()
	first, body, _ := strings.Cut(string(data), "\n")
	if !strings.HasPrefix(first, "# dermaga migrate bridge") {
		t.Fatalf("first line %q", first)
	}
	var d doc
	if err := json.Unmarshal([]byte(body), &d); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	return d
}

func TestRenderFromVpsSetupLabels(t *testing.T) {
	data, err := Render([]Container{{Name: "kapturae-web", Networks: []string{"kapturae", "web"}, Labels: kapturaeLabels}})
	if err != nil {
		t.Fatal(err)
	}
	d := parse(t, data)
	main := d.HTTP.Routers["vps-bridge-kapturae-web"]
	if main["rule"] != "Host(`kapturae.example.com`)" || main["service"] != "vps-bridge-kapturae-web" || main["priority"] != "1" {
		t.Errorf("main router %v", main)
	}
	if got, _ := json.Marshal(main["entrypoints"]); string(got) != `["websecure"]` {
		t.Errorf("entrypoints %s", got)
	}
	// own headers outside dermaga's defaults, so its Permissions-Policy wins (seen on the VM)
	if got, _ := json.Marshal(main["middlewares"]); string(got) != `["vps-bridge-kapturae-web-headers","secure@file"]` {
		t.Errorf("main middlewares %s", got)
	}
	if got, _ := json.Marshal(main["tls"]); string(got) != `{"certresolver":"le"}` {
		t.Errorf("tls %s", got)
	}
	// a redirect runs inside the defaults, as under vps-setup.sh's entrypoint middleware
	redirect := d.HTTP.Routers["vps-bridge-kapturae-web-redirect"]
	if got, _ := json.Marshal(redirect["middlewares"]); string(got) != `["secure@file","vps-bridge-kapturae-web-redirect"]` {
		t.Errorf("redirect middlewares %s", got)
	}
	if got, _ := json.Marshal(d.HTTP.Middlewares["vps-bridge-kapturae-web-headers"]); string(got) != `{"headers":{"customresponseheaders":{"Permissions-Policy":"camera=(self), microphone=(), geolocation=(), payment=(), usb=()"}}}` {
		t.Errorf("headers middleware %s", got)
	}
	if got, _ := json.Marshal(d.HTTP.Middlewares["vps-bridge-kapturae-web-redirect"]); string(got) != `{"redirectregex":{"permanent":"true","regex":"^https?://[^/]+(.*)$","replacement":"https://kapturae.example.com${1}"}}` {
		t.Errorf("redirect middleware %s", got)
	}
	if got, _ := json.Marshal(d.HTTP.Services["vps-bridge-kapturae-web"]); string(got) != `{"loadbalancer":{"servers":[{"url":"http://kapturae-web:4173"}]}}` {
		t.Errorf("service %s", got)
	}
	if len(d.HTTP.Routers) != 2 || len(d.HTTP.Middlewares) != 2 || len(d.HTTP.Services) != 1 {
		t.Errorf("extra objects: %v", d)
	}
}

func TestRenderRefusesWhatItCannotCarry(t *testing.T) {
	noPort := map[string]string{"traefik.enable": "true", "traefik.http.routers.a.rule": "Host(`a.example.com`)", "traefik.http.routers.a.service": "a"}
	if _, err := Render([]Container{{Name: "a", Networks: []string{"web"}, Labels: noPort}}); err == nil || !strings.Contains(err.Error(), "loadbalancer.server.port") {
		t.Errorf("service without port: %v", err)
	}
	ok := map[string]string{"traefik.enable": "true", "traefik.http.routers.a.rule": "Host(`a.example.com`)", "traefik.http.services.a.loadbalancer.server.port": "80"}
	if _, err := Render([]Container{{Name: "a", Networks: []string{"a"}, Labels: ok}}); err == nil || !strings.Contains(err.Error(), "network web") {
		t.Errorf("container off network web: %v", err)
	}
	// a router without a service label uses its container's only service, like the docker provider
	data, err := Render([]Container{{Name: "a", Networks: []string{"web"}, Labels: ok}})
	if err != nil {
		t.Fatal(err)
	}
	if d := parse(t, data); d.HTTP.Routers["vps-bridge-a"]["service"] != "vps-bridge-a" {
		t.Errorf("router %v", d.HTTP.Routers["vps-bridge-a"])
	}
}

func inspectJSON(name string, networks []string, labels map[string]string) string {
	nets := map[string]any{}
	for _, n := range networks {
		nets[n] = map[string]any{}
	}
	b, _ := json.Marshal([]any{map[string]any{"Name": name, "Config": map[string]any{"Labels": labels}, "NetworkSettings": map[string]any{"Networks": nets}}})
	return string(b)
}

func TestRunWritesAndRemovesTheBridge(t *testing.T) {
	fh := host.NewFakeHost()
	running := "traefik\nkapturae-web\n"
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		switch strings.Join(append([]string{name}, args...), " ") {
		case "podman ps --filter label=traefik.enable=true --format {{.Names}}":
			return []byte(running), nil
		case "podman inspect kapturae-web":
			return []byte(inspectJSON("kapturae-web", []string{"kapturae", "web"}, kapturaeLabels)), nil
		}
		return nil, errors.New("unexpected command")
	}
	var out strings.Builder
	if err := Run(context.Background(), fh, "/d", &out); err != nil {
		t.Fatal(err)
	}
	data, err := fh.ReadFile("/d/" + FileName)
	if err != nil {
		t.Fatal(err)
	}
	parse(t, data)
	if !strings.Contains(out.String(), "kapturae-web: Host(`kapturae.example.com`)") || strings.Contains(out.String(), "traefik:") {
		t.Errorf("output:\n%s", out.String())
	}

	// after `vps remove kapturae` nothing is left to bridge: the file goes
	running = "traefik\n"
	out.Reset()
	if err := Run(context.Background(), fh, "/d", &out); err != nil {
		t.Fatal(err)
	}
	if _, err := fh.ReadFile("/d/" + FileName); err == nil || !strings.Contains(out.String(), "removed") {
		t.Errorf("bridge not removed; output:\n%s", out.String())
	}
}

// Found on dermaga-vm (rc.5): a container without middleware labels gave "middlewares": {}, which
// Traefik refuses ("middlewares cannot be a standalone element") for the whole file provider, so no
// route of any app would load while the bridge file existed. Empty sections are left out.
func TestRenderLeavesOutEmptySections(t *testing.T) {
	labels := map[string]string{
		"traefik.enable":                                   "true",
		"traefik.http.routers.a.rule":                      "Host(`a.example.com`)",
		"traefik.http.routers.a.service":                   "a",
		"traefik.http.services.a.loadbalancer.server.port": "80",
		"traefik.http.routers.a.tls.certresolver":          "le",
	}
	data, err := Render([]Container{{Name: "a", Networks: []string{"web"}, Labels: labels}})
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(data), "\n")
	var raw struct {
		HTTP map[string]json.RawMessage `json:"http"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	for name, v := range raw.HTTP {
		if string(v) == "{}" {
			t.Errorf("empty %q section in:\n%s", name, data)
		}
	}
	if _, ok := raw.HTTP["routers"]; !ok {
		t.Errorf("routers missing:\n%s", data)
	}
}
