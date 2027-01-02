package presets

import (
	"errors"
	"fmt"
	"strings"
)

var errNotInScope = errors.New("preset not found in target scope")

// SetModelTags replaces the model-level tags in the target scope ("library" or "user")
// and returns the refreshed merged ModelSummary.
func SetModelTags(modelID, modelDir, scope string, tags []string) (ModelSummary, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	scope = strings.TrimSpace(scope)
	if scope != "library" && scope != "user" {
		return ModelSummary{}, fmt.Errorf("invalid tag scope %q (expected library or user)", scope)
	}
	file, err := openScope(modelID, modelDir, scope)
	if err != nil {
		return ModelSummary{}, err
	}
	file.Tags = NormalizeTags(tags)
	if err := file.save(); err != nil {
		return ModelSummary{}, err
	}
	return loadModelSummaryLocked(modelID, modelDir, false), nil
}

// SetVerification updates verification metadata for a preset in its owning scope.
// For the canonical "base" preset, verification is stored in the top-level "base"
// section of the library preset file and removed when cleared; in "user" scope it is
// the verification of the user's changes to the base preset.
func SetVerification(modelID, modelDir, key, scope string, v *Verification) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("preset key is required")
	}
	if key == "base" && scope != "user" {
		scope = "library"
	}
	file, err := openScope(modelID, modelDir, scope)
	if err != nil {
		return err
	}

	if key == "base" {
		if scope == "user" && !file.Base.hasLayer() {
			return ErrPresetNotFound
		}
		if file.Base == nil {
			file.Base = &BaseSection{}
		}
		file.Base.Verification = NormalizeVerification(v)
		return file.save()
	}

	entry, ok := file.Presets.Get(key)
	if !ok {
		return errNotInScope
	}
	entry.Verification = NormalizeVerification(v)
	file.Presets.Set(key, entry)
	return file.save()
}

// DowngradeBaseVerificationForFile resets the canonical "base" preset's verification status
// in the library preset file corresponding to pyPath (presets.json or <stem>.presets.json) to
// "unverified", keeping any print note. It reports whether there was one to reset.
func DowngradeBaseVerificationForFile(pyPath string) (bool, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	path := LibraryPresetPathForScript(pyPath)
	if path == "" {
		return false, nil
	}
	file, err := readPresetFile(path)
	if err != nil {
		return false, err
	}
	if file.Base == nil || !file.Base.Verification.isTested() {
		return false, nil
	}
	file.Base.Verification = unverified(file.Base.Verification)
	if err := writePresetFile(path, file); err != nil {
		return false, err
	}
	return true, nil
}

// Delete removes a preset key from either "library" or "user" storage.
func Delete(modelID, modelDir, key, scope string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "" || key == "base" {
		return errors.New("cannot delete canonical base preset")
	}
	file, err := openScope(modelID, modelDir, scope)
	if err != nil {
		return err
	}
	if !file.Presets.Has(key) {
		return errNotInScope
	}
	file.Presets.Delete(key)
	if err := file.save(); err != nil {
		return err
	}
	if scope == "library" {
		// The user's layer on the deleted preset has nothing left to sit on.
		if err := dropUserLayerLocked(modelID, key); err != nil {
			return err
		}
	}
	prunePinsLocked(modelID, modelDir, scope)
	return nil
}

// Rename updates a preset's label (and optional description and tags) within its scope,
// migrating its JSON key to the slugified new label while preserving its params.
func Rename(modelID, modelDir, oldKey, scope, newLabel, newDescription string, tags *[]string) (string, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	oldKey = strings.TrimSpace(oldKey)
	if oldKey == "" {
		return "", errors.New("preset key is required")
	}
	label := strings.TrimSpace(newLabel)
	description := strings.TrimSpace(newDescription)
	if oldKey == "base" {
		if err := renameBaseLocked(modelID, modelDir, label, description, tags); err != nil {
			return "", err
		}
		return "base", nil
	}
	if label == "" {
		return "", errors.New("preset name is required")
	}

	file, err := openScope(modelID, modelDir, scope)
	if err != nil {
		return "", err
	}
	entry, ok := file.Presets.Get(oldKey)
	if !ok {
		return "", errNotInScope
	}

	newKey := oldKey
	if !strings.EqualFold(strings.TrimSpace(entry.Label), label) {
		newKey = Slugify(label)
	}
	if nameTaken(file.Presets, newKey, label, oldKey) {
		return "", ErrPresetExists
	}
	if scope == "library" {
		// The user's layer moves with the library preset, so the new key must be free there too.
		if userFile, _ := readUserFile(modelID); newKey != oldKey && userFile.Presets.Has(newKey) {
			return "", ErrPresetExists
		}
	} else {
		// A user preset under a library preset's key would become a layer on it.
		if libFile, _ := readLibraryFile(modelID, modelDir); libFile.Presets.Has(newKey) || libFile.Presets.Has(oldKey) {
			return "", ErrPresetExists
		}
	}

	entry.Label = label
	entry.Description = description
	if tags != nil {
		entry.Tags = NormalizeTags(*tags)
	}
	file.Presets.Rename(oldKey, newKey)
	file.Presets.Set(newKey, entry)
	if err := file.save(); err != nil {
		return "", err
	}
	if scope == "library" {
		if err := moveUserLayerLocked(modelID, oldKey, newKey); err != nil {
			return "", err
		}
	}
	repointPinsLocked(modelID, modelDir, scope, oldKey, newKey)
	prunePinsLocked(modelID, modelDir, scope)
	return newKey, nil
}

// renameBaseLocked changes the name, description and tags of the base preset, which the library's
// preset file holds whatever the scope.
func renameBaseLocked(modelID, modelDir, label, description string, tags *[]string) error {
	file, err := openLibraryFile(modelID, modelDir)
	if err != nil {
		return err
	}
	if file.Base == nil {
		file.Base = &BaseSection{}
	}
	if strings.EqualFold(label, defaultBaseLabel) {
		label = ""
	}
	file.Base.Label = label
	file.Base.Description = description
	if tags != nil {
		file.Base.Tags = NormalizeTags(*tags)
	}
	return file.save()
}

// nameTaken reports whether a preset other than the one under except has key, or label in any case.
func nameTaken(entries PresetEntries, key, label, except string) bool {
	for k, e := range entries.All() {
		if k == "base" || k == except {
			continue
		}
		if k == key || strings.EqualFold(strings.TrimSpace(e.Label), label) {
			return true
		}
	}
	return false
}
