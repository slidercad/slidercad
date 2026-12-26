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

// resolvedSource is the commit an install from GitHub would download.
//
//ts:export ResolvedLibrarySource
type resolvedSource struct {
	// Source is "github.com/<owner>/<repo>".
	Source string `json:"source"`
	// Commit is the latest of the default branch: what the user is asked to approve.
	Commit     string    `json:"commit"`
	CommitDate time.Time `json:"commit_date,omitzero"`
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
		Source:     remote.SourceFor(owner, repo),
		Commit:     commit.SHA,
		CommitDate: commit.Date,
	})
}

// installSourceRequest is either a source and a commit (download that exact commit), or an
// existing path with the source or id its library.json must declare (add a folder already in
// SliderCAD's workspace).
//
//ts:export InstallLibraryRequest
type installSourceRequest struct {
	// Source names the library: a GitHub source to download, or the source an
	// existing folder's library.json must declare.
	Source string `json:"source,omitempty"`
	// ID matches an existing folder by its library.json id when the
	// requirement names no source.
	ID string `json:"id,omitempty"`
	// Commit is the exact commit the user approved, as resolve-source returned it.
	Commit string `json:"commit,omitempty"`
	Name   string `json:"name,omitempty"`
	// ExistingPath adds a folder already in SliderCAD's workspace instead of downloading.
	ExistingPath string `json:"existing_path,omitempty"`
}

// installLibraryResponse reports the library added and everything its adding changed.
//
//ts:export
type installLibraryResponse struct {
	OK bool `json:"ok"`
	// Library is as configured, with the ID the server gave it.
	Library  config.Library  `json:"library"`
	Config   configResponse  `json:"config"`
	Statuses []libraryStatus `json:"statuses"`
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
	dirName, label := repo, source
	if owner == starterOwner && repo == starterRepo {
		dirName, label = setup.StarterDirName, starterLabel
	}
	target := setup.FreeDir(base, dirName)
	defer s.readOnly.hold(target)()

	ctx, cleanup, ok := s.beginSetupTask(w, r)
	if !ok {
		return
	}
	defer cleanup()

	progress := s.libraryProgressBroadcaster("library-install")
	var origin config.LibraryOrigin
	err := downloadStaged(target, func(staging string) error {
		var err error
		origin, err = libraries.Fetch(ctx, libraries.FetchOptions{
			Owner: owner, Repo: repo, Commit: req.Commit, TargetDir: staging, Label: label,
			UserAgent: remote.UserAgent(s.Version()), ArchiveURL: s.archiveURL,
		}, progress)
		return err
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			writeCancelled(w, "Download cancelled")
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
	dir, err := filepath.Abs(config.ExpandPath(req.ExistingPath))
	base := config.DefaultWorkspaceDir()
	// Only SliderCAD's own workspace, so a request cannot probe arbitrary folders.
	if err != nil || base == "" || config.SamePath(dir, base) || !isPathInside(dir, base) {
		writeError(w, http.StatusBadRequest, "invalid_path", "Only a folder inside SliderCAD's library folder can be added this way")
		return
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || fsutil.IsLink(dir, info) {
		writeError(w, http.StatusBadRequest, "invalid_path", "That folder does not exist or is a link")
		return
	}
	m, ok := readManifest(dir)
	if !ok || !m.satisfies(req.ID, req.Source) {
		writeError(w, http.StatusBadRequest, "library_mismatch", "That folder's library.json does not name the requested library")
		return
	}
	if lib, ok := libraryAt(s.cfgStore.Get().Libraries, dir); ok {
		writeError(w, http.StatusConflict, "library_exists", fmt.Sprintf("That folder is already in SliderCAD as %q", lib.Name))
		return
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
	cfg, ok := s.updateConfig(w, func(c *config.Config) { c.Libraries = append(c.Libraries, lib) })
	if !ok {
		return
	}
	resp := s.applyLibraries(r.Context(), cfg)
	added, _ := libraryAt(cfg.Libraries, lib.Path)
	writeJSON(w, http.StatusOK, installLibraryResponse{
		OK:       true,
		Library:  added,
		Config:   resp,
		Statuses: s.librariesStatus(r.Context(), updates.CachedOnly).Libraries,
	})
}

// libraryWithSource finds a configured library that already comes from source.
func (s *Server) libraryWithSource(source string) (config.Library, bool) {
	for _, lib := range s.cfgStore.Get().Libraries {
		if sameSource(librarySource(lib), source) {
			return lib, true
		}
	}
	return config.Library{}, false
}
