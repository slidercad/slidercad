package presets

import (
	"errors"
	"fmt"
	"maps"
	"slices"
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
//
// In "library" scope, user-only links are never written into the library file: the library preset
// receives the resolved numeric values in params, and the user's preset file keeps a user layer
// holding only those links.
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

	if opts.Scope == "library" {
		file, err := openLibraryFile(modelID, modelDir)
		if err != nil {
			return "", err
		}
		links := normalizeLinks(opts.Values.Links)
		compPresets, params, _ := opts.Values.withoutLinks().stored()
		file.Presets.Set(key, PresetEntry{
			Label:            label,
			Description:      strings.TrimSpace(opts.Description),
			Tags:             NormalizeTags(opts.Tags),
			ComponentPresets: compPresets,
			Params:           params,
		})
		if err := file.save(); err != nil {
			return "", err
		}
		if len(links) > 0 {
			if err := setUserLinksLayerLocked(modelID, key, links); err != nil {
				return "", err
			}
		}
		return key, nil
	}

	file, err := openUserFile(modelID)
	if err != nil {
		return "", err
	}
	compPresets, params, links := opts.Values.stored()
	file.Presets.Set(key, PresetEntry{
		Label:            label,
		Description:      strings.TrimSpace(opts.Description),
		Tags:             NormalizeTags(opts.Tags),
		ComponentPresets: compPresets,
		Params:           params,
		Links:            links,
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
// In "library" scope it changes a library preset and drops the user's layer on it (unless user
// links remain, in which case the library entry gets the baked numeric values and the user layer
// keeps only those links). The base preset's values live in the model's code, so they are updated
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
	switch {
	case scope == "library" && key == "base":
		return errors.New("the base preset's values live in the model's code")
	case scope == "library":
		links := normalizeLinks(values.Links)
		compPresets, params, _ := values.withoutLinks().stored()
		return updateLibraryPresetLocked(modelID, modelDir, key, compPresets, params, links)
	case key == "base":
		compPresets, params, links := values.stored()
		return updateBaseLayerLocked(modelID, compPresets, params, links)
	default:
		compPresets, params, links := values.stored()
		return updateUserEntryLocked(modelID, modelDir, key, compPresets, params, links)
	}
}

func updateLibraryPresetLocked(
	modelID, modelDir, key string,
	compPresets map[string]string,
	params map[string]any,
	userLinks map[string]string,
) error {
	file, err := openLibraryFile(modelID, modelDir)
	if err != nil {
		return err
	}
	entry, ok := file.Presets.Get(key)
	if !ok {
		return ErrPresetNotFound
	}
	file.Presets.Set(key, entry.withValues(compPresets, params, nil))
	if err := file.save(); err != nil {
		return err
	}
	if len(userLinks) > 0 {
		return setUserLinksLayerLocked(modelID, key, userLinks)
	}
	return dropUserLayerLocked(modelID, key)
}

func updateBaseLayerLocked(modelID string, compPresets map[string]string, params map[string]any, links map[string]string) error {
	file, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	if len(compPresets) == 0 && len(params) == 0 && len(links) == 0 {
		if file.Base == nil {
			return nil
		}
		file.Base.clearLayer()
		return file.save()
	}
	if file.Base == nil {
		file.Base = &BaseSection{}
	}
	file.Base.ComponentPresets, file.Base.Params, file.Base.Links = compPresets, params, links
	file.Base.Verification = unverified(file.Base.Verification)
	return file.save()
}

// updateUserEntryLocked updates a preset of the user's own, or their layer on a library preset. A
// layer left without changes is dropped, unless it renames, describes or tags the preset.
func updateUserEntryLocked(
	modelID, modelDir, key string,
	compPresets map[string]string,
	params map[string]any,
	links map[string]string,
) error {
	file, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	entry, ok := file.Presets.Get(key)
	noChanges := len(compPresets) == 0 && len(params) == 0 && len(links) == 0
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
	file.Presets.Set(key, entry.withValues(compPresets, params, links))
	return file.save()
}

// withValues returns the entry holding new values, its verification reset since it described the old.
func (e PresetEntry) withValues(compPresets map[string]string, params map[string]any, links map[string]string) PresetEntry {
	e.ComponentPresets, e.Params, e.Links = compPresets, params, links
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
// When the preset links to user-only variables, varValues supplies their numeric values to bake
// into the library preset's params, and the user file keeps a user layer holding only those links.
// Pins keep naming it, since a pin may name a preset in either scope.
func MoveToLibrary(modelID, modelDir, key string, varValues map[string]float64) error {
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

	links := normalizeLinks(entry.Links)
	libEntry := entry
	libEntry.Links = nil
	if len(links) > 0 {
		var baked map[string]any
		if entry.Params != nil {
			baked, _ = deepCopyValue(entry.Params).(map[string]any)
		}
		if baked == nil {
			baked = map[string]any{}
		}
		for _, path := range slices.Sorted(maps.Keys(links)) {
			varName := links[path]
			val, found := varValues[varName]
			if !found {
				return fmt.Errorf("cannot move preset %q to library: linked variable %q does not exist", key, varName)
			}
			setParamPath(baked, path, val)
		}
		libEntry.Params = baked
	}

	libFile.Presets.Set(key, libEntry)
	if err := libFile.save(); err != nil {
		return err
	}
	if len(links) > 0 {
		userFile.Presets.Set(key, PresetEntry{Links: links, Verification: entry.Verification})
		return userFile.save()
	}
	userFile.Presets.Delete(key)
	return userFile.save()
}

// setUserLinksLayerLocked writes a user layer holding only links under key in the user-scope file.
func setUserLinksLayerLocked(modelID, key string, links map[string]string) error {
	file, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	file.Presets.Set(key, PresetEntry{Links: links})
	return file.save()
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
