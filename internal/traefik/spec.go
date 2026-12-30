package traefik

import "dermaga/internal/name"

// Settings keys storing the background Traefik image pull retry state for doctor and the panel.
const (
	SettingPullError     = "traefik_pull_error"
	SettingPullNextRetry = "traefik_pull_next_retry"
)

// StaticSpec specifies parameters for generating Traefik's static configuration.
type StaticSpec struct {
	ACMEEmail      string
	ACMEStaging    bool
	CAServer       string
	CACertificates []string // roots Traefik trusts for CAServer (the test CA, DEC-44)
	AccessLog      bool
	TrustedProxies []string
	DynamicDir     string
	ACMEStorage    string
}

// GlobalSpec specifies 00-global.yml: the server defaults apps reference as default-headers@file,
// default-rate-limit@file and default-compress@file (DEC-42, DEC-43). The zero value renders
// vps-setup.sh's defaults.
type GlobalSpec struct {
	TrustedProxies []string
	// Headers are the default response headers; nil = DefaultHeaders(), empty = none.
	Headers          []Header
	RateLimitOff     bool
	RateLimitAverage int // 0 = 100
	RateLimitBurst   int // 0 = 200
	// VerifyToken, when set, adds a router on the verify entrypoint that answers with the token, so
	// a defaults change is proven like a route change (DEC-33).
	VerifyToken string
}

// Header is one response header; an empty Value removes the header from responses (APP-3).
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DefaultHeaders are vps-setup.sh's response headers (REL-8), written as customResponseHeaders
// (same responses as stsSeconds/contentTypeNosniff, M8 spike) so each one can be removed.
func DefaultHeaders() []Header {
	return []Header{
		{Name: "Strict-Transport-Security", Value: "max-age=31536000; includeSubDomains"},
		{Name: "X-Content-Type-Options", Value: "nosniff"},
		{Name: "X-Frame-Options", Value: "SAMEORIGIN"},
		{Name: "Referrer-Policy", Value: "strict-origin-when-cross-origin"},
		{Name: "Permissions-Policy", Value: DefaultPermissionsPolicy},
		{Name: "Server", Value: ""},
		{Name: "X-Powered-By", Value: ""},
	}
}

// AppSpec specifies all parameters required to generate an app's dynamic configuration file (app-<name>.yml).
type AppSpec struct {
	AppName       name.Unit // the app's unit name (APP-17)
	ReleaseNumber int
	Port          int
	Domains       []DomainSpec
	Headers       HeaderSpec
	Middleware    MiddlewareSpec
	Switch        *SwitchSpec
	// ReservedHost is the panel domain: no app router may claim it (APP-2, PNL-1).
	ReservedHost string
}

// DomainSpec defines a single domain routing configuration.
type DomainSpec struct {
	Domain      string
	IsPrimary   bool
	RedirectTo  string
	PathPrefix  string
	StripPrefix bool
	// Pending: DNS not verified yet or the certificate order failed; no router until it clears
	// (DEC-38). The primary domain still names the verify router, which listens only on :8099.
	Pending bool
}

// HeaderSpec is an app's response headers: the server defaults, or its own list (DEC-42).
type HeaderSpec struct {
	Own  bool     // false: default-headers@file
	List []Header // when Own; empty = no headers middleware at all
}

// MiddlewareSpec is an app's middleware (DEC-43).
type MiddlewareSpec struct {
	Compress            bool
	DefaultRateLimit    bool           // default-rate-limit@file
	RateLimit           *RateLimitSpec // the app's own; ignored when DefaultRateLimit
	BasicAuth           []BasicAuthUser
	IPAllowList         []string
	MaxRequestBodyBytes int64
}

// RateLimitSpec specifies custom rate limit rules.
type RateLimitSpec struct {
	Average int
	Burst   int
}

// BasicAuthUser defines a single basic auth credential.
type BasicAuthUser struct {
	Username string
	Hash     string // bcrypt hash
}

// SwitchSpec defines candidate release routing during a blue-green deploy verification switch.
type SwitchSpec struct {
	CandidateReleaseNumber int
	CandidatePort          int
	VerifyToken            string
}
