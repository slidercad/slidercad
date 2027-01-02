package presets

import (
	"errors"
	"maps"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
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

	file, err := openScope(modelID, modelDir, opts.Scope)
	if err != nil {
		return "", err
	}
	entry := PresetEntry{Label: label, Description: strings.TrimSpace(opts.Description), Tags: NormalizeTags(opts.Tags)}
	file.Presets.Set(key, entry.withValues(opts.Values.stored()))
	if opts.Scope == "library" {
		return key, saveLibraryPreset(modelID, file, key, opts.Values.UserLinks, nil)
	}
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
	if scope == "library" {
		if key == "base" {
			return errors.New("the base preset's values live in the model's code")
		}
		file, err := openLibraryFile(modelID, modelDir)
		if err != nil {
			return err
		}
		entry, ok := file.Presets.Get(key)
		if !ok {
			return ErrPresetNotFound
		}
		file.Presets.Set(key, entry.withValues(values.stored()))
		return saveLibraryPreset(modelID, file, key, values.UserLinks, nil)
	}
	picks, params, links := values.stored()
	if key == "base" {
		return updateBaseLayerLocked(modelID, picks, params, links)
	}
	return updateUserEntryLocked(modelID, modelDir, key, picks, params, links)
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

// MoveToLibrary keeps the metadata and pins, using the same prepared values
// as any other library save. When overridden is true, the user verified the
// preset under an overridden variable value: the library entry is downgraded
// to unverified (keeping any note) and the user preset file keeps the user's
// verification alongside any user-only links.
func MoveToLibrary(modelID, modelDir, key string, values Values, overridden bool) error {
	storeMu.Lock()
	defer storeMu.Unlock()
	if key == "base" {
		return errors.New("the base preset's values live in the model's code")
	}
	user, err := readUserFile(modelID)
	if err != nil {
		return err
	}
	entry, ok := user.Presets.Get(key)
	if !ok {
		return ErrPresetNotFound
	}
	lib, err := openLibraryFile(modelID, modelDir)
	if err != nil {
		return err
	}
	if lib.Presets.Has(key) {
		return ErrPresetExists
	}
	userVerification := NormalizeVerification(entry.Verification)
	if overridden {
		entry.Verification = unverified(entry.Verification)
	}
	entry.ComponentPresets, entry.Params, entry.Links = values.stored()
	lib.Presets.Set(key, entry)
	if len(values.UserLinks) == 0 && !overridden {
		userVerification = nil
	}
	return saveLibraryPreset(modelID, lib, key, values.UserLinks, userVerification)
}

func saveLibraryPreset(modelID string, lib *scopedFile, key string, links map[string]string, verification *Verification) error {
	user, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	links = normalizeLinks(links)
	verification = NormalizeVerification(verification)
	if len(links) > 0 || verification != nil {
		user.Presets.Set(key, PresetEntry{Links: links, Verification: verification})
	} else if user.Presets.Has(key) {
		user.Presets.Delete(key)
	} else {
		return lib.save()
	}
	return savePair(lib, user)
}

func savePair(lib, user *scopedFile) (err error) {
	var undo fsutil.Rollback
	defer undo.Finish(&err)
	if err = undo.Capture(lib.path); err != nil {
		return err
	}
	if err = lib.save(); err != nil {
		return err
	}
	return user.save()
}

// SaveBase stores only links and metadata in a library Base. Numbers live in
// source. A user-only link remains in the user's Base over the new literal.
func SaveBase(modelID, modelDir string, links, userLinks map[string]string, sourceChanged bool) error {
	storeMu.Lock()
	defer storeMu.Unlock()
	lib, err := openLibraryFile(modelID, modelDir)
	if err != nil {
		return err
	}
	user, err := openUserFile(modelID)
	if err != nil {
		return err
	}
	if lib.Base == nil {
		lib.Base = &BaseSection{}
	}
	if sourceChanged || !maps.Equal(lib.Base.Links, links) {
		lib.Base.Verification = unverified(lib.Base.Verification)
	}
	lib.Base.Params, lib.Base.ComponentPresets, lib.Base.Links = nil, nil, normalizeLinks(links)
	if user.Base == nil && len(userLinks) == 0 {
		return lib.save()
	}
	if user.Base == nil {
		user.Base = &BaseSection{}
	}
	// Only replace the links. Unrelated user changes remain private.
	if sourceChanged || !maps.Equal(user.Base.Links, userLinks) {
		user.Base.Verification = unverified(user.Base.Verification)
	}
	for path := range userLinks {
		deleteParamPath(user.Base.Params, path)
	}
	for path := range links {
		deleteParamPath(user.Base.Params, path)
	}
	user.Base.Links = normalizeLinks(userLinks)
	return savePair(lib, user)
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
