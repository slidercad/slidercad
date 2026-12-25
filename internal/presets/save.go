package presets

import (
	"errors"
	"strings"
)

// ErrPresetExists is returned when a new preset would take the name or key of one that exists.
var ErrPresetExists = errors.New("a preset with that name already exists")

// ErrPresetNotFound is returned when the preset to change is not in the scope given.
var ErrPresetNotFound = errors.New("preset not found")

// CreateOptions describes a new preset.
type CreateOptions struct {
	Label       string
	Description string
	Scope       string
	Tags        []string
	Values      Values
}

// Create adds a preset to the library file ("library") or the user-scope file ("user") and
// returns its key. A name or key already used in either scope returns ErrPresetExists: changing
// an existing preset is Update's job.
func Create(modelID, modelDir string, opts CreateOptions) (string, error) {
	storeMu.Lock()
	defer storeMu.Unlock()

	label := strings.TrimSpace(opts.Label)
	if label == "" {
		return "", errors.New("preset name is required")
	}
	key := Slugify(label)
	libFile, err := readLibraryFile(modelID, modelDir)
	if err != nil {
		return "", err
	}
	userFile, err := readUserFile(modelID)
	if err != nil {
		return "", err
	}
	if nameTaken(libFile.Presets, key, label, "") || nameTaken(userFile.Presets, key, label, "") {
		return "", ErrPresetExists
	}

	file, err := openScope(modelID, modelDir, opts.Scope)
	if err != nil {
		return "", err
	}
	compPresets, params := opts.Values.stored()
	file.Presets.Set(key, PresetEntry{
		Label:            label,
		Description:      strings.TrimSpace(opts.Description),
		Tags:             NormalizeTags(opts.Tags),
		ComponentPresets: compPresets,
		Params:           params,
	})
	return key, file.save()
}

// LayerBelow returns the library preset a user-scope Update of key sits on, without the user's
// current changes, or nil when the user's values are measured against the model's defaults:
// for the base preset, and for a preset of the user's own.
func LayerBelow(list []Preset, key string) *Preset {
	for _, p := range list {
		if p.Key == key && p.Source == "library" {
			below := p
			below.UserLayer = nil
			below.ResolvedParams = nil
			return &below
		}
	}
	return nil
}

// Update saves new values into an existing preset and keeps its name, description and tags.
// Its verification goes back to unverified, keeping any note, since it described the old values.
//
// In "library" scope it changes a library preset and drops the user's layer on it, whose values
// the update now holds. The base preset's values live in the model's code, so they are updated
// there instead (update-defaults). In "user" scope it updates a preset of the user's own, or
// saves the user's layer on a library preset or on the base preset; values then come measured
// against that preset (see LayerBelow).
func Update(modelID, modelDir, key, scope string, values Values) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("preset key is required")
	}
	compPresets, params := values.stored()
	switch {
	case scope == "library" && key == "base":
		return errors.New("the base preset's values live in the model's code")
	case scope == "library":
		return updateLibraryPresetLocked(modelID, modelDir, key, compPresets, params)
	case key == "base":
		return updateBaseLayerLocked(modelID, compPresets, params)
	default:
		return updateUserEntryLocked(modelID, modelDir, key, compPresets, params)
	}
}

func updateLibraryPresetLocked(modelID, modelDir, key string, compPresets map[string]string, params map[string]any) error {
	file, err := openLibraryFile(modelID, modelDir)
	if err != nil {
		return err
	}
	entry, ok := file.Presets.Get(key)
	if !ok {
		return ErrPresetNotFound
	}
	file.Presets.Set(key, entry.withValues(compPresets, params))
	if err := file.save(); err != nil {
		return err
	}
	return dropUserLayerLocked(modelID, key)
}

func updateBaseLayerLocked(modelID string, compPresets map[string]string, params map[string]any) error {
	file, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	if len(compPresets) == 0 && len(params) == 0 {
		if file.Base == nil {
			return nil
		}
		file.Base.clearLayer()
		return file.save()
	}
	if file.Base == nil {
		file.Base = &BaseSection{}
	}
	file.Base.ComponentPresets, file.Base.Params = compPresets, params
	file.Base.Verification = unverified(file.Base.Verification)
	return file.save()
}

// updateUserEntryLocked updates a preset of the user's own, or their layer on a library preset. A
// layer left without changes is dropped, unless it renames, describes or tags the preset.
func updateUserEntryLocked(modelID, modelDir, key string, compPresets map[string]string, params map[string]any) error {
	file, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	entry, ok := file.Presets.Get(key)
	noChanges := len(compPresets) == 0 && len(params) == 0
	if !ok || noChanges {
		libFile, err := readLibraryFile(modelID, modelDir)
		if err != nil {
			return err
		}
		inLibrary := libFile.Presets.Has(key)
		switch {
		case !ok && !inLibrary:
			return ErrPresetNotFound
		case !ok && noChanges:
			return nil
		case ok && inLibrary && entry.Label == "" && entry.Description == "" && len(entry.Tags) == 0:
			file.Presets.Delete(key)
			return file.save()
		}
	}
	file.Presets.Set(key, entry.withValues(compPresets, params))
	return file.save()
}

// withValues returns the entry holding new values, its verification reset since it described the old.
func (e PresetEntry) withValues(compPresets map[string]string, params map[string]any) PresetEntry {
	e.ComponentPresets, e.Params = compPresets, params
	e.Verification = unverified(e.Verification)
	return e
}

// Revert drops the user's changes to a library preset or to the base preset, so it gives the
// library's values again.
func Revert(modelID, modelDir, key string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	file, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	if key == "base" {
		if !file.Base.hasLayer() {
			return ErrPresetNotFound
		}
		file.Base.clearLayer()
		return file.save()
	}

	libFile, err := readLibraryFile(modelID, modelDir)
	if err != nil {
		return err
	}
	if !libFile.Presets.Has(key) || !file.Presets.Has(key) {
		return ErrPresetNotFound
	}
	file.Presets.Delete(key)
	return file.save()
}

// MoveToLibrary moves a preset of the user's own into the library's presets file under the same
// key, with its name, description, tags, verification and values, and removes the user's copy.
// Pins keep naming it, since a pin may name a preset in either scope. The library file is written
// first: should removing the user's copy then fail, that copy is read as a layer whose values
// match the preset below it, which changes nothing the user sees.
func MoveToLibrary(modelID, modelDir, key string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	if key == "base" {
		return errors.New("the base preset's values live in the model's code")
	}
	userFile, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	entry, ok := userFile.Presets.Get(key)
	if !ok {
		return ErrPresetNotFound
	}
	libFile, err := openLibraryFile(modelID, modelDir)
	if err != nil {
		return err
	}
	if libFile.Presets.Has(key) {
		// The user's entry is their changes to this library preset, not a preset of their own.
		return ErrPresetExists
	}
	libFile.Presets.Set(key, entry)
	if err := libFile.save(); err != nil {
		return err
	}
	userFile.Presets.Delete(key)
	return userFile.save()
}

// dropUserLayerLocked removes the user's layer under key, once the library preset it sat on
// has taken its values or gone.
func dropUserLayerLocked(modelID, key string) error {
	file, err := openUserFile(modelID)
	if err != nil || !file.Presets.Has(key) {
		return nil
	}
	file.Presets.Delete(key)
	return file.save()
}

// moveUserLayerLocked keeps the user's layer on a library preset whose key has changed.
func moveUserLayerLocked(modelID, oldKey, newKey string) error {
	file, err := openUserFile(modelID)
	if err != nil || oldKey == newKey || !file.Presets.Has(oldKey) {
		return nil
	}
	file.Presets.Rename(oldKey, newKey)
	return file.save()
}
