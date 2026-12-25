//go:build e2e

package e2e_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"io/fs"
	"strings"
	"testing"
)

// ---------- JSON values ----------

func jsonMap(t *testing.T, v any, name string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected %s to be JSON object, got %T (%v)", name, v, v)
	}
	return m
}

func jsonSlice(t *testing.T, v any, name string) []any {
	t.Helper()
	s, ok := v.([]any)
	if !ok {
		t.Fatalf("expected %s to be JSON array, got %T (%v)", name, v, v)
	}
	return s
}

func jsonStr(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// ---------- Schemas, geometry and exported files ----------

// findField returns the schema field or group with this path or name, at any depth.
func findField(fields []any, id string) map[string]any {
	for _, f := range fields {
		field, ok := f.(map[string]any)
		if !ok {
			continue
		}
		if jsonStr(field, "path") == id || jsonStr(field, "name") == id {
			return field
		}
		if children, ok := field["children"].([]any); ok {
			if hit := findField(children, id); hit != nil {
				return hit
			}
		}
	}
	return nil
}

// renderParts returns the parts a render drew, of which there must be some.
func renderParts(t *testing.T, render map[string]any) []any {
	t.Helper()
	parts := jsonSlice(t, jsonMap(t, render["shapes"], "shapes")["parts"], "shapes.parts")
	if len(parts) == 0 {
		t.Fatalf("expected at least 1 part in shapes.parts")
	}
	return parts
}

func countEdgesInRender(t *testing.T, render map[string]any) int {
	t.Helper()
	total := 0
	for _, p := range renderParts(t, render) {
		shape := jsonMap(t, jsonMap(t, p, "part")["shape"], "part.shape")
		switch segments := shape["segments_per_edge"].(type) {
		case map[string]any: // base64 of one uint32 per edge
			raw, err := base64.StdEncoding.DecodeString(jsonStr(segments, "buffer"))
			if err != nil {
				t.Fatalf("decode segments_per_edge b64: %v", err)
			}
			if len(raw)%4 != 0 {
				t.Fatalf("segments_per_edge uint32 byte length %d not divisible by 4", len(raw))
			}
			total += len(raw) / 4
		case []any:
			total += len(segments)
		default:
			t.Fatalf("unexpected segments_per_edge type %T", segments)
		}
	}
	return total
}

func stlTriangleCount(t *testing.T, data []byte) int {
	t.Helper()
	text := bytes.TrimSpace(data)
	if bytes.HasPrefix(text, []byte("solid")) && bytes.Contains(text, []byte("endsolid")) && bytes.Contains(text, []byte("facet")) {
		return bytes.Count(text, []byte("facet normal"))
	}
	if len(data) < 84 {
		t.Fatalf("binary STL too short: %d bytes", len(data))
	}
	count := int(binary.LittleEndian.Uint32(data[80:84]))
	if want := 84 + count*50; len(data) != want {
		t.Fatalf("binary STL length %d != 84 + 50*%d (%d)", len(data), count, want)
	}
	return count
}

func requireValidExport(t *testing.T, format string, data []byte) {
	t.Helper()
	switch format {
	case "stl":
		if stlTriangleCount(t, data) == 0 {
			t.Fatalf("STL has 0 triangles")
		}
	case "step":
		text := strings.TrimSpace(string(data))
		if !strings.HasPrefix(text, "ISO-10303-21;") || !strings.Contains(text, "END-ISO-10303-21;") {
			t.Fatalf("invalid STEP payload (len=%d)", len(data))
		}
	case "3mf":
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("invalid 3MF ZIP: %v", err)
		}
		if _, err := fs.Stat(archive, "3D/3dmodel.model"); err != nil {
			t.Fatalf("3MF has no model: %v", err)
		}
	default:
		t.Fatalf("no check for the %s format", format)
	}
}
