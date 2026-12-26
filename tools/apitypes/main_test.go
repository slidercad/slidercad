package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

const goMod = "module example.com/app\n\ngo 1.27\n"

// module is a source tree with the given files under internal/.
func module(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{"go.mod": {Data: []byte(goMod)}}
	for name, code := range files {
		fsys[sourceDir+"/"+name] = &fstest.MapFile{Data: []byte(code)}
	}
	return fsys
}

// output is what generate writes for files, without the header.
func output(t *testing.T, files map[string]string) string {
	t.Helper()
	got, err := generate(module(files))
	if err != nil {
		t.Fatal(err)
	}
	rest, ok := strings.CutPrefix(got, header)
	if !ok {
		t.Fatalf("no header:\n%s", got)
	}
	return strings.TrimPrefix(rest, "\n")
}

func TestFields(t *testing.T) {
	for name, tc := range map[string]struct{ goType, tag, want string }{
		"json name":                     {"string", "a_name", "a_name: string;"},
		"no tag":                        {"string", "", "A: string;"},
		"options only":                  {"string", ",omitempty", "A?: string;"},
		"numbers":                       {"float64", "a", "a: number;"},
		"bool":                          {"bool", "a", "a: boolean;"},
		"omitempty":                     {"int", "a,omitempty", "a?: number;"},
		"omitzero":                      {"Inner", "a,omitzero", "a?: Inner;"},
		"pointer":                       {"*int", "a", "a: number | null;"},
		"pointer left out":              {"*Inner", "a,omitempty", "a?: Inner;"},
		"slice":                         {"[]string", "a", "a: string[];"},
		"slice of pointers":             {"[]*int", "a", "a: (number | null)[];"},
		"bytes":                         {"[]byte", "a", "a: string;"},
		"map":                           {"map[string][]int", "a", "a: Record<string, number[]>;"},
		"map by union":                  {"map[Mode]int", "a", "a: Partial<Record<Mode, number>>;"},
		"any":                           {"any", "a", "a: unknown;"},
		"empty interface":               {"map[string]interface{}", "a", "a: Record<string, unknown>;"},
		"raw JSON":                      {"json.RawMessage", "a,omitempty", "a?: unknown;"},
		"time":                          {"time.Time", "a", "a: string;"},
		"time pointer":                  {"*time.Time", "a,omitempty", "a?: string;"},
		"another package":               {"other.Thing", "a", "a: Thing;"},
		"renamed import":                {"o.Thing", "a", "a: Thing;"},
		"alias":                         {"Alias", "a", "a: string[];"},
		"named number":                  {"Count", "a", "a: Count;"},
		"key that is not an identifier": {"int", "a-b", "'a-b': number;"},
	} {
		t.Run(name, func(t *testing.T) {
			field := "A " + tc.goType
			if tc.tag != "" {
				field += " `json:\"" + tc.tag + "\"`"
			}
			got := output(t, map[string]string{
				"a/a.go": `package a

import (
	"encoding/json"
	"time"

	"example.com/app/internal/other"
	o "example.com/app/internal/other"
)

//ts:export
type Outer struct {
	` + field + `
}

type Inner struct{}

type Mode string

const ModeOne Mode = "one"

type Alias = []string

type Count int
`,
				"other/other.go": "package other\n\ntype Thing struct{}\n",
			})
			if want := "export interface Outer {\n\t" + tc.want + "\n}\n"; !strings.Contains(got, want) {
				t.Errorf("output lacks %q:\n%s", want, got)
			}
		})
	}
}

// The whole of an output: names, order, embedding, unions, comments, and only what is referred to.
func TestDeclarations(t *testing.T) {
	got := output(t, map[string]string{
		"b/types.go": `package b

// Kind is what a thing is.
type Kind string

const (
	KindOne Kind = "one"
	KindTwo Kind = "it's two"
)

const other = "not a Kind"

// Base is embedded.
type Base struct {
	ID   string ` + "`json:\"id\"`" + `
	Name string ` + "`json:\"name\"`" + `
}

type Unused struct{ A int }
`,
		"b/more.go": `package b

const KindThree Kind = "three"
`,
		"b/testdata/ignored.go": "not Go at all",
		"b/types_test.go":       "package b\n\n//ts:export\ntype InATest struct{}\n",
		"a/a.go": `package a

import "example.com/app/internal/b"

type (
	// payload is */ everything.
	//
	// It has two paragraphs.
	//
	//ts:export Answer
	payload struct {
		b.Base
		// Name hides the embedded one.
		Name int ` + "`json:\"name\"`" + `
		// Kind says what it is.
		Kind   b.Kind   ` + "`json:\"kind\"`" + `
		Skip   chan int ` + "`json:\"-\"`" + `
		hidden func()
		Next   *payload ` + "`json:\"next,omitempty\"`" + ` // the one after
	}

	//ts:export
	empty struct{}
)

type notExported struct{ A int }
`,
	})
	const want = `/**
 * Answer is *\/ everything.
 *
 * It has two paragraphs.
 */
export interface Answer {
	id: string;
	/** name hides the embedded one. */
	name: number;
	/** kind says what it is. */
	kind: Kind;
	/** the one after */
	next?: Answer;
}

export type Empty = Record<string, never>;

/** Kind is what a thing is. */
export type Kind = 'three' | 'one' | 'it\'s two';
`
	if got != want {
		t.Errorf("output:\n%s\nwant:\n%s", got, want)
	}
}

func TestErrors(t *testing.T) {
	// Each is the body of package a, after its imports.
	for name, tc := range map[string]struct{ code, want string }{
		"unknown name":        {"//ts:export\ntype T struct{ A Missing }", "a.T.A: unsupported type Missing"},
		"missing elsewhere":   {"//ts:export\ntype T struct{ A other.Missing }", "a.T.A: other.Missing: no such type"},
		"outside the module":  {"//ts:export\ntype T struct{ A time.Duration }", "a.T.A: cannot resolve time.Duration"},
		"not imported":        {"//ts:export\ntype T struct{ A zip.File }", "a.T.A: cannot resolve zip.File"},
		"deep inside":         {"//ts:export\ntype T struct{ A []map[string]U }\ntype U struct{ B chan int }", "a.U.B: unsupported type channel"},
		"function":            {"//ts:export\ntype T struct{ A func() }", "unsupported type function"},
		"interface":           {"//ts:export\ntype T struct{ A error }", "unsupported type error"},
		"method interface":    {"//ts:export\ntype T struct{ A interface{ M() } }", "unsupported type interface"},
		"anonymous struct":    {"//ts:export\ntype T struct{ A struct{ B int } }", "struct (give it a name)"},
		"complex":             {"//ts:export\ntype T struct{ A complex64 }", "unsupported type complex64"},
		"generic":             {"//ts:export\ntype T[V any] struct{ A V }", "generic types are not supported"},
		"instantiated":        {"//ts:export\ntype T struct{ A U[int] }\ntype U[V any] struct{}", "a.T.A: unsupported type"},
		"map key":             {"//ts:export\ntype T struct{ A map[int]string }", "unsupported map key number"},
		"string option":       {"//ts:export\ntype T struct{ A int `json:\"a,string\"` }", `unsupported json option "string"`},
		"omitempty struct":    {"//ts:export\ntype T struct{ A U `json:\"a,omitempty\"` }\ntype U struct{}", "omitempty never leaves out a struct"},
		"omitempty time":      {"//ts:export\ntype T struct{ A time.Time `json:\"a,omitempty\"` }", "omitempty never leaves out a struct"},
		"own JSON":            {"//ts:export\ntype T struct{ A U }\ntype U struct{}\nfunc (*U) MarshalJSON() ([]byte, error) { return nil, nil }", "a.U writes its own JSON"},
		"own text":            {"//ts:export\ntype T string\nfunc (T) MarshalText() ([]byte, error) { return nil, nil }", "a.T writes its own JSON"},
		"two builds":          {"//ts:export\ntype T struct{ A U }\ntype U struct{}\ntype U int", "a.U is declared 2 times"},
		"one name twice":      {"//ts:export\ntype T struct{}\n//ts:export T\ntype U struct{}", "a.T and a.U are both T"},
		"embedded pointer":    {"//ts:export\ntype T struct{ *U }\ntype U struct{}", "only a struct can be embedded"},
		"embedded non-struct": {"//ts:export\ntype T struct{ U }\ntype U string", "only a struct can be embedded"},
		"embedded conflict":   {"//ts:export\ntype T struct {\nU\nV\n}\ntype U struct{ A int }\ntype V struct{ A int }", `a.T: more than one field is "A"`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := generate(module(map[string]string{
				"a/a.go": "package a\n\nimport (\n\t\"time\"\n\n\t\"example.com/app/internal/other\"\n)\n\n" + tc.code + "\n",
			}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, module(map[string]string{"a/a.go": "package a\n\n//ts:export\ntype T struct{}\n"})); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, filepath.FromSlash(outputPath))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	// Run from a folder below the module's, as `go test` does.
	t.Chdir(filepath.Join(root, sourceDir, "a"))

	stale := func(why string) {
		t.Helper()
		if err := run(true); err == nil || !strings.Contains(err.Error(), "run `"+command+"`") {
			t.Fatalf("check of %s file = %v, want it to say how to regenerate", why, err)
		}
	}
	stale("a missing")
	if _, err := os.Stat(target); err == nil {
		t.Fatal("--check wrote the file")
	}
	if err := run(false); err != nil {
		t.Fatal(err)
	}
	if err := run(true); err != nil {
		t.Fatal(err)
	}
	written, err := fs.ReadFile(os.DirFS(root), outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(strings.ReplaceAll(string(written), "\n", "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(true); err != nil {
		t.Fatalf("CRLF line endings counted as a change: %v", err)
	}
	if err := os.WriteFile(target, append(written, "// more\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	stale("an edited")
}
