package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"dermaga/internal/picture"
	"dermaga/internal/store"
)

const (
	settingPictures = "pictures" // JSON: app ID to pictureState
	pictureEvery    = 24 * time.Hour
	pictureRetry    = time.Hour // after a website that did not answer well
)

// pictureState is what is known about the picture of a website, for the release that was asked last.
type pictureState struct {
	Release string    `json:"release"`
	Next    time.Time `json:"next"` // when to ask again
	Has     bool      `json:"has"`
	At      time.Time `json:"at"` // when the picture came
}

func (s *Server) pictures(ctx context.Context) map[string]pictureState {
	known := map[string]pictureState{}
	if raw, err := s.cfg.Store.GetSetting(ctx, settingPictures); err == nil {
		_ = json.Unmarshal([]byte(raw), &known)
	}
	return known
}

func (s *Server) savePictures(ctx context.Context, known map[string]pictureState) {
	if raw, err := json.Marshal(known); err == nil {
		_ = s.cfg.Store.SetSetting(ctx, settingPictures, string(raw))
	}
}

func (s *Server) pictureFile(appID string) string {
	return filepath.Join(s.cfg.PicturesDir, appID)
}

// pictureURL is the address of an app's picture in the panel, "" when the coloured tile shows. The
// time in it lets the browser keep a picture until there is a new one.
func pictureURL(known map[string]pictureState, app store.App) string {
	if st := known[app.ID]; st.Has && !app.InternalOnly {
		return fmt.Sprintf("/api/apps/%s/picture?v=%d", app.ID, st.At.Unix())
	}
	return ""
}

// refreshPictures gets the picture of each website that is online: after a new version, and once a day.
// A website in trouble keeps the picture it had and is asked again after an hour; one without a usable
// picture gets the coloured tile. Neither is worth an alert.
func (s *Server) refreshPictures(ctx context.Context) {
	if s.cfg.Pictures == nil || s.cfg.Host == nil {
		return
	}
	apps, err := s.cfg.Store.ListApps(ctx)
	if err != nil {
		return
	}
	known := s.pictures(ctx)
	gone := map[string]bool{}
	for id := range known {
		gone[id] = true
	}
	for _, app := range apps {
		delete(gone, app.ID)
		if app.ActiveReleaseID == nil || app.InternalOnly || app.DesiredState == store.StateStopped {
			continue // a stopped app keeps its last picture
		}
		now := s.now().UTC()
		st := known[app.ID]
		if st.Release == *app.ActiveReleaseID && now.Before(st.Next) {
			continue
		}
		domains, err := s.cfg.Store.ListDomainsByApp(ctx, app.ID)
		if err != nil {
			continue
		}
		for _, d := range domains {
			if !d.IsPrimary || !d.Routed() {
				continue
			}
			path := ""
			if d.PathPrefix != nil {
				path = *d.PathPrefix
			}
			data, err := s.cfg.Pictures.Fetch(ctx, d.Domain, path)
			if ctx.Err() != nil {
				return // dermaga stops: this was no try
			}
			if err == nil {
				err = s.cfg.Host.WriteFileAtomic(s.pictureFile(app.ID), data, 0600)
			}
			st.Release, st.Next = *app.ActiveReleaseID, now.Add(pictureEvery)
			switch {
			case err == nil:
				st.Has, st.At = true, now
			case errors.Is(err, picture.ErrNone):
				_ = s.cfg.Host.Remove(s.pictureFile(app.ID))
				st.Has = false
			default:
				st.Next = now.Add(pictureRetry)
			}
			known[app.ID] = st
			s.savePictures(ctx, known)
		}
	}
	for id := range gone { // also an app that was deleted while its picture was on its way
		_ = s.cfg.Host.Remove(s.pictureFile(id))
		delete(known, id)
	}
	if len(gone) > 0 {
		s.savePictures(ctx, known)
	}
}

func (s *Server) handleAppPicture(w http.ResponseWriter, r *http.Request) {
	app, err := s.cfg.Store.GetApp(r.Context(), r.PathValue("id"))
	if err != nil || s.cfg.Host == nil || pictureURL(s.pictures(r.Context()), *app) == "" {
		writeError(w, http.StatusNotFound, "this app has no picture")
		return
	}
	data, err := s.cfg.Host.ReadFile(s.pictureFile(app.ID))
	kind := picture.Kind(data)
	if err != nil || kind == "" {
		writeError(w, http.StatusNotFound, "this app has no picture")
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}
