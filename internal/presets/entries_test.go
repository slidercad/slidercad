package presets

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func entryKeys(p PresetEntries) []string {
	var keys []string
	for k := range p.All() {
		keys = append(keys, k)
	}
	return keys
}

func TestPresetEntriesRoundTripKeepsFileOrder(t *testing.T) {
	raw := `{"presets": {"m5": {"label": "M5"}, "m10": {"label": "M10"}, "m3": {"label": "M3"}}}`
	var file PresetFile
	if err := json.Unmarshal([]byte(raw), &file); err != nil {
		t.Fatal(err)
	}
	if got := entryKeys(file.Presets); !slices.Equal(got, []string{"m5", "m10", "m3"}) {
		t.Fatalf("read order = %v", got)
	}

	out, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	m5, m10, m3 := strings.Index(string(out), `"m5"`), strings.Index(string(out), `"m10"`), strings.Index(string(out), `"m3"`)
	if !(m5 < m10 && m10 < m3) {
		t.Fatalf("written out of order:\n%s", out)
	}
	if !strings.Contains(string(out), "\n    \"m5\": {\n      \"label\": \"M5\"") {
		t.Fatalf("expected indented output, got:\n%s", out)
	}
}

func TestPresetEntriesEditsKeepPlaces(t *testing.T) {
	var p PresetEntries
	for _, k := range []string{"a", "b", "c"} {
		p.Set(k, PresetEntry{Label: strings.ToUpper(k)})
	}

	p.Set("b", PresetEntry{Label: "B2"})
	p.Set("d", PresetEntry{Label: "D"})
	if got := entryKeys(p); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("after Set = %v", got)
	}
	if e, _ := p.Get("b"); e.Label != "B2" {
		t.Fatalf("Set did not replace b: %#v", e)
	}

	p.Rename("b", "beta")
	p.Delete("c")
	p.Delete("missing")
	if got := entryKeys(p); !slices.Equal(got, []string{"a", "beta", "d"}) || p.Has("b") || p.Len() != 3 {
		t.Fatalf("after Rename and Delete = %v", got)
	}
	if e, _ := p.Get("beta"); e.Label != "B2" {
		t.Fatalf("Rename lost the entry: %#v", e)
	}
}

func TestPresetEntriesReadEdgeCases(t *testing.T) {
	var file PresetFile
	if err := json.Unmarshal([]byte(`{"presets": null}`), &file); err != nil || file.Presets.Len() != 0 {
		t.Fatalf("null presets: len=%d err=%v", file.Presets.Len(), err)
	}

	// A repeated key keeps its first place and its last value, as a Go map would.
	if err := json.Unmarshal([]byte(`{"presets": {"a": {"label": "1"}, "b": {}, "a": {"label": "2"}}}`), &file); err != nil {
		t.Fatal(err)
	}
	if got := entryKeys(file.Presets); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("repeated key order = %v", got)
	}
	if e, _ := file.Presets.Get("a"); e.Label != "2" {
		t.Fatalf("repeated key value = %#v", e)
	}

	if err := json.Unmarshal([]byte(`{"presets": ["a"]}`), &file); err == nil {
		t.Fatal("expected an error for a presets array")
	}

	out, err := json.Marshal(PresetFile{Preferred: "a"})
	if err != nil || string(out) != `{"preferred":"a"}` {
		t.Fatalf("empty presets should be omitted, got %s (%v)", out, err)
	}
}
