package presets

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// MoveUserPresets migrates a model's user-scope preset file when its canonical model ID changes.
func MoveUserPresets(oldModelID, newModelID string) error {
	oldID := strings.TrimSpace(oldModelID)
	newID := strings.TrimSpace(newModelID)
	if oldID == "" || newID == "" || oldID == newID {
		return nil
	}
	oldPath, err := userPresetPath(oldID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(oldPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	newPath, err := userPresetPath(newID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(newPath); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		return err
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return err
	}
	// Keep provenance in step with the move, so a later reconciliation pass does not see
	// this file as stranded by a model ID that no longer exists.
	file, err := readPresetFile(newPath)
	if err != nil {
		return nil
	}
	if strings.TrimSpace(file.Model) == newID {
		return nil
	}
	file.Model = newID
	return writePresetFile(newPath, file)
}

// ReconcileResult reports what a reconciliation pass changed.
type ReconcileResult struct {
	// Adopted maps a model's current ID to the ID its preset file previously recorded.
	Adopted map[string]string
	// Ambiguous lists recorded IDs that matched more than one candidate and were left alone.
	Ambiguous []string
}

// ReconcileUserPresets re-attaches user-scope preset files whose model has moved on disk.
// A file is orphaned when the model ID it records is no longer discovered; it is adopted by a
// discovered model in the same library with the same file stem and no user presets of its own.
// Only an unambiguous match is adopted, and no file holding presets is ever deleted: a stranded
// file is recoverable, so the pass errs towards leaving it in place.
func ReconcileUserPresets(knownModelIDs []string) (ReconcileResult, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	res := ReconcileResult{Adopted: map[string]string{}}
	known := make(map[string]bool, len(knownModelIDs))
	for _, id := range knownModelIDs {
		known[strings.TrimSpace(id)] = true
	}
	orphans, err := findOrphans(known)
	if err != nil || len(orphans) == 0 {
		return res, err
	}

	// Only discovered models that hold no user presets of their own can adopt an orphan.
	var free []string
	for _, id := range knownModelIDs {
		if id = strings.TrimSpace(id); id != "" && !hasUserFile(id) {
			free = append(free, id)
		}
	}
	for _, o := range orphans {
		matches := adoptersOf(o.modelID, free)
		if len(matches) > 1 {
			res.Ambiguous = append(res.Ambiguous, o.modelID)
			continue
		}
		if len(matches) == 0 || !adopt(o, matches[0]) {
			continue
		}
		res.Adopted[matches[0]] = o.modelID
		free = slices.DeleteFunc(free, func(id string) bool { return id == matches[0] })
	}
	return res, nil
}

// orphan is a user-scope preset file whose recorded model is no longer discovered.
type orphan struct {
	path    string
	modelID string
}

func findOrphans(known map[string]bool) ([]orphan, error) {
	root, err := UserRoot()
	if err != nil {
		return nil, err
	}
	libDirs, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read user preset root %s: %w", root, err)
	}

	var orphans []orphan
	for _, libDir := range libDirs {
		if !libDir.IsDir() {
			continue
		}
		dir := filepath.Join(root, libDir.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			log.Printf("presets: skipping %s: %v", dir, err)
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
				continue
			}
			path := filepath.Join(dir, f.Name())
			file, err := readPresetFile(path)
			if err != nil || file.isEmpty() {
				continue
			}
			// A file written before provenance was recorded has no model to match on.
			if recorded := strings.TrimSpace(file.Model); recorded != "" && !known[recorded] {
				orphans = append(orphans, orphan{path: path, modelID: recorded})
			}
		}
	}
	return orphans, nil
}

// hasUserFile reports whether a model has a user-scope preset file, or can have none.
func hasUserFile(modelID string) bool {
	path, err := userPresetPath(modelID)
	if err != nil {
		return true
	}
	_, err = os.Stat(path)
	return err == nil
}

// adoptersOf returns the models among free that a lost model may have become: those in the same
// library with the same file stem.
func adoptersOf(lostID string, free []string) []string {
	lib, _ := splitModelID(lostID)
	stem := extractModelStem(lostID)
	if stem == "" {
		return nil
	}
	var matches []string
	for _, id := range free {
		if idLib, _ := splitModelID(id); idLib == lib && extractModelStem(id) == stem {
			matches = append(matches, id)
		}
	}
	return matches
}

// adopt moves an orphan to the model newID, and reports whether that model now has its presets.
func adopt(o orphan, newID string) bool {
	newPath, err := userPresetPath(newID)
	if err != nil {
		return false
	}
	file, err := readPresetFile(o.path)
	if err != nil {
		return false
	}
	file.Model = newID
	if err := writePresetFile(newPath, file); err != nil {
		log.Printf("presets: adopting %s as %s: %v", o.path, newID, err)
		return false
	}
	if err := os.Remove(o.path); err != nil && !os.IsNotExist(err) {
		// The adopted copy is already in place, so leaving the original costs nothing.
		log.Printf("presets: could not remove adopted file %s: %v", o.path, err)
	}
	return true
}
