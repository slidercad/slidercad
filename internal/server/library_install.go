package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/setup"
	"github.com/slidercad/slidercad/internal/updates"
)

// Installing a library from GitHub is two requests. resolve-source names the
// exact commit the confirmation shows; install-source downloads that commit and
// nothing else, so what the user approved is what runs.

type resolvedSource struct {
	Owner      string    `json:"owner"`
	Repo       string    `json:"repo"`
	Source     string    `json:"source"`
	Commit     string    `json:"commit"`
	CommitDate time.Time `json:"commit_date,omitzero"`
	HTMLURL    string    `json:"html_url"`
}

// handleResolveSource serves GET /api/libraries/resolve-source?source=...: the
// latest commit of a GitHub repository's default branch.
func (s *Server) handleResolveSource(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgLibraryChangesUnavailable) {
		return
	}
	owner, repo, ok := remote.ParseGitHubSource(r.URL.Query().Get("source"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_source", "Enter a GitHub repository as owner/repo or its github.com address")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	commit, _, _, err := s.githubClient().LatestCommit(ctx, owner, repo, "")
	if errors.Is(err, remote.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repo_not_found", "GitHub has no public repository "+remote.SourceFor(owner, repo))
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "github_unavailable", "Could not read "+remote.SourceFor(owner, repo)+" from GitHub: "+err.Error())
		return
	}
	s.updateChecker().RecordLibraryHead(remote.SourceFor(owner, repo), commit)
	writeJSON(w, http.StatusOK, resolvedSource{
		Owner:      owner,
		Repo:       repo,
		Source:     remote.SourceFor(owner, repo),
		Commit:     commit.SHA,
		CommitDate: commit.Date,
		HTMLURL:    remote.RepoURL(owner, repo),
	})
}

type installSourceRequest struct {
	// Source names the library: a GitHub source to download, or the source an
	// existing folder's library.json must declare.
	Source string `json:"source"`
	// ID matches an existing folder by its library.json id when the
	// requirement names no source.
	ID string `json:"id"`
	// Commit is the exact commit the user approved, as resolve-source returned it.
	Commit string `json:"commit"`
	Name   string `json:"name"`
	// ExistingPath adds a folder already in SliderCAD's workspace instead of downloading.
	ExistingPath string `json:"existing_path"`
}

// handleInstallSource serves POST /api/libraries/install-source. It adds a
// library as read-only, either a folder already downloaded into SliderCAD's
// workspace or a fresh download of the approved commit, then points the
// worker at it. The download's folder is chosen here, never by the request.
func (s *Server) handleInstallSource(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgLibraryChangesUnavailable) {
		return
	}
	var req installSourceRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.ExistingPath != "" {
		s.addExistingLibrary(w, r, req)
		return
	}

	owner, repo, ok := remote.ParseGitHubSource(req.Source)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_source", "Enter a GitHub repository as owner/repo or its github.com address")
		return
	}
	if !remote.ValidCommitSHA(req.Commit) {
		writeError(w, http.StatusBadRequest, "invalid_commit", "A full commit ID is required")
		return
	}
	source := remote.SourceFor(owner, repo)
	if lib, found := s.libraryWithSource(source); found {
		writeError(w, http.StatusConflict, "library_exists", fmt.Sprintf("%s is already in SliderCAD as %q", source, lib.Name))
		return
	}
	base := config.DefaultWorkspaceDir()
	if base == "" {
		writeError(w, http.StatusInternalServerError, "workspace_unavailable", "SliderCAD's library folder could not be found")
		return
	}
	dirName := repo
	if owner == starterOwner && repo == starterRepo {
		dirName = setup.StarterDirName
	}
	target := setup.FreeDir(base, dirName)
	defer s.readOnly.hold(target)()

	ctx, cleanup, err := s.beginSetupTask(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, "setup_conflict", err.Error())
		return
	}
	defer cleanup()

	label := source
	if owner == starterOwner && repo == starterRepo {
		label = starterLabel
	}
	progress := s.libraryProgressBroadcaster("library-install")
	var origin config.LibraryOrigin
	err = downloadStaged(target, func(staging string) error {
		var err error
		origin, err = libraries.Fetch(ctx, libraries.FetchOptions{
			Owner: owner, Repo: repo, Commit: req.Commit, TargetDir: staging, Label: label,
			UserAgent: remote.UserAgent(s.Version()), ArchiveURL: s.archiveURL,
		}, progress)
		return err
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "cancelled": true, "error": "Download cancelled"})
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "download_failed", err.Error())
		return
	}
	ensureWorkspaceContext(target)

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = label
	}
	progress(remote.DownloadProgress{Stage: "done", Message: fmt.Sprintf("Downloaded %s.", name)})
	s.registerInstalledLibrary(w, r, config.Library{Name: name, Path: target, ReadOnly: true, Origin: origin})
}

// addExistingLibrary registers a folder already in SliderCAD's workspace whose
// library.json names the requested library. It stays untracked until the user
// checks it for updates, which adopts it.
func (s *Server) addExistingLibrary(w http.ResponseWriter, r *http.Request, req installSourceRequest) {
	dir, err := filepath.Abs(setup.ExpandPath(req.ExistingPath))
	base := config.DefaultWorkspaceDir()
	// Only SliderCAD's own workspace, so a request cannot probe arbitrary folders.
	if err != nil || base == "" || config.SamePath(dir, base) || !isPathContainedInAny(dir, []string{base}) {
		writeError(w, http.StatusBadRequest, "invalid_path", "Only a folder inside SliderCAD's library folder can be added this way")
		return
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || fsutil.IsLink(dir, info) {
		writeError(w, http.StatusBadRequest, "invalid_path", "That folder does not exist or is a link")
		return
	}
	m, ok := readManifest(dir)
	matches := ok && ((req.Source != "" && sameSource(m.Source, req.Source)) ||
		(req.Source == "" && req.ID != "" && namespaceID(m.ID) == namespaceID(req.ID)))
	if !matches {
		writeError(w, http.StatusBadRequest, "library_mismatch", "That folder's library.json does not name the requested library")
		return
	}
	for _, lib := range s.cfgStore.Get().Libraries {
		if config.SamePath(lib.Path, dir) {
			writeError(w, http.StatusConflict, "library_exists", fmt.Sprintf("That folder is already in SliderCAD as %q", lib.Name))
			return
		}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = filepath.Base(dir)
	}
	s.registerInstalledLibrary(w, r, config.Library{Name: name, Path: dir, ReadOnly: true})
}

// registerInstalledLibrary appends lib to the configured libraries, points the
// worker at the new list and answers with the config and library status.
func (s *Server) registerInstalledLibrary(w http.ResponseWriter, r *http.Request, lib config.Library) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	cfg, err := s.cfgStore.Update(func(c *config.Config) {
		c.Libraries = append(c.Libraries, lib)
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}
	resp := s.applyLibraries(r.Context(), cfg)
	var added config.Library
	for _, l := range cfg.Libraries {
		if config.SamePath(l.Path, lib.Path) {
			added = l
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"library":  added,
		"config":   resp,
		"statuses": s.librariesStatus(r.Context(), updates.CachedOnly).Libraries,
	})
}

// libraryWithSource finds a configured library that already comes from source.
func (s *Server) libraryWithSource(source string) (config.Library, bool) {
	for _, lib := range s.cfgStore.Get().Libraries {
		libSource := lib.Origin.Source
		if libSource == "" {
			libSource = manifestSource(lib.Path)
		}
		if libSource != "" && sameSource(libSource, source) {
			return lib, true
		}
	}
	return config.Library{}, false
}
