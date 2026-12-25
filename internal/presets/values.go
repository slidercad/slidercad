package presets

import (
	"reflect"
	"strings"
)

// FilterParams removes keys not present in canonical defaults/shape (recursively for nested maps).
func FilterParams(raw map[string]any, defaults map[string]any) map[string]any {
	res := make(map[string]any)
	for k, defVal := range defaults {
		val, ok := raw[k]
		if !ok {
			continue
		}
		if val == nil {
			res[k] = nil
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
		var shapeMap map[string]any
		if shape != nil {
			if sm, sok := shape[k].(map[string]any); sok {
				shapeMap = sm
			}
		}
		if defIsMap && curIsMap {
			sub := sparseDiffWithShape(curMap, defMap, shapeMap)
			if len(sub) > 0 {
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

func getMapAtPath(root map[string]any, path string) (any, bool) {
	if root == nil || path == "" {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var curr any = root
	for _, part := range parts {
		m, ok := curr.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[part]
		if !exists {
			return nil, false
		}
		curr = v
	}
	return curr, true
}

func setOrDeleteAtPath(root map[string]any, path string, val any, remove bool) {
	if root == nil || path == "" {
		return
	}
	parts := strings.Split(path, ".")
	curr := root
	for i := 0; i < len(parts)-1; i++ {
		next, ok := curr[parts[i]].(map[string]any)
		if !ok {
			if remove {
				return
			}
			next = map[string]any{}
			curr[parts[i]] = next
		}
		curr = next
	}
	last := parts[len(parts)-1]
	if remove {
		delete(curr, last)
	} else {
		curr[last] = val
	}
}

func valuesEqual(a, b any) bool {
	// Normalize int/float64 comparison since JSON numbers decode as float64
	af, aok := toFloat(a)
	bf, bok := toFloat(b)
	if aok && bok {
		return af == bf
	}
	am, amok := a.(map[string]any)
	bm, bmok := b.(map[string]any)
	if amok && bmok {
		if len(am) != len(bm) {
			return false
		}
		for k, av := range am {
			bv, exists := bm[k]
			if !exists || !valuesEqual(av, bv) {
				return false
			}
		}
		return true
	}
	as, asok := a.([]any)
	bs, bsok := b.([]any)
	if asok && bsok {
		if len(as) != len(bs) {
			return false
		}
		for i := range as {
			if !valuesEqual(as[i], bs[i]) {
				return false
			}
		}
		return true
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
		return deepCopyMap(val)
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

func deepCopyMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = deepCopyValue(v)
	}
	return dst
}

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
	for compPath := range compPresets {
		curSub, curOk := getMapAtPath(v.CurrentParams, compPath)
		baseSub, baseOk := getMapAtPath(v.Baseline, compPath)
		shapeSub, _ := getMapAtPath(shape, compPath)
		curMap, curIsMap := curSub.(map[string]any)
		baseMap, baseIsMap := baseSub.(map[string]any)
		shapeMap, _ := shapeSub.(map[string]any)
		if curOk && baseOk && curIsMap && baseIsMap {
			subDiff := sparseDiffWithShape(curMap, baseMap, shapeMap)
			setOrDeleteAtPath(params, compPath, subDiff, len(subDiff) == 0)
		}
	}
	return compPresets, params
}
