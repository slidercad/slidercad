package presets

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// deletedPresetRetention is how long a deleted model's user presets are kept.
const deletedPresetRetention = 90 * 24 * time.Hour

// nowFunc is the clock, which tests replace.
var nowFunc = time.Now

// MoveUserPresets migrates a model's user-scope preset file when its canonical model ID changes.
// It leaves alone presets the new ID already has, unless they are those of a deleted model.
func MoveUserPresets(oldModelID, newModelID string) error {
	oldID := strings.TrimSpace(oldModelID)
	newID := strings.TrimSpace(newModelID)
	if oldID == "" || newID == "" || oldID == newID {
		return nil
	}
	storeMu.Lock()
	defer storeMu.Unlock()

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
		existing, err := readPresetFile(newPath)
		if err != nil || strings.TrimSpace(existing.DeletedAt) == "" {
			return nil
		}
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
	if strings.TrimSpace(file.Model) == newID && file.DeletedAt == "" {
		return nil
	}
	file.Model, file.DeletedAt = newID, ""
	return writePresetFile(newPath, file)
}

// MarkUserPresetsDeleted records that SliderCAD deleted these models, so that their user presets
// are not taken for those of a model that moved.
func MarkUserPresetsDeleted(modelIDs []string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	var errs []error
	for _, id := range modelIDs {
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		path, err := userPresetPath(id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		file, err := readPresetFile(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if file.isEmpty() {
			continue
		}
		file.Model = id
		file.DeletedAt = nowFunc().UTC().Format(time.RFC3339)
		if err := writePresetFile(path, file); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ReconcileResult reports what a reconciliation pass changed.
type ReconcileResult struct {
	// Adopted maps a model's current ID to the ID its preset file previously recorded.
	Adopted map[string]string
	// Ambiguous lists recorded IDs that matched more than one candidate and were left alone.
	Ambiguous []string
	// Restored lists the deleted models that are back under the same ID, with their presets.
	Restored []string
	// Pruned lists the deleted models whose presets were removed for good.
	Pruned []string
}

// ReconcileUserPresets re-attaches user-scope preset files whose model has moved on disk.
// A file is orphaned when the model ID it records is no longer discovered; it is adopted by a
// discovered model in the same library with the same file stem and no user presets of its own.
// Only an unambiguous match is adopted: a stranded file is recoverable, so the pass errs towards
// leaving it in place.
//
// The presets of a model that SliderCAD deleted (see MarkUserPresetsDeleted) are never adopted.
// They come back with a model of exactly the same ID, and are removed after deletedPresetRetention.
func ReconcileUserPresets(knownModelIDs []string) (ReconcileResult, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	res := ReconcileResult{Adopted: map[string]string{}}
	known := make(map[string]bool, len(knownModelIDs))
	for _, id := range knownModelIDs {
		known[strings.TrimSpace(id)] = true
	}
	orphans, err := findOrphans(known, &res)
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

// findOrphans lists the files left behind by a model that moved, and settles those of deleted
// models on the way, which it reports in res.
func findOrphans(known map[string]bool, res *ReconcileResult) ([]orphan, error) {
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
			recorded := strings.TrimSpace(file.Model)
			if strings.TrimSpace(file.DeletedAt) != "" {
				settleDeleted(path, file, known[recorded], res)
				continue
			}
			// A file written before provenance was recorded has no model to match on.
			if recorded != "" && !known[recorded] {
				orphans = append(orphans, orphan{path: path, modelID: recorded})
			}
		}
	}
	return orphans, nil
}

// settleDeleted brings back the presets of a deleted model that is there again, and removes those
// kept for long enough.
func settleDeleted(path string, file PresetFile, isBack bool, res *ReconcileResult) {
	name := strings.TrimSpace(file.Model)
	if name == "" {
		name = filepath.Base(path)
	}
	if isBack {
		file.DeletedAt = ""
		if err := writePresetFile(path, file); err != nil {
			log.Printf("presets: restoring %s: %v", path, err)
			return
		}
		res.Restored = append(res.Restored, name)
		return
	}
	deletedAt, err := time.Parse(time.RFC3339, strings.TrimSpace(file.DeletedAt))
	if err != nil || nowFunc().Sub(deletedAt) < deletedPresetRetention {
		return
	}
	if err := os.Remove(path); err != nil {
		log.Printf("presets: could not remove %s: %v", path, err)
		return
	}
	res.Pruned = append(res.Pruned, name)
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
