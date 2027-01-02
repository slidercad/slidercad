package variables

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLibraryAndUserScopes(t *testing.T) {
	s, err := NewStoreAt(filepath.Join(t.TempDir(), "variables.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := LibraryPath(root)
	if err := os.WriteFile(path, []byte(`{"extra":1,"variables":{"gap":{"value":1,"unit":" mm "},"width":{"value":5}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{"global":{"gap":{"value":2}},"libraries":{"a":{"gap":{"value":3}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	c := s.Catalog(map[string]string{"a": root, "b": t.TempDir()})
	effective, own := c.Values()
	if effective["a"]["gap"] != 3 || effective["b"]["gap"] != 2 || own["a"]["gap"] != 1 || len(own["b"]) != 0 || effective["a"]["width"] != 5 || c.Libraries["a"]["gap"].Unit != "mm" {
		t.Fatal(c, effective, own)
	}
	if err := WriteLibrary(root, c.Libraries["a"], Entries{"x": {Value: 22}}); err != nil {
		t.Fatal(err)
	}
	if err := WriteLibrary(root, c.Libraries["a"], Entries{}); err == nil {
		t.Fatal("accepted stale write")
	}
	for _, bad := range []string{"", "null", `{"variables":null}`, `{"variables":{"gap":{"value":true}}}`} {
		if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadLibrary(root, false); err == nil {
			t.Fatal("read invalid", bad)
		}
		if err := WriteLibrary(root, nil, Entries{}); err == nil {
			t.Fatal("overwrote invalid", bad)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != bad {
			t.Fatal("lost original")
		}
	}
	backups, _ := filepath.Glob(path + ".corrupt.*")
	if len(backups) != 4 {
		t.Fatal(backups)
	}
}
