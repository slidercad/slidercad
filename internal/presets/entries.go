package presets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
)

// PresetEntries is a preset file's "presets" object, kept in the order the file lists
// it. The order is the library author's: pickers show presets in it, a spec without a
// preferred preset opens on the first, and a save keeps it, adding new presets at the end.
// The zero value is empty and ready to use.
type PresetEntries struct {
	keys    []string
	entries map[string]PresetEntry
}

// Len reports how many presets there are.
func (p PresetEntries) Len() int { return len(p.keys) }

// IsZero lets `omitzero` drop an empty object.
func (p PresetEntries) IsZero() bool { return len(p.keys) == 0 }

// Get returns the entry stored under key.
func (p PresetEntries) Get(key string) (PresetEntry, bool) {
	e, ok := p.entries[key]
	return e, ok
}

// Has reports whether key is present.
func (p PresetEntries) Has(key string) bool {
	_, ok := p.entries[key]
	return ok
}

// All yields every key and entry in file order.
func (p PresetEntries) All() iter.Seq2[string, PresetEntry] {
	return func(yield func(string, PresetEntry) bool) {
		for _, k := range p.keys {
			if !yield(k, p.entries[k]) {
				return
			}
		}
	}
}

// Set stores entry under key: in place when key exists, otherwise at the end.
func (p *PresetEntries) Set(key string, entry PresetEntry) {
	if p.entries == nil {
		p.entries = make(map[string]PresetEntry)
	}
	if _, ok := p.entries[key]; !ok {
		p.keys = append(p.keys, key)
	}
	p.entries[key] = entry
}

// Delete removes key, if present.
func (p *PresetEntries) Delete(key string) {
	if _, ok := p.entries[key]; !ok {
		return
	}
	delete(p.entries, key)
	p.keys = slices.DeleteFunc(p.keys, func(k string) bool { return k == key })
}

// Rename moves the entry under oldKey to newKey, keeping its place. Any entry already
// under newKey is replaced, so callers check for a clash first.
func (p *PresetEntries) Rename(oldKey, newKey string) {
	if oldKey == newKey || !p.Has(oldKey) {
		return
	}
	p.Delete(newKey)
	i := slices.Index(p.keys, oldKey)
	p.keys[i] = newKey
	p.entries[newKey] = p.entries[oldKey]
	delete(p.entries, oldKey)
}

// MarshalJSON writes the presets in their stored order.
func (p PresetEntries) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range p.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		entry, err := json.Marshal(p.entries[k])
		if err != nil {
			return nil, fmt.Errorf("preset %q: %w", k, err)
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(entry)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON reads a JSON object, recording its keys in order. A key listed twice
// keeps its first place and its last value, as encoding/json would for a map.
func (p *PresetEntries) UnmarshalJSON(data []byte) error {
	*p = PresetEntries{}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return fmt.Errorf("presets must be a JSON object, got %v", tok)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		var entry PresetEntry
		if err := dec.Decode(&entry); err != nil {
			return fmt.Errorf("preset %q: %w", key, err)
		}
		p.Set(key, entry)
	}
	_, err = dec.Token()
	return err
}
