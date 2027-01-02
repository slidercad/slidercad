package presets

import (
	"maps"
	"reflect"
	"slices"
	"strings"
)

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
	for path := range compPresets {
		current, baseline := mapAtPath(v.CurrentParams, path), mapAtPath(v.Baseline, path)
		if current != nil && baseline != nil {
			setMapAtPath(params, path, sparseDiffWithShape(current, baseline, mapAtPath(shape, path)))
		}
	}
	return compPresets, params
}

// areSame reports whether component presets and params of v.stored() come to the values that entry holds.
func (v Values) areSame(entry PresetEntry, compPresets map[string]string, params map[string]any) bool {
	shape := v.SchemaShape
	if shape == nil {
		shape = v.Baseline
	}
	return maps.Equal(normalizeComponentPresets(entry.ComponentPresets), compPresets) &&
		valuesEqual(filledIn(entry.Params, v.Baseline, shape), filledIn(params, v.Baseline, shape))
}

// filledIn returns every value of shape: the one in params, else the one in baseline. A group that params
// turns on starts from what shape has for it.
func filledIn(params, baseline, shape map[string]any) map[string]any {
	out := make(map[string]any, len(shape))
	for k, shapeVal := range shape {
		val, ok := params[k]
		if !ok {
			out[k] = baseline[k]
			continue
		}
		out[k] = val
		group, isGroup := shapeVal.(map[string]any)
		changes, isOn := val.(map[string]any)
		if isGroup && isOn {
			below, wasOn := baseline[k].(map[string]any)
			if !wasOn {
				below = group
			}
			out[k] = filledIn(changes, below, group)
		}
	}
	return out
}

// FilterParams removes keys not present in canonical defaults/shape (recursively for nested maps).
func FilterParams(raw map[string]any, defaults map[string]any) map[string]any {
	res := make(map[string]any)
	for k, defVal := range defaults {
		val, ok := raw[k]
		if !ok {
			continue
		}
		defMap, defIsMap := defVal.(map[string]any)
		valMap, valIsMap := val.(map[string]any)
		if defIsMap && valIsMap {
			nested := FilterParams(valMap, defMap)
			if len(nested) > 0 || len(valMap) == 0 {
				res[k] = nested
			}
		} else {
			res[k] = deepCopyValue(val)
		}
	}
	return res
}

// sparseDiffWithShape returns the values in current that differ from baseline. shape names the
// valid keys of a nullable group that baseline has turned off.
func sparseDiffWithShape(current map[string]any, baseline map[string]any, shape map[string]any) map[string]any {
	diff := make(map[string]any)
	for k, defVal := range baseline {
		curVal, ok := current[k]
		if !ok {
			continue
		}
		defMap, defIsMap := defVal.(map[string]any)
		curMap, curIsMap := curVal.(map[string]any)
		shapeMap, _ := shape[k].(map[string]any)
		if defIsMap && curIsMap {
			if sub := sparseDiffWithShape(curMap, defMap, shapeMap); len(sub) > 0 {
				diff[k] = sub
			}
			continue
		}
		if !valuesEqual(curVal, defVal) {
			if curIsMap && shapeMap != nil {
				diff[k] = FilterParams(curMap, shapeMap)
			} else {
				diff[k] = deepCopyValue(curVal)
			}
		}
	}
	return diff
}

// mapAtPath returns the nested map at a dotted path, or nil when there is none.
func mapAtPath(root map[string]any, path string) map[string]any {
	for _, part := range strings.Split(path, ".") {
		root, _ = root[part].(map[string]any)
	}
	return root
}

// setMapAtPath puts val at a dotted path, making the maps on the way, or removes what is there when
// val is empty.
func setMapAtPath(root map[string]any, path string, val map[string]any) {
	parts := strings.Split(path, ".")
	parents, last := parts[:len(parts)-1], parts[len(parts)-1]
	for _, part := range parents {
		next, ok := root[part].(map[string]any)
		if !ok {
			if len(val) == 0 {
				return
			}
			next = map[string]any{}
			root[part] = next
		}
		root = next
	}
	if len(val) == 0 {
		delete(root, last)
	} else {
		root[last] = val
	}
}

func valuesEqual(a, b any) bool {
	// Normalize int/float64 comparison since JSON numbers decode as float64
	if af, ok := toFloat(a); ok {
		if bf, ok := toFloat(b); ok {
			return af == bf
		}
	}
	if am, ok := a.(map[string]any); ok {
		if bm, ok := b.(map[string]any); ok {
			return maps.EqualFunc(am, bm, valuesEqual)
		}
	}
	if as, ok := a.([]any); ok {
		if bs, ok := b.([]any); ok {
			return slices.EqualFunc(as, bs, valuesEqual)
		}
	}
	return reflect.DeepEqual(a, b)
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func deepCopyValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = deepCopyValue(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = deepCopyValue(item)
		}
		return out
	default:
		return v
	}
}
