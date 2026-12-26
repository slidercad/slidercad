package server

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
)

// fakeTrash stands in for the system's trash: it moves what it is given into its own folder.
type fakeTrash struct {
	dir   string
	moved []string
	// err makes every move fail; keep makes it report success and leave the folder where it is.
	err  error
	keep bool
}

func (f *fakeTrash) MoveToTrash(path string) error {
	if f.err != nil {
		return f.err
	}
	f.moved = append(f.moved, path)
	if f.keep {
		return nil
	}
	return os.Rename(path, filepath.Join(f.dir, filepath.Base(path)))
}

// folderServer serves a writable library "lib" and returns its folder and the server's trash.
func folderServer(t *testing.T, extra ...config.Library) (*Server, string, *fakeTrash) {
	t.Helper()
	srv := newTestServer(t, nil)
	root := filepath.Join(t.TempDir(), "lib")
	mkdir(t, root)
	trash := &fakeTrash{dir: t.TempDir()}
	srv.SetTrash(trash)
	serveLibraries(t, srv, append([]config.Library{{ID: "lib", Name: "Lib", Path: root}}, extra...)...)
	return srv, root, trash
}

const testModel = "def create_bin(): return None\n"

func createFolder(srv *Server, library, parent, name string) (int, string) {
	rec := serve(srv, http.MethodPost, "/api/libraries/"+library+"/folders",
		createFolderRequest{Parent: parent, Name: name})
	return rec.Code, rec.Body.String()
}

func contentsURL(library, folder string) string {
	return "/api/libraries/" + library + "/folders/contents?path=" + url.QueryEscape(folder)
}

func folderContents(t *testing.T, srv *Server, folder string) folderContentsResponse {
	t.Helper()
	var resp folderContentsResponse
	decode(t, mustServe(t, srv, http.MethodGet, contentsURL("lib", folder), nil), &resp)
	return resp
}

func deleteFolder(srv *Server, library, folder, fingerprint string) (int, string) {
	rec := serve(srv, http.MethodPost, "/api/libraries/"+library+"/folders/delete",
		deleteFolderRequest{Path: folder, Fingerprint: fingerprint})
	return rec.Code, rec.Body.String()
}

// wantRefused checks that neither describing nor deleting a folder is allowed.
func wantRefused(t *testing.T, srv *Server, library, folder string, status int, code string) {
	t.Helper()
	rec := serve(srv, http.MethodGet, contentsURL(library, folder), nil)
	if rec.Code != status || !strings.Contains(rec.Body.String(), code) {
		t.Errorf("contents of %s %q = %d %s, want %d %s", library, folder, rec.Code, rec.Body, status, code)
	}
	got, body := deleteFolder(srv, library, folder, "any")
	if got != status || !strings.Contains(body, code) {
		t.Errorf("delete of %s %q = %d %s, want %d %s", library, folder, got, body, status, code)
	}
}

func wantExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("%s should still be there: %v", path, err)
	}
}

func TestCreateFolder(t *testing.T) {
	srv, root, _ := folderServer(t)

	for _, tc := range []struct{ parent, name, want string }{
		{"", " parts ", "parts"},
		{"parts", "clips", "parts/clips"},
		// Only a library's root skips these names.
		{"parts", "tests", "parts/tests"},
	} {
		var resp createFolderResponse
		decode(t, mustServe(t, srv, http.MethodPost, "/api/libraries/lib/folders",
			createFolderRequest{Parent: tc.parent, Name: tc.name}), &resp)
		if resp.Path != tc.want {
			t.Errorf("created %q, want %q", resp.Path, tc.want)
		}
		wantExists(t, filepath.Join(root, filepath.FromSlash(tc.want)))
	}

	var listed struct {
		EmptyFolders []struct {
			Path   string   `json:"path"`
			Labels []string `json:"labels"`
		} `json:"empty_folders"`
	}
	decode(t, mustServe(t, srv, http.MethodGet, "/api/models", nil), &listed)
	var paths []string
	for _, f := range listed.EmptyFolders {
		paths = append(paths, f.Path)
	}
	slices.Sort(paths)
	if want := []string{"parts", "parts/clips", "parts/tests"}; !slices.Equal(paths, want) {
		t.Errorf("empty folders = %v, want %v", paths, want)
	}
}

func TestCreateFolderRefusals(t *testing.T) {
	readOnly := filepath.Join(t.TempDir(), "readonly")
	mkdir(t, readOnly)
	srv, root, _ := folderServer(t, config.Library{ID: "ro", Name: "RO", Path: readOnly, ReadOnly: true})
	writeTestFile(t, filepath.Join(root, "notes"), "")
	mkdir(t, filepath.Join(root, "taken"))
	mkdir(t, filepath.Join(root, "exports"))

	for _, name := range []string{
		"", "  ", ".", "..", ".hidden", "end.", "a..b", "a/b", `a\b`, "a:b", "a*", "___", "CON", "nul.old",
		"__pycache__", "venv", "node_modules", "build", "dist", "exports", "tests", "test", strings.Repeat("a", 65),
	} {
		if code, body := createFolder(srv, "lib", "", name); code != http.StatusBadRequest {
			t.Errorf("name %q = %d %s, want 400", name, code, body)
		}
	}
	for _, name := range []string{"taken", "notes"} {
		if code, body := createFolder(srv, "lib", "", name); code != http.StatusConflict {
			t.Errorf("existing name %q = %d %s, want 409", name, code, body)
		}
	}
	for _, parent := range []string{".", "..", "../lib", "taken/..", "/tmp", "missing", "notes", "exports", "taken/"} {
		if code, body := createFolder(srv, "lib", parent, "new"); code != http.StatusBadRequest {
			t.Errorf("parent %q = %d %s, want 400", parent, code, body)
		}
	}
	if code, _ := createFolder(srv, "ro", "", "new"); code != http.StatusForbidden {
		t.Errorf("read-only library = %d, want 403", code)
	}
	wantNotExist(t, filepath.Join(readOnly, "new"))
	if code, _ := createFolder(srv, "nope", "", "new"); code != http.StatusNotFound {
		t.Errorf("unknown library = %d, want 404", code)
	}
}

func TestFolderRefusesLinks(t *testing.T) {
	for kind, link := range linkKinds {
		t.Run(kind, func(t *testing.T) {
			srv, root, trash := folderServer(t)
			outside := t.TempDir()
			mkdir(t, filepath.Join(outside, "inner"))
			link(t, outside, filepath.Join(root, "linked"))

			for _, folder := range []string{"linked", "linked/inner"} {
				wantRefused(t, srv, "lib", folder, http.StatusConflict, "symlink_not_allowed")
			}
			for _, parent := range []string{"linked", "linked/inner"} {
				if code, body := createFolder(srv, "lib", parent, "new"); code != http.StatusConflict {
					t.Errorf("create in %q = %d %s, want 409", parent, code, body)
				}
			}
			wantNotExist(t, filepath.Join(outside, "new"))
			wantExists(t, filepath.Join(outside, "inner"))
			if len(trash.moved) != 0 {
				t.Errorf("trashed %v", trash.moved)
			}
		})
	}
}

// A link in the folder goes to the trash as a link: what it points at stays.
func TestDeleteFolderDoesNotFollowLinksInside(t *testing.T) {
	for kind, link := range linkKinds {
		t.Run(kind, func(t *testing.T) {
			srv, root, trash := folderServer(t)
			outside := t.TempDir()
			writeTestFile(t, filepath.Join(outside, "keep.txt"), "kept")
			mkdir(t, filepath.Join(root, "folder"))
			link(t, outside, filepath.Join(root, "folder", "link"))

			contents := folderContents(t, srv, "folder")
			if contents.Empty || contents.OtherFiles.Count != 1 {
				t.Fatalf("contents = %+v, want one other file", contents)
			}
			if code, body := deleteFolder(srv, "lib", "folder", contents.Fingerprint); code != http.StatusOK {
				t.Fatalf("delete = %d %s", code, body)
			}
			if len(trash.moved) != 1 {
				t.Errorf("trashed %v", trash.moved)
			}
			wantFileContent(t, filepath.Join(outside, "keep.txt"), "kept")
		})
	}
}

func TestDeleteFolderRefusals(t *testing.T) {
	readOnly := filepath.Join(t.TempDir(), "readonly")
	mkdir(t, filepath.Join(readOnly, "folder"))
	srv, root, trash := folderServer(t, config.Library{ID: "ro", Name: "RO", Path: readOnly, ReadOnly: true})
	writeTestFile(t, filepath.Join(root, "file"), "")
	for _, folder := range []string{"folder", ".git", "exports", "build"} {
		mkdir(t, filepath.Join(root, folder))
	}

	for _, folder := range []string{"", ".", "..", "../lib", "folder/..", "folder/", root, ".git", "exports", "build", "file"} {
		wantRefused(t, srv, "lib", folder, http.StatusBadRequest, "invalid_folder")
	}
	wantRefused(t, srv, "lib", "missing", http.StatusBadRequest, "invalid_folder")
	wantRefused(t, srv, "ro", "folder", http.StatusForbidden, "library_read_only")
	wantRefused(t, srv, "nope", "folder", http.StatusNotFound, "library_not_found")
	if len(trash.moved) != 0 {
		t.Errorf("trashed %v", trash.moved)
	}
	for _, path := range []string{filepath.Join(root, "folder"), filepath.Join(readOnly, "folder")} {
		wantExists(t, path)
	}
}

func TestDeleteFolderRefusesOtherLibraries(t *testing.T) {
	root := filepath.Join(t.TempDir(), "lib")
	nested := filepath.Join(root, "holder", "nested")
	locked := filepath.Join(root, "locked")
	mkdir(t, filepath.Join(nested, "inner"))
	mkdir(t, filepath.Join(locked, "inner"))
	srv := newTestServer(t, nil)
	trash := &fakeTrash{dir: t.TempDir()}
	srv.SetTrash(trash)
	serveLibraries(t, srv,
		config.Library{ID: "lib", Name: "Lib", Path: root},
		config.Library{ID: "nested", Name: "Nested", Path: nested},
		config.Library{ID: "locked", Name: "Locked", Path: locked, ReadOnly: true})

	// Holds a library, or is one.
	wantRefused(t, srv, "lib", "holder", http.StatusConflict, "folder_holds_library")
	wantRefused(t, srv, "lib", "holder/nested", http.StatusConflict, "folder_holds_library")
	// Is in a read-only library, however it is reached.
	wantRefused(t, srv, "lib", "locked", http.StatusForbidden, "library_read_only")
	wantRefused(t, srv, "lib", "locked/inner", http.StatusForbidden, "library_read_only")
	if code, _ := createFolder(srv, "lib", "locked", "new"); code != http.StatusForbidden {
		t.Errorf("create in a nested read-only library = %d, want 403", code)
	}
	if len(trash.moved) != 0 {
		t.Errorf("trashed %v", trash.moved)
	}
}

func TestDeleteEmptyFolderRemovesItWithoutTheTrash(t *testing.T) {
	srv, root, trash := folderServer(t)
	writeTestFile(t, filepath.Join(root, "old", "sub", "__pycache__", "x.pyc"), "")
	writeTestFile(t, filepath.Join(root, "old", ".DS_Store"), "")

	contents := folderContents(t, srv, "old")
	if !contents.Empty || !contents.TrashAvailable {
		t.Fatalf("contents = %+v, want empty", contents)
	}
	if code, body := deleteFolder(srv, "lib", "old", contents.Fingerprint); code != http.StatusOK {
		t.Fatalf("delete = %d %s", code, body)
	}
	wantNotExist(t, filepath.Join(root, "old"))
	if len(trash.moved) != 0 {
		t.Errorf("trashed %v", trash.moved)
	}
}

func TestDeleteFolderMovesItToTheTrash(t *testing.T) {
	srv, root, trash := folderServer(t)
	writeTestFile(t, filepath.Join(root, "shelf", "bin", "bin.py"), testModel)
	writeTestFile(t, filepath.Join(root, "user.py"), "from shelf.bin import bin\n")

	contents := folderContents(t, srv, "shelf")
	if contents.Empty || len(contents.Models) != 1 || contents.Models[0].ID != "lib/shelf/bin" {
		t.Fatalf("contents = %+v, want the one model", contents)
	}
	if !contents.ImportsChecked || len(contents.ImportedBy) != 1 || contents.ImportedBy[0].Path != "user.py" {
		t.Errorf("imported by = %+v (checked %v)", contents.ImportedBy, contents.ImportsChecked)
	}
	if contents.UserPresets {
		t.Error("no user presets were saved")
	}
	if code, body := deleteFolder(srv, "lib", "shelf", contents.Fingerprint); code != http.StatusOK {
		t.Fatalf("delete = %d %s", code, body)
	}
	wantNotExist(t, filepath.Join(root, "shelf"))
	wantExists(t, filepath.Join(trash.dir, "shelf", "bin", "bin.py"))
}

func TestFolderContentsReportUserPresets(t *testing.T) {
	srv, root, _ := folderServer(t)
	writeTestFile(t, filepath.Join(root, "shelf", "bin", "bin.py"),
		"from dataclasses import dataclass\n\n@dataclass\nclass BinParams:\n    width: int = 1\n\ndef create_bin(params: BinParams): return None\n")
	mustServe(t, srv, http.MethodPost, modelPath("lib/shelf/bin", "/presets"),
		map[string]any{"label": "Mine", "params": map[string]any{"width": 2}, "scope": "user"})

	if !folderContents(t, srv, "shelf").UserPresets {
		t.Error("user presets were not reported")
	}
}

func TestDeleteFolderRefusesAChangedFolder(t *testing.T) {
	srv, root, trash := folderServer(t)
	writeTestFile(t, filepath.Join(root, "folder", "a.txt"), "a")
	mkdir(t, filepath.Join(root, "empty"))
	full := folderContents(t, srv, "folder")
	empty := folderContents(t, srv, "empty")

	writeTestFile(t, filepath.Join(root, "folder", "b.txt"), "b")
	writeTestFile(t, filepath.Join(root, "empty", "new.txt"), "new")

	for folder, fingerprint := range map[string]string{"folder": full.Fingerprint, "empty": empty.Fingerprint} {
		if code, body := deleteFolder(srv, "lib", folder, fingerprint); code != http.StatusConflict ||
			!strings.Contains(body, "folder_changed") {
			t.Errorf("delete %q = %d %s, want 409 folder_changed", folder, code, body)
		}
	}
	wantFileContent(t, filepath.Join(root, "empty", "new.txt"), "new")
	wantExists(t, filepath.Join(root, "folder", "b.txt"))
	if len(trash.moved) != 0 {
		t.Errorf("trashed %v", trash.moved)
	}
}

// What turns up in an empty folder after it was read is not on the list, so stops the delete.
func TestRemoveEmptyFolderKeepsWhatWasNotListed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "folder")
	writeTestFile(t, filepath.Join(dir, "sub", ".DS_Store"), "")
	writeTestFile(t, filepath.Join(dir, "sub", "new.py"), "mine")

	err := removeEmptyFolder(dir, []string{"sub/.DS_Store", "sub"})
	var refused *refusal
	if !errors.As(err, &refused) || refused.code != "folder_changed" {
		t.Fatalf("err = %v, want folder_changed", err)
	}
	wantFileContent(t, filepath.Join(dir, "sub", "new.py"), "mine")

	if err := removeEmptyFolder(dir, []string{"../escape"}); err == nil {
		t.Error("a path outside the folder was accepted")
	}
}

func TestDeleteFolderLeavesItWhenTheTrashFails(t *testing.T) {
	for name, trash := range map[string]*fakeTrash{
		"error":       {err: errors.New("no trash on this drive")},
		"still there": {keep: true},
	} {
		t.Run(name, func(t *testing.T) {
			srv, root, _ := folderServer(t)
			srv.SetTrash(trash)
			writeTestFile(t, filepath.Join(root, "folder", "a.txt"), "a")
			contents := folderContents(t, srv, "folder")

			code, body := deleteFolder(srv, "lib", "folder", contents.Fingerprint)
			if code != http.StatusInternalServerError || !strings.Contains(body, "trash_failed") {
				t.Errorf("delete = %d %s, want 500 trash_failed", code, body)
			}
			wantFileContent(t, filepath.Join(root, "folder", "a.txt"), "a")
		})
	}
}

// Server builds have no trash: they delete empty folders only.
func TestDeleteFolderWithoutATrash(t *testing.T) {
	srv, root, _ := folderServer(t)
	srv.SetTrash(nil)
	writeTestFile(t, filepath.Join(root, "full", "a.txt"), "a")
	mkdir(t, filepath.Join(root, "empty"))

	full := folderContents(t, srv, "full")
	if full.TrashAvailable {
		t.Error("there is no trash")
	}
	if code, body := deleteFolder(srv, "lib", "full", full.Fingerprint); code != http.StatusBadRequest ||
		!strings.Contains(body, "desktop_unavailable") {
		t.Errorf("delete = %d %s, want 400 desktop_unavailable", code, body)
	}
	wantFileContent(t, filepath.Join(root, "full", "a.txt"), "a")

	empty := folderContents(t, srv, "empty")
	if code, body := deleteFolder(srv, "lib", "empty", empty.Fingerprint); code != http.StatusOK {
		t.Errorf("delete an empty folder = %d %s", code, body)
	}
	wantNotExist(t, filepath.Join(root, "empty"))
}
