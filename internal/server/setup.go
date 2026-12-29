package server

import (
	"encoding/json"
	"net/http"
	"time"

	"dermaga/internal/auth"
)

const (
	// MinAdminPasswordLength is the shortest admin password accepted anywhere (ADM-1, INST-14).
	MinAdminPasswordLength = 12
	maxPasswordLength      = 1024
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// issueAdminSessionCookie records a new session and sets its cookie: __Host- and Secure on the
// public panel (PNL-1), the plain name on loopback.
func (s *Server) issueAdminSessionCookie(w http.ResponseWriter, r *http.Request) error {
	token, err := auth.GenerateSessionToken()
	if err != nil {
		return err
	}
	tokenHash := auth.HashSessionToken(token)
	expiresAt := time.Now().Add(auth.IdleTimeout)
	if err := s.cfg.Store.CreateSessionWithMeta(r.Context(), tokenHash, "admin", r.UserAgent(), clientIPFromRequest(r), expiresAt); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(r),
		Value:    token,
		Path:     "/",
		Expires:  time.Now().Add(auth.AbsoluteTimeout),
		Secure:   isPublic(r),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	return nil
}
