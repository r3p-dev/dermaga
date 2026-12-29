package traefik

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"dermaga/internal/name"
)

// RenderStatic renders Traefik's static startup configuration as pretty-printed JSON.
func RenderStatic(spec StaticSpec) ([]byte, error) {
	dynamicDir := spec.DynamicDir
	if dynamicDir == "" {
		dynamicDir = "/etc/traefik/dynamic"
	}
	acmeStorage := spec.ACMEStorage
	if acmeStorage == "" {
		acmeStorage = "/acme/acme.json"
	}

	cfg := StaticConfig{
		Global: StaticGlobal{
			CheckNewVersion:    false,
			SendAnonymousUsage: false,
		},
		Log: LogConfig{
			Level:  "WARN",
			Format: "json",
		},
		EntryPoints: map[string]EntryPoint{
			"web": {
				Address: ":80",
				HTTP: EntryPointHTTP{
					Redirections: &Redirections{
						EntryPoint: RedirectEntryPoint{
							To:        "websecure",
							Scheme:    "https",
							Permanent: true,
						},
					},
					AliasHeadersStrategy: "delete",
					EncodedCharacters: EncodedCharacters{
						AllowEncodedBackSlash:     false,
						AllowEncodedNullCharacter: false,
					},
				},
			},
			"websecure": {
				Address: ":443",
				HTTP3:   &struct{}{},
				HTTP: EntryPointHTTP{
					TLS: &RouterTLS{
						CertResolver: CertResolverName,
					},
					AliasHeadersStrategy: "delete",
					EncodedCharacters: EncodedCharacters{
						AllowEncodedBackSlash:     false,
						AllowEncodedNullCharacter: false,
					},
				},
			},
			// Internal only: not socket-activated, not published; the verify probe's target (DEC-33).
			VerifyEntryPoint: {
				Address: fmt.Sprintf(":%d", VerifyPort),
				HTTP: EntryPointHTTP{
					AliasHeadersStrategy: "delete",
					EncodedCharacters: EncodedCharacters{
						AllowEncodedBackSlash:     false,
						AllowEncodedNullCharacter: false,
					},
				},
			},
		},
		Providers: ProvidersConfig{
			File: FileProvider{
				Directory: dynamicDir,
				Watch:     true,
			},
		},
		CertificatesResolvers: map[string]CertificatesResolver{
			CertResolverName: {
				ACME: ACMEConfig{
					Email:   spec.ACMEEmail,
					Storage: acmeStorage,
					HTTPChallenge: &HTTPChallenge{
						EntryPoint: "web",
					},
				},
			},
		},
		API: APIConfig{
			Dashboard: false,
		},
	}

	if spec.AccessLog {
		cfg.AccessLog = &AccessLogConfig{
			Format:        "json",
			BufferingSize: 64,
		}
	}

	if len(spec.TrustedProxies) > 0 {
		fwd := &ForwardedHeaders{TrustedIPs: spec.TrustedProxies}
		web := cfg.EntryPoints["web"]
		web.ForwardedHeaders = fwd
		cfg.EntryPoints["web"] = web

		websec := cfg.EntryPoints["websecure"]
		websec.ForwardedHeaders = fwd
		cfg.EntryPoints["websecure"] = websec
	}

	if spec.CAServer != "" {
		resolver := cfg.CertificatesResolvers[CertResolverName]
		resolver.ACME.CAServer = spec.CAServer
		resolver.ACME.CACertificates = spec.CACertificates
		cfg.CertificatesResolvers[CertResolverName] = resolver
	} else if spec.ACMEStaging {
		resolver := cfg.CertificatesResolvers[CertResolverName]
		resolver.ACME.CAServer = "https://acme-staging-v02.api.letsencrypt.org/directory"
		cfg.CertificatesResolvers[CertResolverName] = resolver
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf("%s\n%s\n", StaticMarker(), string(data))), nil
}

// GlobalVerifyHost is the Host of 00-global.yml's verify router; it answers only on the internal
// verify entrypoint, so the name never needs DNS.
const GlobalVerifyHost = "global.dermaga.internal"

// Names in 00-global.yml that app routes reference (DEC-42, DEC-43).
const (
	DefaultHeadersMiddleware   = "default-headers@file"
	DefaultRateLimitMiddleware = "default-rate-limit@file"
	DefaultCompressMiddleware  = "default-compress@file"
)

// noop stands in for a default that is off: the name must stay defined because apps reference
// it, and Traefik refuses an empty headers middleware (M8b spike).
var noop = Middleware{Chain: &Chain{Middlewares: []string{}}}

// RenderGlobal renders 00-global.yml: the server defaults for headers, rate limit and compression,
// the TLS options and, with spec.VerifyToken, a verify router proving this exact file is loaded.
func RenderGlobal(spec GlobalSpec) ([]byte, error) {
	headers := spec.Headers
	if headers == nil {
		headers = DefaultHeaders()
	}
	if err := validateHeaders(headers); err != nil {
		return nil, err
	}
	rateAvg, rateBurst := spec.RateLimitAverage, spec.RateLimitBurst
	if rateAvg <= 0 {
		rateAvg = 100
	}
	if rateBurst <= 0 {
		rateBurst = 200
	}

	middlewares := map[string]Middleware{
		"default-headers":  headersMiddleware(headers),
		"default-compress": {Compress: &Compress{MinResponseBodyBytes: 1024}},
		// vps-setup.sh's name for the same set, for routes written by hand
		"secure": {Chain: &Chain{Middlewares: []string{"default-headers", "default-rate-limit", "default-compress"}}},
	}
	if spec.RateLimitOff {
		middlewares["default-rate-limit"] = noop
	} else {
		rl := &RateLimit{Average: rateAvg, Burst: rateBurst, Period: "1s"}
		if len(spec.TrustedProxies) > 0 {
			rl.SourceCriterion = &SourceCriterion{IPStrategy: IPStrategy{Depth: 1}}
		}
		middlewares["default-rate-limit"] = Middleware{RateLimit: rl}
	}

	var routers map[string]Router
	if spec.VerifyToken != "" {
		if !tokenRegex.MatchString(spec.VerifyToken) {
			return nil, fmt.Errorf("invalid verification token %q", spec.VerifyToken)
		}
		middlewares["global-verify-ack"] = Middleware{Headers: &Headers{
			CustomResponseHeaders: map[string]string{VerifyHeader: spec.VerifyToken},
		}}
		routers = map[string]Router{"global-verify": {
			EntryPoints: []string{VerifyEntryPoint},
			Rule:        fmt.Sprintf("Host(`%s`) && Header(`%s`, `%s`)", GlobalVerifyHost, VerifyHeader, spec.VerifyToken),
			Service:     "noop@internal", // answers 418; the ack header is what counts
			Middlewares: []string{"global-verify-ack", "secure"},
			Priority:    10000,
		}}
	}

	tlsOptions := map[string]TLSOptions{
		"default": {
			MinVersion: "VersionTLS12",
			SNIStrict:  true,
			CipherSuites: []string{
				"TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256",
				"TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256",
				"TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384",
				"TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384",
				"TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305",
				"TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305",
			},
		},
	}

	doc := Dynamic{
		HTTP: &HTTPConfig{
			Routers:     routers,
			Middlewares: middlewares,
		},
		TLS: &TLSConfig{
			Options: tlsOptions,
		},
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf("%s\n%s\n", GlobalMarker(), string(data))), nil
}

// RenderApp renders an application's dynamic configuration file (app-<name>.yml) as pretty-printed JSON.
func RenderApp(spec AppSpec) ([]byte, error) {
	if err := ValidateAppSpec(spec); err != nil {
		return nil, fmt.Errorf("validating app spec: %w", err)
	}

	appIdentifier := "app-" + string(spec.AppName)
	routers := make(map[string]Router)
	services := make(map[string]Service)
	middlewares := make(map[string]Middleware)

	// Chain order (DEC-43): headers -> allowlist -> rate limit -> basic auth -> buffering ->
	// compress -> strip prefix. Defaults are referenced from 00-global.yml (DEC-42).
	var appMiddlewareChain []string
	add := func(suffix string, m Middleware) {
		middlewares[appIdentifier+"-"+suffix] = m
		appMiddlewareChain = append(appMiddlewareChain, appIdentifier+"-"+suffix)
	}
	mw := spec.Middleware

	switch {
	case !spec.Headers.Own:
		appMiddlewareChain = append(appMiddlewareChain, DefaultHeadersMiddleware)
	case len(spec.Headers.List) > 0:
		add("headers", headersMiddleware(spec.Headers.List))
	}
	if len(mw.IPAllowList) > 0 {
		add("allowlist", Middleware{IPAllowList: &IPAllowList{SourceRange: mw.IPAllowList}})
	}
	switch {
	case mw.DefaultRateLimit:
		appMiddlewareChain = append(appMiddlewareChain, DefaultRateLimitMiddleware)
	case mw.RateLimit != nil:
		add("ratelimit", Middleware{RateLimit: &RateLimit{Average: mw.RateLimit.Average, Burst: mw.RateLimit.Burst, Period: "1s"}})
	}
	if len(mw.BasicAuth) > 0 {
		users := make([]string, 0, len(mw.BasicAuth))
		for _, u := range mw.BasicAuth {
			users = append(users, u.Username+":"+u.Hash)
		}
		add("auth", Middleware{BasicAuth: &BasicAuth{Users: users}})
	}
	if mw.MaxRequestBodyBytes > 0 {
		add("buffering", Middleware{Buffering: &Buffering{MaxRequestBodyBytes: mw.MaxRequestBodyBytes}})
	}
	if mw.Compress {
		appMiddlewareChain = append(appMiddlewareChain, DefaultCompressMiddleware)
	}

	// Path prefix stripping: one middleware per prefix, so an address only loses its own part.
	var stripPrefixes []string
	for _, d := range spec.Domains {
		if d.PathPrefix != "" && d.StripPrefix && !slices.Contains(stripPrefixes, d.PathPrefix) {
			stripPrefixes = append(stripPrefixes, d.PathPrefix)
		}
	}
	sort.Strings(stripPrefixes)
	stripName := func(i int) string {
		if i == 0 { // the name from before each address had its own part: those routes stay byte for byte the same
			return appIdentifier + "-stripprefix"
		}
		return fmt.Sprintf("%s-stripprefix-%d", appIdentifier, i)
	}
	for i, p := range stripPrefixes {
		middlewares[stripName(i)] = Middleware{StripPrefix: &StripPrefix{Prefixes: []string{p}}}
	}
	ruleOf := func(d DomainSpec) string {
		if d.PathPrefix == "" {
			return fmt.Sprintf("Host(`%s`)", d.Domain)
		}
		return fmt.Sprintf("Host(`%s`) && PathPrefix(`%s`)", d.Domain, d.PathPrefix)
	}
	chainOf := func(d DomainSpec) []string {
		if d.PathPrefix == "" || !d.StripPrefix {
			return appMiddlewareChain
		}
		return append(slices.Clone(appMiddlewareChain), stripName(slices.Index(stripPrefixes, d.PathPrefix)))
	}

	// Routers: one per host, so each domain gets its own certificate and a domain with wrong DNS
	// or a failed order cannot block the others (DEC-39). Pending domains get no router yet (DEC-38).
	var primary DomainSpec
	var serving, redirects []DomainSpec
	for _, d := range spec.Domains {
		if d.IsPrimary {
			primary = d
		}
		switch {
		case d.Pending:
		case d.RedirectTo != "":
			redirects = append(redirects, d)
		default:
			serving = append(serving, d)
		}
	}
	byDomain := func(list []DomainSpec) {
		sort.Slice(list, func(i, j int) bool { return list[i].Domain < list[j].Domain })
	}
	byDomain(serving)
	byDomain(redirects)

	for i, d := range serving {
		routers[fmt.Sprintf("%s-host-%d", appIdentifier, i)] = Router{
			EntryPoints: []string{"websecure"},
			Rule:        ruleOf(d),
			Service:     appIdentifier,
			Middlewares: chainOf(d),
			TLS:         &RouterTLS{CertResolver: CertResolverName},
		}
	}
	for i, d := range redirects {
		name := fmt.Sprintf("%s-redirect-%d", appIdentifier, i)
		middlewares[name] = Middleware{
			RedirectRegex: &RedirectRegex{
				Regex:       fmt.Sprintf(`^https?://%s/(.*)`, regexp.QuoteMeta(d.Domain)),
				Replacement: fmt.Sprintf("https://%s/${1}", d.RedirectTo),
				Permanent:   true,
			},
		}
		routers[name] = Router{
			EntryPoints: []string{"websecure"},
			Rule:        fmt.Sprintf("Host(`%s`)", d.Domain),
			Service:     appIdentifier,
			Middlewares: []string{name},
			TLS:         &RouterTLS{CertResolver: CertResolverName},
		}
	}

	// Main Service (points to active release container)
	services[appIdentifier] = Service{
		LoadBalancer: LoadBalancer{
			Servers: []Server{
				{
					URL: fmt.Sprintf("http://%s:%d", name.AppContainerName(spec.AppName, spec.ReleaseNumber), spec.Port),
				},
			},
		},
	}

	// Switch rendering (Verify Router and Candidate Service)
	if spec.Switch != nil {
		candidateServiceName := appIdentifier + "-candidate"
		services[candidateServiceName] = Service{
			LoadBalancer: LoadBalancer{
				Servers: []Server{
					{
						URL: fmt.Sprintf("http://%s:%d", name.AppContainerName(spec.AppName, spec.Switch.CandidateReleaseNumber), spec.Switch.CandidatePort),
					},
				},
			},
		}

		verifyRouterName := appIdentifier + "-verify"
		verifyRule := fmt.Sprintf("%s && Header(`%s`, `%s`)", ruleOf(primary), VerifyHeader, spec.Switch.VerifyToken)

		// The token comes back as a response header only through this router, so seeing it proves
		// Traefik loaded this exact file version (DEC-33). First in the chain: added even on 401/403.
		ackMiddlewareName := appIdentifier + "-verify-ack"
		middlewares[ackMiddlewareName] = Middleware{Headers: &Headers{
			CustomResponseHeaders: map[string]string{VerifyHeader: spec.Switch.VerifyToken},
		}}
		routers[verifyRouterName] = Router{
			EntryPoints: []string{VerifyEntryPoint},
			Rule:        verifyRule,
			Service:     candidateServiceName,
			Middlewares: append([]string{ackMiddlewareName}, chainOf(primary)...),
			Priority:    10000,
		}
	}

	doc := Dynamic{
		HTTP: &HTTPConfig{
			Routers:     routers,
			Services:    services,
			Middlewares: middlewares,
		},
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf("%s\n%s\n", AppMarker(spec.AppName), string(data))), nil
}

// headersMiddleware sets each header as a response header ("" removes it); an empty list is a no-op.
func headersMiddleware(list []Header) Middleware {
	if len(list) == 0 {
		return noop
	}
	m := make(map[string]string, len(list))
	for _, h := range list {
		m[h.Name] = h.Value
	}
	return Middleware{Headers: &Headers{CustomResponseHeaders: m}}
}

// AppMarker returns the explicit ownership marker comment for an app dynamic file.
func AppMarker(app name.Unit) string {
	return fmt.Sprintf("# managed by dermaga; app=%s", app)
}

// GlobalMarker returns the explicit ownership marker comment for the global dynamic config.
func GlobalMarker() string {
	return "# managed by dermaga; global"
}

// StaticMarker returns the explicit ownership marker comment for the static config.
func StaticMarker() string {
	return "# managed by dermaga; static"
}

// HasAppMarker reports whether content contains the expected ownership marker for app.
func HasAppMarker(content string, app name.Unit) bool {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return false
	}
	expected := AppMarker(app)
	for i := 0; i < len(lines) && i < 3; i++ {
		line := strings.TrimSpace(lines[i])
		if line == expected || strings.HasPrefix(line, "# managed by dermaga; app="+string(app)) {
			return true
		}
	}
	return false
}

// HasGlobalMarker reports whether content contains the global ownership marker.
func HasGlobalMarker(content string) bool {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return false
	}
	for i := 0; i < len(lines) && i < 3; i++ {
		if strings.TrimSpace(lines[i]) == GlobalMarker() {
			return true
		}
	}
	return false
}

// HasAnyMarker reports whether content contains any dermaga management marker.
func HasAnyMarker(content string) bool {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return false
	}
	for i := 0; i < len(lines) && i < 3; i++ {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "# managed by dermaga") {
			return true
		}
	}
	return false
}

// StripHeaderComment strips any leading comment lines (e.g. # managed by dermaga)
// so the remaining bytes can be parsed by encoding/json.
func StripHeaderComment(data []byte) []byte {
	lines := strings.Split(string(data), "\n")
	start := 0
	for start < len(lines) {
		trimmed := strings.TrimSpace(lines[start])
		if len(trimmed) > 0 && trimmed[0] == '#' {
			start++
		} else {
			break
		}
	}
	return []byte(strings.Join(lines[start:], "\n"))
}

// AppConfigFileName returns the dynamic configuration filename for an app (e.g. "app-demo.yml").
func AppConfigFileName(app name.Unit) string {
	return fmt.Sprintf("app-%s.yml", app)
}

// GlobalConfigFileName returns the filename for global dynamic configuration.
func GlobalConfigFileName() string {
	return "00-global.yml"
}

// LiveRelease reads which release an app's route file sends traffic to (the main service), and
// whether a verify router is still present. Recovery after a crash mid-switch uses it (DEP-10).
func LiveRelease(data []byte, app name.Unit) (release int, hasVerify bool, ok bool) {
	var doc Dynamic
	if err := json.Unmarshal(StripHeaderComment(data), &doc); err != nil || doc.HTTP == nil {
		return 0, false, false
	}
	svc, found := doc.HTTP.Services["app-"+string(app)]
	if !found || len(svc.LoadBalancer.Servers) != 1 {
		return 0, false, false
	}
	prefix := "http://" + name.AppPrefix + string(app) + "-r" // name.AppContainerName without the number
	rest, cut := strings.CutPrefix(svc.LoadBalancer.Servers[0].URL, prefix)
	if !cut {
		return 0, false, false
	}
	num, _, _ := strings.Cut(rest, ":")
	n, err := strconv.Atoi(num)
	if err != nil || n <= 0 {
		return 0, false, false
	}
	_, hasVerify = doc.HTTP.Routers["app-"+string(app)+"-verify"]
	return n, hasVerify, true
}
