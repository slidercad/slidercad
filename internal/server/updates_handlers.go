package server

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/updates"
)

// updateChecker builds the release checker on first use, so it picks up the
// version set by SetVersion. Tests may assign s.updates before any request.
func (s *Server) updateChecker() *updates.Checker {
	s.updatesOnce.Do(func() {
		if s.updates != nil {
			return
		}
		cachePath := ""
		if dir, err := config.ConfigDir(); err == nil {
			cachePath = filepath.Join(dir, updates.CacheFileName)
		} else {
			log.Printf("Update cache disabled: %v", err)
		}
		s.updates = updates.NewChecker(cachePath, remote.NewGitHub("SliderCAD/"+s.Version()))
	})
	return s.updates
}

// handleUpdatesStatus reports the latest SliderCAD release. ?force=1 is the
// user pressing Check for Updates; otherwise GitHub is only asked when automatic
// checks are on and the cached answer has expired.
func (s *Server) handleUpdatesStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgStore.Get()
	mode := updates.CachedOnly
	switch {
	case r.URL.Query().Get("force") == "1":
		mode = updates.Force
	case cfg.UpdatesCheckEnabled(s.dialogs != nil):
		mode = updates.Auto
	}
	st, err := s.updateChecker().LatestRelease(r.Context(), s.Version(), mode)
	if err != nil {
		writeError(w, http.StatusBadGateway, "update_check_failed", "Could not check for updates: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, withDismissed(st, cfg))
}

// handleUpdatesDismiss records that the user has seen the notice for a release,
// which clears the Settings badge until a newer one appears.
func (s *Server) handleUpdatesDismiss(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version string `json:"version"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	v, ok := updates.ParseSemver(req.Version)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_version", "Not a release version")
		return
	}
	cfg, err := s.cfgStore.Update(func(c *config.Config) {
		c.DismissedAppVersion = v.String()
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}
	st, _ := s.updateChecker().LatestRelease(r.Context(), s.Version(), updates.CachedOnly)
	writeJSON(w, http.StatusOK, withDismissed(st, cfg))
}

func withDismissed(st updates.ReleaseStatus, cfg config.Config) updates.ReleaseStatus {
	st.Dismissed = st.LatestVersion != "" && st.LatestVersion == cfg.DismissedAppVersion
	return st
}

var errURLNotAllowed = errors.New("SliderCAD only opens its own release pages")

// allowedExternalURL accepts only HTTPS links to SliderCAD's GitHub release
// pages, in a form a browser cannot reinterpret into somewhere else.
func allowedExternalURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\\\r\n\t ") {
		return "", errURLNotAllowed
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil ||
		u.Opaque != "" || u.RawPath != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", errURLNotAllowed
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if seg == "." || seg == ".." {
			return "", errURLNotAllowed
		}
	}
	clean := u.String()
	if !strings.HasPrefix(clean, updates.ReleasePagePrefix) {
		return "", errURLNotAllowed
	}
	return clean, nil
}

// handleDesktopOpenURL opens an allowlisted link in the user's browser. Server
// builds have no desktop browser; their frontend uses a plain link instead.
func (s *Server) handleDesktopOpenURL(w http.ResponseWriter, r *http.Request) {
	browser := s.getBrowser()
	if browser == nil {
		writeError(w, http.StatusBadRequest, "desktop_unavailable", "Opening links is unavailable in server mode")
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	target, err := allowedExternalURL(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "url_not_allowed", err.Error())
		return
	}
	if err := browser.OpenURL(target); err != nil {
		writeError(w, http.StatusInternalServerError, "desktop_launch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
