package server

import (
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/readme"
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
		s.updates = updates.NewChecker(cachePath, s.githubClient())
	})
	return s.updates
}

// handleUpdatesStatus reports the latest SliderCAD release; ?check is read by
// updatesMode.
func (s *Server) handleUpdatesStatus(w http.ResponseWriter, r *http.Request) {
	mode := s.updatesMode(r)
	st, err := s.updateChecker().LatestRelease(r.Context(), s.Version(), mode)
	if err != nil {
		// A background check that fails (offline, rate limited) still shows what
		// the cache knows; only the user's own check, or one with nothing cached,
		// reports the failure.
		if mode == updates.Force || st.CheckedAt.IsZero() {
			writeError(w, http.StatusBadGateway, "update_check_failed", "Could not check for updates: "+err.Error())
			return
		}
		log.Printf("Update check failed, using cached answer: %v", err)
	}
	// Read after the GitHub call, which can take seconds: a dismissal that landed
	// meanwhile must show in this answer.
	writeJSON(w, http.StatusOK, withDismissed(st, s.cfgStore.Get()))
}

// dismissUpdateRequest names the release whose notice the user has seen.
//
//ts:export
type dismissUpdateRequest struct {
	Version string `json:"version"`
}

// openURLRequest is the link to open in the user's browser.
//
//ts:export
type openURLRequest struct {
	URL string `json:"url"`
}

// handleUpdatesDismiss records that the user has seen the notice for a release,
// which clears the Settings badge until a newer one appears.
func (s *Server) handleUpdatesDismiss(w http.ResponseWriter, r *http.Request) {
	var req dismissUpdateRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	v, ok := updates.ParseSemver(req.Version)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_version", "Not a release version")
		return
	}
	cfg, ok := s.updateConfig(w, func(c *config.Config) { c.DismissedAppVersion = v.String() })
	if !ok {
		return
	}
	st, _ := s.updateChecker().LatestRelease(r.Context(), s.Version(), updates.CachedOnly)
	writeJSON(w, http.StatusOK, withDismissed(st, cfg))
}

func withDismissed(st updates.ReleaseStatus, cfg config.Config) updates.ReleaseStatus {
	st.Dismissed = st.LatestVersion != "" && st.LatestVersion == cfg.DismissedAppVersion
	return st
}

var errURLNotAllowed = errors.New("SliderCAD opens only https links")

// allowedExternalURL accepts an https link with a host and no credentials:
// release pages, guides, library pages and the links in READMEs.
func allowedExternalURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !readme.IsHTTPS(raw) {
		return "", errURLNotAllowed
	}
	return raw, nil
}

// handleDesktopOpenURL opens an https link in the user's browser. Server
// builds have no desktop browser; their frontend uses a plain link instead.
func (s *Server) handleDesktopOpenURL(w http.ResponseWriter, r *http.Request) {
	browser := s.getBrowser()
	if browser == nil {
		writeError(w, http.StatusBadRequest, "desktop_unavailable", "Opening links is unavailable in server mode")
		return
	}
	var req openURLRequest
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
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}
