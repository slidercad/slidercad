package presets

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

const boxID = "lib/box"

const boxLibrary = `{
  "base": {"label": "Standard", "description": "As designed"},
  "presets": {
    "wide": {
      "label": "Wide", "description": "For shelves",
      "verification": {"status": "verified", "note": "PETG"},
      "params": {"width": 80}
    },
    "tall": {"label": "Tall", "params": {"height": 50}}
  }
}`

// box is a model on disk, with a folder of its own for the user's presets.
type box struct {
	t                 *testing.T
	dir, root         string
	library, userFile string
}

func newBox(t *testing.T, library, user string) box {
	t.Helper()
	testutil.IsolateHome(t)
	b := box{t: t, dir: makeCanonicalModelDir(t, "box"), root: filepath.Join(t.TempDir(), "presets")}
	b.library = filepath.Join(b.dir, "presets.json")
	var err error
	if b.userFile, err = userPresetPathIn(b.root, boxID); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{b.library: library, b.userFile: user} {
		if data != "" {
			testutil.WriteFile(t, path, data)
		}
	}
	return b
}

// values are the box's, whose defaults are 40 by 10, measured against `below` on top of them.
func values(below, changes map[string]any) Values {
	baseline := map[string]any{"width": 40.0, "height": 10.0}
	for k, v := range below {
		baseline[k] = v
	}
	current := map[string]any{"width": baseline["width"], "height": baseline["height"]}
	for k, v := range changes {
		current[k] = v
	}
	return Values{CurrentParams: current, Baseline: baseline}
}

func (b box) save(opts SaveOptions) (SaveResult, error) {
	b.t.Helper()
	opts.UserRoot = b.root
	return Save(boxID, b.dir, opts)
}

func (b box) mustSave(opts SaveOptions, action SaveAction) SaveResult {
	b.t.Helper()
	got, err := b.save(opts)
	if err != nil {
		b.t.Fatalf("Save(%s, %s): %v", opts.Key, opts.Scope, err)
	}
	if got.Action != action {
		b.t.Errorf("action = %q, want %q", got.Action, action)
	}
	if got.Key != opts.Key || got.Scope != opts.Scope {
		b.t.Errorf("result names %s in %s", got.Key, got.Scope)
	}
	return got
}

func (b box) file(path string) PresetFile {
	b.t.Helper()
	file, err := readPresetFile(path)
	if err != nil {
		b.t.Fatal(err)
	}
	return file
}

func (b box) missing(path string) {
	b.t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		b.t.Errorf("expected no file at %s: %v", path, err)
	}
}

func TestSaveCreatesAPresetUnderItsKey(t *testing.T) {
	for _, scope := range []string{"library", "user"} {
		t.Run(scope, func(t *testing.T) {
			b := newBox(t, boxLibrary, "")
			got := b.mustSave(SaveOptions{
				Key: "desk", Scope: scope, Label: new("My Own Desk "), Description: new("At home"),
				Values: values(nil, map[string]any{"width": 55.0}),
			}, ActionCreated)
			path := map[string]string{"library": b.library, "user": b.userFile}[scope]
			if got.Path != path || got.Label != "My Own Desk" || got.Description != "At home" ||
				!reflect.DeepEqual(got.Params, map[string]any{"width": 55.0}) || got.VerificationReset {
				t.Errorf("result = %+v", got)
			}
			if keys := entryKeys(b.file(path).Presets); keys[len(keys)-1] != "desk" {
				t.Errorf("presets = %v, want the new one last", keys)
			}
			if scope == "user" {
				if model := b.file(path).Model; model != boxID {
					t.Errorf("model = %q", model)
				}
				if got := readText(t, b.library); got != boxLibrary {
					t.Errorf("the library's presets were changed: %s", got)
				}
			} else {
				b.missing(b.userFile)
			}
		})
	}
	// The folder given is used in place of the user's real one.
	b := newBox(t, boxLibrary, "")
	b.mustSave(SaveOptions{Key: "desk", Scope: "user", Label: new("Desk"), Values: values(nil, nil)}, ActionCreated)
	b.missing(mustUserPath(t, boxID))
}

func TestSaveRefuses(t *testing.T) {
	const user = `{"presets": {"mine": {"label": "My Box"}, "wide": {"params": {"width": 90}}}}`
	for name, c := range map[string]struct {
		opts SaveOptions
		want string
	}{
		"no key":                     {SaveOptions{Key: " ", Scope: "user", Label: new("X")}, "key is required"},
		"a space in a key":           {SaveOptions{Key: "my box", Scope: "user", Label: new("X")}, "invalid preset key"},
		"a control character":        {SaveOptions{Key: "a\x00b", Scope: "user", Label: new("X")}, "invalid preset key"},
		"no scope":                   {SaveOptions{Key: "x", Label: new("X")}, "invalid preset scope"},
		"a new preset without name":  {SaveOptions{Key: "x", Scope: "user"}, "name is required"},
		"an empty name":              {SaveOptions{Key: "tall", Scope: "library", Label: new(" ")}, "name is required"},
		"base in the library":        {SaveOptions{Key: "base", Scope: "library"}, "live in the model's code"},
		"a name for the user's base": {SaveOptions{Key: "base", Scope: "user", Label: new("X")}, "base preset's name"},
		"user presets of a library that has none": {
			SaveOptions{Key: "x", Scope: "user", Label: new("X"), LibraryOnly: true}, "no user presets",
		},
		"the user's key":              {SaveOptions{Key: "mine", Scope: "library", Label: new("X")}, ErrPresetExists.Error()},
		"a name the library has":      {SaveOptions{Key: "x", Scope: "user", Label: new("WIDE")}, ErrPresetExists.Error()},
		"a name the user has":         {SaveOptions{Key: "x", Scope: "library", Label: new("my box")}, ErrPresetExists.Error()},
		"renaming to a name in use":   {SaveOptions{Key: "tall", Scope: "library", Label: new("My Box")}, ErrPresetExists.Error()},
		"renaming a layer to another": {SaveOptions{Key: "wide", Scope: "user", Label: new("Tall")}, ErrPresetExists.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t, boxLibrary, user)
			c.opts.Values = values(nil, map[string]any{"width": 1.0})
			if _, err := b.save(c.opts); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want %q", err, c.want)
			}
			if readText(t, b.library) != boxLibrary || readText(t, b.userFile) != user {
				t.Error("a refused save changed a file")
			}
		})
	}
}

func TestSaveUpdatesALibraryPresetAndTakesInTheUsersChanges(t *testing.T) {
	b := newBox(t, boxLibrary, `{"presets": {"mine": {"label": "Mine"}, "wide": {"params": {"width": 90}}}}`)
	got := b.mustSave(SaveOptions{
		Key: "wide", Scope: "library", Values: values(nil, map[string]any{"width": 95.0}),
	}, ActionUpdated)
	if got.Label != "Wide" || got.Description != "For shelves" || !got.VerificationReset {
		t.Errorf("result = %+v", got)
	}
	entry, _ := b.file(b.library).Presets.Get("wide")
	if want := (&Verification{Status: StatusUnverified, Note: "PETG"}); !reflect.DeepEqual(entry.Verification, want) {
		t.Errorf("verification = %+v, want the note kept", entry.Verification)
	}
	if keys := entryKeys(b.file(b.userFile).Presets); !reflect.DeepEqual(keys, []string{"mine"}) {
		t.Errorf("user presets = %v, want only mine", keys)
	}
}

func TestSaveKeepsAVerificationWhenTheValuesStayTheSame(t *testing.T) {
	// The optional lid is off by default, and this preset sets only one of its values.
	library := `{"presets": {"lidded": {
      "label": "Lidded", "verification": {"status": "usable"}, "params": {"width": 40, "lid": {"lip": 3}}
    }}}`
	same := Values{
		CurrentParams: map[string]any{"width": 40.0, "lid": map[string]any{"lip": 3.0, "gap": 1.0}},
		Baseline:      map[string]any{"width": 40.0, "lid": nil},
		SchemaShape:   map[string]any{"width": 40.0, "lid": map[string]any{"lip": 2.0, "gap": 1.0}},
	}
	b := newBox(t, library, "")
	got := b.mustSave(SaveOptions{Key: "lidded", Scope: "library", Label: new("With a Lid"), Values: same}, ActionUpdated)
	if entry, _ := b.file(b.library).Presets.Get("lidded"); got.VerificationReset || !entry.Verification.isTested() || entry.Label != "With a Lid" {
		t.Errorf("result = %+v, entry = %+v", got, entry)
	}
	before := readText(t, b.library)
	b.mustSave(SaveOptions{Key: "lidded", Scope: "library", Values: same}, ActionUnchanged)
	if readText(t, b.library) != before {
		t.Error("a save that changes nothing wrote the file")
	}

	same.CurrentParams = map[string]any{"width": 40.0, "lid": map[string]any{"lip": 3.0, "gap": 2.0}}
	if got := b.mustSave(SaveOptions{Key: "lidded", Scope: "library", Values: same}, ActionUpdated); !got.VerificationReset {
		t.Error("another gap left the preset verified")
	}
}

func TestSaveUpdatesAPresetOfTheUsersOwn(t *testing.T) {
	b := newBox(t, boxLibrary, `{"presets": {"mine": {
      "label": "Mine", "description": "Old", "tags": ["Desk"],
      "verification": {"status": "usable", "note": "Tight"}, "params": {"width": 60}
    }}}`)
	got := b.mustSave(SaveOptions{
		Key: "mine", Scope: "user", Description: new("New"), Values: values(nil, map[string]any{"width": 61.0}),
	}, ActionUpdated)
	entry, _ := b.file(b.userFile).Presets.Get("mine")
	want := PresetEntry{
		Label: "Mine", Description: "New", Tags: []string{"Desk"},
		Verification: &Verification{Status: StatusUnverified, Note: "Tight"}, Params: map[string]any{"width": 61.0},
	}
	if entry.unknown = nil; !reflect.DeepEqual(entry, want) || !got.VerificationReset {
		t.Errorf("entry = %+v, result = %+v", entry, got)
	}
}

func TestSaveLayersTheUsersChangesOnALibraryPreset(t *testing.T) {
	b := newBox(t, boxLibrary, "")
	wide := map[string]any{"width": 80.0}
	changed := values(wide, map[string]any{"height": 30.0})
	got := b.mustSave(SaveOptions{Key: "wide", Scope: "user", Values: changed}, ActionUpdated)
	if got.Label != "Wide" || got.Description != "For shelves" || !reflect.DeepEqual(got.Params, map[string]any{"height": 30.0}) {
		t.Errorf("result = %+v", got)
	}
	if entry, _ := b.file(b.userFile).Presets.Get("wide"); entry.Label != "" {
		t.Errorf("the layer took the library's name: %+v", entry)
	}
	b.mustSave(SaveOptions{Key: "wide", Scope: "user", Values: changed}, ActionUnchanged)
	b.mustSave(SaveOptions{Key: "wide", Scope: "user", Values: values(wide, nil)}, ActionCleared)
	b.missing(b.userFile)
	b.mustSave(SaveOptions{Key: "wide", Scope: "user", Values: values(wide, nil)}, ActionUnchanged)
	b.missing(b.userFile)

	// A name of the user's keeps a layer that changes no values.
	named := b.mustSave(SaveOptions{Key: "wide", Scope: "user", Label: new("Shelf"), Values: values(wide, nil)}, ActionUpdated)
	if named.Label != "Shelf" || !b.file(b.userFile).Presets.Has("wide") {
		t.Errorf("result = %+v", named)
	}
	if got := readText(t, b.library); got != boxLibrary {
		t.Errorf("the library's presets were changed: %s", got)
	}
}

func TestSaveLayersTheUsersChangesOnBase(t *testing.T) {
	b := newBox(t, boxLibrary, "")
	got := b.mustSave(SaveOptions{Key: "base", Scope: "user", Values: values(nil, map[string]any{"width": 44.0})}, ActionUpdated)
	if got.Label != "Standard" || got.Description != "As designed" {
		t.Errorf("result = %+v", got)
	}
	if base := b.file(b.userFile).Base; !base.hasLayer() || base.Params["width"] != 44.0 {
		t.Errorf("base = %+v", base)
	}
	b.mustSave(SaveOptions{Key: "base", Scope: "user", Values: values(nil, nil)}, ActionCleared)
	b.missing(b.userFile)
}

func TestSaveLeavesACorruptFileAlone(t *testing.T) {
	const corrupt = `{"presets": [`
	for _, scope := range []string{"library", "user"} {
		for _, broken := range []string{"library", "user"} {
			b := newBox(t, boxLibrary, `{"presets": {"mine": {"label": "Mine"}}}`)
			path := map[string]string{"library": b.library, "user": b.userFile}[broken]
			testutil.WriteFile(t, path, corrupt)
			if _, err := b.save(SaveOptions{Key: "x", Scope: scope, Label: new("X"), Values: values(nil, nil)}); err == nil {
				t.Errorf("saved in %s with a corrupt %s file", scope, broken)
			}
			if got := readText(t, path); got != corrupt {
				t.Errorf("the corrupt %s file became %q", broken, got)
			}
		}
	}
}

func TestSaveInALibraryOutsideSliderCADLeavesUserFilesAlone(t *testing.T) {
	const user = `{"presets": {"wide": {"params": {"width": 90}}, "desk": {"label": "Desk"}}}`
	b := newBox(t, boxLibrary, user)
	b.mustSave(SaveOptions{
		Key: "wide", Scope: "library", Values: values(nil, map[string]any{"width": 95.0}), LibraryOnly: true,
	}, ActionUpdated)
	b.mustSave(SaveOptions{
		Key: "desk", Scope: "library", Label: new("Desk"), Values: values(nil, nil), LibraryOnly: true,
	}, ActionCreated)
	if got := readText(t, b.userFile); got != user {
		t.Errorf("user presets = %s", got)
	}
}

func TestDowngradeSaysWhetherThereWasAVerification(t *testing.T) {
	for file, want := range map[string]bool{
		`{"base": {"verification": {"status": "verified", "note": "PLA"}}}`:   true,
		`{"base": {"verification": {"status": "unverified", "note": "PLA"}}}`: false,
		`{"base": {"label": "Standard"}}`:                                     false,
		"":                                                                    false,
	} {
		b := newBox(t, file, "")
		got, err := DowngradeBaseVerificationForFile(filepath.Join(b.dir, "box.py"))
		if err != nil || got != want {
			t.Errorf("%s: reset = %v, %v, want %v", file, got, err, want)
		}
	}
	if err := Update(boxID, newBox(t, boxLibrary, "").dir, "nope", "library", Values{}); !errors.Is(err, ErrPresetNotFound) {
		t.Errorf("Update of a missing preset: %v", err)
	}
}
