package presets

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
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

// Update saves new values into an existing preset and keeps its name, description and tags. It is
// Save for a preset that has to be there already: ErrPresetNotFound says that it is not.
func Update(modelID, modelDir, key, scope string, values Values) error {
	if scope != "library" {
		scope = "user"
	}
	storeMu.Lock()
	defer storeMu.Unlock()
	_, err := saveLocked(modelID, modelDir, SaveOptions{Key: key, Scope: scope, Values: values}, false)
	return err
}

// SaveOptions describes a preset to add or to change.
type SaveOptions struct {
	Key   string
	Scope string // "library" or "user"
	// Label and Description stay as they are when nil. A new preset needs a label.
	Label       *string
	Description *string
	// Values come measured against what the preset sits on (see LayerBelow).
	Values Values
	// UserRoot is the folder of the user-scope preset files, or empty for UserRoot().
	UserRoot string
	// LibraryOnly says that the library is not in SliderCAD, so the model has no user presets. A file
	// of an earlier library with the same ID may still be there, and is left alone.
	LibraryOnly bool
}

// SaveAction is what a save did.
type SaveAction string

const (
	ActionCreated   SaveAction = "created"
	ActionUpdated   SaveAction = "updated"
	ActionCleared   SaveAction = "cleared" // the user's changes to a preset are gone, as they changed nothing
	ActionUnchanged SaveAction = "unchanged"
)

// SaveResult is a preset as a save left it: its name as SliderCAD shows it, and the values its entry stores.
type SaveResult struct {
	Action            SaveAction        `json:"action"`
	Key               string            `json:"key"`
	Scope             string            `json:"scope"`
	Path              string            `json:"path"`
	Label             string            `json:"label"`
	Description       string            `json:"description"`
	ComponentPresets  map[string]string `json:"component_presets"`
	Params            map[string]any    `json:"params"`
	VerificationReset bool              `json:"verification_reset"`
}

// Save adds the preset opts.Key, or changes the one that is there. When its values change, its
// verification goes back to unverified, keeping any note, since it described the old values.
//
// In "library" scope it changes the library preset and drops the user's layer on it, whose values
// the save now holds. The base preset's values live in the model's code, so they are updated
// there instead (update-defaults). In "user" scope it changes a preset of the user's own, or the
// user's layer on a library preset or on the base preset.
func Save(modelID, modelDir string, opts SaveOptions) (SaveResult, error) {
	storeMu.Lock()
	defer storeMu.Unlock()
	return saveLocked(modelID, modelDir, opts, true)
}

func (o SaveOptions) validate() error {
	isBase := o.Key == "base"
	switch {
	case o.Key == "":
		return errors.New("preset key is required")
	case o.Scope != "library" && o.Scope != "user":
		return fmt.Errorf("invalid preset scope %q (expected library or user)", o.Scope)
	case o.Scope == "user" && o.LibraryOnly:
		return errors.New("a library that is not in SliderCAD has no user presets")
	case o.Scope == "library" && isBase:
		return errors.New("the base preset's values live in the model's code")
	case isBase && (o.Label != nil || o.Description != nil):
		return errors.New("the base preset's name and description live in the library's presets file, not with your changes to it")
	}
	return nil
}

// saveLocked is Save, and Update when mayCreate is false.
func saveLocked(modelID, modelDir string, opts SaveOptions, mayCreate bool) (SaveResult, error) {
	opts.Key = strings.TrimSpace(opts.Key)
	if err := opts.validate(); err != nil {
		return SaveResult{}, err
	}
	libFile, err := readLibraryFile(modelID, modelDir)
	if err != nil {
		return SaveResult{}, err
	}
	var userFile PresetFile
	if !opts.LibraryOnly {
		if userFile, err = readUserFileIn(opts.UserRoot, modelID); err != nil {
			return SaveResult{}, err
		}
	}
	file, err := openScopeIn(opts.UserRoot, modelID, modelDir, opts.Scope)
	if err != nil {
		return SaveResult{}, err
	}
	contents := file.contents()

	before, exists := file.entry(opts.Key)
	// A user's entry for a preset that the library has is their changes to it.
	isLayer := opts.Scope == "user" && (opts.Key == "base" || libFile.Presets.Has(opts.Key))
	isNew := !exists && !isLayer
	if isNew && !mayCreate {
		return SaveResult{}, ErrPresetNotFound
	}
	entry := before.withValues(opts.Values)
	if isLayer && !entry.hasValues() {
		entry.Verification = nil // it described the changes, and none are left
	}
	if opts.Label != nil {
		entry.Label = strings.TrimSpace(*opts.Label)
	}
	if opts.Description != nil {
		entry.Description = strings.TrimSpace(*opts.Description)
	}
	// A layer without a name of its own goes by the library's.
	if entry.Label == "" && !isLayer && (isNew || opts.Label != nil) {
		return SaveResult{}, errors.New("preset name is required")
	}
	if isNew {
		err = checkNewPreset(opts.Key, entry.Label, libFile.Presets, userFile.Presets)
	} else if entry.Label != "" && !strings.EqualFold(entry.Label, strings.TrimSpace(before.Label)) &&
		(nameTaken(libFile.Presets, opts.Key, entry.Label, opts.Key) || nameTaken(userFile.Presets, opts.Key, entry.Label, opts.Key)) {
		err = ErrPresetExists
	}
	if err != nil {
		return SaveResult{}, err
	}
	file.setEntry(opts.Key, entry, isLayer)

	result := SaveResult{
		Action: ActionUpdated, Key: opts.Key, Scope: opts.Scope, Path: file.path,
		ComponentPresets: entry.ComponentPresets, Params: entry.Params,
	}
	result.Label, result.Description = shownName(opts.Key, entry, isLayer, libFile)
	hasUserLayer := opts.Scope == "library" && userFile.Presets.Has(opts.Key)
	switch {
	case isNew:
		result.Action = ActionCreated
	case isLayer && before.hasValues() && !entry.hasValues():
		result.Action = ActionCleared
	case !hasUserLayer && file.DeletedAt == "" && file.contents() == contents:
		result.Action = ActionUnchanged
		return result, nil
	default:
		result.VerificationReset = before.Verification.isTested() && !entry.Verification.isTested()
	}
	if err := file.save(); err != nil {
		return SaveResult{}, err
	}
	if hasUserLayer {
		err = dropUserLayerInLocked(opts.UserRoot, modelID, opts.Key)
	}
	return result, err
}

// checkNewPreset refuses a key that is no key, and a key or label that a preset in either scope has.
func checkNewPreset(key, label string, library, user PresetEntries) error {
	if strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return fmt.Errorf("invalid preset key %q: it cannot hold spaces or control characters", key)
	}
	if nameTaken(library, key, label, "") || nameTaken(user, key, label, "") {
		return ErrPresetExists
	}
	return nil
}

// shownName gives the name and description that SliderCAD shows for a preset with this entry.
func shownName(key string, entry PresetEntry, isLayer bool, libFile PresetFile) (label, description string) {
	if key == "base" {
		base := libraryBase(libFile)
		return base.Label, base.Description
	}
	shown := mergedEntry{key: key, entry: entry}
	if isLayer {
		shown.entry, _ = libFile.Presets.Get(key)
		shown.layer = &entry
	}
	label, description, _, _ = shown.display()
	return label, description
}

// withValues returns the entry holding new values. Its verification is reset if they differ from the
// old, which it described.
func (e PresetEntry) withValues(values Values) PresetEntry {
	compPresets, params := values.stored()
	if !values.areSame(e, compPresets, params) {
		e.Verification = unverified(e.Verification)
	}
	e.ComponentPresets, e.Params = compPresets, params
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
	return dropUserLayerInLocked("", modelID, key)
}

func dropUserLayerInLocked(root, modelID, key string) error {
	file, err := openUserFileIn(root, modelID)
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
