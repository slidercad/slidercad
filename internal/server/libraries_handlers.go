package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/updates"
	"github.com/slidercad/slidercad/internal/worker"
)

// libraryBackupDirName holds previous library folders an update kept because
// they held something the new version could not take over (a dot-directory
// upstream now ships, or the leftovers of an interrupted update). It sits in
// SliderCAD's config folder rather than beside the library.
const libraryBackupDirName = "library-backups"

type missingRequirement struct {
	Alias  string `json:"alias"`
	ID     string `json:"id"`
	Source string `json:"source"`
	// ExistingPath is a folder under SliderCAD's workspace that already holds
	// this library, so it can be added without downloading.
	ExistingPath string `json:"existing_path,omitempty"`
}

type libraryStatus struct {
	ID string `json:"id"`
	// Source is the GitHub source the library tracks ("github.com/<owner>/<repo>"),
	// from its origin, or else from its library.json.
	Source        string `json:"source,omitempty"`
	ManifestID    string `json:"manifest_id,omitempty"`
	ManifestError string `json:"manifest_error,omitempty"`
	IsGitRepo     bool   `json:"is_git_repo"`
	// GitRemote and GitBranch describe a git checkout for its tooltip.
	GitRemote string `json:"git_remote,omitempty"`
	GitBranch string `json:"git_branch,omitempty"`
	// Updatable: tracked, and a plain folder SliderCAD may replace.
	Updatable bool `json:"updatable"`
	// Adoptable: read-only with a GitHub source but no origin yet.
	Adoptable        bool                  `json:"adoptable"`
	Origin           *config.LibraryOrigin `json:"origin,omitempty"`
	LatestCommit     string                `json:"latest_commit,omitempty"`
	LatestCommitDate time.Time             `json:"latest_commit_date,omitzero"`
	UpdateAvailable  bool                  `json:"update_available"`
	LocallyModified  bool                  `json:"locally_modified"`
	MissingRequires  []missingRequirement  `json:"missing_requires"`
	RepoURL          string                `json:"repo_url,omitempty"`
	CompareURL       string                `json:"compare_url,omitempty"`
}

type librariesStatusResponse struct {
	Libraries []libraryStatus `json:"libraries"`
	// CheckError is a failed GitHub check; cached answers are still shown.
	CheckError string `json:"check_error,omitempty"`
}

// manifestSource reads the "source" a library's library.json declares,
// normalized to "github.com/<owner>/<repo>"; empty when it names no GitHub repo.
func manifestSource(root string) string {
	m, ok := readManifest(root)
	if !ok {
		return ""
	}
	src, _ := remote.NormalizeGitHubSource(m.Source)
	return src
}

type manifestFields struct {
	ID     string `json:"id"`
	Source string `json:"source"`
}

func readManifest(root string) (manifestFields, bool) {
	f, err := os.Open(filepath.Join(root, "library.json"))
	if err != nil {
		return manifestFields{}, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return manifestFields{}, false
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var m manifestFields
	if json.Unmarshal(data, &m) != nil {
		return manifestFields{}, false
	}
	return m, true
}

var nonNamespaceChars = regexp.MustCompile(`[^a-z0-9_]+`)

// namespaceID matches the worker's normalize_namespace_id closely enough to
// compare library IDs.
func namespaceID(raw string) string {
	return strings.Trim(nonNamespaceChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "_"), "_")
}

func sameSource(a, b string) bool {
	if na, ok := remote.NormalizeGitHubSource(a); ok {
		if nb, ok := remote.NormalizeGitHubSource(b); ok {
			return na == nb
		}
	}
	return a != "" && strings.EqualFold(a, b)
}

// findExistingLibrary looks for a requirement already downloaded into
// SliderCAD's workspace folder but not configured.
func findExistingLibrary(req worker.MissingRequirement, configured []config.Library) string {
	base := config.DefaultWorkspaceDir()
	if base == "" {
		return ""
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		dir := filepath.Join(base, e.Name())
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || fsutil.IsLink(dir, info) {
			continue
		}
		taken := false
		for _, lib := range configured {
			if config.SamePath(lib.Path, dir) {
				taken = true
				break
			}
		}
		if taken {
			continue
		}
		m, ok := readManifest(dir)
		if !ok {
			continue
		}
		if req.Source != "" {
			if sameSource(m.Source, req.Source) {
				return dir
			}
		} else if req.ID != "" && namespaceID(m.ID) == req.ID {
			return dir
		}
	}
	return ""
}

// updatesMode decides how far an update check may go: forceParam=1 is the
// user's own check (always ask GitHub); otherwise GitHub is asked only when
// automatic checks are on and the cached answer has expired.
func (s *Server) updatesMode(r *http.Request, forceParam string) updates.Mode {
	switch {
	case r.URL.Query().Get(forceParam) == "1":
		return updates.Force
	case s.cfgStore.Get().UpdatesCheckEnabled(s.hasDesktop()):
		return updates.Auto
	}
	return updates.CachedOnly
}

// librariesStatus reports, for each configured library, where it came from,
// whether it can be updated or adopted, and what it requires that is missing.
// It never calls the worker: manifests come from the worker's last report.
func (s *Server) librariesStatus(ctx context.Context, mode updates.Mode) librariesStatusResponse {
	cfg := s.cfgStore.Get()
	out := librariesStatusResponse{Libraries: make([]libraryStatus, 0, len(cfg.Libraries))}
	var sources []string
	for _, lib := range cfg.Libraries {
		st := libraryStatus{ID: lib.ID, MissingRequires: []missingRequirement{}}
		info, lerr := os.Lstat(lib.Path)
		replaceable := lerr == nil && info.IsDir() && !fsutil.IsLink(lib.Path, info)
		st.IsGitRepo = lerr == nil && libraries.IsGitRepo(lib.Path)
		if st.IsGitRepo {
			st.GitRemote, st.GitBranch = libraries.GitInfo(lib.Path)
		}
		replaceable = replaceable && !st.IsGitRepo

		st.Source = lib.Origin.Source
		if st.Source == "" && lerr == nil {
			st.Source = manifestSource(lib.Path)
		}
		if owner, repo, ok := remote.ParseGitHubSource(st.Source); ok {
			st.RepoURL = remote.RepoURL(owner, repo)
		}
		if wi, ok := s.worker.LibraryInfo(lib.ID); ok {
			st.ManifestID = wi.ManifestID
			st.ManifestError = wi.ManifestError
			for _, req := range wi.MissingRequires {
				st.MissingRequires = append(st.MissingRequires, missingRequirement{
					Alias: req.Alias, ID: req.ID, Source: req.Source,
					ExistingPath: findExistingLibrary(req, cfg.Libraries),
				})
			}
		}

		tracked := lib.Origin.Commit != ""
		st.Updatable = tracked && replaceable
		st.Adoptable = !tracked && replaceable && lib.ReadOnly && st.Source != ""
		if tracked {
			origin := lib.Origin
			st.Origin = &origin
			if replaceable {
				if hash, err := libraries.TreeHash(lib.Path); err == nil {
					st.LocallyModified = origin.TreeHash == "" || hash != origin.TreeHash
				}
			}
		}
		if st.Updatable || st.Adoptable {
			sources = append(sources, st.Source)
		}
		out.Libraries = append(out.Libraries, st)
	}

	heads, err := s.updateChecker().LibraryHeads(ctx, sources, mode)
	if err != nil {
		out.CheckError = err.Error()
	}
	for i := range out.Libraries {
		st := &out.Libraries[i]
		head, ok := heads[st.Source]
		if !ok || head.Commit == "" {
			continue
		}
		st.LatestCommit = head.Commit
		st.LatestCommitDate = head.Date
		if st.Origin != nil && head.Commit != st.Origin.Commit {
			// A library that cannot be replaced (a git checkout, a linked folder)
			// is not offered an update it could not install.
			st.UpdateAvailable = st.Updatable
			st.CompareURL = compareURL(st.Source, st.Origin.Commit, head.Commit)
		}
	}
	return out
}

// compareURL is the GitHub compare page between two commits, or empty unless
// both are full commit IDs: the origin comes from config.json and the head from
// a cache file, and both are plain files that end up in a link.
func compareURL(source, from, to string) string {
	owner, repo, ok := remote.ParseGitHubSource(source)
	if !ok || !remote.ValidCommitSHA(from) || !remote.ValidCommitSHA(to) {
		return ""
	}
	clean, err := remote.StrictGitHubURL(remote.CompareURL(owner, repo, from, to))
	if err != nil {
		return ""
	}
	return clean
}

// handleLibrariesStatus serves GET /api/libraries/status. ?check_remote=1 is
// the user's Check for updates; otherwise GitHub is asked only when automatic
// checks are on and the cached answer has expired.
func (s *Server) handleLibrariesStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.librariesStatus(r.Context(), s.updatesMode(r, "check_remote")))
}

func (s *Server) statusFor(ctx context.Context, id string) *libraryStatus {
	for _, st := range s.librariesStatus(ctx, updates.CachedOnly).Libraries {
		if st.ID == id {
			return &st
		}
	}
	return nil
}

// libraryForChange looks up the library and the GitHub repository a change to
// it would download from: its origin, or else its library.json source.
func (s *Server) libraryForChange(w http.ResponseWriter, id string) (config.Library, string, string, bool) {
	lib, ok := s.cfgStore.Get().FindLibrary(id)
	if !ok {
		writeError(w, http.StatusNotFound, "library_not_found", "No library with that ID is configured")
		return config.Library{}, "", "", false
	}
	source := lib.Origin.Source
	if source == "" {
		source = manifestSource(lib.Path)
	}
	owner, repo, ok := remote.ParseGitHubSource(source)
	if !ok {
		writeError(w, http.StatusBadRequest, "no_source", "This library does not name a GitHub repository in its library.json")
		return config.Library{}, "", "", false
	}
	return lib, owner, repo, true
}

// setLibraryOrigin records origin on the library with id, provided it still
// points at root: the library may have been removed or moved meanwhile.
func (s *Server) setLibraryOrigin(id, root string, origin config.LibraryOrigin) error {
	found := false
	_, err := s.cfgStore.Update(func(c *config.Config) {
		for i := range c.Libraries {
			if c.Libraries[i].ID == id && config.SamePath(c.Libraries[i].Path, root) {
				c.Libraries[i].Origin = origin
				found = true
			}
		}
	})
	if err != nil {
		return err
	}
	if !found {
		return errors.New("the library was removed from SliderCAD during the change")
	}
	return nil
}

func writeLibraryChangeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, context.Canceled):
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "cancelled": true, "error": "Cancelled"})
	case errors.Is(err, libraries.ErrModified):
		writeError(w, http.StatusConflict, "library_modified", "This library has changes that are not in the version SliderCAD installed. Updating replaces them.")
	case errors.Is(err, libraries.ErrGitRepo):
		writeError(w, http.StatusConflict, "git_repo_managed", err.Error())
	case errors.Is(err, libraries.ErrWritable):
		writeError(w, http.StatusConflict, "library_writable", err.Error())
	case errors.Is(err, libraries.ErrSymlink):
		writeError(w, http.StatusConflict, "symlink_not_allowed", err.Error())
	case errors.Is(err, libraries.ErrInUse):
		writeError(w, http.StatusConflict, "library_in_use", "Close programs using this folder (editors, terminals, AI agents) and try again. "+err.Error())
	default:
		writeError(w, http.StatusUnprocessableEntity, "library_change_failed", err.Error())
	}
}

// handleLibraryAdopt compares an untracked library with an exact upstream
// commit and, when nothing differs, starts tracking it without touching a file.
func (s *Server) handleLibraryAdopt(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgLibraryChangesUnavailable) {
		return
	}
	var req struct {
		Commit string `json:"commit"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if !remote.ValidCommitSHA(req.Commit) {
		writeError(w, http.StatusBadRequest, "invalid_commit", "A full commit ID is required")
		return
	}
	lib, owner, repo, ok := s.libraryForChange(w, r.PathValue("id"))
	if !ok {
		return
	}
	ctx, cleanup, err := s.beginSetupTask(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, "setup_conflict", err.Error())
		return
	}
	defer cleanup()

	origin, modified, err := libraries.Adopt(ctx, libraries.AdoptOptions{
		Root: lib.Path, Owner: owner, Repo: repo, Commit: req.Commit, ArchiveURL: s.archiveURL,
		UserAgent: remote.UserAgent(s.Version()),
	}, s.libraryProgressBroadcaster("library-adopt"))
	if err != nil {
		writeLibraryChangeError(w, err)
		return
	}
	if modified {
		writeError(w, http.StatusConflict, "library_modified",
			"This folder differs from that version. Updating replaces it and discards your changes.")
		return
	}
	if err := s.setLibraryOrigin(lib.ID, lib.Path, origin); err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.statusFor(r.Context(), lib.ID)})
}

// handleLibraryUpdate replaces a downloaded library with the exact commit the
// user approved. Local edits block it until the user confirms they may be
// discarded; confirmed, they are deleted with the old folder, not backed up.
func (s *Server) handleLibraryUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgLibraryChangesUnavailable) {
		return
	}
	var req struct {
		Commit          string `json:"commit"`
		DiscardModified bool   `json:"discard_modified"`
		Force           bool   `json:"force"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if !remote.ValidCommitSHA(req.Commit) {
		writeError(w, http.StatusBadRequest, "invalid_commit", "A full commit ID is required")
		return
	}
	lib, owner, repo, ok := s.libraryForChange(w, r.PathValue("id"))
	if !ok {
		return
	}
	configDir, err := config.ConfigDir()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "config_dir_unavailable", err.Error())
		return
	}
	ctx, cleanup, err := s.beginSetupTask(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, "setup_conflict", err.Error())
		return
	}
	defer cleanup()

	root, err := filepath.Abs(lib.Path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "library_change_failed", err.Error())
		return
	}
	// The swap and the files it puts down are SliderCAD's own doing, not a change to report.
	defer s.readOnly.hold(root)()
	workerStopped := false
	res, err := libraries.Update(ctx, libraries.UpdateOptions{
		Library: lib, Owner: owner, Repo: repo, Commit: req.Commit,
		DiscardModified: req.DiscardModified, Force: req.Force,
		BackupRoot: filepath.Join(configDir, libraryBackupDirName),
		ArchiveURL: s.archiveURL,
		UserAgent:  remote.UserAgent(s.Version()),
		BeforeSwap: func() error {
			// Library saves wait while the folder is swapped, so nothing re-watches it
			// mid-way. Released in AfterSwap, which always follows.
			s.libraryOpMu.Lock()
			// The download took a while; the library may have changed since.
			if err := s.recheckLibrary(lib.ID, root, req.Force); err != nil {
				return err
			}
			// fsnotify holds a handle on every watched folder, and a worker
			// whose Python lives in the library holds that open too.
			s.watcher.Stop()
			if s.workerPythonInside(root) {
				s.worker.Stop()
				workerStopped = true
			}
			return nil
		},
		AfterSwap: func() {
			defer s.libraryOpMu.Unlock()
			if roots := s.cfgStore.Get().LibraryRoots(); len(roots) > 0 {
				if err := s.watcher.Watch(roots); err != nil {
					log.Printf("Watcher restart after library update: %v", err)
				}
			}
		},
		Persist: func(origin config.LibraryOrigin) error { return s.setLibraryOrigin(lib.ID, root, origin) },
	}, s.libraryProgressBroadcaster("library-update"))
	// Before answering, so the status below and the next request see the
	// worker as it is after the swap.
	switch {
	case res.Swapped:
		// Reloads the worker (starting it again if it was stopped) and tells the
		// frontend to refresh, whether or not the update succeeded.
		s.handlePyFileChanged(root)
	case workerStopped:
		// Nothing changed on disk, so only the stopped worker needs bringing back.
		s.startWorkerReporting(context.Background())
	}
	if err != nil {
		writeLibraryChangeError(w, err)
		return
	}
	s.libraryProgressBroadcaster("library-update")(remote.DownloadProgress{
		Stage: "done", Message: fmt.Sprintf("Updated %s.", lib.Name),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"origin":      res.Origin,
		"backup_path": res.BackupPath,
		"status":      s.statusFor(r.Context(), lib.ID),
	})
}

// recheckLibrary confirms, once nothing else can change the folder, that the
// library is still configured at root and still may be replaced.
func (s *Server) recheckLibrary(id, root string, force bool) error {
	cur, ok := s.cfgStore.Get().FindLibrary(id)
	if !ok || !config.SamePath(cur.Path, root) {
		return errors.New("the library was removed from SliderCAD or moved during the download")
	}
	if !cur.ReadOnly && !force {
		return libraries.ErrWritable
	}
	return nil
}

// workerPythonInside reports whether a Python the worker runs, or would run
// after a restart, lives inside root and so keeps files there open.
func (s *Server) workerPythonInside(root string) bool {
	for _, py := range []string{s.worker.PythonPath(), s.cfgStore.Get().ResolvePython()} {
		if py == "" {
			continue
		}
		if abs, err := filepath.Abs(py); err == nil && isPathContainedInAny(abs, []string{root}) {
			return true
		}
	}
	return false
}

// msgLibraryChangesUnavailable is the desktop_unavailable message for library downloads.
const msgLibraryChangesUnavailable = "Downloading libraries is unavailable in server mode"

func (s *Server) libraryProgressBroadcaster(task string) func(remote.DownloadProgress) {
	return func(p remote.DownloadProgress) {
		s.broadcastSSE("setup-progress", map[string]any{
			"task":             task,
			"stage":            p.Stage,
			"message":          p.Message,
			"bytes_downloaded": p.BytesDownloaded,
			"total_bytes":      p.TotalBytes,
			"files_extracted":  p.FilesExtracted,
			"total_files":      p.TotalFiles,
		})
	}
}

// sweepLibraryLeftovers finishes what a crash interrupted: see libraries.SweepLeftovers.
func (s *Server) sweepLibraryLeftovers(cfg config.Config) {
	configDir, err := config.ConfigDir()
	if err != nil {
		return
	}
	parents := make([]string, 0, len(cfg.Libraries))
	for _, lib := range cfg.Libraries {
		parents = append(parents, filepath.Dir(filepath.Clean(lib.Path)))
	}
	libraries.SweepLeftovers(parents, filepath.Join(configDir, libraryBackupDirName))
}

var githubComparePath = regexp.MustCompile(`^/([a-z0-9._-]+)/([a-z0-9._-]+)/compare/[0-9a-f]{40}\.\.\.[0-9a-f]{40}$`)

// libraryLinkAllowed accepts a configured library's GitHub page, or a compare
// page between two commits of it.
func libraryLinkAllowed(link string, libs []config.Library) bool {
	clean, err := remote.StrictGitHubURL(link)
	if err != nil {
		return false
	}
	path := strings.TrimPrefix(clean, "https://github.com")
	for _, lib := range libs {
		source := lib.Origin.Source
		if source == "" {
			source = manifestSource(lib.Path)
		}
		owner, repo, ok := remote.ParseGitHubSource(source)
		if !ok {
			continue
		}
		if path == "/"+owner+"/"+repo {
			return true
		}
		if m := githubComparePath.FindStringSubmatch(path); m != nil && m[1] == owner && m[2] == repo {
			return true
		}
	}
	return false
}
