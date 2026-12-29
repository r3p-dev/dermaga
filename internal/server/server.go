// Package server implements the loopback HTTP server and Unix domain socket server
// for the dermaga panel and CLI recovery commands.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/auth"
	"dermaga/internal/crypto"
	"dermaga/internal/deploy"
	"dermaga/internal/doctor"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/notify"
	"dermaga/internal/reconciler"
	"dermaga/internal/store"
	"dermaga/internal/update"
	"dermaga/internal/webhook"
)

// EnsureNonRoot validates SEC-1: dermaga refuses to run with root privileges.
func EnsureNonRoot() error {
	if os.Geteuid() == 0 {
		return errors.New("dermaga refuses to run as root")
	}
	return nil
}

// Config specifies the runtime configuration for the dermaga server.
type Config struct {
	ListenAddr string // Defaults to "127.0.0.1:7070"
	SocketPath string // Defaults to "$XDG_RUNTIME_DIR/dermaga/daemon.sock"
	// PanelSocketPath is the public panel's socket behind the relay (PNL-1): $XDG_RUNTIME_DIR/dermaga/panel.sock.
	PanelSocketPath string
	// Hooks serves POST /hooks/github-app on panel.sock (GHA-9).
	Hooks http.Handler
	// FailLog receives one line per failed panel login for fail2ban (HOST-8); default os.Stdout.
	FailLog         io.Writer
	Store           *store.Store
	Reconciler      *reconciler.Reconciler
	Deploy          *deploy.Engine
	Host            host.Host
	GitHub          *github.Client
	DNSLookup       access.DNSLookup
	MasterKey       []byte
	Version         string
	Commit          string
	Updates         *update.Manager
	Registry        *deploy.RegistryClient
	Notifier        *notify.Dispatcher
	MonitorInterval time.Duration
	Now             func() time.Time
}

// Server encapsulates the HTTP and Unix socket listeners.
type Server struct {
	cfg               Config
	httpServer        *http.Server
	unixListener      net.Listener
	mux               *http.ServeMux
	panelServer       *http.Server
	rateLimiter       *auth.RateLimiter
	startedAt         time.Time
	mu                sync.Mutex
	manifestState     map[string]pendingManifestState
	doctorMu          sync.Mutex
	cachedNetChecks   []doctor.Result
	notifier          *notify.Dispatcher
	notifyTestLimiter simpleRateLimiter
	monitorMu         sync.Mutex
	monitorCancel     context.CancelFunc
	monitorDone       chan struct{}
}

// NewServer initializes the Server instance.
func NewServer(cfg Config) (*Server, error) {
	if err := EnsureNonRoot(); err != nil {
		return nil, err
	}

	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:7070"
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.Registry == nil {
		cfg.Registry = deploy.NewRegistryClient()
	}

	s := &Server{
		cfg:           cfg,
		rateLimiter:   auth.NewRateLimiter(),
		startedAt:     time.Now(),
		manifestState: make(map[string]pendingManifestState),
		notifier:      cfg.Notifier,
	}

	mux := http.NewServeMux()
	s.registerRoutes(mux)
	s.mux = mux

	// Wrap mux with DNS-rebinding protection and timeout middleware (SEC-3, SEC-15)
	handler := limitBody(s.securityMiddleware(mux))

	s.httpServer = &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	return s, nil
}

// securityMiddleware enforces SEC-3:
// 1. Host header must resolve to 127.0.0.1 or localhost (returns 421 Misdirected Request if invalid).
// 2. Mutating requests (POST, PUT, DELETE, PATCH) must send an Origin equal to http://<Host> (returns 403 Forbidden).
func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Host verification
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(host)

		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "Misdirected Request: host must be 127.0.0.1 or localhost", http.StatusMisdirectedRequest)
			return
		}

		// 2. Origin verification on mutating methods (SEC-3)
		if !checkMutating(w, r, "http://"+r.Host) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// checkMutating enforces, on mutating methods, the exact same Origin (scheme, host and port: a page
// on another localhost port gets the session cookie too, SameSite ignores ports) and a JSON body
// (S1 / threat model; bodyless calls may omit Content-Type). It writes the error and returns false.
func checkMutating(w http.ResponseWriter, r *http.Request, wantOrigin string) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
	default:
		return true
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		http.Error(w, "Forbidden: missing Origin header on mutating request", http.StatusForbidden)
		return false
	}
	if !strings.EqualFold(origin, wantOrigin) {
		http.Error(w, "Forbidden: foreign Origin rejected", http.StatusForbidden)
		return false
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || (mediaType != "application/json" && (mediaType != "application/x-www-form-urlencoded" || !isDumpPath(r.URL.Path)) &&
			(mediaType != "application/octet-stream" || !isUploadPartPath(r.URL.Path))) {
			http.Error(w, "Unsupported Media Type: Content-Type must be application/json", http.StatusUnsupportedMediaType)
			return false
		}
	}
	return true
}

// defaultBodyBytes bounds every request body unless bodyLimit gives its route more (SEC-15); the
// largest JSON a handler takes is 256 KiB. The relay forwards bytes without a limit of its own.
const defaultBodyBytes = 1 << 20

// bodyLimit returns the most bytes a request body on path may have.
func bodyLimit(path string) int64 {
	if path == "/hooks/github-app" {
		return webhook.MaxBodyBytes
	}
	if isUploadPartPath(path) {
		return deploy.UploadPartMax
	}
	return defaultBodyBytes
}

// limitBody refuses a declared body over the route's limit with 413 before any handler runs, and caps
// what a handler can read from a body of unknown length (chunked).
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := bodyLimit(r.URL.Path)
		if r.ContentLength > limit {
			w.Header().Set("Connection", "close")
			http.Error(w, "Request Entity Too Large", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// isDumpPath: the panel downloads a dump with a form, so that the browser saves it as it arrives (DB-7).
// The route reads no body; the Origin check above still applies.
func isDumpPath(path string) bool {
	return (strings.HasPrefix(path, "/api/databases/") && (strings.HasSuffix(path, "/dump") || strings.HasSuffix(path, "/raw-files"))) ||
		(strings.HasPrefix(path, "/api/apps/") && strings.HasSuffix(path, "/download")) // VOL-10
}

// registerRoutes configures all HTTP endpoints.
func (s *Server) registerRoutes(mux *http.ServeMux) {
	// Authentication routes
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/session", s.handleSession)
	mux.HandleFunc("GET /api/auth/sessions", s.requireAuth(s.handleListSessions))
	mux.HandleFunc("DELETE /api/auth/sessions/{id}", s.requireAuth(s.handleRevokeSession))
	mux.HandleFunc("POST /api/auth/sessions/revoke-others", s.requireAuth(s.handleRevokeOtherSessions))

	// Settings routes (LAP-3, ADM-4, SEC-10, SETUP-2)
	mux.HandleFunc("GET /api/settings/access", s.requireAuth(s.handleGetAccessSettings))
	mux.HandleFunc("POST /api/settings/password", s.requireAuth(s.handleChangePassword))
	mux.HandleFunc("POST /api/settings/totp/init", s.requireAuth(s.handleSettingsTOTPInit))
	mux.HandleFunc("POST /api/settings/totp/enable", s.requireAuth(s.handleSettingsTOTPEnable))
	mux.HandleFunc("POST /api/settings/totp/disable", s.requireAuth(s.handleSettingsTOTPDisable))
	mux.HandleFunc("GET /api/settings/panel", s.requireAuth(s.handleGetPanelSettings))
	mux.HandleFunc("POST /api/settings/panel/check", s.requireAuth(s.handleCheckPanelDomain))
	mux.HandleFunc("PUT /api/settings/panel", s.requireAuth(s.handleSavePanelDomain))
	mux.HandleFunc("POST /api/settings/github/url-notice/dismiss", s.requireAuth(s.handleDismissGitHubURLNotice))
	mux.HandleFunc("GET /api/settings/github", s.requireAuth(s.handleGetGitHubStatus))
	mux.HandleFunc("POST /api/settings/github/manifest", s.requireAuth(s.handleStartGitHubManifest))
	mux.HandleFunc("POST /api/settings/github/callback", s.requireAuth(s.handleGitHubCallback))
	mux.HandleFunc("POST /api/settings/github/sync", s.requireAuth(s.handleSyncGitHub))
	mux.HandleFunc("DELETE /api/settings/github", s.requireAuth(s.handleDisconnectGitHub))

	// Wizard & Apps routes (WIZ-1–WIZ-6, APP-1, APP-5–APP-7, APP-9, DEP-3, DEP-5–DEP-9, LOG-1–LOG-2)
	mux.HandleFunc("GET /api/github/repos/{owner}/{repo}/branches", s.requireAuth(s.handleListRepoBranches))
	mux.HandleFunc("GET /api/github/repos/{owner}/{repo}/inspect", s.requireAuth(s.handleInspectRepo))
	mux.HandleFunc("GET /api/github/repos/{owner}/{repo}/env-example", s.requireAuth(s.handleGetRepoEnvExample))
	mux.HandleFunc("POST /api/images/inspect", s.requireAuth(s.handleInspectImage))
	mux.HandleFunc("POST /api/domains/check", s.requireAuth(s.handleCheckDomainDNS))
	mux.HandleFunc("GET /api/projects", s.requireAuth(s.handleListProjects))
	mux.HandleFunc("POST /api/projects", s.requireAuth(s.handleCreateProject))
	mux.HandleFunc("GET /api/projects/{id}", s.requireAuth(s.handleGetProject))
	mux.HandleFunc("PATCH /api/projects/{id}", s.requireAuth(s.handleUpdateProject))
	mux.HandleFunc("DELETE /api/projects/{id}", s.requireAuth(s.handleDeleteProject))
	mux.HandleFunc("GET /api/notifications", s.requireAuth(s.handleListNotifications))
	mux.HandleFunc("POST /api/notifications/read", s.requireAuth(s.handleMarkNotificationsRead))
	mux.HandleFunc("GET /api/settings/notifications", s.requireAuth(s.handleGetNotificationSettings))
	mux.HandleFunc("PUT /api/settings/notifications", s.requireAuth(s.handleUpdateNotificationSettings))
	mux.HandleFunc("POST /api/settings/notifications/test", s.requireAuth(s.handleTestNotification))
	mux.HandleFunc("GET /api/projects/{id}/env", s.requireAuth(s.handleGetProjectEnv))
	mux.HandleFunc("PUT /api/projects/{id}/env", s.requireAuth(s.handleUpdateProjectEnv))
	mux.HandleFunc("DELETE /api/projects/{id}/env/{key}", s.requireAuth(s.handleDeleteProjectEnv))
	mux.HandleFunc("POST /api/projects/{id}/env/copy", s.requireAuth(s.handleCopyProjectEnv))
	mux.HandleFunc("GET /api/apps", s.requireAuth(s.handleListApps))
	mux.HandleFunc("POST /api/apps", s.requireAuth(s.handleCreateApp))
	mux.HandleFunc("GET /api/apps/{id}", s.requireAuth(s.handleGetApp))
	mux.HandleFunc("PATCH /api/apps/{id}", s.requireAuth(s.handleUpdateAppSettings))
	mux.HandleFunc("DELETE /api/apps/{id}", s.requireAuth(s.handleDeleteApp))
	mux.HandleFunc("POST /api/apps/{id}/move", s.requireAuth(s.handleMoveApp))
	mux.HandleFunc("POST /api/apps/{id}/image/check", s.requireAuth(s.handleCheckImageDigest))
	mux.HandleFunc("GET /api/volumes", s.requireAuth(s.handleListVolumes))
	mux.HandleFunc("POST /api/volumes", s.requireAuth(s.handleCreateVolume))
	mux.HandleFunc("PATCH /api/volumes/{id}", s.requireAuth(s.handleUpdateVolume))
	mux.HandleFunc("DELETE /api/volumes/{id}", s.requireAuth(s.handleDeleteVolume))
	mux.HandleFunc("GET /api/apps/{id}/volumes", s.requireAuth(s.handleListAppVolumes))
	mux.HandleFunc("POST /api/apps/{id}/volumes", s.requireAuth(s.handleAttachAppVolume))
	mux.HandleFunc("DELETE /api/apps/{id}/volumes/{volumeId}", s.requireAuth(s.handleDetachAppVolume))
	mux.HandleFunc("POST /api/apps/{id}/volumes/{volumeId}/download", s.requireAuth(s.handleDownloadVolume))
	// Uploads into a volume or for a restore (VOL-9, DB-10)
	mux.HandleFunc("POST /api/uploads", s.requireAuth(s.handleCreateUpload))
	mux.HandleFunc("GET /api/uploads", s.requireAuth(s.handleActiveUpload))
	mux.HandleFunc("GET /api/uploads/{id}", s.requireAuth(s.handleGetUpload))
	mux.HandleFunc("PUT /api/uploads/{id}/parts", s.requireAuth(s.handleUploadPart))
	mux.HandleFunc("POST /api/uploads/{id}/complete", s.requireAuth(s.handleCompleteUpload))
	mux.HandleFunc("DELETE /api/uploads/{id}", s.requireAuth(s.handleCancelUpload))
	mux.HandleFunc("GET /api/databases/{id}/restores", s.requireAuth(s.handleListRestores))
	mux.HandleFunc("GET /api/databases/{id}/pre-restore-dump", s.requireAuth(s.handleDownloadPreRestoreDump))
	// Scheduled jobs (JOB-1..JOB-7)
	mux.HandleFunc("GET /api/apps/{id}/jobs", s.requireAuth(s.handleListJobs))
	mux.HandleFunc("POST /api/apps/{id}/jobs", s.requireAuth(s.handleCreateJob))
	mux.HandleFunc("PUT /api/jobs/{id}", s.requireAuth(s.handleUpdateJob))
	mux.HandleFunc("DELETE /api/jobs/{id}", s.requireAuth(s.handleDeleteJob))
	mux.HandleFunc("POST /api/jobs/{id}/run", s.requireAuth(s.handleRunJob))
	mux.HandleFunc("GET /api/jobs/{id}/runs", s.requireAuth(s.handleListJobRuns))
	mux.HandleFunc("GET /api/apps/{id}/databases", s.requireAuth(s.handleListAppDatabases))
	mux.HandleFunc("POST /api/apps/{id}/databases", s.requireAuth(s.handleLinkAppDatabase))
	mux.HandleFunc("DELETE /api/apps/{id}/databases/{databaseId}", s.requireAuth(s.handleUnlinkAppDatabase))

	// Databases (DB-1–DB-9)
	mux.HandleFunc("GET /api/databases/options", s.requireAuth(s.handleDatabaseOptions))
	mux.HandleFunc("GET /api/databases", s.requireAuth(s.handleListDatabases))
	mux.HandleFunc("POST /api/databases", s.requireAuth(s.handleCreateDatabase))
	mux.HandleFunc("GET /api/databases/{id}", s.requireAuth(s.handleGetDatabase))
	mux.HandleFunc("PATCH /api/databases/{id}", s.requireAuth(s.handleUpdateDatabase))
	mux.HandleFunc("DELETE /api/databases/{id}", s.requireAuth(s.handleDeleteDatabase))
	mux.HandleFunc("POST /api/databases/{id}/start", s.requireAuth(s.handleStartDatabase))
	mux.HandleFunc("POST /api/databases/{id}/stop", s.requireAuth(s.handleStopDatabase))
	mux.HandleFunc("POST /api/databases/{id}/restart", s.requireAuth(s.handleRestartDatabase))
	mux.HandleFunc("POST /api/databases/{id}/password", s.requireAuth(s.handleChangeDatabasePassword))
	mux.HandleFunc("POST /api/databases/{id}/raw-files", s.requireAuth(s.handleRawDatabaseFiles))
	mux.HandleFunc("POST /api/databases/{id}/put-back", s.requireAuth(s.handlePutOldDataBack))
	mux.HandleFunc("POST /api/databases/{id}/copy", s.requireAuth(s.handleCopyDatabase))
	mux.HandleFunc("PUT /api/databases/{id}/env", s.requireAuth(s.handleUpdateDatabaseEnv))
	mux.HandleFunc("POST /api/databases/{id}/env/copy", s.requireAuth(s.handleCopyDatabaseEnv))
	mux.HandleFunc("GET /api/databases/{id}/logs/stream", s.requireAuth(s.handleStreamDatabaseLogs))
	mux.HandleFunc("GET /api/databases/{id}/logs/summary", s.requireAuth(s.handleDatabaseLogSummary))
	mux.HandleFunc("POST /api/databases/{id}/dump", s.requireAuth(s.handleDumpDatabase))
	mux.HandleFunc("POST /api/databases/{id}/image/check", s.requireAuth(s.handleCheckDatabaseImage))
	mux.HandleFunc("POST /api/databases/{id}/image/apply", s.requireAuth(s.handleApplyDatabaseImage))
	// Scheduled database backups & S3/local destinations (v0.17.1)
	mux.HandleFunc("GET /api/backup-destinations", s.requireAuth(s.handleListBackupDestinations))
	mux.HandleFunc("POST /api/backup-destinations", s.requireAuth(s.handleCreateBackupDestination))
	mux.HandleFunc("PATCH /api/backup-destinations/{id}", s.requireAuth(s.handleUpdateBackupDestination))
	mux.HandleFunc("DELETE /api/backup-destinations/{id}", s.requireAuth(s.handleDeleteBackupDestination))
	mux.HandleFunc("POST /api/backup-destinations/{id}/test", s.requireAuth(s.handleTestBackupDestination))
	mux.HandleFunc("GET /api/databases/{id}/backups", s.requireAuth(s.handleGetDatabaseBackups))
	mux.HandleFunc("PUT /api/databases/{id}/backups/schedule", s.requireAuth(s.handleSaveBackupSchedule))
	mux.HandleFunc("POST /api/databases/{id}/backups/run", s.requireAuth(s.handleRunBackupNow))
	mux.HandleFunc("GET /api/databases/{id}/backups/{runId}/targets/{targetId}/download", s.requireAuth(s.handleDownloadBackup))
	mux.HandleFunc("POST /api/databases/{id}/backups/{runId}/targets/{targetId}/restore", s.requireAuth(s.handleRestoreBackup))

	mux.HandleFunc("PUT /api/apps/{id}/env", s.requireAuth(s.handleUpdateAppEnv))
	mux.HandleFunc("POST /api/apps/{id}/env/copy", s.requireAuth(s.handleCopyAppEnv))
	mux.HandleFunc("GET /api/apps/{id}/env-example", s.requireAuth(s.handleGetAppEnvExample))
	mux.HandleFunc("GET /api/apps/{id}/reference-options", s.requireAuth(s.handleReferenceOptions))
	mux.HandleFunc("POST /api/apps/{id}/deploy", s.requireAuth(s.handleTriggerDeploy))
	mux.HandleFunc("POST /api/apps/{id}/restart", s.requireAuth(s.handleRestartApp))
	mux.HandleFunc("POST /api/apps/{id}/stop", s.requireAuth(s.handleStopApp))
	mux.HandleFunc("POST /api/apps/{id}/start", s.requireAuth(s.handleStartApp))
	mux.HandleFunc("POST /api/apps/{id}/copy", s.requireAuth(s.handleCopyApp))
	mux.HandleFunc("POST /api/apps/{id}/rename", s.requireAuth(s.handleRenameApp))
	mux.HandleFunc("GET /api/apps/{id}/deployments", s.requireAuth(s.handleListAppDeployments))
	mux.HandleFunc("POST /api/apps/{id}/rollback", s.requireAuth(s.handleRollback))
	mux.HandleFunc("GET /api/apps/{id}/rollback-preview", s.requireAuth(s.handleRollbackPreview))
	mux.HandleFunc("GET /api/apps/{id}/memory-check", s.requireAuth(s.handleMemoryCheck))
	mux.HandleFunc("GET /api/apps/{id}/domains", s.requireAuth(s.handleListDomains))
	mux.HandleFunc("PUT /api/apps/{id}/domains", s.requireAuth(s.handleUpdateDomains))
	mux.HandleFunc("PUT /api/apps/{id}/network", s.requireAuth(s.handleUpdateNetwork))
	mux.HandleFunc("POST /api/apps/{id}/domains/check", s.requireAuth(s.handleCheckDomainsAgain))
	mux.HandleFunc("GET /api/apps/{id}/routing", s.requireAuth(s.handleGetRouting))
	mux.HandleFunc("PUT /api/apps/{id}/headers", s.requireAuth(s.handleUpdateHeaders))
	mux.HandleFunc("PUT /api/apps/{id}/middleware", s.requireAuth(s.handleUpdateMiddleware))
	mux.HandleFunc("GET /api/settings/defaults", s.requireAuth(s.handleGetDefaults))
	mux.HandleFunc("PUT /api/settings/defaults", s.requireAuth(s.handleUpdateDefaults))
	mux.HandleFunc("GET /api/apps/{id}/logs/stream", s.requireAuth(s.handleStreamRuntimeLogs))
	mux.HandleFunc("GET /api/deployments", s.requireAuth(s.handleListGlobalDeployments))
	mux.HandleFunc("GET /api/domains", s.requireAuth(s.handleListGlobalDomains))
	mux.HandleFunc("GET /api/deployments/{id}", s.requireAuth(s.handleGetDeployment))
	mux.HandleFunc("POST /api/deployments/{id}/cancel", s.requireAuth(s.handleCancelDeployment))
	mux.HandleFunc("GET /api/deployments/{id}/logs/stream", s.requireAuth(s.handleStreamBuildLogs))

	// Audit logs
	mux.HandleFunc("GET /api/audit-logs", s.requireAuth(s.handleAuditLogs))

	// Server status & system care
	mux.HandleFunc("GET /api/server/status", s.requireAuth(s.handleServerStatus))
	mux.HandleFunc("GET /api/system", s.requireAuth(s.handleGetSystem))
	mux.HandleFunc("POST /api/system/cleanup", s.requireAuth(s.handleSystemCleanup))
	mux.HandleFunc("GET /api/settings/health", s.requireAuth(s.handleGetHealth))

	// Updating dermaga (UPD-1–UPD-3); /api/health is public: the update job and the installer poll it
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/updates", s.requireAuth(s.handleGetUpdates))
	mux.HandleFunc("POST /api/updates/check", s.requireAuth(s.handleCheckUpdates))
	mux.HandleFunc("POST /api/updates/apply", s.requireAuth(s.handleApplyUpdate))

	// Embedded UI; unknown API paths are 404, not the UI
	mux.Handle("/", uiHandler(DistHandler()))
}

func uiHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireAuth middleware validates the session cookie.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName(r))
		if err != nil || cookie.Value == "" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		tokenHash := auth.HashSessionToken(cookie.Value)
		sess, err := s.cfg.Store.GetSession(r.Context(), tokenHash)
		if err != nil || sess == nil {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		// Check idle timeout
		now := s.now()
		if now.After(sess.ExpiresAt) {
			_ = s.cfg.Store.DeleteSession(r.Context(), tokenHash)
			http.Error(w, `{"error":"session expired"}`, http.StatusUnauthorized)
			return
		}

		// Check absolute timeout (7 days from creation)
		if now.After(sess.CreatedAt.Add(auth.AbsoluteTimeout)) {
			_ = s.cfg.Store.DeleteSession(r.Context(), tokenHash)
			http.Error(w, `{"error":"absolute session timeout reached"}`, http.StatusUnauthorized)
			return
		}

		// Update last_seen_at at most once per minute (ADM-5)
		if now.Sub(sess.LastSeenAt) >= time.Minute {
			_ = s.cfg.Store.TouchSession(r.Context(), tokenHash, now, now.Add(auth.IdleTimeout))
		}

		next.ServeHTTP(w, r)
	}
}

// handleLogin handles admin password and optional TOTP authentication (ADM-1, ADM-2).
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	clientIP := clientIPFromRequest(r)

	// Rate limit check
	if delay, allowed := s.rateLimiter.Begin(clientIP); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(delay.Seconds())+1))
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(LoginResponse{
			Success: false,
			Error:   fmt.Sprintf("Too many failed attempts. Try again in %d seconds.", int(delay.Seconds())+1),
		})
		return
	}
	defer s.rateLimiter.End(clientIP)

	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(LoginResponse{Success: false, Error: "Invalid JSON payload"})
		return
	}

	// Verify admin password
	storedHash, err := s.cfg.Store.GetSetting(r.Context(), auth.SettingAdminPassword)
	if errors.Is(err, store.ErrNotFound) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(LoginResponse{Success: false, Error: "No admin password is set yet. On the server, run: dermaga admin set-password"})
		return
	} else if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(LoginResponse{Success: false, Error: "Database error"})
		return
	}

	valid, err := auth.VerifyPassword(req.Password, storedHash)
	if err != nil || !valid {
		backoff := s.rateLimiter.RecordFailure(clientIP)
		s.logFailedLogin(r)
		_ = s.cfg.Store.RecordAudit(r.Context(), "panel", clientIP, "login_failed", "Failed admin login attempt", nil, nil)

		w.WriteHeader(http.StatusUnauthorized)
		resp := LoginResponse{Success: false, Error: "Invalid password"}
		if backoff > 0 {
			resp.Error = fmt.Sprintf("Invalid password. Backoff delay: %d seconds.", int(backoff.Seconds()))
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	// Verify TOTP when enabled (ADM-1)
	if auth.IsTOTPEnabled(r.Context(), s.cfg.Store) {
		if strings.TrimSpace(req.TOTPCode) == "" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(LoginResponse{
				Success:      false,
				TOTPRequired: true,
				Error:        "Enter your 6-digit authenticator code.",
			})
			return
		}

		sealed, err := s.cfg.Store.GetSetting(r.Context(), auth.SettingTOTPSecret)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(LoginResponse{Success: false, Error: "Failed to load TOTP configuration"})
			return
		}
		secretBytes, err := crypto.Decrypt(s.cfg.MasterKey, auth.SettingTOTPSecret, sealed)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(LoginResponse{Success: false, Error: "Failed to decrypt TOTP configuration"})
			return
		}

		step, err := auth.VerifyTOTPCode(string(secretBytes), req.TOTPCode, time.Now(), auth.LastTOTPStep(r.Context(), s.cfg.Store))
		if err != nil {
			backoff := s.rateLimiter.RecordFailure(clientIP)
			s.logFailedLogin(r)
			_ = s.cfg.Store.RecordAudit(r.Context(), "panel", clientIP, "login_failed", "Failed admin TOTP verification", nil, nil)

			w.WriteHeader(http.StatusUnauthorized)
			msg := "Invalid authenticator code"
			if errors.Is(err, auth.ErrTOTPCodeReused) {
				msg = "That code was already used. Wait for the next code."
			}
			if backoff > 0 {
				msg = fmt.Sprintf("%s. Backoff delay: %d seconds.", msg, int(backoff.Seconds()))
			}
			_ = json.NewEncoder(w).Encode(LoginResponse{Success: false, TOTPRequired: true, Error: msg})
			return
		}
		_ = auth.SaveLastTOTPStep(r.Context(), s.cfg.Store, step)
	}

	// Clear failure count on successful authentication
	s.rateLimiter.RecordSuccess(clientIP)

	// Create session
	if err := s.issueAdminSessionCookie(w, r); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(LoginResponse{Success: false, Error: "Failed to record session"})
		return
	}
	s.checkAndSetDeviceCookie(w, r, clientIP)

	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "login", "Admin logged in successfully", nil, nil)

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(LoginResponse{Success: true})
}

// handleLogout ends the session (ADM-3).
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName(r))
	if err == nil && cookie.Value != "" {
		tokenHash := auth.HashSessionToken(cookie.Value)
		_ = s.cfg.Store.DeleteSession(r.Context(), tokenHash)
	}

	// Clear cookie
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(r),
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		Secure:   isPublic(r),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})

	_ = s.cfg.Store.RecordAudit(r.Context(), "panel", "admin", "logout", "Admin logged out", nil, nil)

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
}

// handleSession returns the authentication state, the onboarding state and whether TOTP is on (ADM-7).
func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	resp := SessionInfo{
		TOTPEnabled: auth.IsTOTPEnabled(r.Context(), s.cfg.Store),
	}

	cookie, err := r.Cookie(sessionCookieName(r))
	if err == nil && cookie.Value != "" {
		tokenHash := auth.HashSessionToken(cookie.Value)
		sess, err := s.cfg.Store.GetSession(r.Context(), tokenHash)
		if err == nil && sess != nil {
			if time.Now().Before(sess.ExpiresAt) && time.Now().Before(sess.CreatedAt.Add(auth.AbsoluteTimeout)) {
				resp.Authenticated = true
				resp.UserID = sess.UserID
				resp.ExpiresAt = sess.ExpiresAt
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// handleAuditLogs lists audit logs with filtering (AUD-2).
func (s *Server) handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := store.AuditFilter{
		Origin: q.Get("origin"),
	}

	if appID := q.Get("app_id"); appID != "" {
		filter.AppID = &appID
	}
	if sinceStr := q.Get("since"); sinceStr != "" {
		if t, err := time.Parse(time.RFC3339, sinceStr); err == nil {
			filter.Since = &t
		}
	}
	if untilStr := q.Get("until"); untilStr != "" {
		if t, err := time.Parse(time.RFC3339, untilStr); err == nil {
			filter.Until = &t
		}
	}
	page, err := parsePagination(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	filter.Limit = page.Limit
	filter.Offset = page.Offset

	logs, err := s.cfg.Store.ListAuditLogs(r.Context(), filter)
	if err != nil {
		http.Error(w, `{"error":"failed to fetch audit logs"}`, http.StatusInternalServerError)
		return
	}

	var entries []AuditLogEntry
	for _, l := range logs {
		entries = append(entries, AuditLogEntry{
			ID:          l.ID,
			Origin:      l.Origin,
			AppID:       l.AppID,
			Event:       l.Event,
			Actor:       l.Actor,
			Description: l.Description,
			Details:     l.Details,
			CreatedAt:   l.CreatedAt,
		})
	}

	total, err := s.cfg.Store.CountAuditLogs(r.Context(), filter)
	if err != nil {
		http.Error(w, `{"error":"internal error"}`, http.StatusInternalServerError)
		return
	}

	resp := AuditLogsResponse{
		Logs:   entries,
		Total:  total,
		Limit:  filter.Limit,
		Offset: filter.Offset,
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// handleServerStatus returns daemon runtime status (DASH-1).
func readProcRSS() uint64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		return mem.Sys
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				kb, err := strconv.ParseUint(fields[1], 10, 64)
				if err == nil {
					return kb * 1024
				}
			}
		}
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	return mem.Sys
}

func (s *Server) handleServerStatus(w http.ResponseWriter, r *http.Request) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	ver, _ := s.cfg.Store.CurrentVersion(r.Context())

	status := ServerStatus{
		Version:     s.cfg.Version,
		Commit:      s.cfg.Commit,
		StartedAt:   s.startedAt,
		UptimeSec:   int64(time.Since(s.startedAt).Seconds()),
		DatabaseOK:  true,
		SchemaVer:   ver,
		TotalMemory: mem.Sys,
		UsedMemory:  mem.Alloc,
		DaemonRSS:   readProcRSS(),

		CertificateWarnings: s.certificateWarnings(r.Context()),
		Warnings:            s.serverWarnings(r.Context()),
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}

// Start launches the loopback HTTP server, the recovery socket and the public panel socket.
func (s *Server) Start() error {
	if s.cfg.SocketPath != "" {
		if err := s.startUnixSocket(); err != nil {
			return fmt.Errorf("starting unix socket: %w", err)
		}
	}
	if s.cfg.PanelSocketPath != "" {
		if err := s.StartPanelSocket(); err != nil {
			return err
		}
	}

	return s.httpServer.ListenAndServe()
}

// startUnixSocket initializes the Unix domain socket for CLI recovery commands (SRV-2).
func (s *Server) startUnixSocket() error {
	dir := filepath.Dir(s.cfg.SocketPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("creating socket directory: %w", err)
	}

	_ = os.Remove(s.cfg.SocketPath)

	l, err := net.Listen("unix", s.cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("listening on unix socket: %w", err)
	}

	// Enforce 0600 socket permissions
	if err := os.Chmod(s.cfg.SocketPath, 0600); err != nil {
		_ = l.Close()
		return fmt.Errorf("chmod unix socket: %w", err)
	}

	s.unixListener = l

	go s.serveUnixSocket(l)
	return nil
}

// serveUnixSocket handles incoming recovery connections over daemon.sock (SRV-2).
func (s *Server) serveUnixSocket(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		go s.handleUnixConn(conn)
	}
}

// handleUnixConn processes a single CLI command over daemon.sock.
func (s *Server) handleUnixConn(conn net.Conn) {
	defer conn.Close()

	var req RecoveryRequest
	if err := json.NewDecoder(conn).Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: false, Message: "invalid command request"})
		return
	}

	ctx := context.Background()

	switch req.Action {
	case "set-password":
		if len(req.Password) < MinAdminPasswordLength {
			_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: false, Message: fmt.Sprintf("password must be at least %d characters long", MinAdminPasswordLength)})
			return
		}
		if err := auth.SetAdminPassword(ctx, s.cfg.Store, "server_command", req.Password); err != nil {
			_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: false, Message: err.Error()})
			return
		}
		_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: true, Message: "Admin password updated and all sessions revoked."})

	case "totp-disable":
		if err := auth.DisableAdminTOTP(ctx, s.cfg.Store, "server_command"); err != nil {
			_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: false, Message: err.Error()})
			return
		}
		_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: true, Message: "TOTP two-factor authentication disabled."})

	case "status":
		ver, _ := s.cfg.Store.CurrentVersion(ctx)
		msg := fmt.Sprintf("dermaga daemon is active (uptime: %s, schema: v%d)", time.Since(s.startedAt).Round(time.Second), ver)
		_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: true, Message: msg})

	case "wake-traefik-pull":
		if s.cfg.Reconciler != nil {
			s.cfg.Reconciler.WakeTraefikPull()
		}
		_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: true, Message: "Traefik image pull loop woken."})

	case "job-run":
		run, err := s.cfg.Deploy.RunJob(ctx, req.JobID, store.JobTriggerSchedule)
		if err != nil {
			_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: false, Message: err.Error()})
			return
		}
		_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: true, Message: fmt.Sprintf("run %s: %s", run.ID, run.Status)})

	case "backup-run":
		run, err := s.cfg.Deploy.RunDatabaseBackup(ctx, req.DatabaseID, store.BackupTriggerSchedule)
		if err != nil {
			_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: false, Message: err.Error()})
			return
		}
		_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: true, Message: fmt.Sprintf("backup %s: %s", run.ID, run.Status)})

	default:
		_ = json.NewEncoder(conn).Encode(RecoveryResponse{Success: false, Message: fmt.Sprintf("unknown action %q", req.Action)})
	}
}

// Close gracefully shuts down the server.
func (s *Server) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var errs []error
	if s.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := s.httpServer.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if s.panelServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := s.panelServer.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
		_ = os.Remove(s.cfg.PanelSocketPath)
	}
	if s.unixListener != nil {
		if err := s.unixListener.Close(); err != nil {
			errs = append(errs, err)
		}
		_ = os.Remove(s.cfg.SocketPath)
	}

	if len(errs) > 0 {
		return fmt.Errorf("errors closing server: %v", errs)
	}
	return nil
}

// Handler returns the HTTP handler for testing.
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}
