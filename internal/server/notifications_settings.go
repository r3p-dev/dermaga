package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/crypto"
	"dermaga/internal/notify"
	"dermaga/internal/store"
)

const (
	smtpPasswordColumn = "notification_settings.smtp_password_encrypted"
	webhookURLColumn   = "notification_settings.webhook_url_encrypted"
	deviceCookieName   = "dermaga_device"
	deviceCookieMaxAge = 365 * 24 * 3600
	testRateLimitMax   = 5
	testRateWindow     = time.Minute
)

// NotificationChannelSwitches toggles email and webhook delivery for one event.
type NotificationChannelSwitches struct {
	Email   bool `json:"email"`
	Webhook bool `json:"webhook"`
}

// SMTPSettingsView is the public SMTP representation (password is never returned).
type SMTPSettingsView struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	HasPassword bool   `json:"has_password"`
	From        string `json:"from"`
	To          string `json:"to"`
}

// SMTPSettingsInput updates SMTP settings.
type SMTPSettingsInput struct {
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Username      string `json:"username"`
	Password      string `json:"password,omitempty"`
	ClearPassword bool   `json:"clear_password,omitempty"`
	From          string `json:"from"`
	To            string `json:"to"`
}

// NotificationSettingsResponse is returned by GET/PUT /api/settings/notifications.
type NotificationSettingsResponse struct {
	SMTP          SMTPSettingsView                       `json:"smtp"`
	HasWebhook    bool                                   `json:"has_webhook"`
	WebhookHost   string                                 `json:"webhook_host"`
	WebhookFormat string                                 `json:"webhook_format"`
	Events        map[string]NotificationChannelSwitches `json:"events"`
	UpdatedAt     string                                 `json:"updated_at,omitempty"`
}

// UpdateNotificationSettingsRequest saves notification channel settings and switches.
type UpdateNotificationSettingsRequest struct {
	SMTP          SMTPSettingsInput                      `json:"smtp"`
	WebhookURL    string                                 `json:"webhook_url,omitempty"`
	WebhookFormat string                                 `json:"webhook_format,omitempty"`
	ClearWebhook  bool                                   `json:"clear_webhook,omitempty"`
	Events        map[string]NotificationChannelSwitches `json:"events"`
}

// TestNotificationRequest triggers a test delivery using saved settings.
type TestNotificationRequest struct {
	Channel string `json:"channel"` // "email", "webhook", or "all"
}

// TestNotificationResult reports one channel's test outcome without leaking secrets or URLs.
type TestNotificationResult struct {
	Channel string `json:"channel"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
}

// TestNotificationResponse is returned by POST /api/settings/notifications/test.
type TestNotificationResponse struct {
	Results []TestNotificationResult `json:"results"`
}

type simpleRateLimiter struct {
	mu    sync.Mutex
	times []time.Time
}

func (l *simpleRateLimiter) allow(now time.Time, max int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-window)
	kept := l.times[:0]
	for _, ts := range l.times {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= max {
		l.times = kept
		return false
	}
	l.times = append(kept, now)
	return true
}

func (s *Server) decodeEventSwitches(raw string) map[string]NotificationChannelSwitches {
	defaults := notify.DefaultSwitches()
	out := make(map[string]NotificationChannelSwitches, len(defaults))
	for k, v := range defaults {
		out[k] = NotificationChannelSwitches{Email: v.Email, Webhook: v.Webhook}
	}
	if raw == "" || raw == "{}" {
		return out
	}
	var saved map[string]NotificationChannelSwitches
	if err := json.Unmarshal([]byte(raw), &saved); err == nil {
		for _, k := range notify.AllChannelEvents {
			if v, ok := saved[k]; ok {
				out[k] = v
			}
		}
	}
	return out
}

func (s *Server) notificationSettingsPublic(row *store.NotificationSettingsRow) NotificationSettingsResponse {
	return NotificationSettingsResponse{
		SMTP: SMTPSettingsView{
			Host:        row.SMTPHost,
			Port:        row.SMTPPort,
			Username:    row.SMTPUsername,
			HasPassword: row.SMTPPasswordEncrypted != "",
			From:        row.SMTPFrom,
			To:          row.SMTPTo,
		},
		HasWebhook:    row.WebhookURLEncrypted != "",
		WebhookHost:   row.WebhookHost,
		WebhookFormat: row.WebhookFormat,
		Events:        s.decodeEventSwitches(row.EventsJSON),
		UpdatedAt:     row.UpdatedAt,
	}
}

func (s *Server) loadNotifySettings(ctx context.Context) (notify.Settings, error) {
	row, err := s.cfg.Store.GetNotificationSettings(ctx)
	if err != nil {
		return notify.Settings{}, err
	}
	out := notify.Settings{
		SMTPHost:      row.SMTPHost,
		SMTPPort:      row.SMTPPort,
		SMTPUsername:  row.SMTPUsername,
		SMTPFrom:      row.SMTPFrom,
		SMTPTo:        row.SMTPTo,
		WebhookFormat: row.WebhookFormat,
		Events:        make(map[string]notify.ChannelSwitches),
	}
	if row.SMTPPasswordEncrypted != "" {
		pw, err := crypto.Decrypt(s.cfg.MasterKey, smtpPasswordColumn, row.SMTPPasswordEncrypted)
		if err != nil {
			return notify.Settings{}, errors.New("failed to decrypt SMTP password")
		}
		out.SMTPPassword = string(pw)
	}
	if row.WebhookURLEncrypted != "" {
		u, err := crypto.Decrypt(s.cfg.MasterKey, webhookURLColumn, row.WebhookURLEncrypted)
		if err != nil {
			return notify.Settings{}, errors.New("failed to decrypt webhook URL")
		}
		out.WebhookURL = string(u)
	}
	for k, v := range s.decodeEventSwitches(row.EventsJSON) {
		out.Events[k] = notify.ChannelSwitches{Email: v.Email, Webhook: v.Webhook}
	}
	return out, nil
}

func (s *Server) handleGetNotificationSettings(w http.ResponseWriter, r *http.Request) {
	row, err := s.cfg.Store.GetNotificationSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load notification settings")
		return
	}
	writeJSON(w, http.StatusOK, s.notificationSettingsPublic(row))
}

func (s *Server) handleUpdateNotificationSettings(w http.ResponseWriter, r *http.Request) {
	cur, err := s.cfg.Store.GetNotificationSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load notification settings")
		return
	}
	var req UpdateNotificationSettingsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	next := *cur
	next.SMTPHost = strings.TrimSpace(req.SMTP.Host)
	next.SMTPPort = req.SMTP.Port
	if next.SMTPPort == 0 {
		next.SMTPPort = 587
	}
	if next.SMTPPort < 1 || next.SMTPPort > 65535 {
		writeError(w, http.StatusBadRequest, "SMTP port must be between 1 and 65535")
		return
	}
	next.SMTPUsername = strings.TrimSpace(req.SMTP.Username)
	next.SMTPFrom = strings.TrimSpace(req.SMTP.From)
	next.SMTPTo = strings.TrimSpace(req.SMTP.To)

	// Reject CRLF and malformed SMTP addresses.
	if strings.ContainsAny(next.SMTPFrom+next.SMTPTo, "\r\n") {
		writeError(w, http.StatusBadRequest, "SMTP addresses must not contain line breaks")
		return
	}
	if next.SMTPFrom != "" {
		if _, err := mail.ParseAddress(next.SMTPFrom); err != nil {
			writeError(w, http.StatusBadRequest, "SMTP From address is invalid")
			return
		}
	}
	if next.SMTPTo != "" {
		if _, err := mail.ParseAddress(next.SMTPTo); err != nil {
			writeError(w, http.StatusBadRequest, "SMTP To address is invalid")
			return
		}
	}

	// If host, port, or username changed, require re-entering the SMTP password so a stored
	// password is never sent to a different server or account.
	targetChanged := next.SMTPHost != cur.SMTPHost || next.SMTPPort != cur.SMTPPort || next.SMTPUsername != cur.SMTPUsername
	if req.SMTP.ClearPassword {
		next.SMTPPasswordEncrypted = ""
	} else if req.SMTP.Password != "" {
		sealed, err := crypto.Encrypt(s.cfg.MasterKey, smtpPasswordColumn, []byte(req.SMTP.Password))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encrypt SMTP password")
			return
		}
		next.SMTPPasswordEncrypted = sealed
	} else if targetChanged && cur.SMTPPasswordEncrypted != "" {
		writeError(w, http.StatusBadRequest, "re-enter the SMTP password when changing host, port, or username")
		return
	}

	// Webhook format and encrypted URL validation (SSRF + Telegram chat_id).
	format := strings.ToLower(strings.TrimSpace(req.WebhookFormat))
	if format == "" {
		format = cur.WebhookFormat
	}
	if format == "" {
		format = "auto"
	}
	if !notify.ValidWebhookFormats[format] {
		writeError(w, http.StatusBadRequest, "invalid webhook_format")
		return
	}
	next.WebhookFormat = format

	if req.ClearWebhook {
		next.WebhookURLEncrypted = ""
		next.WebhookHost = ""
	} else if strings.TrimSpace(req.WebhookURL) != "" {
		u, err := notify.ValidateWebhookURL(req.WebhookURL, format)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		sealed, err := crypto.Encrypt(s.cfg.MasterKey, webhookURLColumn, []byte(strings.TrimSpace(req.WebhookURL)))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encrypt webhook URL")
			return
		}
		next.WebhookURLEncrypted = sealed
		next.WebhookHost = u.Hostname()
	} else if next.WebhookURLEncrypted != "" {
		// Re-validate stored URL if format changed (e.g. switching to telegram without chat_id).
		rawURL, decErr := crypto.Decrypt(s.cfg.MasterKey, webhookURLColumn, next.WebhookURLEncrypted)
		if decErr == nil {
			if _, err := notify.ValidateWebhookURL(string(rawURL), format); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
	}

	events := s.decodeEventSwitches(cur.EventsJSON)
	for _, k := range notify.AllChannelEvents {
		if v, ok := req.Events[k]; ok {
			events[k] = v
		}
	}
	evJSON, _ := json.Marshal(events)
	next.EventsJSON = string(evJSON)

	if err := s.cfg.Store.SaveNotificationSettings(r.Context(), &next); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save notification settings")
		return
	}
	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "notification_settings_update",
		"Updated notification settings", nil, map[string]any{
			"smtp_configured":    next.SMTPHost != "" && next.SMTPFrom != "" && next.SMTPTo != "",
			"webhook_configured": next.WebhookURLEncrypted != "",
			"webhook_format":     next.WebhookFormat,
		})
	writeJSON(w, http.StatusOK, s.notificationSettingsPublic(&next))
}

func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	if !s.notifyTestLimiter.allow(time.Now(), testRateLimitMax, testRateWindow) {
		writeError(w, http.StatusTooManyRequests, "too many test notifications; wait a minute and try again")
		return
	}
	var req TestNotificationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ch := strings.ToLower(strings.TrimSpace(req.Channel))
	if ch == "" {
		ch = "all"
	}
	if ch != "email" && ch != "webhook" && ch != "all" {
		writeError(w, http.StatusBadRequest, "channel must be email, webhook, or all")
		return
	}

	settings, err := s.loadNotifySettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	tctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	ev := notify.Event{
		ID:        "ntf_test",
		Event:     "deploy_succeeded",
		Severity:  "info",
		Title:     "Dermaga test notification",
		Detail:    "Your notification channel is configured correctly.",
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}

	results := make([]TestNotificationResult, 0, 2)
	if ch == "email" || ch == "all" {
		if !settings.HasSMTP() {
			results = append(results, TestNotificationResult{Channel: "email", OK: false, Error: "SMTP is not configured"})
		} else {
			emailSender := &notify.EmailSender{}
			if err := emailSender.Send(tctx, settings, ev); err != nil {
				results = append(results, TestNotificationResult{Channel: "email", OK: false, Error: err.Error()})
			} else {
				results = append(results, TestNotificationResult{Channel: "email", OK: true})
			}
		}
	}
	if ch == "webhook" || ch == "all" {
		if !settings.HasWebhook() {
			results = append(results, TestNotificationResult{Channel: "webhook", OK: false, Error: "Webhook is not configured"})
		} else {
			whSender := &notify.WebhookSender{}
			if err := whSender.Send(tctx, settings.WebhookURL, settings.WebhookFormat, ev); err != nil {
				results = append(results, TestNotificationResult{Channel: "webhook", OK: false, Error: err.Error()})
			} else {
				results = append(results, TestNotificationResult{Channel: "webhook", OK: true})
			}
		}
	}
	writeJSON(w, http.StatusOK, TestNotificationResponse{Results: results})
}

// checkAndSetDeviceCookie checks the HttpOnly device cookie after a successful login (including
// after 2FA when enabled). Only a SHA-256 hash is stored in known_devices. The first device on an
// empty table is registered silently without raising a notification.
func (s *Server) checkAndSetDeviceCookie(w http.ResponseWriter, r *http.Request, clientIP string) {
	rawToken := ""
	if c, err := r.Cookie(deviceCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		rawToken = strings.TrimSpace(c.Value)
	}
	if rawToken == "" {
		var buf [32]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return
		}
		rawToken = base64.RawURLEncoding.EncodeToString(buf[:])
	}
	// Always set/renew the one-year device cookie on successful login using isPublic(r) for Secure.
	http.SetCookie(w, &http.Cookie{
		Name:     deviceCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   isPublic(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   deviceCookieMaxAge,
	})
	sum := sha256.Sum256([]byte(rawToken))
	hash := hex.EncodeToString(sum[:])
	ua := strings.TrimSpace(r.UserAgent())
	if ua == "" {
		ua = "Unknown browser"
	}
	now := s.now().UTC()
	isNew, err := s.cfg.Store.RecordKnownDevice(r.Context(), hash, ua, now)
	if err != nil || !isNew {
		return
	}
	s.emitNotification(r.Context(), notify.Event{
		Event:     "new_device_login",
		Severity:  "warning",
		Title:     "Sign-in from a new device",
		Detail:    fmt.Sprintf("Browser: %s · IP: %s", ua, clientIP),
		Href:      "/settings/sessions",
		CreatedAt: now.Format(time.RFC3339),
	}, "", 0)
}

// absoluteNotifyHref turns a relative panel path into an absolute https://<panel_domain>/... URL
// for outgoing messages (email/webhooks). Without a panel domain, links are omitted.
func (s *Server) absoluteNotifyHref(ctx context.Context, relPath string) string {
	if relPath == "" {
		return ""
	}
	if strings.HasPrefix(relPath, "https://") || strings.HasPrefix(relPath, "http://") {
		return relPath
	}
	panelDomain, err := s.cfg.Store.GetSetting(ctx, access.SettingPanelDomain)
	panelDomain = strings.TrimSpace(panelDomain)
	if err != nil || panelDomain == "" {
		return ""
	}
	if !strings.HasPrefix(relPath, "/") {
		relPath = "/" + relPath
	}
	return "https://" + panelDomain + relPath
}

// emitNotification persists the bell row first (even if channels are off/fail/full) and then
// queues asynchronous delivery to any configured & enabled channel. On 24 h repeats, it keeps
// the single open row and updates last_sent_at instead of inserting a second open row.
func (s *Server) emitNotification(ctx context.Context, ev notify.Event, dedupeKey string, repeatAfter time.Duration) {
	now := s.now().UTC()
	var open *store.Notification
	if dedupeKey != "" {
		var err error
		open, err = s.cfg.Store.GetOpenNotificationByDedupeKey(ctx, dedupeKey)
		if err != nil {
			return
		}
		if open != nil {
			if repeatAfter <= 0 {
				return
			}
			lastStr := open.CreatedAt
			if open.LastSentAt != nil && *open.LastSentAt != "" {
				lastStr = *open.LastSentAt
			}
			lastAt, parseErr := time.Parse(time.RFC3339, lastStr)
			if parseErr == nil && now.Sub(lastAt) < repeatAfter {
				return
			}
			// Repeat send to channels only; keep the single open row.
			_ = s.cfg.Store.UpdateNotificationLastSent(ctx, open.ID, now)
			ev.ID = open.ID
			ev.CreatedAt = open.CreatedAt
			ev.Read = open.ReadAt != nil
			s.dispatchToChannels(ctx, ev)
			return
		}
	}
	ts := now.Format(time.RFC3339)
	row := &store.Notification{
		Event:      ev.Event,
		Severity:   ev.Severity,
		Title:      ev.Title,
		Body:       ev.Detail,
		Link:       ev.Href, // bell keeps relative path
		AppID:      ev.AppID,
		ProjectID:  ev.ProjectID,
		DedupeKey:  dedupeKey,
		LastSentAt: &ts,
		CreatedAt:  ts,
	}
	if ev.Event == "deploy_succeeded" {
		row.ReadAt = &ts
	}
	if err := s.cfg.Store.CreateNotification(ctx, row); err != nil {
		return
	}
	ev.ID = row.ID
	ev.CreatedAt = row.CreatedAt
	ev.Read = row.ReadAt != nil
	s.dispatchToChannels(ctx, ev)
}

func (s *Server) dispatchToChannels(ctx context.Context, ev notify.Event) {
	if s.notifier == nil {
		return
	}
	// Bell-only events never dispatch to channels.
	if ev.Event == "dns_problem" || ev.Event == "update_available" {
		return
	}
	settings, err := s.loadNotifySettings(ctx)
	if err != nil {
		return
	}
	// Outgoing messages get absolute links (or omitted if no panel domain is configured).
	ev.Href = s.absoluteNotifyHref(ctx, ev.Href)
	s.notifier.Enqueue(settings, ev)
}
