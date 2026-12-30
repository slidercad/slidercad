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

func TestParamFieldPreservesNullDefault(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		present bool
		want    string
	}{
		{"absent", `{"name":"major_diameter","type":"float"}`, false, ""},
		{"null", `{"name":"pitch","type":"float","default":null,"nullable":true}`, true, "null"},
		{"number", `{"name":"width","type":"float","default":40.0}`, true, "40.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var f ParamField
			if err := json.Unmarshal([]byte(tc.in), &f); err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			var back map[string]json.RawMessage
			if err := json.Unmarshal(out, &back); err != nil {
				t.Fatal(err)
			}
			got, present := back["default"]
			if present != tc.present {
				t.Fatalf("default present=%v, want %v (json=%s)", present, tc.present, out)
			}
			if present && string(got) != tc.want {
				t.Fatalf("default=%s, want %s", got, tc.want)
			}
		})
	}
}

func TestParamFieldKeepsCallout(t *testing.T) {
	in := `{"name":"width","type":"float","callout":{"severity":"warning","text":"Check the bed"},"dynamic":["callout"]}`
	var f ParamField
	if err := json.Unmarshal([]byte(in), &f); err != nil {
		t.Fatal(err)
	}
	want := ParamCallout{Severity: CalloutWarning, Text: "Check the bed"}
	if f.Callout == nil || *f.Callout != want {
		t.Fatalf("Callout = %v, want %v", f.Callout, want)
	}
	if len(f.Dynamic) != 1 || f.Dynamic[0] != DynamicCallout {
		t.Fatalf("Dynamic = %v, want [%s]", f.Dynamic, DynamicCallout)
	}
	out, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var back ParamField
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if back.Callout == nil || *back.Callout != want {
		t.Fatalf("re-serialised callout = %v, want %v (json=%s)", back.Callout, want, out)
	}

	out, err = json.Marshal(ParamField{Name: "plain"})
	if err != nil {
		t.Fatal(err)
	}
	var plain map[string]json.RawMessage
	if err := json.Unmarshal(out, &plain); err != nil {
		t.Fatal(err)
	}
	if _, present := plain["callout"]; present {
		t.Fatalf("a field without a callout must not emit one: %s", out)
	}
}
