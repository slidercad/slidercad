package openmodel

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func readState(t *testing.T, path string) State {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func publish(t *testing.T, dir string) *Publisher {
	t.Helper()
	p, err := Publish(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestLatestFollowsARunningAppUntilItQuits(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "open-models")
	if got := Latest(dir); got != "" {
		t.Fatalf("with no app running, Latest = %q", got)
	}

	p := publish(t, dir)
	if got := readState(t, Latest(dir)); got.Model != "" {
		t.Fatalf("an app that has just started has %q open", got.Model)
	}
	want := State{
		Model: "lib/box", Preset: "wide", Params: json.RawMessage(`{"width":4}`),
		Error: &ScreenError{Stage: StageBuild, Message: "boom", Traceback: "Traceback"},
	}
	if err := p.Set(want); err != nil {
		t.Fatal(err)
	}
	if got := readState(t, Latest(dir)); !reflect.DeepEqual(got, want) {
		t.Fatalf("state = %+v, want %+v", got, want)
	}

	want = State{
		Model: "lib/box", Preset: "wide", Layout: "print_flat",
		Error: &ScreenError{Stage: StageLayout, Message: "no such side"},
	}
	if err := p.Set(want); err != nil {
		t.Fatal(err)
	}
	if got := readState(t, Latest(dir)); !reflect.DeepEqual(got, want) {
		t.Fatalf("state with a layout = %+v, want %+v", got, want)
	}
	data, err := os.ReadFile(p.statePath)
	if err != nil {
		t.Fatal(err)
	}
	// The names slidercad-cli reads.
	for _, field := range []string{`"layout":"print_flat"`, `"stage":"layout"`} {
		if !strings.Contains(string(data), field) {
			t.Fatalf("state file has no %s: %s", field, data)
		}
	}

	p.Close()
	if err := p.Set(want); !errors.Is(err, ErrClosed) {
		t.Fatalf("Set after Close = %v, want ErrClosed", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if Latest(dir) != "" || len(entries) != 0 {
		t.Fatalf("quitting left %v behind", entries)
	}
}

func TestSelectionRoundTripAndOmitEmpty(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "open-models")
	p := publish(t, dir)

	// Empty selection is omitted from the JSON file.
	if err := p.Set(State{Model: "lib/box", Preset: "base"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"selection"`) {
		t.Fatalf("empty selection should be omitted: %s", data)
	}

	area := 480.0
	length := 24.0
	radius := 2.1
	diameter := 4.2
	arc := 360.0
	want := State{
		Model:  "lib/bracket",
		Preset: "base",
		Selection: []SelectedElement{
			{
				Part:     "Bracket",
				PartID:   "/Bracket/Bracket",
				Kind:     SelectedFace,
				Index:    4,
				Geometry: "plane",
				Bounds: &SelectedBounds{
					Min:  []float64{-12, 0, 20},
					Max:  []float64{12, 24, 20},
					Size: []float64{24, 24, 0},
				},
				Center: []float64{0, 12, 20},
				Normal: []float64{0, 0, 1},
				Area:   &area,
			},
			{
				Part:       "Extrusion",
				PartID:     "/Bracket/Extrusion",
				Reference:  true,
				Kind:       SelectedEdge,
				Index:      2,
				Geometry:   "circle",
				Center:     []float64{0, 0, 5},
				Axis:       []float64{0, 0, 1},
				Length:     &length,
				Radius:     &radius,
				Diameter:   &diameter,
				ArcDegrees: &arc,
			},
		},
	}
	if err := p.Set(want); err != nil {
		t.Fatal(err)
	}
	if got := readState(t, Latest(dir)); !reflect.DeepEqual(got, want) {
		t.Fatalf("state with selection = %+v, want %+v", got, want)
	}
	data, err = os.ReadFile(p.statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{
		`"selection":[`,
		`"part":"Bracket"`,
		`"part_id":"/Bracket/Bracket"`,
		`"kind":"face"`,
		`"index":4`,
		`"geometry":"plane"`,
		`"bounds":{"min":[-12,0,20],"max":[12,24,20],"size":[24,24,0]}`,
		`"center":[0,12,20]`,
		`"normal":[0,0,1]`,
		`"area":480`,
		`"reference":true`,
		`"kind":"edge"`,
		`"diameter":4.2`,
	} {
		if !strings.Contains(string(data), field) {
			t.Fatalf("state file missing %s: %s", field, data)
		}
	}
}

func TestLatestIgnoresWhatACrashLeft(t *testing.T) {
	dir := t.TempDir()
	// Both files are there, but nobody holds the lock.
	for name, data := range map[string]string{"app-1.lock": "", "app-1.json": `{"model":"lib/old"}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := Latest(dir); got != "" {
		t.Fatalf("Latest took a crashed app's file for a running one: %q", got)
	}

	publish(t, dir)
	if _, err := os.Stat(filepath.Join(dir, "app-1.json")); !os.IsNotExist(err) {
		t.Fatalf("the next app should clear the leftovers away: %v", err)
	}
}

func TestLatestIsTheAppUsedLast(t *testing.T) {
	dir := t.TempDir()
	first, second := publish(t, dir), publish(t, dir)
	for p, model := range map[*Publisher]string{first: "lib/first", second: "lib/second"} {
		if err := p.Set(State{Model: model}); err != nil {
			t.Fatal(err)
		}
	}
	earlier := time.Now().Add(-time.Minute)
	if err := os.Chtimes(second.statePath, earlier, earlier); err != nil {
		t.Fatal(err)
	}
	if got := readState(t, Latest(dir)); got.Model != "lib/first" {
		t.Fatalf("Latest = %q, want the app whose model changed last", got.Model)
	}
}

func TestAppsThatStartTogetherAreAllSeen(t *testing.T) {
	for range 100 {
		dir := t.TempDir()
		var starting sync.WaitGroup
		for range 8 {
			starting.Go(func() {
				p, err := Publish(dir)
				if err != nil {
					t.Error(err)
					return
				}
				t.Cleanup(p.Close)
				if _, err := os.Stat(p.statePath); err != nil || !isHeld(p.lock.Name()) {
					t.Errorf("a running app cannot be seen: %v", err)
				}
			})
		}
		starting.Wait()
	}
}
