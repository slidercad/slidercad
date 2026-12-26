package server

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/setup"
	"github.com/slidercad/slidercad/internal/worker"
)

func defaultDemoTargetDir() (string, error) {
	baseDir := config.DefaultWorkspaceDir()
	if strings.TrimSpace(baseDir) == "" {
		return "", fmt.Errorf("cannot determine home directory for demo library")
	}
	if st, err := os.Stat(baseDir); err == nil {
		if !st.IsDir() {
			return "", fmt.Errorf("not a directory: %s", baseDir)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	for i := 1; i <= 1000; i++ {
		name := "demo"
		if i > 1 {
			name = fmt.Sprintf("demo-%d", i)
		}
		cand := filepath.Join(baseDir, name)
		st, statErr := os.Lstat(cand)
		if errors.Is(statErr, fs.ErrNotExist) {
			return cand, nil
		}
		if statErr != nil {
			return "", statErr
		}
		if !fsutil.IsLink(cand, st) && st.IsDir() {
			if entries, rerr := os.ReadDir(cand); rerr == nil && len(entries) == 0 {
				return cand, nil
			}
		}
	}
	return "", fmt.Errorf("could not find an available demo folder under %s", baseDir)
}

func copyEmbeddedFS(src fs.FS, targetDir string) error {
	if err := rejectSymlinkTarget(targetDir); err != nil {
		return err
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}
	return fs.WalkDir(src, ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return nil
		}
		dstPath := filepath.Join(targetDir, filepath.FromSlash(rel))
		if err := ensureNoSymlinkTree(targetDir, dstPath); err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(dstPath, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		data, err := fs.ReadFile(src, rel)
		if err != nil {
			return err
		}
		return os.WriteFile(dstPath, data, 0o644)
	})
}

// validateEntryName applies the rules every name SliderCAD creates in a library must pass. what
// is what is being named, "Model" or "Folder".
func validateEntryName(what, name string) error {
	if name == "" || len(name) > 64 {
		return fmt.Errorf("%s name must be 1–64 characters.", what)
	}
	if name == "." || name == ".." || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return fmt.Errorf("%s name cannot start or end with a dot.", what)
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf("%s name cannot contain '..'.", what)
	}
	hasAlphaNum := false
	for _, r := range name {
		if r < 32 || r == 127 {
			return fmt.Errorf("%s name contains control characters.", what)
		}
		if strings.ContainsRune(`/\\:*?"<>|`, r) {
			return fmt.Errorf("%s name cannot contain path separators or OS-reserved characters (/ \\ : * ? \" < > |).", what)
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			hasAlphaNum = true
		}
	}
	if !hasAlphaNum {
		return fmt.Errorf("%s name must include at least one letter or number.", what)
	}
	if isWindowsReservedDeviceName(name) {
		return fmt.Errorf("%s name %q is a reserved Windows filename.", what, name)
	}
	return nil
}

func validateScaffoldModelName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if strings.HasSuffix(strings.ToLower(name), ".py") {
		name = strings.TrimSpace(name[:len(name)-3])
	}
	if err := validateEntryName("Model", name); err != nil {
		return "", err
	}
	if strings.HasPrefix(name, "_") {
		return "", fmt.Errorf("Model name cannot start with '_' (ignored by model discovery).")
	}
	if name == "setup" {
		return "", fmt.Errorf("Model name cannot be 'setup' (ignored by model discovery).")
	}
	// New models get their own folder at the library root, so a name discovery skips there
	// would create a model nobody can see.
	if setup.SkippedByDiscovery(name, true) {
		return "", fmt.Errorf("Model name %q is reserved (SliderCAD does not list folders with that name at a library root).", name)
	}
	return name, nil
}

// starterDeclarations is the module-level declaration a starter needs: none for a plain model.
func starterDeclarations(role worker.ModelRole) string {
	if role == worker.RoleModel {
		return ""
	}
	return fmt.Sprintf("\n__role__ = %q\n", role)
}

func splitIdentifierWords(name string) []string {
	var words []string
	var cur []rune
	runes := []rune(name)
	isLower := func(r rune) bool { return r >= 'a' && r <= 'z' }
	isUpper := func(r rune) bool { return r >= 'A' && r <= 'Z' }
	isDigit := func(r rune) bool { return r >= '0' && r <= '9' }
	isAlphaNum := func(r rune) bool { return isLower(r) || isUpper(r) || isDigit(r) }

	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = cur[:0]
		}
	}
	for i, r := range runes {
		if !isAlphaNum(r) {
			flush()
			continue
		}
		if len(cur) > 0 && isUpper(r) {
			prev := cur[len(cur)-1]
			nextIsLower := i+1 < len(runes) && isLower(runes[i+1])
			if isLower(prev) || isDigit(prev) || (isUpper(prev) && nextIsLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

// toFileIdentifier is the file name as it appears in Python names, matching
// the worker's identifier_stem: characters a name cannot hold become underscores.
func toFileIdentifier(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, name)
}

// titleWords splits a model name into capitalised words: "cable_clip" and "CableClip" both
// give ["Cable", "Clip"].
func titleWords(name string) []string {
	var out []string
	for _, w := range splitIdentifierWords(name) {
		out = append(out, strings.ToUpper(w[:1])+strings.ToLower(w[1:]))
	}
	return out
}

// toDisplayName gives a model name as people read it ("Cable Clip"), for the text a new model
// shows in the app: its description and its part's label.
func toDisplayName(name string) string {
	words := titleWords(name)
	if len(words) == 0 {
		return "Model"
	}
	return strings.Join(words, " ")
}

func toPascalCase(name string) string {
	out := strings.Join(titleWords(name), "")
	if out == "" {
		return "Model"
	}
	if out[0] >= '0' && out[0] <= '9' {
		return "Model" + out
	}
	return out
}

// scaffoldFolder resolves the folder a new model goes in, given relative to its library with
// forward slashes ("" for the library itself). It must exist. Links are the caller's to reject.
func scaffoldFolder(libraryRoot, folder string) (string, error) {
	if folder == "" {
		return libraryRoot, nil
	}
	rel := filepath.FromSlash(folder)
	if !filepath.IsLocal(rel) {
		return "", refuse(http.StatusBadRequest, "invalid_folder", "Folder must be inside the library.")
	}
	dir := filepath.Join(libraryRoot, rel)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", refuse(http.StatusBadRequest, "invalid_folder", "Folder %q was not found in the library.", folder)
	}
	return dir, nil
}

// modelIDForPath mirrors the worker's canonical model ID rule (see
// docs/MODEL_CONTRACT.md): the .py file's path below the library root with the
// extension dropped, and a <name>/<name>.py directory wrapper collapsed. No
// directory name carries meaning, so a models/ segment is part of the ID.
// Derived from the path actually written so it cannot drift from discovery.
func modelIDForPath(libraryID, libraryRoot, pyPath string) (string, error) {
	rel, err := filepath.Rel(libraryRoot, pyPath)
	if err != nil {
		return "", fmt.Errorf("model path outside library root: %w", err)
	}
	segments := strings.Split(filepath.ToSlash(rel), "/")
	stem := strings.TrimSuffix(segments[len(segments)-1], ".py")
	parents := segments[:len(segments)-1]
	if len(parents) > 0 && parents[len(parents)-1] == stem {
		parents = parents[:len(parents)-1]
	}
	return libraryID + "/" + strings.Join(append(parents, stem), "/"), nil
}

func buildStarterModelSource(name string, role worker.ModelRole) string {
	pascal := toPascalCase(name)
	display := toDisplayName(name)
	// Discovery looks for create_<file name> exactly, so the function takes the file's own name.
	fileIdent := toFileIdentifier(name)
	declarations := starterDeclarations(role)
	if role == worker.RoleSpec {
		// A spec holds values and no geometry: its fields have no defaults, because every
		// value lives in a preset of its presets.json (see starterSpecPresets).
		return fmt.Sprintf(`"""%s — shared parameter specification."""
%s
from dataclasses import dataclass

from slidercad import param


@dataclass
class %sParams:
    """Shared parameters."""

    width: float = param(
        description="Nominal width",
        unit="mm", min=5.0, max=300.0, step=1.0,
    )
    thickness: float = param(
        description="Nominal thickness",
        unit="mm", min=1.0, max=50.0, step=0.5,
    )
`, display, declarations, pascal)
	}

	return fmt.Sprintf(`"""%s — parametric build123d model."""
%s
from dataclasses import dataclass

from slidercad import param


@dataclass
class %sParams:
    width: float = param(
        40.0,
        description="Overall width",
        unit="mm", min=5.0, max=300.0, step=1.0,
    )
    depth: float = param(
        30.0,
        description="Overall depth",
        unit="mm", min=5.0, max=300.0, step=1.0,
    )
    height: float = param(
        10.0,
        description="Overall height",
        unit="mm", min=1.0, max=200.0, step=0.5,
    )


def create_%s(params: %sParams):
    import build123d as b3d

    with b3d.BuildPart() as bp:
        b3d.Box(params.width, params.depth, params.height)
    part = bp.part
    part.label = "%s"
    return part


if __name__ == "__main__":
    from slidercad import main

    main()
`, display, declarations, pascal, fileIdent, pascal, display)
}

// starterSpecPresets is the presets.json a new spec starts with: one complete preset,
// marked preferred, since a spec has no base preset to open on.
const starterSpecPresets = `{
	"preferred": "standard",
	"presets": {
		"standard": {
			"label": "Standard",
			"description": "Starting values: replace them with the real thing",
			"params": {
				"width": 40.0,
				"thickness": 6.0
			}
		}
	}
}
`

func writeExclusiveFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// demoEntryModelRel is the model the demo library opens on, relative to the library root and
// slash-separated. It is the only place in Go that has to track examples/demo_library's layout;
// TestDemoEntryModelExistsInExamples keeps the two in step.
const demoEntryModelRel = "gridfinity_bin/gridfinity_bin.py"

// scaffoldMode is what a scaffold creates: a copy of the demo library, or one new model.
type scaffoldMode string

const (
	modeDemo scaffoldMode = "demo"
	modeNew  scaffoldMode = "new"
)

//ts:export
type scaffoldRequest struct {
	Mode scaffoldMode `json:"mode"`
	// TargetDir is the folder a demo goes in; the next free one when empty.
	TargetDir string `json:"target_dir,omitempty"`
	// LibraryID is the library a new model goes in; the first writable one when empty.
	LibraryID string `json:"library_id,omitempty"`
	// Folder is the library folder to put a new model in, e.g. parts/clips; its root when empty.
	Folder string           `json:"folder,omitempty"`
	Name   string           `json:"name,omitempty"`
	Role   worker.ModelRole `json:"role,omitempty"`
}

// scaffoldResponse names the model created, and for a demo the library it is in.
//
//ts:export
type scaffoldResponse struct {
	OK        bool            `json:"ok"`
	TargetDir string          `json:"target_dir,omitempty"`
	LibraryID string          `json:"library_id,omitempty"`
	ModelID   string          `json:"model_id"`
	Config    *configResponse `json:"config,omitempty"`
}

func (s *Server) handleScaffoldModel(w http.ResponseWriter, r *http.Request) {
	var req scaffoldRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	switch scaffoldMode(strings.ToLower(strings.TrimSpace(string(req.Mode)))) {
	case modeDemo:
		s.scaffoldDemo(w, r, req)
	case modeNew:
		s.scaffoldNewModel(w, r, req)
	default:
		writeError(w, http.StatusBadRequest, "invalid_mode", "Scaffold mode must be 'demo' or 'new'")
	}
}

// demoTargetDir resolves the folder a demo library goes in, which must be empty or not exist yet.
func demoTargetDir(requested string) (string, error) {
	targetDir := config.ExpandPath(requested)
	if targetDir == "" {
		var err error
		if targetDir, err = defaultDemoTargetDir(); err != nil {
			return "", err
		}
	}
	targetDir, err := filepath.Abs(targetDir)
	if err != nil {
		return "", refuse(http.StatusBadRequest, "invalid_path", "%v", err)
	}
	if err := rejectSymlinkTarget(targetDir); err != nil {
		return "", err
	}
	st, err := os.Stat(targetDir)
	if os.IsNotExist(err) {
		return targetDir, nil
	}
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", refuse(http.StatusConflict, "target_not_dir", "Target path exists and is not a directory")
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return "", err
	}
	if len(entries) > 0 {
		return "", refuse(http.StatusConflict, "target_not_empty", "Target directory is not empty")
	}
	return targetDir, nil
}

// scaffoldDemo copies the embedded demo library into a folder and adds it to the config.
func (s *Server) scaffoldDemo(w http.ResponseWriter, r *http.Request, req scaffoldRequest) {
	if s.demoFS == nil {
		writeError(w, http.StatusInternalServerError, "scaffold_unavailable", "Embedded demo library assets are not configured")
		return
	}
	targetDir, err := demoTargetDir(req.TargetDir)
	if err == nil {
		err = copyEmbeddedFS(s.demoFS, targetDir)
	}
	if err != nil {
		writeFailure(w, err, "scaffold_failed")
		return
	}
	ensureWorkspaceContext(targetDir)

	cfg, ok := s.updateConfig(w, func(c *config.Config) {
		if _, listed := libraryAt(c.Libraries, targetDir); !listed {
			c.Libraries = append(c.Libraries, config.Library{Name: filepath.Base(targetDir), Path: targetDir})
		}
		c.OnboardingCompleted = true
	})
	if !ok {
		return
	}
	workerErr := s.worker.ConfigureOrRestart(r.Context(), cfg.ResolvePython(), librarySpecs(cfg))
	_ = s.watcher.Watch(cfg.LibraryRoots())

	lib, _ := libraryAt(cfg.Libraries, targetDir)
	modelID, err := modelIDForPath(lib.ID, targetDir, filepath.Join(targetDir, filepath.FromSlash(demoEntryModelRel)))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
		return
	}
	answer := s.buildConfigResponse(cfg, workerErr)
	writeJSON(w, http.StatusOK, scaffoldResponse{
		OK: true, TargetDir: targetDir, LibraryID: lib.ID, ModelID: modelID, Config: &answer,
	})
}

// libraryForNewModel picks the library a new model goes in: the one with id, or the first that is
// not read-only when id is empty.
func libraryForNewModel(cfg config.Config, id string) (config.Library, error) {
	if len(cfg.Libraries) == 0 {
		return config.Library{}, refuse(http.StatusBadRequest, "no_library", "Configure a model library before creating a new model")
	}
	if id != "" {
		lib, ok := cfg.FindLibrary(id)
		if !ok {
			return lib, refuse(http.StatusNotFound, "library_not_found", "Library %q not found", id)
		}
		if lib.ReadOnly {
			return lib, refuseReadOnlyLibrary(lib)
		}
		return lib, nil
	}
	for _, lib := range cfg.Libraries {
		if !lib.ReadOnly {
			return lib, nil
		}
	}
	return config.Library{}, refuse(http.StatusForbidden, "library_read_only",
		"Every configured library is read-only. Add a library of your own, or turn off read-only in Manage Libraries.")
}

// writeStarterModel creates <name>/<name>.py in a folder of the library, with the starter presets
// a spec needs, and returns the new file's path. Every role gets the same layout, at the library's
// root unless the user chose a folder: no folder name carries meaning, so the app does not invent one.
func writeStarterModel(lib config.Library, folder, name string, role worker.ModelRole) (string, error) {
	if err := rejectSymlinkTarget(lib.Path); err != nil {
		return "", err
	}
	parent, err := scaffoldFolder(lib.Path, folder)
	if err != nil {
		return "", err
	}
	modelDir := filepath.Join(parent, name)
	pyPath := filepath.Join(modelDir, name+".py")
	if err := ensureNoSymlinkTree(lib.Path, pyPath); err != nil {
		return "", err
	}
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		return "", err
	}
	err = writeExclusiveFile(pyPath, []byte(buildStarterModelSource(name, role)))
	if os.IsExist(err) {
		return "", refuse(http.StatusConflict, "model_exists", "Model already exists at %s", pyPath)
	}
	if err == nil && role == worker.RoleSpec {
		err = writeExclusiveFile(filepath.Join(modelDir, "presets.json"), []byte(starterSpecPresets))
	}
	return pyPath, err
}

// scaffoldNewModel adds a starter model to one of the user's libraries.
func (s *Server) scaffoldNewModel(w http.ResponseWriter, r *http.Request, req scaffoldRequest) {
	name, err := validateScaffoldModelName(req.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_model_name", err.Error())
		return
	}
	role := worker.ModelRole(strings.ToLower(strings.TrimSpace(string(req.Role))))
	if role == "" {
		role = worker.RoleModel
	}
	if role != worker.RoleModel && role != worker.RoleComponent && role != worker.RoleSpec {
		writeError(w, http.StatusBadRequest, "invalid_role", "Role must be 'model', 'component', or 'spec'")
		return
	}
	lib, err := libraryForNewModel(s.cfgStore.Get(), strings.TrimSpace(req.LibraryID))
	if err != nil {
		writeFailure(w, err, "scaffold_failed")
		return
	}
	pyPath, err := writeStarterModel(lib, req.Folder, name, role)
	if err != nil {
		writeFailure(w, err, "scaffold_failed")
		return
	}
	if running, _ := s.worker.Status(); running {
		_ = s.worker.Reload(r.Context())
	}
	modelID, err := modelIDForPath(lib.ID, lib.Path, pyPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, scaffoldResponse{OK: true, ModelID: modelID})
}
