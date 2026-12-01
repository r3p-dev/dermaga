package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"dermaga/internal/builder"
	"dermaga/internal/deploy"
	"dermaga/internal/store"
	"dermaga/internal/traefik"
)

// Limits of the headers and middleware forms (APP-3, APP-4). MaxBodyLimitMB: bodies over 1 MiB
// spill to Traefik's tmpfs, which counts against its 256 MiB memory limit (DEC-43, owner decision).
const (
	MaxHeaders        = 30
	MaxBasicAuthUsers = 20
	MaxAllowListRows  = 100
	MaxBodyLimitMB    = 32
	MinPasswordLength = 12
	maxRate           = 100000
)

var (
	headerNameRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	usernameRE   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	cpuLimitRE   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	// Headers that would break responses or dermaga's own route proof.
	reservedHeaders = map[string]bool{"x-dermaga-verify": true, "content-length": true, "content-type": true,
		"content-encoding": true, "transfer-encoding": true, "connection": true}
)

func (s *Server) handleGetRouting(w http.ResponseWriter, r *http.Request) {
	app, ok := s.appFromPath(w, r)
	if !ok {
		return
	}
	s.writeRouting(w, r.Context(), app)
}

// handleUpdateHeaders sets an app's response headers and applies the route with proof before it
// is saved (APP-3, APP-10).
func (s *Server) handleUpdateHeaders(w http.ResponseWriter, r *http.Request) {
	app, ok := s.appFromPath(w, r)
	if !ok {
		return
	}
	var req UpdateHeadersRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	headers, fields := validateHeaderRows(req.Headers)
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": fields})
		return
	}
	routing := app.Routing
	routing.OwnHeaders, routing.Headers = req.OwnHeaders, nil
	if req.OwnHeaders {
		routing.Headers = headers
	}
	if !s.applyRouting(w, r, app, routing) {
		return
	}
	desc := fmt.Sprintf("Headers of %s: server defaults", app.Name)
	if req.OwnHeaders {
		desc = fmt.Sprintf("Headers of %s: own list (%d)", app.Name, len(headers))
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "headers_update", desc, &app.ID, nil)
	s.writeRouting(w, r.Context(), app)
}

// handleUpdateMiddleware sets an app's middleware and applies the route with proof before it is
// saved (APP-4, APP-10). Passwords are hashed here (bcrypt cost 5, DEC-43) and never stored or
// returned in clear.
func (s *Server) handleUpdateMiddleware(w http.ResponseWriter, r *http.Request) {
	app, ok := s.appFromPath(w, r)
	if !ok {
		return
	}
	var req UpdateMiddlewareRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	routing, fields := buildMiddleware(app.Routing, req)
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": fields})
		return
	}
	if !s.applyRouting(w, r, app, routing) {
		return
	}
	rate := map[string]string{store.RateLimitDefault: "server default", store.RateLimitOff: "off",
		store.RateLimitCustom: fmt.Sprintf("%d/s burst %d", routing.RateAverage, routing.RateBurst)}[routing.RateLimit]
	body := "no limit"
	if routing.MaxBodyMB > 0 {
		body = fmt.Sprintf("%d MB", routing.MaxBodyMB)
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "middleware_update",
		fmt.Sprintf("Middleware of %s: compression %s, rate limit %s, %d basic-auth user(s), %d allowlist row(s), max body %s",
			app.Name, map[bool]string{true: "on", false: "off"}[routing.Compress], rate, len(routing.BasicAuth), len(routing.IPAllowList), body),
		&app.ID, nil)
	s.writeRouting(w, r.Context(), app)
}

// applyRouting proves the route with the new routing through Traefik, then saves it (APP-10);
// app.Routing is updated on success. It writes the error response and returns false on failure.
func (s *Server) applyRouting(w http.ResponseWriter, r *http.Request, app *store.App, routing store.AppRouting) bool {
	err := s.cfg.Deploy.ApplyRoute(r.Context(), app.ID, nil, &routing, func(ctx context.Context) error {
		return s.cfg.Store.SetAppRouting(ctx, app.ID, routing)
	})
	if s.writeRouteError(w, err) {
		return false
	}
	app.Routing = routing
	return true
}

func (s *Server) writeRouting(w http.ResponseWriter, ctx context.Context, app *store.App) {
	d, err := s.cfg.Deploy.Defaults(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rt := app.Routing
	resp := RoutingResponse{
		OwnHeaders: rt.OwnHeaders, Headers: []HeaderRow{}, DefaultHeaders: headerRowsOf(d.Headers),
		Compress: rt.Compress, RateLimit: rt.RateLimit, RateAverage: rt.RateAverage, RateBurst: rt.RateBurst,
		DefaultRateLimitOff: d.RateLimitOff, DefaultRateAverage: d.RateLimitAverage, DefaultRateBurst: d.RateLimitBurst,
		BasicAuth: []BasicAuthUserView{}, IPAllowList: append([]string{}, rt.IPAllowList...),
		MaxBodyMB: rt.MaxBodyMB, MaxBodyLimitMB: MaxBodyLimitMB, Live: app.ActiveReleaseID != nil,
	}
	for _, h := range rt.Headers {
		resp.Headers = append(resp.Headers, HeaderRow{Name: h.Name, Value: h.Value})
	}
	for _, u := range rt.BasicAuth {
		resp.BasicAuth = append(resp.BasicAuth, BasicAuthUserView{Username: u.Username})
	}
	writeJSON(w, http.StatusOK, resp)
}

func headerRowsOf(list []traefik.Header) []HeaderRow {
	rows := make([]HeaderRow, 0, len(list))
	for _, h := range list {
		rows = append(rows, HeaderRow{Name: h.Name, Value: h.Value})
	}
	return rows
}

// validateHeaderRows checks a header list from the panel; field errors are keyed "headers.<i>"
// or "headers" (SEC-16: nothing that could break out of the file or the response).
func validateHeaderRows(rows []HeaderRow) ([]store.Header, map[string]string) {
	fields := map[string]string{}
	if len(rows) > MaxHeaders {
		fields["headers"] = fmt.Sprintf("Use at most %d headers.", MaxHeaders)
		return nil, fields
	}
	seen := map[string]bool{}
	out := make([]store.Header, 0, len(rows))
	for i, h := range rows {
		key := fmt.Sprintf("headers.%d", i)
		name, value := strings.TrimSpace(h.Name), strings.TrimSpace(h.Value)
		lower := strings.ToLower(name)
		switch {
		case !headerNameRE.MatchString(name):
			fields[key] = "A header name has only letters, digits and dashes, like Content-Security-Policy."
		case reservedHeaders[lower]:
			fields[key] = fmt.Sprintf("%s is set by the app or by dermaga and cannot be changed here.", name)
		case seen[lower]:
			fields[key] = fmt.Sprintf("%s is already in the list.", name)
		case len(value) > 1024 || strings.IndexFunc(value, func(r rune) bool { return r < 0x20 || r > 0x7e }) >= 0:
			fields[key] = "The value must be printable ASCII on one line, at most 1024 characters."
		}
		seen[lower] = true
		out = append(out, store.Header{Name: name, Value: value})
	}
	return out, fields
}

// buildMiddleware validates a middleware form against the current routing (existing users keep
// their hash when the password is empty) and returns the new routing.
func buildMiddleware(cur store.AppRouting, req UpdateMiddlewareRequest) (store.AppRouting, map[string]string) {
	fields := map[string]string{}
	next := cur
	next.Compress = req.Compress
	next.RateLimit, next.RateAverage, next.RateBurst = req.RateLimit, 0, 0
	switch req.RateLimit {
	case store.RateLimitDefault, store.RateLimitOff:
	case store.RateLimitCustom:
		if req.RateAverage < 1 || req.RateAverage > maxRate || req.RateBurst < 1 || req.RateBurst > maxRate {
			fields["rate_limit"] = fmt.Sprintf("Requests per second and burst are whole numbers from 1 to %d.", maxRate)
		}
		next.RateAverage, next.RateBurst = req.RateAverage, req.RateBurst
	default:
		fields["rate_limit"] = "Choose the server default, a custom limit or off."
	}

	if len(req.BasicAuth) > MaxBasicAuthUsers {
		fields["basic_auth"] = fmt.Sprintf("Use at most %d users.", MaxBasicAuthUsers)
	}
	hashes := map[string]string{}
	for _, u := range cur.BasicAuth {
		hashes[u.Username] = u.Hash
	}
	next.BasicAuth = nil
	seen := map[string]bool{}
	for i, u := range req.BasicAuth {
		if i >= MaxBasicAuthUsers {
			break
		}
		name := strings.TrimSpace(u.Username)
		switch {
		case !usernameRE.MatchString(name):
			fields[fmt.Sprintf("basic_auth.%d.username", i)] = "A username has letters, digits, dots, dashes or underscores, at most 64."
			continue
		case seen[name]:
			fields[fmt.Sprintf("basic_auth.%d.username", i)] = fmt.Sprintf("%s is already in the list.", name)
			continue
		}
		seen[name] = true
		hash, known := hashes[name]
		if u.Password != "" || !known {
			if len(u.Password) < MinPasswordLength || len(u.Password) > 72 || strings.ContainsAny(u.Password, "\r\n\x00") {
				fields[fmt.Sprintf("basic_auth.%d.password", i)] = fmt.Sprintf("Use a password of %d to 72 characters on one line.", MinPasswordLength)
				continue
			}
			var err error
			if hash, err = traefik.HashBasicAuthPassword(u.Password); err != nil {
				fields[fmt.Sprintf("basic_auth.%d.password", i)] = "The password could not be hashed."
				continue
			}
		}
		next.BasicAuth = append(next.BasicAuth, store.BasicAuthUser{Username: name, Hash: hash})
	}

	if len(req.IPAllowList) > MaxAllowListRows {
		fields["ip_allowlist"] = fmt.Sprintf("Use at most %d rows.", MaxAllowListRows)
	}
	next.IPAllowList = nil
	for i, row := range req.IPAllowList {
		row = strings.TrimSpace(row)
		if row == "" || i >= MaxAllowListRows {
			continue
		}
		if p, err := netip.ParsePrefix(row); err == nil {
			next.IPAllowList = append(next.IPAllowList, p.Masked().String())
		} else if a, err := netip.ParseAddr(row); err == nil && a.Zone() == "" {
			next.IPAllowList = append(next.IPAllowList, a.String())
		} else {
			fields[fmt.Sprintf("ip_allowlist.%d", i)] = fmt.Sprintf("%q is not an IP address or a range like 203.0.113.0/24.", row)
		}
	}

	if req.MaxBodyMB < 0 || req.MaxBodyMB > MaxBodyLimitMB {
		fields["max_body_mb"] = fmt.Sprintf("Use 0 (no limit) to %d MB.", MaxBodyLimitMB)
	}
	next.MaxBodyMB = req.MaxBodyMB
	return next, fields
}

// ---- Settings -> Defaults (APP-11) ----

func (s *Server) handleGetDefaults(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}
	s.writeDefaults(w, r.Context())
}

// handleUpdateDefaults saves the server defaults after 00-global.yml with them is proven through
// Traefik (APP-10, APP-11, DEC-42). Only apps without their own headers or rate limit change.
func (s *Server) handleUpdateDefaults(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusInternalServerError, "deployment engine is not configured")
		return
	}
	var req ServerDefaults
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	headers, fields := validateHeaderRows(req.Headers)
	d := deploy.Defaults{RateLimitOff: req.RateLimitOff, RateLimitAverage: req.RateLimitAverage, RateLimitBurst: req.RateLimitBurst,
		MemoryLimit: strings.TrimSpace(req.MemoryLimit), CPULimit: strings.TrimSpace(req.CPULimit), PidsLimit: req.PidsLimit,
		Headers: make([]traefik.Header, 0, len(headers))}
	for _, h := range headers {
		d.Headers = append(d.Headers, traefik.Header{Name: h.Name, Value: h.Value})
	}
	if !d.RateLimitOff && (d.RateLimitAverage < 1 || d.RateLimitAverage > maxRate || d.RateLimitBurst < 1 || d.RateLimitBurst > maxRate) {
		fields["rate_limit"] = fmt.Sprintf("Requests per second and burst are whole numbers from 1 to %d.", maxRate)
	}
	if builder.ValidateMemoryLimit(d.MemoryLimit) != nil {
		fields["memory_limit"] = "Use a size like 512m or 1g."
	}
	if cpu, err := strconv.ParseFloat(d.CPULimit, 64); !cpuLimitRE.MatchString(d.CPULimit) || err != nil || cpu <= 0 || cpu > 256 {
		fields["cpu_limit"] = "Use a number of CPUs like 1.0 or 0.5."
	}
	if d.PidsLimit < 16 || d.PidsLimit > 65536 {
		fields["pids_limit"] = "Use 16 to 65536 processes."
	}
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": fields})
		return
	}
	err := s.cfg.Deploy.ApplyDefaults(r.Context(), d, func(ctx context.Context) error {
		raw, err := json.Marshal(d)
		if err != nil {
			return err
		}
		return s.cfg.Store.SetSetting(ctx, deploy.SettingDefaults, string(raw))
	})
	switch {
	case errors.Is(err, deploy.ErrDefaultsBusy):
		writeError(w, http.StatusConflict, "The server defaults are being saved. Try again in a few seconds.")
		return
	case err != nil:
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	rate := "off"
	if !d.RateLimitOff {
		rate = fmt.Sprintf("%d/s burst %d", d.RateLimitAverage, d.RateLimitBurst)
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "defaults_update",
		fmt.Sprintf("Server defaults: %d header(s), rate limit %s, new apps %s memory, %s CPU, %d processes",
			len(d.Headers), rate, d.MemoryLimit, d.CPULimit, d.PidsLimit), nil, nil)
	s.writeDefaults(w, r.Context())
}

func (s *Server) writeDefaults(w http.ResponseWriter, ctx context.Context) {
	d, err := s.cfg.Deploy.Defaults(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	apps, err := s.cfg.Store.ListApps(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load apps")
		return
	}
	resp := DefaultsResponse{Defaults: ServerDefaults{Headers: headerRowsOf(d.Headers), RateLimitOff: d.RateLimitOff,
		RateLimitAverage: d.RateLimitAverage, RateLimitBurst: d.RateLimitBurst,
		MemoryLimit: d.MemoryLimit, CPULimit: d.CPULimit, PidsLimit: d.PidsLimit}, AppCount: len(apps)}
	for _, a := range apps {
		if !a.Routing.OwnHeaders {
			resp.AppsUsingHeaders++
		}
		if a.Routing.RateLimit == store.RateLimitDefault {
			resp.AppsUsingRateLimit++
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
