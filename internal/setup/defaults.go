package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
)

const (
	DefaultRepoURL = "https://github.com/slidercad/models"
	// DefaultArchiveURL is the starter library's default branch, used only when
	// GitHub's API cannot say which commit that is.
	DefaultArchiveURL = "https://github.com/slidercad/models/archive/refs/heads/main.zip"

	// StarterDirName is the folder the official library downloads into. It names the library
	// rather than saying "models", so it never reads as the place for the user's own work.
	StarterDirName = "slidercad-models"
	// MyModelsDirName is the folder setup creates for the user's own models.
	MyModelsDirName = "my-models"
)

// DetectedProject represents an existing build123d project folder discovered on disk.
type DetectedProject struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	ModelCount  int    `json:"model_count"`
	HasVenv     bool   `json:"has_venv"`
	HasAgentsMD bool   `json:"has_agents_md"`
	Source      string `json:"source,omitempty"`
}

// ProjectDirInfo summarizes the current state of a candidate project directory.
type ProjectDirInfo struct {
	Path            string `json:"path"`
	Exists          bool   `json:"exists"`
	IsDir           bool   `json:"is_dir"`
	IsEmpty         bool   `json:"is_empty"`
	HasModels       bool   `json:"has_models"`
	ModelCount      int    `json:"model_count"`
	HasVenv         bool   `json:"has_venv"`
	VenvPython      string `json:"venv_python,omitempty"`
	HasRequirements bool   `json:"has_requirements"`
	HasAgentsMD     bool   `json:"has_agents_md"`
	// Source is the "source" its library.json declares: where the library is published. A
	// folder that declares one was most likely downloaded, so it is added read-only by default.
	Source string `json:"source,omitempty"`
}

// DefaultsResult holds OS-aware onboarding defaults and any auto-detected projects.
type DefaultsResult struct {
	DefaultDownloadDir string            `json:"default_download_dir"`
	DefaultMyModelsDir string            `json:"default_my_models_dir"`
	StudioVenvDir      string            `json:"studio_venv_dir"`
	DetectedProjects   []DetectedProject `json:"detected_projects"`
	DefaultRepoURL     string            `json:"default_repo_url"`
	OS                 string            `json:"os"`
}

var alwaysSkipDirs = map[string]struct{}{
	".git":          {},
	".venv":         {},
	"venv":          {},
	"__pycache__":   {},
	"node_modules":  {},
	".mypy_cache":   {},
	".pytest_cache": {},
	".ruff_cache":   {},
	"build":         {},
	"dist":          {},
}

// rootOnlySkipDirs matches discovery's ROOT_ONLY_SKIP_DIRS (slidercad_worker/discovery.py): tool
// output and test suites. No other folder name means anything, so utils/ or docs/ count too.
var rootOnlySkipDirs = map[string]struct{}{
	"exports": {},
	"tests":   {},
	"test":    {},
}

// ExpandPath expands a leading "~" to the user's home directory and cleans the path.
func ExpandPath(p string) string {
	return config.ExpandPath(p)
}

// FindProjectVenvPython returns the Python executable inside <projectRoot>/.venv or venv if present.
func FindProjectVenvPython(projectRoot string) string {
	return config.FindDirVenvPython(projectRoot)
}

// FindStudioVenvPython returns the Python executable inside SliderCAD's shared managed venv if present.
func FindStudioVenvPython() string {
	return config.StudioVenvPython()
}

// VenvPythonPath returns the expected Python executable path inside a venv directory.
func VenvPythonPath(venvDir string) string {
	return config.VenvPythonExecutable(venvDir)
}

// InspectProjectDir inspects a folder path without running Python so UI feedback is instant.
func InspectProjectDir(dir string) ProjectDirInfo {
	clean := ExpandPath(dir)
	info := ProjectDirInfo{Path: clean}
	if clean == "" {
		return info
	}

	st, err := os.Stat(clean)
	if err != nil {
		return info
	}
	info.Exists = true
	info.IsDir = st.IsDir()
	if !st.IsDir() {
		return info
	}

	entries, err := os.ReadDir(clean)
	if err != nil {
		return info
	}
	info.IsEmpty = len(entries) == 0

	if venvPy := FindProjectVenvPython(clean); venvPy != "" {
		info.HasVenv = true
		info.VenvPython = venvPy
	}

	if reqSt, err := os.Stat(filepath.Join(clean, "requirements.txt")); err == nil && !reqSt.IsDir() {
		info.HasRequirements = true
	}
	if agentsSt, err := os.Stat(filepath.Join(clean, "AGENTS.md")); err == nil && !agentsSt.IsDir() {
		info.HasAgentsMD = true
	}

	info.Source = librarySource(clean)
	info.ModelCount = countLikelyModels(clean)
	info.HasModels = info.ModelCount > 0
	return info
}

// librarySource returns the "source" declared by <root>/library.json, or "" when there is no
// readable manifest or it declares none.
func librarySource(root string) string {
	path := filepath.Join(root, "library.json")
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 64*1024 {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var manifest struct {
		Source string `json:"source"`
	}
	if json.Unmarshal(data, &manifest) != nil {
		return ""
	}
	return strings.TrimSpace(manifest.Source)
}

// SkippedByDiscovery reports whether model discovery ignores a folder with this name, either
// anywhere or (atRoot) directly in a library root.
func SkippedByDiscovery(name string, atRoot bool) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	if _, skip := alwaysSkipDirs[name]; skip {
		return true
	}
	_, skip := rootOnlySkipDirs[name]
	return atRoot && skip
}

func countLikelyModels(root string) int {
	count := 0
	cleanRoot := filepath.Clean(root)
	_ = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path == cleanRoot {
				return nil
			}
			if SkippedByDiscovery(d.Name(), filepath.Dir(path) == cleanRoot) {
				return filepath.SkipDir
			}
			return nil
		}

		name := d.Name()
		if !strings.HasSuffix(name, ".py") {
			return nil
		}
		if strings.HasPrefix(name, "_") || strings.HasPrefix(name, "test_") || name == "setup.py" {
			return nil
		}
		count++
		return nil
	})
	return count
}

// Defaults computes OS-aware suggested download/venv locations and scans
// common directories for existing build123d repositories.
func Defaults() DefaultsResult {
	home, _ := os.UserHomeDir()
	studioVenv, _ := config.StudioVenvDir()
	res := DefaultsResult{
		StudioVenvDir:    studioVenv,
		DetectedProjects: []DetectedProject{},
		DefaultRepoURL:   DefaultRepoURL,
		OS:               runtime.GOOS,
	}

	if home == "" {
		return res
	}

	baseDir := config.DefaultWorkspaceDir()

	// Scan managed libraries directory and common directories for existing projects.
	searchCandidates := []string{}
	if baseDir != "" {
		if entries, err := os.ReadDir(baseDir); err == nil {
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".") {
					continue
				}
				if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
					searchCandidates = append(searchCandidates, filepath.Join(baseDir, entry.Name()))
				}
			}
		}
	}
	searchCandidates = append(searchCandidates,
		filepath.Join(home, "Documents", "models"),
		filepath.Join(home, "Documents", "slidercad-models"),
		filepath.Join(home, "slidercad-models"),
		filepath.Join(home, "Repos", "slidercad-models"),
		filepath.Join(home, "repos", "slidercad-models"),
		filepath.Join(home, "Projects", "slidercad-models"),
		filepath.Join(home, "projects", "slidercad-models"),
		filepath.Join(home, "src", "slidercad-models"),
	)

	seen := map[string]struct{}{}
	var seenInfos []os.FileInfo
	for _, cand := range searchCandidates {
		info := InspectProjectDir(cand)
		if !info.Exists || !info.IsDir || !info.HasModels {
			continue
		}
		displayPath := info.Path
		if resolved, err := filepath.EvalSymlinks(info.Path); err == nil && resolved != "" {
			displayPath = resolved
		}
		key := filepath.Clean(displayPath)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, dup := seen[key]; dup {
			continue
		}
		st, statErr := os.Stat(displayPath)
		if statErr == nil {
			dup := false
			for _, prev := range seenInfos {
				if os.SameFile(st, prev) {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			seenInfos = append(seenInfos, st)
		}
		seen[key] = struct{}{}
		res.DetectedProjects = append(res.DetectedProjects, DetectedProject{
			Path:        displayPath,
			Name:        filepath.Base(displayPath),
			ModelCount:  info.ModelCount,
			HasVenv:     info.HasVenv,
			HasAgentsMD: info.HasAgentsMD,
			Source:      info.Source,
		})
	}

	if baseDir != "" {
		res.DefaultDownloadDir = freeDir(baseDir, StarterDirName)
		// An existing my-models folder is the user's own library from an earlier setup: reuse it.
		res.DefaultMyModelsDir = filepath.Join(baseDir, MyModelsDirName)
	}
	return res
}

// freeDir returns <base>/<name>, or <base>/<name>-2, -3, ... when that path is taken. A path is
// freeDir returns the first available directory among base/name, base/name-2, ...
// A path is free when nothing is there, or an empty real directory is. A link, even a broken
// one, is taken, because the download refuses to extract through one. If base cannot be
// searched (for example because it is a file or lacks permission), freeDir stops immediately.
func freeDir(base, name string) string {
	fallback := filepath.Join(base, name)
	if st, err := os.Stat(base); err == nil && !st.IsDir() {
		return fallback
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fallback
	}
	dir := fallback
	for n := 2; n <= 1000; n++ {
		free, stop := isFreeDir(dir)
		if free {
			return dir
		}
		if stop {
			return fallback
		}
		dir = filepath.Join(base, fmt.Sprintf("%s-%d", name, n))
	}
	return fallback
}

func isFreeDir(dir string) (free bool, stop bool) {
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return true, false
	}
	if err != nil {
		return false, true
	}
	if !st.IsDir() || fsutil.IsLink(dir, st) {
		return false, false
	}
	f, err := os.Open(dir)
	if err != nil {
		return false, false
	}
	defer f.Close()
	_, err = f.Readdirnames(1)
	return errors.Is(err, io.EOF), false
}
