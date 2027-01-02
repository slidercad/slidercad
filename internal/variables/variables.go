// Package variables manages SliderCAD's user variables file (<config>/variables.json).
package variables

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
)

const maxNameLength = 64

var validNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ErrVariableExists is returned when creating or renaming to a variable name that is already taken.
var ErrVariableExists = errors.New("a variable with that name already exists")

// ErrVariableNotFound is returned when the named variable does not exist.
var ErrVariableNotFound = errors.New("variable not found")

// Variable is one named numeric value.
//
//ts:export
type Variable struct {
	Value       float64 `json:"value"`
	Unit        string  `json:"unit,omitempty"`
	Description string  `json:"description,omitempty"`
}

// UserVariablesFile is the on-disk shape of <config>/variables.json. Unknown top-level keys are
// ignored on read; there is no version envelope.
type UserVariablesFile struct {
	Global    map[string]Variable            `json:"global,omitempty"`
	Libraries map[string]map[string]Variable `json:"libraries,omitempty"`
}

// ValidateName checks that name is a valid ASCII identifier (up to 64 characters).
func ValidateName(name string) error {
	if name == "" {
		return errors.New("variable name is required")
	}
	if len(name) > maxNameLength {
		return fmt.Errorf("variable name %q exceeds %d characters", name, maxNameLength)
	}
	if !validNamePattern.MatchString(name) {
		return fmt.Errorf("invalid variable name %q: use letters, digits, and underscores starting with a letter or underscore", name)
	}
	return nil
}

// ValidateValue checks that value is a finite number.
func ValidateValue(value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return errors.New("variable value must be a finite number")
	}
	return nil
}

// normalizeVariable trims optional text fields.
func normalizeVariable(v Variable) Variable {
	v.Unit = strings.TrimSpace(v.Unit)
	v.Description = strings.TrimSpace(v.Description)
	return v
}

func isNullJSON(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func parseObject(raw json.RawMessage, what string) (map[string]json.RawMessage, error) {
	if isNullJSON(raw) {
		return nil, fmt.Errorf("%s must be a JSON object", what)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("%s must be a JSON object", what)
	}
	return obj, nil
}

func parseString(raw json.RawMessage, what string) (string, error) {
	if isNullJSON(raw) {
		return "", fmt.Errorf("%s must be a string", what)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("%s must be a string", what)
	}
	return strings.TrimSpace(s), nil
}

func parseVariableEntry(raw json.RawMessage, where string) (Variable, error) {
	obj, err := parseObject(raw, where)
	if err != nil {
		return Variable{}, err
	}
	rawVal, hasVal := obj["value"]
	if !hasVal {
		return Variable{}, fmt.Errorf("%s is missing required numeric field \"value\"", where)
	}
	if isNullJSON(rawVal) {
		return Variable{}, fmt.Errorf("%s.value must be a finite number", where)
	}
	var val float64
	if err := json.Unmarshal(rawVal, &val); err != nil {
		return Variable{}, fmt.Errorf("%s.value must be a finite number", where)
	}
	if err := ValidateValue(val); err != nil {
		return Variable{}, fmt.Errorf("%s.value: %w", where, err)
	}

	var unit string
	if rawUnit, ok := obj["unit"]; ok {
		unit, err = parseString(rawUnit, where+".unit")
		if err != nil {
			return Variable{}, err
		}
	}

	var desc string
	if rawDesc, ok := obj["description"]; ok {
		desc, err = parseString(rawDesc, where+".description")
		if err != nil {
			return Variable{}, err
		}
	}

	return Variable{
		Value:       val,
		Unit:        unit,
		Description: desc,
	}, nil
}

func parseVariableMap(raw json.RawMessage, where string) (map[string]Variable, error) {
	obj, err := parseObject(raw, where)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Variable, len(obj))
	for name, entryRaw := range obj {
		if err := ValidateName(name); err != nil {
			return nil, fmt.Errorf("%s.%s: %w", where, name, err)
		}
		v, err := parseVariableEntry(entryRaw, fmt.Sprintf("%s.%s", where, name))
		if err != nil {
			return nil, err
		}
		out[name] = v
	}
	return out, nil
}

// ParseUserVariables parses and validates variables.json fail-closed.
func ParseUserVariables(data []byte) (UserVariablesFile, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if len(bytes.TrimSpace(data)) == 0 {
		return UserVariablesFile{}, errors.New("variables.json is empty")
	}
	root, err := parseObject(data, "variables.json")
	if err != nil {
		return UserVariablesFile{}, err
	}

	out := UserVariablesFile{
		Global:    map[string]Variable{},
		Libraries: map[string]map[string]Variable{},
	}

	if rawGlobal, ok := root["global"]; ok {
		parsed, err := parseVariableMap(rawGlobal, "global")
		if err != nil {
			return UserVariablesFile{}, err
		}
		out.Global = parsed
	}

	if rawLibs, ok := root["libraries"]; ok {
		libsObj, err := parseObject(rawLibs, "libraries")
		if err != nil {
			return UserVariablesFile{}, err
		}
		for libID, rawLibVars := range libsObj {
			if strings.TrimSpace(libID) == "" {
				return UserVariablesFile{}, errors.New("libraries key must not be empty")
			}
			parsed, err := parseVariableMap(rawLibVars, fmt.Sprintf("libraries.%s", libID))
			if err != nil {
				return UserVariablesFile{}, err
			}
			out.Libraries[libID] = parsed
		}
	}

	return out, nil
}

func cloneFile(src UserVariablesFile) UserVariablesFile {
	out := UserVariablesFile{
		Global:    make(map[string]Variable, len(src.Global)),
		Libraries: make(map[string]map[string]Variable, len(src.Libraries)),
	}
	for k, v := range src.Global {
		out.Global[k] = v
	}
	for libID, vars := range src.Libraries {
		cp := make(map[string]Variable, len(vars))
		for k, v := range vars {
			cp[k] = v
		}
		out.Libraries[libID] = cp
	}
	return out
}
