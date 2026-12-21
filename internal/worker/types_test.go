package worker

import (
	"encoding/json"
	"testing"
)

func TestParamFieldKeepsDynamicKeywords(t *testing.T) {
	in := `{"name":"width","path":"cutouts.width","label":"Width","type":"float","description":"","min":3,"dynamic":["max","when"]}`
	var f ParamField
	if err := json.Unmarshal([]byte(in), &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Dynamic) != 2 || f.Dynamic[0] != "max" || f.Dynamic[1] != "when" {
		t.Fatalf("Dynamic = %v, want [max when]", f.Dynamic)
	}
	out, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if got, ok := back["dynamic"].([]any); !ok || len(got) != 2 || got[0] != "max" || got[1] != "when" {
		t.Fatalf("re-serialised dynamic = %v", back["dynamic"])
	}

	out, _ = json.Marshal(ParamField{Name: "plain"})
	var plain map[string]any
	_ = json.Unmarshal(out, &plain)
	if _, present := plain["dynamic"]; present {
		t.Fatalf("a static field must not emit dynamic: %s", out)
	}
}
