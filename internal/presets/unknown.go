package presets

import (
	"encoding/json"
	"reflect"
	"strings"
)

// unknownKeys holds what a JSON object in a preset file has besides the keys this version of
// SliderCAD knows, so that saving the file leaves them in place.
type unknownKeys map[string]json.RawMessage

// decodeKeeping reads the JSON object data into known, a pointer to a struct, and returns its other keys.
func decodeKeeping(data []byte, known any) (unknownKeys, error) {
	if err := json.Unmarshal(data, known); err != nil {
		return nil, err
	}
	var others unknownKeys
	if err := json.Unmarshal(data, &others); err != nil {
		return nil, err
	}
	fields := reflect.TypeOf(known).Elem()
	for i := range fields.NumField() {
		name, _, _ := strings.Cut(fields.Field(i).Tag.Get("json"), ",")
		for key := range others {
			// As encoding/json matches them, so that no key is both read and kept.
			if name != "" && strings.EqualFold(key, name) {
				delete(others, key)
			}
		}
	}
	return others, nil
}

// encodeWith writes the struct known as a JSON object, followed by the other keys in alphabetical order.
func encodeWith(known any, others unknownKeys) ([]byte, error) {
	data, err := json.Marshal(known)
	if err != nil || len(others) == 0 {
		return data, err
	}
	rest, err := json.Marshal(others)
	if err != nil {
		return nil, err
	}
	if string(data) == "{}" {
		return rest, nil
	}
	return append(append(data[:len(data)-1], ','), rest[1:]...), nil
}

// The same structs without the methods below, for encoding/json to read and write their known keys.
type (
	knownFile  PresetFile
	knownBase  BaseSection
	knownEntry PresetEntry
)

func (f *PresetFile) UnmarshalJSON(data []byte) (err error) {
	f.unknown, err = decodeKeeping(data, (*knownFile)(f))
	return err
}

func (f PresetFile) MarshalJSON() ([]byte, error) { return encodeWith(knownFile(f), f.unknown) }

func (b *BaseSection) UnmarshalJSON(data []byte) (err error) {
	b.unknown, err = decodeKeeping(data, (*knownBase)(b))
	return err
}

func (b BaseSection) MarshalJSON() ([]byte, error) { return encodeWith(knownBase(b), b.unknown) }

func (e *PresetEntry) UnmarshalJSON(data []byte) (err error) {
	e.unknown, err = decodeKeeping(data, (*knownEntry)(e))
	return err
}

func (e PresetEntry) MarshalJSON() ([]byte, error) { return encodeWith(knownEntry(e), e.unknown) }
