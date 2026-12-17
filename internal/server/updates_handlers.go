package server

import (
	"errors"
	"log"
	"net/http"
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

var errURLNotAllowed = errors.New("SliderCAD only opens its release pages, its docs and its libraries' GitHub pages")

// docsPagePrefix is where SliderCAD's own guides live; the app links to them for help.
const docsPagePrefix = "https://github.com/slidercad/slidercad/blob/main/docs/"

// allowedExternalURL accepts only links SliderCAD itself shows: a release page
// (updates.ValidReleaseURL, the rule the release notice uses), one of its docs,
// or a configured library's GitHub or compare page. All go through
// remote.StrictGitHubURL.
func allowedExternalURL(raw string, libs []config.Library) (string, error) {
	raw = strings.TrimSpace(raw)
	if !updates.ValidReleaseURL(raw) && !docsLinkAllowed(raw) && !libraryLinkAllowed(raw, libs) {
		return "", errURLNotAllowed
	}
	return raw, nil
}

// docsLinkAllowed accepts a Markdown page under docsPagePrefix.
func docsLinkAllowed(raw string) bool {
	clean, err := remote.StrictGitHubURL(raw)
	return err == nil && strings.HasPrefix(clean, docsPagePrefix) && strings.HasSuffix(clean, ".md")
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
	target, err := allowedExternalURL(req.URL, s.cfgStore.Get().Libraries)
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
