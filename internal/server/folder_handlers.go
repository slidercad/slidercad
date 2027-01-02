package server

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/setup"
	"github.com/slidercad/slidercad/internal/worker"
)

// The Explorer's New Folder and Delete. The page names a library and a folder in it, never a path
// of its own, and whatever cannot be shown to be safe is refused.

// createFolderRequest is the body of POST /api/libraries/{id}/folders.
//
//ts:export
type createFolderRequest struct {
	// Parent is the folder to make it in, from the library's root with forward slashes; "" for the root.
	Parent string `json:"parent"`
	Name   string `json:"name"`
}

//ts:export
type createFolderResponse struct {
	OK bool `json:"ok"`
	// Path is the new folder, from the library's root with forward slashes.
	Path string `json:"path"`
}

// folderContentsResponse is what deleting a folder would take with it.
//
//ts:export FolderContents
type folderContentsResponse struct {
	OK   bool   `json:"ok"`
	Path string `json:"path"`
	worker.FolderContents
	// UserPresets is true when the user has presets of their own for a model in the folder.
	UserPresets bool `json:"user_presets"`
	// TrashAvailable is false in server builds, which delete empty folders only.
	TrashAvailable bool `json:"trash_available"`
}

// deleteFolderRequest is the body of POST /api/libraries/{id}/folders/delete.
//
//ts:export
type deleteFolderRequest struct {
	Path string `json:"path"`
	// Fingerprint is the one the folder's contents had when the user was shown them.
	Fingerprint string `json:"fingerprint"`
}

// trashName is what the operating system calls its trash.
func trashName() string {
	if runtime.GOOS == "windows" {
		return "Recycle Bin"
	}
	return "Trash"
}

func validateFolderName(raw string, atRoot bool) (string, error) {
	name := strings.TrimSpace(raw)
	if err := validateEntryName("Folder", name); err != nil {
		return "", err
	}
	if setup.SkippedByDiscovery(name, atRoot) {
		return "", fmt.Errorf("Folder name %q is reserved (SliderCAD does not list folders with that name there).", name)
	}
	return name, nil
}

// isListedFolderPath reports whether folder is written as the path of a folder the Explorer could
// show: inside the library, from its root, with forward slashes, and nothing discovery skips.
func isListedFolderPath(folder string) bool {
	if folder == "." || folder != path.Clean(folder) || !filepath.IsLocal(filepath.FromSlash(folder)) {
		return false
	}
	for i, segment := range strings.Split(folder, "/") {
		if setup.SkippedByDiscovery(segment, i == 0) {
			return false
		}
		// Windows reads these as another name, or as something other than a folder.
		if runtime.GOOS == "windows" && (strings.ContainsAny(segment, `\:*?`) || strings.TrimRight(segment, ". ") != segment) {
			return false
		}
	}
	return true
}

// isAtOrBelow reports whether name is the folder dir or somewhere in it, going by the files they
// name rather than how they are spelled.
func isAtOrBelow(name string, dir fs.FileInfo) bool {
	for current := filepath.Clean(name); ; current = filepath.Dir(current) {
		if info, err := os.Stat(current); err == nil && os.SameFile(info, dir) {
			return true
		}
		if filepath.Dir(current) == current {
			return false
		}
	}
}

func (s *Server) writableLibrary(id string) (config.Library, error) {
	lib, ok := s.cfgStore.Get().FindLibrary(id)
	if !ok {
		return lib, refuse(http.StatusNotFound, "library_not_found", "Library %q not found", id)
	}
	if lib.ReadOnly {
		return lib, refuseReadOnlyLibrary(lib)
	}
	return lib, nil
}

// changeableFolder resolves folder, "" for the library's root, to a folder on disk that SliderCAD
// may change: one the Explorer lists, reached through no link, and in no read-only library.
func (s *Server) changeableFolder(lib config.Library, folder string) (string, error) {
	if folder != "" && !isListedFolderPath(folder) {
		return "", refuse(http.StatusBadRequest, "invalid_folder", "Folder %q is not one SliderCAD lists.", folder)
	}
	dir, err := scaffoldFolder(lib.Path, folder)
	if err != nil {
		return "", err
	}
	if err := ensureNoSymlinkTree(lib.Path, dir); err != nil {
		return "", err
	}
	return dir, s.ensureNotReadOnly(dir)
}

// ensureNotReadOnly refuses a path in a read-only library, which may sit inside another one.
func (s *Server) ensureNotReadOnly(path string) error {
	for _, other := range s.cfgStore.Get().Libraries {
		if !other.ReadOnly {
			continue
		}
		if root, err := os.Stat(other.Path); err == nil && isAtOrBelow(path, root) {
			return refuseReadOnlyLibrary(other)
		}
	}
	return nil
}

// ensureRemovable checks that a file or folder of lib may go from where it is, to the trash or
// elsewhere: it is inside the library, reached through no link, in no read-only library, and neither
// a library nor holding one.
func (s *Server) ensureRemovable(lib config.Library, path string) error {
	if !isPathInside(path, lib.Path) || config.SamePath(path, lib.Path) {
		return refuse(http.StatusForbidden, "forbidden_path", "%s is not inside the library", path)
	}
	if err := ensureNoSymlinkTree(lib.Path, path); err != nil {
		return err
	}
	if err := s.ensureNotReadOnly(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	for _, other := range s.cfgStore.Get().Libraries {
		// Both as configured and resolved: taking away a link on the way to a library breaks it too.
		roots := []string{other.Path}
		if resolved, err := filepath.EvalSymlinks(other.Path); err == nil {
			roots = append(roots, resolved)
		}
		if slices.ContainsFunc(roots, func(root string) bool { return isAtOrBelow(root, info) }) {
			return refuse(http.StatusConflict, "folder_holds_library",
				"This folder holds the library %q. Remove it in Manage Libraries first.", other.Name)
		}
	}
	return nil
}

// removableFolder is changeableFolder for a folder about to be deleted or moved.
func (s *Server) removableFolder(libraryID, folder string) (string, error) {
	lib, err := s.writableLibrary(libraryID)
	if err != nil {
		return "", err
	}
	if folder == "" {
		return "", refuse(http.StatusBadRequest, "invalid_folder",
			"This is the library's own folder. Change or remove the library in Manage Libraries.")
	}
	dir, err := s.changeableFolder(lib, folder)
	if err != nil {
		return "", err
	}
	return dir, s.ensureRemovable(lib, dir)
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var req createFolderRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	name, err := validateFolderName(req.Name, req.Parent == "")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_folder_name", err.Error())
		return
	}
	if err := s.createFolder(r.PathValue("id"), req.Parent, name); err != nil {
		writeFailure(w, err, "folder_create_failed")
		return
	}
	writeJSON(w, http.StatusOK, createFolderResponse{OK: true, Path: path.Join(req.Parent, name)})
}

func (s *Server) createFolder(libraryID, parent, name string) error {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	lib, err := s.writableLibrary(libraryID)
	if err != nil {
		return err
	}
	parentDir, err := s.changeableFolder(lib, parent)
	if err != nil {
		return err
	}
	dir := filepath.Join(parentDir, name)
	if err := ensureNoSymlinkTree(lib.Path, dir); err != nil {
		return err
	}
	// Mkdir also refuses a name that differs only in case, where the disk takes them for one.
	err = os.Mkdir(dir, 0o755)
	if errors.Is(err, fs.ErrExist) {
		return refuse(http.StatusConflict, "folder_exists", "%q already exists there.", name)
	}
	return err
}

// describeFolder asks the worker what a folder holds, or writes the error and reports false.
func (s *Server) describeFolder(
	w http.ResponseWriter,
	r *http.Request,
	libraryID, folder string,
	imports bool,
) (*worker.FolderDescription, bool) {
	if !s.requireWorker(w) {
		return nil, false
	}
	description, err := s.worker.DescribeFolder(r.Context(), libraryID, folder, imports)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "folder_unreadable", err.Error())
		return nil, false
	}
	return description, true
}

func (s *Server) handleFolderContents(w http.ResponseWriter, r *http.Request) {
	id, folder := r.PathValue("id"), r.URL.Query().Get("path")
	if _, err := s.removableFolder(id, folder); err != nil {
		writeFailure(w, err, "folder_unreadable")
		return
	}
	description, ok := s.describeFolder(w, r, id, folder, true)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, folderContentsResponse{
		OK:             true,
		Path:           folder,
		FolderContents: description.FolderContents,
		UserPresets: slices.ContainsFunc(description.Models, func(m worker.FolderModel) bool {
			return presets.HasUserPresets(m.ID)
		}),
		TrashAvailable: s.getTrash() != nil,
	})
}

// handleDeleteFolder deletes an empty folder outright, and moves any other to the trash. It never
// deletes for good what it cannot move there.
func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	var req deleteFolderRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	id := r.PathValue("id")
	if _, err := s.removableFolder(id, req.Path); err != nil {
		writeFailure(w, err, "folder_delete_failed")
		return
	}
	description, ok := s.describeFolder(w, r, id, req.Path, false)
	if !ok {
		return
	}
	if description.Fingerprint != req.Fingerprint {
		writeError(w, http.StatusConflict, "folder_changed", "The folder has changed. Check it again.")
		return
	}
	trash := s.getTrash()
	if !description.Empty && trash == nil {
		writeError(w, http.StatusBadRequest, "desktop_unavailable",
			"Only empty folders can be deleted in server mode, which has no "+trashName()+".")
		return
	}

	removed, err := s.removeFolder(id, req.Path, description, trash)
	switch {
	case removed.workerStopped || (err == nil && !description.Empty):
		// Reloads the worker (starting it again if it was stopped) and refreshes the page.
		s.handleSourceFileChanged(removed.dir)
	case err == nil:
		s.broadcastFoldersChanged(removed.dir)
	}
	if err != nil {
		writeFailure(w, err, "folder_delete_failed")
		return
	}
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}

type folderRemoval struct {
	dir           string
	workerStopped bool
}

// removeFolder does the deleting, while nothing else swaps or re-watches a library's folders.
func (s *Server) removeFolder(
	libraryID, folder string,
	description *worker.FolderDescription,
	trash DesktopTrash,
) (removed folderRemoval, err error) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	// The libraries may have changed while the worker read the folder.
	dir, err := s.removableFolder(libraryID, folder)
	if err != nil {
		return removed, err
	}
	if removed.dir, err = filepath.Abs(dir); err != nil {
		return removed, err
	}

	defer s.holdLibraryFiles()()
	if description.Empty {
		return removed, removeEmptyFolder(removed.dir, description.Leftovers)
	}
	removed.workerStopped = s.stopWorkerInside(removed.dir)
	if err := moveToTrash(trash, removed.dir); err != nil {
		return removed, err
	}
	ids := make([]string, 0, len(description.Models))
	for _, model := range description.Models {
		ids = append(ids, model.ID)
	}
	markUserPresetsDeleted(ids)
	return removed, nil
}

// stopWorkerInside stops the workers when their Python lives in dir, which they hold open, and reports
// whether it did.
func (s *Server) stopWorkerInside(dir string) bool {
	if !s.workerPythonInside(dir) {
		return false
	}
	s.stopWorkers()
	return true
}

// moveToTrash moves a file or folder to the trash, and makes sure that it is gone.
func moveToTrash(trash DesktopTrash, path string) error {
	err := trash.MoveToTrash(path)
	if err == nil {
		if _, statErr := os.Lstat(path); !errors.Is(statErr, fs.ErrNotExist) {
			err = errors.New("it is still there")
		}
	}
	if err != nil {
		return refuse(http.StatusInternalServerError, "trash_failed",
			"Could not move %s to the %s: %v", filepath.Base(path), trashName(), err)
	}
	return nil
}

// markUserPresetsDeleted keeps the user's presets for deleted models from going to other models.
func markUserPresetsDeleted(modelIDs []string) {
	if err := presets.MarkUserPresetsDeleted(modelIDs); err != nil {
		log.Printf("Marking the user presets of deleted models: %v", err)
	}
}

// removeEmptyFolder deletes dir for good: only what the worker listed as left over in it, one
// entry at a time, so that anything else that has turned up stops it.
func removeEmptyFolder(dir string, leftovers []string) error {
	for _, leftover := range leftovers {
		rel := filepath.FromSlash(leftover)
		if !filepath.IsLocal(rel) {
			return fmt.Errorf("not a path inside the folder: %s", leftover)
		}
		target := filepath.Join(dir, rel)
		if err := ensureNoSymlinkTree(dir, filepath.Dir(target)); err != nil {
			return err
		}
		if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removalFailure(err)
		}
	}
	return removalFailure(os.Remove(dir))
}

// removalFailure says that a folder is no longer empty when that is why it could not be removed.
func removalFailure(err error) error {
	// errors.Is counts "directory not empty" as ErrExist, on every system.
	if errors.Is(err, fs.ErrExist) {
		return refuse(http.StatusConflict, "folder_changed", "The folder is no longer empty. Check it again.")
	}
	return err
}
