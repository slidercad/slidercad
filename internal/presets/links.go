package presets

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log"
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
	FilePath    string
	ReadOnly    bool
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

func walkLibraryPresetFiles(libRoot string, visit func(filePath string)) {
	if strings.TrimSpace(libRoot) == "" {
		return
	}
	cleanRoot := filepath.Clean(libRoot)
	_ = filepath.WalkDir(cleanRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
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

func walkUserPresetFiles(visit func(filePath string)) error {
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
		if !libDir.IsDir() {
			continue
		}
		dir := filepath.Join(root, libDir.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			log.Printf("presets: skipping %s: %v", dir, err)
			continue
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

// FindVariableUsages scans all user preset files (skipping deleted models) and all configured
// library preset files, returning every linked field grouped by variable name.
func FindVariableUsages(libraryRoots map[string]string, readOnlyLibs map[string]bool) (map[string][]LinkUsage, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	usages := map[string][]LinkUsage{}
	// Record library preset labels while scanning libraries so user layers without a custom label
	// inherit the library preset's label.
	libLabels := map[string]map[string]string{}

	for _, libID := range slices.Sorted(maps.Keys(libraryRoots)) {
		root := libraryRoots[libID]
		ro := readOnlyLibs[libID]
		walkLibraryPresetFiles(root, func(filePath string) {
			file, err := readPresetFile(filePath)
			if err != nil {
				return
			}
			modelID := modelIDFromLibraryPreset(libID, root, filePath)
			if modelID == "" {
				return
			}
			labels := map[string]string{}
			if file.Base != nil {
				if lbl := strings.TrimSpace(file.Base.Label); lbl != "" {
					labels["base"] = lbl
				}
				for _, fieldPath := range slices.Sorted(maps.Keys(file.Base.Links)) {
					varName := strings.TrimSpace(file.Base.Links[fieldPath])
					fp := strings.TrimSpace(fieldPath)
					if fp == "" || varName == "" {
						continue
					}
					usages[varName] = append(usages[varName], LinkUsage{
						ModelID:     modelID,
						PresetKey:   "base",
						PresetLabel: cmp.Or(labels["base"], defaultBaseLabel),
						FieldPath:   fp,
						Scope:       "library",
						FilePath:    filePath,
						ReadOnly:    ro,
					})
				}
			}
			for key, entry := range file.Presets.All() {
				if key == "base" {
					continue
				}
				lbl := cmp.Or(strings.TrimSpace(entry.Label), key)
				labels[key] = lbl
				for _, fieldPath := range slices.Sorted(maps.Keys(entry.Links)) {
					varName := strings.TrimSpace(entry.Links[fieldPath])
					fp := strings.TrimSpace(fieldPath)
					if fp == "" || varName == "" {
						continue
					}
					usages[varName] = append(usages[varName], LinkUsage{
						ModelID:     modelID,
						PresetKey:   key,
						PresetLabel: lbl,
						FieldPath:   fp,
						Scope:       "library",
						FilePath:    filePath,
						ReadOnly:    ro,
					})
				}
			}
			if len(labels) > 0 {
				libLabels[modelID] = labels
			}
		})
	}

	err := walkUserPresetFiles(func(filePath string) {
		file, err := readPresetFile(filePath)
		if err != nil || strings.TrimSpace(file.DeletedAt) != "" {
			return
		}
		modelID := strings.TrimSpace(file.Model)
		labels := libLabels[modelID]
		if file.Base != nil {
			baseLabel := cmp.Or(labels["base"], defaultBaseLabel)
			for _, fieldPath := range slices.Sorted(maps.Keys(file.Base.Links)) {
				varName := strings.TrimSpace(file.Base.Links[fieldPath])
				fp := strings.TrimSpace(fieldPath)
				if fp == "" || varName == "" {
					continue
				}
				usages[varName] = append(usages[varName], LinkUsage{
					ModelID:     modelID,
					PresetKey:   "base",
					PresetLabel: baseLabel,
					FieldPath:   fp,
					Scope:       "user",
					FilePath:    filePath,
				})
			}
		}
		for key, entry := range file.Presets.All() {
			if key == "base" {
				continue
			}
			lbl := cmp.Or(strings.TrimSpace(entry.Label), labels[key], key)
			for _, fieldPath := range slices.Sorted(maps.Keys(entry.Links)) {
				varName := strings.TrimSpace(entry.Links[fieldPath])
				fp := strings.TrimSpace(fieldPath)
				if fp == "" || varName == "" {
					continue
				}
				usages[varName] = append(usages[varName], LinkUsage{
					ModelID:     modelID,
					PresetKey:   key,
					PresetLabel: lbl,
					FieldPath:   fp,
					Scope:       "user",
					FilePath:    filePath,
				})
			}
		}
	})
	return usages, err
}

func rewriteWritablePresetFiles(writableLibRoots []string, mutate func(file *PresetFile) bool) error {
	type pendingWrite struct {
		path     string
		file     PresetFile
		original []byte
		perm     os.FileMode
	}
	var (
		pending []pendingWrite
		errs    []error
	)
	inspect := func(filePath string) {
		file, err := readPresetFile(filePath)
		if err != nil {
			errs = append(errs, err)
			return
		}
		if mutate(&file) {
			original, err := os.ReadFile(filePath)
			if err != nil {
				errs = append(errs, err)
				return
			}
			perm := os.FileMode(0o644)
			if info, statErr := os.Stat(filePath); statErr == nil && info.Mode().Perm() != 0 {
				perm = info.Mode().Perm()
			}
			pending = append(pending, pendingWrite{
				path:     filePath,
				file:     file,
				original: original,
				perm:     perm,
			})
		}
	}
	if err := walkUserPresetFiles(inspect); err != nil {
		errs = append(errs, err)
	}
	for _, root := range writableLibRoots {
		walkLibraryPresetFiles(root, inspect)
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	var written []pendingWrite
	for _, item := range pending {
		if err := writePresetFile(item.path, item.file); err != nil {
			rollbackErrs := []error{err}
			for i := len(written) - 1; i >= 0; i-- {
				prev := written[i]
				if rbErr := fsutil.WriteFileAtomic(prev.path, prev.original, prev.perm); rbErr != nil {
					rollbackErrs = append(rollbackErrs, fmt.Errorf("rollback %s: %w", prev.path, rbErr))
				}
			}
			return errors.Join(rollbackErrs...)
		}
		written = append(written, item)
	}
	return nil
}

// RenameVariableLinks updates every link referencing oldName to newName across all writable preset
// files (all user preset files and all preset files under writableLibRoots).
func RenameVariableLinks(oldName, newName string, writableLibRoots []string) error {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" || oldName == newName {
		return nil
	}
	storeMu.Lock()
	defer storeMu.Unlock()

	renameInLinks := func(links map[string]string) bool {
		changed := false
		for k, v := range links {
			if strings.TrimSpace(v) == oldName {
				links[k] = newName
				changed = true
			}
		}
		return changed
	}

	return rewriteWritablePresetFiles(writableLibRoots, func(file *PresetFile) bool {
		changed := false
		if file.Base != nil && renameInLinks(file.Base.Links) {
			changed = true
		}
		for key, entry := range file.Presets.All() {
			if renameInLinks(entry.Links) {
				file.Presets.Set(key, entry)
				changed = true
			}
		}
		return changed
	})
}

// BakeDeletedVariableLinks replaces every link referencing varName with value in params across all
// writable preset files, removing the link so presets keep working after varName is deleted.
func BakeDeletedVariableLinks(varName string, value float64, writableLibRoots []string) error {
	varName = strings.TrimSpace(varName)
	if varName == "" {
		return nil
	}
	storeMu.Lock()
	defer storeMu.Unlock()

	bakeIn := func(links *map[string]string, params *map[string]any) bool {
		if len(*links) == 0 {
			return false
		}
		var matched []string
		for fieldPath, target := range *links {
			if strings.TrimSpace(target) == varName {
				matched = append(matched, fieldPath)
			}
		}
		if len(matched) == 0 {
			return false
		}
		slices.Sort(matched)
		if *params == nil {
			*params = map[string]any{}
		}
		for _, fieldPath := range matched {
			delete(*links, fieldPath)
			if fp := strings.TrimSpace(fieldPath); fp != "" {
				setParamPath(*params, fp, value)
			}
		}
		if len(*links) == 0 {
			*links = nil
		}
		return true
	}

	return rewriteWritablePresetFiles(writableLibRoots, func(file *PresetFile) bool {
		changed := false
		if file.Base != nil && bakeIn(&file.Base.Links, &file.Base.Params) {
			changed = true
		}
		for key, entry := range file.Presets.All() {
			if bakeIn(&entry.Links, &entry.Params) {
				file.Presets.Set(key, entry)
				changed = true
			}
		}
		return changed
	})
}
