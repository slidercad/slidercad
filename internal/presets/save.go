package presets

import (
	"errors"
	"strings"
)

// ErrPresetExists is returned when a new preset would take the name or key of one that exists.
var ErrPresetExists = errors.New("a preset with that name already exists")

// ErrPresetNotFound is returned when the preset to change is not in the scope given.
var ErrPresetNotFound = errors.New("preset not found")

// Values says what a saved preset stores: the UI's current values, kept as a sparse diff
// against Baseline (what the preset sits on, as the worker's preset engine gives it), or in
// full when FullSnapshot is set (for standalone spec presets, which have no Base to diff against).
type Values struct {
	FullSnapshot     bool
	CurrentParams    map[string]any
	Baseline         map[string]any
	SchemaShape      map[string]any
	ComponentPresets map[string]string
}

// stored returns the component presets and params a preset entry keeps.
func (v Values) stored() (map[string]string, map[string]any) {
	shape := v.SchemaShape
	if shape == nil {
		shape = v.Baseline
	}
	compPresets := normalizeComponentPresets(v.ComponentPresets)
	if !v.FullSnapshot {
		return compPresets, sparseDiffWithShape(v.CurrentParams, v.Baseline, shape)
	}
	params := FilterParams(v.CurrentParams, shape)
	// A group that names a component preset still stores only what differs from it.
	for compPath := range compPresets {
		curSub, curOk := getMapAtPath(v.CurrentParams, compPath)
		baseSub, baseOk := getMapAtPath(v.Baseline, compPath)
		shapeSub, _ := getMapAtPath(shape, compPath)
		curMap, curIsMap := curSub.(map[string]any)
		baseMap, baseIsMap := baseSub.(map[string]any)
		shapeMap, _ := shapeSub.(map[string]any)
		if curOk && baseOk && curIsMap && baseIsMap {
			subDiff := sparseDiffWithShape(curMap, baseMap, shapeMap)
			setOrDeleteAtPath(params, compPath, subDiff, len(subDiff) == 0)
		}
	}
	return compPresets, params
}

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
	libPath := LibraryPresetPath(modelID, modelDir)
	isLibrary := opts.Scope == "library"
	if isLibrary && libPath == "" {
		return "", errors.New("the model's folder is unavailable")
	}
	userPath, err := userPresetPath(modelID)
	if err != nil && !isLibrary {
		return "", err
	}

	var libFile, userFile PresetFile
	if libPath != "" {
		if libFile, err = readPresetFile(libPath); err != nil {
			return "", err
		}
	}
	if userPath != "" {
		if userFile, err = readPresetFile(userPath); err != nil {
			return "", err
		}
	}

	key := Slugify(label)
	for _, entries := range []PresetEntries{libFile.Presets, userFile.Presets} {
		if _, taken := findMatchingKey(entries, label); taken || entries.Has(key) {
			return "", ErrPresetExists
		}
	}

	compPresets, params := opts.Values.stored()
	entry := PresetEntry{
		Label:            label,
		Description:      strings.TrimSpace(opts.Description),
		Tags:             NormalizeTags(opts.Tags),
		ComponentPresets: compPresets,
		Params:           params,
	}
	if isLibrary {
		libFile.Presets.Set(key, entry)
		return key, writePresetFile(libPath, libFile)
	}
	userFile.Presets.Set(key, entry)
	userFile.Model = strings.TrimSpace(modelID)
	return key, writePresetFile(userPath, userFile)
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
	libPath := LibraryPresetPath(modelID, modelDir)

	if scope == "library" {
		if key == "base" {
			return errors.New("the base preset's values live in the model's code")
		}
		if libPath == "" {
			return errors.New("the model's folder is unavailable")
		}
		libFile, err := readPresetFile(libPath)
		if err != nil {
			return err
		}
		entry, ok := libFile.Presets.Get(key)
		if !ok {
			return ErrPresetNotFound
		}
		entry.ComponentPresets, entry.Params = compPresets, params
		entry.Verification = unverified(entry.Verification)
		libFile.Presets.Set(key, entry)
		if err := writePresetFile(libPath, libFile); err != nil {
			return err
		}
		return dropUserLayerLocked(modelID, key)
	}

	userPath, err := userPresetPath(modelID)
	if err != nil {
		return err
	}
	userFile, err := readPresetFile(userPath)
	if err != nil {
		return err
	}
	userFile.Model = strings.TrimSpace(modelID)

	if key == "base" {
		if len(compPresets) == 0 && len(params) == 0 {
			if userFile.Base != nil {
				userFile.Base.ComponentPresets, userFile.Base.Params, userFile.Base.Verification = nil, nil, nil
				return writePresetFile(userPath, userFile)
			}
			return nil
		}
		if userFile.Base == nil {
			userFile.Base = &BaseSection{}
		}
		userFile.Base.Verification = unverified(userFile.Base.Verification)
		userFile.Base.ComponentPresets, userFile.Base.Params = compPresets, params
		return writePresetFile(userPath, userFile)
	}

	var libFile PresetFile
	libLoaded := false
	loadLib := func() error {
		if libLoaded || libPath == "" {
			return nil
		}
		var readErr error
		libFile, readErr = readPresetFile(libPath)
		libLoaded = true
		return readErr
	}

	entry, ok := userFile.Presets.Get(key)
	if len(compPresets) == 0 && len(params) == 0 {
		if err := loadLib(); err != nil {
			return err
		}
		if ok && libFile.Presets.Has(key) && entry.Label == "" && entry.Description == "" && len(entry.Tags) == 0 {
			userFile.Presets.Delete(key)
			return writePresetFile(userPath, userFile)
		}
		if !ok && libFile.Presets.Has(key) {
			return nil
		}
	}
	if !ok {
		if err := loadLib(); err != nil {
			return err
		}
		if !libFile.Presets.Has(key) {
			return ErrPresetNotFound
		}
		// The user's first changes to a library preset: a layer under its key.
		entry = PresetEntry{}
	}
	entry.ComponentPresets, entry.Params = compPresets, params
	entry.Verification = unverified(entry.Verification)
	userFile.Presets.Set(key, entry)
	return writePresetFile(userPath, userFile)
}

// Revert drops the user's changes to a library preset or to the base preset, so it gives the
// library's values again.
func Revert(modelID, modelDir, key string) error {
	storeMu.Lock()
	defer storeMu.Unlock()

	key = strings.TrimSpace(key)
	userPath, err := userPresetPath(modelID)
	if err != nil {
		return err
	}
	userFile, err := readPresetFile(userPath)
	if err != nil {
		return err
	}
	if key == "base" {
		if !userFile.Base.hasLayer() {
			return ErrPresetNotFound
		}
		userFile.Base.ComponentPresets, userFile.Base.Params, userFile.Base.Verification = nil, nil, nil
		return writePresetFile(userPath, userFile)
	}

	var libFile PresetFile
	if libPath := LibraryPresetPath(modelID, modelDir); libPath != "" {
		if libFile, err = readPresetFile(libPath); err != nil {
			return err
		}
	}
	if !libFile.Presets.Has(key) || !userFile.Presets.Has(key) {
		return ErrPresetNotFound
	}
	userFile.Presets.Delete(key)
	userFile.Model = strings.TrimSpace(modelID)
	return writePresetFile(userPath, userFile)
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
	libPath := LibraryPresetPath(modelID, modelDir)
	if libPath == "" {
		return errors.New("the model's folder is unavailable")
	}
	userPath, err := userPresetPath(modelID)
	if err != nil {
		return err
	}
	userFile, err := readPresetFile(userPath)
	if err != nil {
		return err
	}
	entry, ok := userFile.Presets.Get(key)
	if !ok {
		return ErrPresetNotFound
	}
	libFile, err := readPresetFile(libPath)
	if err != nil {
		return err
	}
	if libFile.Presets.Has(key) {
		// The user's entry is their changes to this library preset, not a preset of their own.
		return ErrPresetExists
	}
	libFile.Presets.Set(key, entry)
	if err := writePresetFile(libPath, libFile); err != nil {
		return err
	}
	userFile.Presets.Delete(key)
	userFile.Model = strings.TrimSpace(modelID)
	return writePresetFile(userPath, userFile)
}

// dropUserLayerLocked removes the user's layer under key, once the library preset it sat on
// has taken its values or gone.
func dropUserLayerLocked(modelID, key string) error {
	userPath, err := userPresetPath(modelID)
	if err != nil {
		return nil
	}
	userFile, err := readPresetFile(userPath)
	if err != nil || !userFile.Presets.Has(key) {
		return nil
	}
	userFile.Presets.Delete(key)
	userFile.Model = strings.TrimSpace(modelID)
	return writePresetFile(userPath, userFile)
}

// unverified resets a preset's verification after its values change, keeping the note.
func unverified(v *Verification) *Verification {
	if v == nil {
		return nil
	}
	return NormalizeVerification(&Verification{Status: StatusUnverified, Note: v.Note})
}
