package libraries

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func mustHash(t *testing.T, root string) string {
	t.Helper()
	h, err := TreeHash(root)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestTreeHash(t *testing.T) {
	base := map[string]string{
		"library.json":           `{"id":"m"}`,
		"box/box.py":             "x = 1\n",
		"components/__init__.py": "",
		".gitignore":             "*.pyc\n",
	}
	a, b := t.TempDir(), t.TempDir()
	writeTree(t, a, base)
	writeTree(t, b, base)
	h := mustHash(t, a)
	if !strings.HasPrefix(h, "sha256:") || h != mustHash(t, b) {
		t.Fatalf("identical trees hash differently: %s vs %s", h, mustHash(t, b))
	}

	// What a library in use accumulates does not count as an edit.
	writeTree(t, b, map[string]string{
		".venv/pyvenv.cfg":                    "home = x\n",
		"venv/bin/python":                     "",
		"box/__pycache__/box.cpython-313.pyc": "bytecode",
		"stray.pyc":                           "bytecode",
		".DS_Store":                           "finder",
		".agents/skills/x/SKILL.md":           "skill",
		".git/HEAD":                           "ref",
	})
	if mustHash(t, b) != h {
		t.Fatal("skipped entries changed the hash")
	}

	// A CRLF re-save is not an edit; a content change, new file or dotfile is.
	writeTree(t, b, map[string]string{"box/box.py": "x = 1\r\n"})
	if mustHash(t, b) != h {
		t.Fatal("line endings changed the hash")
	}
	for rel, content := range map[string]string{"box/box.py": "x = 2\n", "box/new.py": "", ".editorconfig": "root = true\n"} {
		c := t.TempDir()
		writeTree(t, c, base)
		writeTree(t, c, map[string]string{rel: content})
		if mustHash(t, c) == h {
			t.Errorf("change to %s not detected", rel)
		}
	}
}

func TestTreeHashDoesNotFollowLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root, outside := t.TempDir(), t.TempDir()
	writeTree(t, root, map[string]string{"a.py": ""})
	writeTree(t, outside, map[string]string{"secret.py": "x"})
	before := mustHash(t, root)
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	withLink := mustHash(t, root)
	if withLink == before {
		t.Fatal("a new link should count as a change")
	}
	writeTree(t, outside, map[string]string{"secret.py": "changed"})
	if mustHash(t, root) != withLink {
		t.Fatal("hash followed the link into another folder")
	}
}

func zipOf(t *testing.T, prefix string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for rel, content := range files {
		w, err := zw.Create(prefix + rel)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFetchRecordsOriginOfExactCommit(t *testing.T) {
	sha := strings.Repeat("c", 40)
	files := map[string]string{"library.json": `{"id":"m"}`, "box/box.py": "x = 1\n"}
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write(zipOf(t, "models-"+sha+"/", files))
	}))
	defer srv.Close()
	archiveURL := func(owner, repo, ref string) string { return srv.URL + "/" + owner + "/" + repo + "/" + ref + ".zip" }

	target := filepath.Join(t.TempDir(), "models")
	origin, err := Fetch(context.Background(), FetchOptions{
		Owner: "slidercad", Repo: "models", Commit: sha, TargetDir: target, ArchiveURL: archiveURL,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/slidercad/models/"+sha+".zip" {
		t.Fatalf("downloaded %s", gotPath)
	}
	if origin.Source != "github.com/slidercad/models" || origin.Commit != sha || origin.TreeHash != mustHash(t, target) {
		t.Fatalf("origin = %+v", origin)
	}

	if _, err := Fetch(context.Background(), FetchOptions{Owner: "o", Repo: "r", Commit: "HEAD", TargetDir: t.TempDir()}, nil); err == nil {
		t.Fatal("fetched without a full commit ID")
	}
}
