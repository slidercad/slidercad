package presets

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"iter"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// LinkUsage identifies one preset field linked to a variable.
type LinkUsage struct {
	ModelID     string
	PresetKey   string
	PresetLabel string
	FieldPath   string
	Scope       string // "user" or "library"
}

var skipWalkDirs = map[string]bool{
	".git":          true,
	".venv":         true,
	"venv":          true,
	"__pycache__":   true,
	"node_modules":  true,
	".mypy_cache":   true,
	".pytest_cache": true,
	".ruff_cache":   true,
	"build":         true,
	"dist":          true,
}

var skipRootOnlyDirs = map[string]bool{
	"exports": true,
	"tests":   true,
	"test":    true,
}

func isLibraryPresetFile(name string) bool {
	if name == "presets.json" {
		return true
	}
	return strings.HasSuffix(name, ".presets.json") && len(name) > len(".presets.json") && !strings.HasPrefix(name, ".")
}

func modelIDFromLibraryPreset(libID, libRoot, filePath string) string {
	dir := filepath.Dir(filePath)
	relDir, err := filepath.Rel(libRoot, dir)
	if err != nil {
		return ""
	}
	relDir = filepath.ToSlash(relDir)
	if relDir == "." {
		relDir = ""
	}
	base := filepath.Base(filePath)
	if base == "presets.json" {
		if relDir == "" {
			return ""
		}
		return libID + "/" + relDir
	}
	stem := strings.TrimSuffix(base, ".presets.json")
	if stem == "" {
		return ""
	}
	if relDir == "" {
		return libID + "/" + stem
	}
	return libID + "/" + path.Join(relDir, stem)
}

func walkLibraryPresetFiles(libRoot string, visit func(filePath string)) error {
	if strings.TrimSpace(libRoot) == "" {
		return nil
	}
	cleanRoot := filepath.Clean(libRoot)
	return filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == cleanRoot {
				return nil
			}
			name := d.Name()
			if skipWalkDirs[name] || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			if filepath.Dir(p) == cleanRoot && skipRootOnlyDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if isLibraryPresetFile(d.Name()) {
			visit(p)
		}
		return nil
	})
}

func walkUserPresetFiles(libID string, visit func(filePath string)) error {
	root, err := UserRoot()
	if err != nil {
		return err
	}
	libDirs, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, libDir := range libDirs {
		if !libDir.IsDir() || (libID != "" && libDir.Name() != sanitizeSlugForFilename(libID, "_default")) {
			continue
		}
		dir := filepath.Join(root, libDir.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			visit(filepath.Join(dir, entry.Name()))
		}
	}
	return nil
}

// LinkFile is a private copy for planning edits before changing any files.
// Its digest guards the interval spent loading schemas and resolving presets.
type LinkFile struct {
	ModelID, Scope, Path string
	Digest               [32]byte
	file                 PresetFile
	changed              bool
}

type LinkFiles []*LinkFile

// LinkIssue is a presets file that could not be read, or with no Path a folder that could not be
// listed. ModelID is empty for a user file, as only its contents name the model.
type LinkIssue struct {
	ModelID, Path string
	Err           error
}

// Name is what to call the model of a user file: the readable part of the file's name.
func (i LinkIssue) Name() string {
	if i.ModelID != "" {
		return ""
	}
	name, _, _ := strings.Cut(filepath.Base(i.Path), "--")
	return name
}

// ScanLinks reads library files under roots and user files for userLibrary
// (empty means all). Report each unreadable file separately from usable ones.
func ScanLinks(roots map[string]string, userLibrary string) (LinkFiles, []LinkIssue) {
	storeMu.Lock()
	defer storeMu.Unlock()
	var files LinkFiles
	var problems []LinkIssue
	read := func(path, id, scope string) {
		raw, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, LinkIssue{id, path, err})
			return
		}
		file, err := parsePresetFile(path, raw)
		if err != nil {
			problems = append(problems, LinkIssue{id, path, err})
			return
		}
		if scope == "user" {
			id = strings.TrimSpace(file.Model)
			if file.DeletedAt != "" || (userLibrary != "" && !strings.HasPrefix(id, userLibrary+"/")) {
				return
			}
		}
		if id != "" {
			files = append(files, &LinkFile{ModelID: id, Scope: scope, Path: path, Digest: sha256.Sum256(raw), file: file})
		}
	}
	if err := walkUserPresetFiles(userLibrary, func(path string) { read(path, "", "user") }); err != nil {
		problems = append(problems, LinkIssue{Err: err})
	}
	for _, id := range slices.Sorted(maps.Keys(roots)) {
		root := roots[id]
		if err := walkLibraryPresetFiles(root, func(path string) { read(path, modelIDFromLibraryPreset(id, root, path), "library") }); err != nil {
			problems = append(problems, LinkIssue{Err: err})
		}
	}
	return files, problems
}

func (f *LinkFile) Entries() iter.Seq2[string, PresetEntry] {
	return func(yield func(string, PresetEntry) bool) {
		if b := f.file.Base; b != nil && !yield("base", PresetEntry(*b)) {
			return
		}
		for key, entry := range f.file.Presets.All() {
			if key != "base" && !yield(key, entry) {
				return
			}
		}
	}
}

func (files LinkFiles) Usages() map[string][]LinkUsage {
	labels := map[[2]string]string{}
	for _, f := range files {
		if f.Scope == "library" {
			for key, e := range f.Entries() {
				labels[[2]string{f.ModelID, key}] = strings.TrimSpace(e.Label)
			}
		}
	}
	out := map[string][]LinkUsage{}
	for _, f := range files {
		for key, e := range f.Entries() {
			label := cmp.Or(strings.TrimSpace(e.Label), labels[[2]string{f.ModelID, key}])
			if key == "base" {
				label = cmp.Or(label, defaultBaseLabel)
			}
			for path, name := range normalizeLinks(e.Links) {
				out[name] = append(out[name], LinkUsage{ModelID: f.ModelID, PresetKey: key, PresetLabel: cmp.Or(label, key), FieldPath: path, Scope: f.Scope})
			}
		}
	}
	return out
}

func (f *LinkFile) set(key string, e PresetEntry) {
	if key == "base" {
		b := BaseSection(e)
		if f.Scope == "library" {
			b.Params, b.ComponentPresets = nil, nil
		}
		f.file.Base = &b
	} else {
		f.file.Presets.Set(key, e)
	}
	f.changed = true
}

// Rewrite renames links in this file only. An empty target bakes the
// number, except for a library Base whose literal belongs in source.
func (f *LinkFile) Rewrite(name, target string, value float64) {
	for key, e := range f.Entries() {
		for path, link := range e.Links {
			if strings.TrimSpace(link) != name {
				continue
			}
			if target != "" {
				e.Links[path] = target
			} else {
				delete(e.Links, path)
				if f.Scope != "library" || key != "base" {
					if e.Params == nil {
						e.Params = map[string]any{}
					}
					setParamPath(e.Params, path, value)
				}
			}
			f.set(key, e)
		}
	}
}

func (f *LinkFile) ResetVerification(key string) bool {
	if f == nil {
		return false
	}
	for k, e := range f.Entries() {
		if k != key {
			continue
		}
		v := NormalizeVerification(e.Verification)
		if v == nil || v.Status == StatusUnverified {
			return false
		}
		e.Verification = unverified(v)
		f.set(key, e)
		return true
	}
	return false
}

// Changed reports whether applying the plan would write this file.
func (f *LinkFile) Changed() bool { return f.changed }

func (files LinkFiles) Apply(undo *fsutil.Rollback) error {
	storeMu.Lock()
	defer storeMu.Unlock()
	for _, f := range files {
		if !f.changed {
			continue
		}
		raw, err := os.ReadFile(f.Path)
		if err != nil {
			return err
		}
		if sha256.Sum256(raw) != f.Digest {
			return fmt.Errorf("%s changed while planning", f.Path)
		}
		if err := undo.Capture(f.Path); err != nil {
			return err
		}
		if err := writePresetFile(f.Path, f.file); err != nil {
			return err
		}
	}
	return nil
}

// Uses reports whether the file names a variable, optionally in Base alone.
func (f *LinkFile) Uses(name string, baseOnly bool) bool {
	if f == nil {
		return false
	}
	for key, entry := range f.Entries() {
		if baseOnly && key != "base" {
			break
		}
		for _, link := range entry.Links {
			if strings.TrimSpace(link) == name {
				return true
			}
		}
	}
	return false
}

// LinkedDefaults returns the direct Base fields whose Python literals follow
// name. Sending a nested value to update-defaults would switch on a disabled
// group, so return those paths separately for the preview.
func (f *LinkFile) LinkedDefaults(name string, value float64, defaults map[string]any) (map[string]any, []string) {
	if f == nil || f.file.Base == nil {
		return nil, nil
	}
	params := map[string]any{}
	var skipped []string
	for path, link := range normalizeLinks(f.file.Base.Links) {
		if link != name {
			continue
		}
		if dot := strings.LastIndexByte(path, '.'); dot >= 0 && mapAtPath(defaults, path[:dot]) == nil {
			skipped = append(skipped, path)
			continue
		}
		setParamPath(params, path, value)
	}
	slices.Sort(skipped)
	return params, skipped
}
