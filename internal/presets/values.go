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
	Links            map[string]string
	UserLinks        map[string]string
	Keep             []string
}

// stored returns the component presets, params, and links a preset entry keeps.
// Every path present in links is stripped from params so no layer stores both a link and a value
// for the same field.
func (v Values) stored() (map[string]string, map[string]any, map[string]string) {
	shape := v.SchemaShape
	if shape == nil {
		shape = v.Baseline
	}
	compPresets := normalizeComponentPresets(v.ComponentPresets)
	links := normalizeLinks(v.Links)
	var params map[string]any
	if !v.FullSnapshot {
		params = sparseDiffWithShape(v.CurrentParams, v.Baseline, shape)
	} else {
		params = FilterParams(v.CurrentParams, shape)
		// A group that names a component preset still stores only what differs from it.
		for path := range compPresets {
			current, baseline := mapAtPath(v.CurrentParams, path), mapAtPath(v.Baseline, path)
			if current != nil && baseline != nil {
				setMapAtPath(params, path, sparseDiffWithShape(current, baseline, mapAtPath(shape, path)))
			}
		}
	}
	// A number that breaks an inherited link or backs a user-only link
	// must survive even when it happens to equal the baseline.
	keep := func(fullPath string) {
		path := fullPath
		parent := v.CurrentParams
		for {
			head, tail, more := strings.Cut(path, ".")
			if !more {
				break
			}
			parent, _ = parent[head].(map[string]any)
			path = tail
		}
		if val, ok := parent[path]; ok {
			setParamPath(params, fullPath, val)
		}
	}
	for _, path := range v.Keep {
		keep(path)
	}
	for path := range v.UserLinks {
		keep(path)
	}
	for path := range links {
		deleteParamPath(params, path)
	}
	return compPresets, params, links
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

// deleteParamPath removes the leaf at a dotted path from root, pruning any nested maps that
// become empty as a result.
func deleteParamPath(root map[string]any, path string) {
	if len(root) == 0 || path == "" {
		return
	}
	deleteParamSegments(root, strings.Split(path, "."))
}

func deleteParamSegments(curr map[string]any, parts []string) {
	if len(parts) == 0 {
		return
	}
	if len(parts) == 1 {
		delete(curr, parts[0])
		return
	}
	sub, ok := curr[parts[0]].(map[string]any)
	if !ok {
		return
	}
	deleteParamSegments(sub, parts[1:])
	if len(sub) == 0 {
		delete(curr, parts[0])
	}
}

// setParamPath writes val at a dotted path inside root, creating intermediate maps as needed.
// If an ancestor group is explicitly set to nil (disabled), it leaves that group untouched.
func setParamPath(root map[string]any, path string, val any) {
	parts := strings.Split(path, ".")
	curr := root
	for _, part := range parts[:len(parts)-1] {
		existing, exists := curr[part]
		if exists {
			if existing == nil {
				return
			}
			next, ok := existing.(map[string]any)
			if !ok {
				return
			}
			curr = next
		} else {
			next := map[string]any{}
			curr[part] = next
			curr = next
		}
	}
	curr[parts[len(parts)-1]] = val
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
