package traefik

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// PanelFileName is the dynamic Traefik file for the public panel (PNL-1, DEC-52).
const PanelFileName = "01-panel.yml"

// PanelMarker is the ownership comment on 01-panel.yml (DEC-17).
const PanelMarker = "# managed by dermaga; panel"

// PanelVerifyHost is the Host of the panel file's verify router (DEC-33).
const PanelVerifyHost = "panel.dermaga.internal"

// PanelSpec specifies 01-panel.yml.
type PanelSpec struct {
	Domain     string
	BackendURL string // the relay to panel.sock (DEC-02, DEC-30)
	CSP        string // Content-Security-Policy for the embedded UI build
	// Attempt names the routers; a new name makes Traefik order the certificate again, which it does
	// not do by itself after a failed order (M12 spike 3).
	Attempt     int
	VerifyToken string
}

// HasPanelMarker checks whether content carries dermaga's panel ownership marker.
func HasPanelMarker(content string) bool {
	first, _, _ := strings.Cut(content, "\n")
	return strings.TrimSpace(first) == PanelMarker
}

// RenderPanel renders 01-panel.yml: the panel domain over HTTPS to the relay with the server default
// headers and a strict CSP, and the login route with its own rate limit keyed by the TCP peer, since
// the entry points trust no forwarded headers (PNL-1, PNL-2, ADM-2).
func RenderPanel(spec PanelSpec) ([]byte, error) {
	d := strings.ToLower(strings.TrimSpace(spec.Domain))
	if err := ValidateHookDomain(d); err != nil {
		return nil, fmt.Errorf("panel domain: %w", err)
	}
	if spec.CSP == "" || strings.ContainsAny(spec.CSP, "\r\n`") {
		return nil, fmt.Errorf("invalid panel CSP")
	}
	servers := []Server{}
	if spec.BackendURL != "" {
		servers = []Server{{URL: spec.BackendURL}}
	}
	tls := &RouterTLS{CertResolver: CertResolverName}
	host := fmt.Sprintf("Host(`%s`)", d)
	login := host + " && Path(`/api/auth/login`)"
	chain := []string{DefaultHeadersMiddleware, "panel-csp", "panel-compress"}
	routers := map[string]Router{
		fmt.Sprintf("panel-%d", spec.Attempt): {
			EntryPoints: []string{"websecure"}, Rule: host, Service: "panel", Middlewares: chain, TLS: tls,
		},
		fmt.Sprintf("panel-login-%d", spec.Attempt): {
			EntryPoints: []string{"websecure"}, Rule: login, Service: "panel", TLS: tls, Priority: len(login) + 100,
			Middlewares: append([]string{"panel-login-rate-limit"}, chain...),
		},
	}
	middlewares := map[string]Middleware{
		"panel-csp": {Headers: &Headers{CustomResponseHeaders: map[string]string{"Content-Security-Policy": spec.CSP}}},
		// Compress panel JS/CSS/HTML while keeping SSE log streams uncompressed and flushed immediately.
		"panel-compress": {Compress: &Compress{MinResponseBodyBytes: 1024, ExcludedContentTypes: []string{"text/event-stream"}}},
		// 10 attempts a minute per address; the daemon's backoff (ADM-2) and fail2ban (HOST-8) come after.
		"panel-login-rate-limit": {RateLimit: &RateLimit{Average: 10, Burst: 10, Period: "1m"}},
	}
	if spec.VerifyToken != "" {
		if !tokenRegex.MatchString(spec.VerifyToken) {
			return nil, fmt.Errorf("invalid verification token %q", spec.VerifyToken)
		}
		middlewares["panel-verify-ack"] = Middleware{Headers: &Headers{
			CustomResponseHeaders: map[string]string{VerifyHeader: spec.VerifyToken},
		}}
		routers["panel-verify"] = Router{
			EntryPoints: []string{VerifyEntryPoint},
			Rule:        fmt.Sprintf("Host(`%s`) && Header(`%s`, `%s`)", PanelVerifyHost, VerifyHeader, spec.VerifyToken),
			Service:     "noop@internal",
			Middlewares: []string{"panel-verify-ack"},
			Priority:    10000,
		}
	}
	doc := Dynamic{HTTP: &HTTPConfig{
		Routers:     routers,
		Services:    map[string]Service{"panel": {LoadBalancer: LoadBalancer{Servers: servers}}},
		Middlewares: middlewares,
	}}
	var buf bytes.Buffer
	buf.WriteString(PanelMarker + "\n")
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("marshaling panel config: %w", err)
	}
	return buf.Bytes(), nil
}
