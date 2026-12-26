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
	"slices"
	"strings"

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

// missingRequirement is a library.json "requires" entry no configured library satisfies.
//
//ts:export LibraryMissingRequirement
type missingRequirement struct {
	Alias  string `json:"alias"`
	ID     string `json:"id"`
	Source string `json:"source"`
	// ExistingPath is a folder under SliderCAD's workspace that already holds
	// this library, so it can be added without downloading.
	ExistingPath string `json:"existing_path,omitempty"`
}

// libraryStatus is one configured library's upstream and update state.
//
//ts:export
type libraryStatus struct {
	ID string `json:"id"`
	// Source is the GitHub source the library tracks ("github.com/<owner>/<repo>"),
	// from its origin, or else from its library.json.
	Source        string `json:"source,omitempty"`
	ManifestError string `json:"manifest_error,omitempty"`
	IsGitRepo     bool   `json:"is_git_repo"`
	// GitRemote is a git checkout's origin, credentials removed.
	GitRemote string `json:"git_remote,omitempty"`
	// GitBranch is a git checkout's branch, or short commit when detached.
	GitBranch string `json:"git_branch,omitempty"`
	// Updatable: tracked, and a plain folder SliderCAD may replace.
	Updatable bool `json:"updatable"`
	// Adoptable: read-only with a GitHub source but no origin yet.
	Adoptable       bool                  `json:"adoptable"`
	Origin          *config.LibraryOrigin `json:"origin,omitempty"`
	LatestCommit    string                `json:"latest_commit,omitempty"`
	UpdateAvailable bool                  `json:"update_available"`
	// LocallyModified: the files differ from what SliderCAD installed.
	LocallyModified bool                 `json:"locally_modified"`
	MissingRequires []missingRequirement `json:"missing_requires"`
	CompareURL      string               `json:"compare_url,omitempty"`
}

//ts:export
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

// satisfies reports whether the library is the one a requirement names: by source, or by ID when
// it names none.
func (m manifestFields) satisfies(id, source string) bool {
	if source != "" {
		return sameSource(m.Source, source)
	}
	return id != "" && namespaceID(m.ID) == namespaceID(id)
}

var nonNamespaceChars = regexp.MustCompile(`[^a-z0-9_]+`)

// namespaceID matches the SDK's namespace_id closely enough to compare library
// IDs.
func namespaceID(raw string) string {
	return strings.Trim(nonNamespaceChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "_"), "_")
}

// libraryAt finds the configured library at path.
func libraryAt(libs []config.Library, path string) (config.Library, bool) {
	i := slices.IndexFunc(libs, func(lib config.Library) bool { return config.SamePath(lib.Path, path) })
	if i < 0 {
		return config.Library{}, false
	}
	return libs[i], true
}

// librarySource is the GitHub source a library came from: its origin, or else the one its
// library.json declares.
func librarySource(lib config.Library) string {
	if lib.Origin.Source != "" {
		return lib.Origin.Source
	}
	return manifestSource(lib.Path)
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
		if _, taken := libraryAt(configured, dir); taken {
			continue
		}
		if m, ok := readManifest(dir); ok && m.satisfies(req.ID, req.Source) {
			return dir
		}
	}
	return ""
}

// updatesMode reads ?check on an update status request. "now" is the user's
// Check for Updates and always asks GitHub. "auto" is the check the app makes
// when it starts, which asks GitHub only when automatic checks are on and the
// cached answer has expired. Without it the answer comes from the cache alone.
func (s *Server) updatesMode(r *http.Request) updates.Mode {
	switch r.URL.Query().Get("check") {
	case "now":
		return updates.Force
	case "auto":
		if s.cfgStore.Get().UpdatesCheckEnabled(s.hasDesktop()) {
			return updates.Auto
		}
	}
	return updates.CachedOnly
}

// localLibraryStatus is what lib's folder and the worker's last report say about it. all are the
// configured libraries.
func (s *Server) localLibraryStatus(lib config.Library, all []config.Library) libraryStatus {
	st := libraryStatus{ID: lib.ID, Source: librarySource(lib), MissingRequires: []missingRequirement{}}

	info, err := os.Lstat(lib.Path)
	st.IsGitRepo = err == nil && libraries.IsGitRepo(lib.Path)
	if st.IsGitRepo {
		st.GitRemote, st.GitBranch = libraries.GitInfo(lib.Path)
	}
	replaceable := err == nil && info.IsDir() && !fsutil.IsLink(lib.Path, info) && !st.IsGitRepo
	tracked := lib.Origin.Commit != ""
	st.Updatable = tracked && replaceable
	st.Adoptable = !tracked && replaceable && lib.ReadOnly && st.Source != ""
	if tracked {
		st.Origin = &lib.Origin
	}
	if st.Updatable {
		if hash, err := libraries.TreeHash(lib.Path); err == nil {
			st.LocallyModified = hash != lib.Origin.TreeHash
		}
	}

	if report, ok := s.worker.LibraryInfo(lib.ID); ok {
		st.ManifestError = report.ManifestError
		for _, req := range report.MissingRequires {
			st.MissingRequires = append(st.MissingRequires, missingRequirement{
				Alias: req.Alias, ID: req.ID, Source: req.Source,
				ExistingPath: findExistingLibrary(req, all),
			})
		}
	}
	return st
}

// librariesStatus reports, for each configured library, where it came from,
// whether it can be updated or adopted, and what it requires that is missing.
// It never calls the worker: manifests come from the worker's last report.
func (s *Server) librariesStatus(ctx context.Context, mode updates.Mode) librariesStatusResponse {
	libs := s.cfgStore.Get().Libraries
	out := librariesStatusResponse{Libraries: make([]libraryStatus, 0, len(libs))}
	var sources []string
	for _, lib := range libs {
		st := s.localLibraryStatus(lib, libs)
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

// handleLibrariesStatus serves GET /api/libraries/status; ?check is read by
// updatesMode.
func (s *Server) handleLibrariesStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.librariesStatus(r.Context(), s.updatesMode(r)))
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
	owner, repo, ok := remote.ParseGitHubSource(librarySource(lib))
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
		writeCancelled(w, "Cancelled")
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

// adoptLibraryRequest names the commit the user approved.
//
//ts:export
type adoptLibraryRequest struct {
	Commit string `json:"commit"`
}

//ts:export
type libraryAdoptResponse struct {
	OK     bool           `json:"ok"`
	Status *libraryStatus `json:"status"`
}

// updateLibraryRequest names the commit to update to, and what the user agreed to lose.
//
//ts:export
type updateLibraryRequest struct {
	Commit string `json:"commit"`
	// DiscardModified replaces a library that has local edits.
	DiscardModified bool `json:"discard_modified,omitempty"`
	// Force replaces a library that is not read-only.
	Force bool `json:"force,omitempty"`
}

//ts:export
type libraryUpdateResponse struct {
	OK     bool                 `json:"ok"`
	Origin config.LibraryOrigin `json:"origin"`
	// BackupPath is where the replaced folder was kept; empty when it was not.
	BackupPath string         `json:"backup_path"`
	Status     *libraryStatus `json:"status"`
}

// handleLibraryAdopt compares an untracked library with an exact upstream
// commit and, when nothing differs, starts tracking it without touching a file.
func (s *Server) handleLibraryAdopt(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgLibraryChangesUnavailable) {
		return
	}
	var req adoptLibraryRequest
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
	ctx, cleanup, ok := s.beginSetupTask(w, r)
	if !ok {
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
	writeJSON(w, http.StatusOK, libraryAdoptResponse{OK: true, Status: s.statusFor(r.Context(), lib.ID)})
}

// handleLibraryUpdate replaces a downloaded library with the exact commit the
// user approved. Local edits block it until the user confirms they may be
// discarded; confirmed, they are deleted with the old folder, not backed up.
func (s *Server) handleLibraryUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgLibraryChangesUnavailable) {
		return
	}
	var req updateLibraryRequest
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
	ctx, cleanup, ok := s.beginSetupTask(w, r)
	if !ok {
		return
	}
	defer cleanup()

	root, err := filepath.Abs(lib.Path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "library_change_failed", err.Error())
		return
	}
	progress := s.libraryProgressBroadcaster("library-update")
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
	}, progress)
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
	progress(remote.DownloadProgress{Stage: "done", Message: fmt.Sprintf("Updated %s.", lib.Name)})
	writeJSON(w, http.StatusOK, libraryUpdateResponse{
		OK: true, Origin: res.Origin, BackupPath: res.BackupPath, Status: s.statusFor(r.Context(), lib.ID),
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
		if abs, err := filepath.Abs(py); err == nil && isPathInside(abs, root) {
			return true
		}
	}
	return false
}

// msgLibraryChangesUnavailable is the desktop_unavailable message for library downloads.
const msgLibraryChangesUnavailable = "Downloading libraries is unavailable in server mode"

func (s *Server) libraryProgressBroadcaster(task string) func(remote.DownloadProgress) {
	return func(p remote.DownloadProgress) {
		s.broadcastSSE("setup-progress", setupProgressEvent{
			Task:            task,
			Stage:           p.Stage,
			Message:         p.Message,
			BytesDownloaded: &p.BytesDownloaded,
			TotalBytes:      &p.TotalBytes,
			FilesExtracted:  &p.FilesExtracted,
			TotalFiles:      &p.TotalFiles,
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
