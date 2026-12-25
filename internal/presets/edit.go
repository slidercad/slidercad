package presets

import (
	"errors"
	"fmt"
	"strings"
)

// SetModelTags replaces the model-level tags in the target scope ("library" or "user")
// and returns the refreshed merged ModelSummary.
func SetModelTags(modelID, modelDir, scope string, tags []string) (ModelSummary, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	scope = strings.TrimSpace(scope)
	if scope != "library" && scope != "user" {
		return ModelSummary{}, fmt.Errorf("invalid tag scope %q (expected library or user)", scope)
	}

	var targetPath string
	if scope == "library" {
		targetPath = LibraryPresetPath(modelID, modelDir)
		if targetPath == "" {
			return ModelSummary{}, errors.New("the model's folder is unavailable")
		}
	} else {
		p, err := userPresetPath(modelID)
		if err != nil {
			return ModelSummary{}, err
		}
		targetPath = p
	}

	existing, err := readPresetFile(targetPath)
	if err != nil {
		return ModelSummary{}, err
	}
	existing.Tags = NormalizeTags(tags)
	if scope == "user" {
		existing.Model = strings.TrimSpace(modelID)
	}
	if err := writePresetFile(targetPath, existing); err != nil {
		return ModelSummary{}, err
	}

	var libFile, userFile PresetFile
	if scope == "library" {
		libFile = existing
		if upath, uerr := userPresetPath(modelID); uerr == nil {
			if f, rerr := readPresetFile(upath); rerr == nil {
				userFile = f
			}
		}
	} else {
		userFile = existing
		if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
			if f, rerr := readPresetFile(libPath); rerr == nil {
				libFile = f
			}
		}
	}
	return summarizeFiles(libFile, userFile, false), nil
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

	norm := NormalizeVerification(v)

	if key == "base" && scope == "user" {
		// The user's changes to the base preset carry their own verification.
		userPath, err := userPresetPath(modelID)
		if err != nil {
			return err
		}
		existing, err := readPresetFile(userPath)
		if err != nil {
			return err
		}
		if !existing.Base.hasLayer() {
			return ErrPresetNotFound
		}
		existing.Base.Verification = norm
		existing.Model = strings.TrimSpace(modelID)
		return writePresetFile(userPath, existing)
	}
	if key == "base" {
		targetPath := LibraryPresetPath(modelID, modelDir)
		if targetPath == "" {
			return errors.New("the model's folder is unavailable")
		}
		existing, err := readPresetFile(targetPath)
		if err != nil {
			return err
		}
		if existing.Base == nil {
			existing.Base = &BaseSection{}
		}
		existing.Base.Verification = norm
		if existing.Base.isEmpty() {
			existing.Base = nil
		}
		return writePresetFile(targetPath, existing)
	}

	var targetPath string
	if scope == "library" {
		targetPath = LibraryPresetPath(modelID, modelDir)
		if targetPath == "" {
			return errors.New("the model's folder is unavailable")
		}
	} else {
		p, err := userPresetPath(modelID)
		if err != nil {
			return err
		}
		targetPath = p
	}

	existing, err := readPresetFile(targetPath)
	if err != nil {
		return err
	}
	entry, ok := existing.Presets.Get(key)
	if !ok {
		return errors.New("preset not found in target scope")
	}
	entry.Verification = norm
	existing.Presets.Set(key, entry)
	if scope != "library" {
		existing.Model = strings.TrimSpace(modelID)
	}
	return writePresetFile(targetPath, existing)
}

// DowngradeBaseVerificationForFile resets the canonical "base" preset's verification status
// in the library preset file corresponding to pyPath (presets.json or <stem>.presets.json) to
// "unverified", keeping any print note.
func DowngradeBaseVerificationForFile(pyPath string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	path := LibraryPresetPathForScript(pyPath)
	if path == "" {
		return nil
	}
	file, err := readPresetFile(path)
	if err != nil {
		return err
	}
	if file.Base == nil {
		return nil
	}
	if v := NormalizeVerification(file.Base.Verification); v == nil || v.Status == StatusUnverified {
		return nil
	}
	file.Base.Verification = unverified(file.Base.Verification)
	return writePresetFile(path, file)
}

// Delete removes a preset key from either "library" or "user" storage.
func Delete(modelID, modelDir, key, scope string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "" || key == "base" {
		return errors.New("cannot delete canonical base preset")
	}

	var targetPath string
	if scope == "library" {
		targetPath = LibraryPresetPath(modelID, modelDir)
		if targetPath == "" {
			return errors.New("the model's folder is unavailable")
		}
	} else {
		p, err := userPresetPath(modelID)
		if err != nil {
			return err
		}
		targetPath = p
	}

	existing, err := readPresetFile(targetPath)
	if err != nil {
		return err
	}
	if !existing.Presets.Has(key) {
		return errors.New("preset not found in target scope")
	}
	existing.Presets.Delete(key)
	if scope != "library" {
		existing.Model = strings.TrimSpace(modelID)
	}
	if err := writePresetFile(targetPath, existing); err != nil {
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
	if oldKey == "base" {
		targetPath := LibraryPresetPath(modelID, modelDir)
		if targetPath == "" {
			return "", errors.New("the model's folder is unavailable")
		}
		existing, err := readPresetFile(targetPath)
		if err != nil {
			return "", err
		}
		if existing.Base == nil {
			existing.Base = &BaseSection{}
		}
		trimmedLabel := strings.TrimSpace(newLabel)
		if strings.EqualFold(trimmedLabel, defaultBaseLabel) {
			trimmedLabel = ""
		}
		existing.Base.Label = trimmedLabel
		existing.Base.Description = strings.TrimSpace(newDescription)
		if tags != nil {
			existing.Base.Tags = NormalizeTags(*tags)
		}
		if existing.Base.isEmpty() {
			existing.Base = nil
		}
		if err := writePresetFile(targetPath, existing); err != nil {
			return "", err
		}
		return "base", nil
	}
	trimmedLabel := strings.TrimSpace(newLabel)
	if trimmedLabel == "" {
		return "", errors.New("preset name is required")
	}

	var targetPath string
	if scope == "library" {
		targetPath = LibraryPresetPath(modelID, modelDir)
		if targetPath == "" {
			return "", errors.New("the model's folder is unavailable")
		}
	} else {
		p, err := userPresetPath(modelID)
		if err != nil {
			return "", err
		}
		targetPath = p
	}

	existing, err := readPresetFile(targetPath)
	if err != nil {
		return "", err
	}
	entry, ok := existing.Presets.Get(oldKey)
	if !ok {
		return "", errors.New("preset not found in target scope")
	}

	newKey := oldKey
	if !strings.EqualFold(strings.TrimSpace(entry.Label), trimmedLabel) {
		newKey = Slugify(trimmedLabel)
	}
	for k, e := range existing.Presets.All() {
		if k == oldKey || k == "base" {
			continue
		}
		if k == newKey || strings.EqualFold(strings.TrimSpace(e.Label), trimmedLabel) {
			return "", ErrPresetExists
		}
	}
	// A library preset's user layer moves with it, so the new key must be free there too.
	var userFile PresetFile
	userPath, userPathErr := userPresetPath(modelID)
	movesLayer := false
	if scope == "library" && userPathErr == nil {
		if f, rerr := readPresetFile(userPath); rerr == nil {
			userFile = f
			if newKey != oldKey && userFile.Presets.Has(newKey) {
				return "", ErrPresetExists
			}
			movesLayer = newKey != oldKey && userFile.Presets.Has(oldKey)
		}
	}
	// A user preset under a library preset's key would become a layer on it.
	if scope != "library" {
		if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
			if f, rerr := readPresetFile(libPath); rerr == nil && (f.Presets.Has(newKey) || f.Presets.Has(oldKey)) {
				return "", ErrPresetExists
			}
		}
	}
	entry.Label = trimmedLabel
	entry.Description = strings.TrimSpace(newDescription)
	if tags != nil {
		entry.Tags = NormalizeTags(*tags)
	}
	existing.Presets.Rename(oldKey, newKey)
	existing.Presets.Set(newKey, entry)
	if scope != "library" {
		existing.Model = strings.TrimSpace(modelID)
	}

	if err := writePresetFile(targetPath, existing); err != nil {
		return "", err
	}
	if movesLayer {
		userFile.Presets.Rename(oldKey, newKey)
		userFile.Model = strings.TrimSpace(modelID)
		if err := writePresetFile(userPath, userFile); err != nil {
			return "", err
		}
	}
	repointPinsLocked(modelID, modelDir, scope, oldKey, newKey)
	prunePinsLocked(modelID, modelDir, scope)
	return newKey, nil
}
