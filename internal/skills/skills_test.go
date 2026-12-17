package skills

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var bundledSkillDir = filepath.Join("..", "..", "skills", SkillName)

func testSkill(body string) fstest.MapFS {
	return fstest.MapFS{
		"SKILL.md":          {Data: []byte("# Skill\n" + body + "\n")},
		"references/api.md": {Data: []byte("api\nreference\n")},
	}
}

func mustHash(t *testing.T, fsys fs.FS) string {
	t.Helper()
	hash, err := ContentHash(fsys)
	if err != nil {
		t.Fatalf("ContentHash: %v", err)
	}
	return hash
}

func writeTestFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func mkdirAll(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
}

func readTestFile(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(data)
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func statusFor(t *testing.T, home, id string, skill fs.FS) TargetStatus {
	t.Helper()
	for _, ts := range Inspect(home, mustHash(t, skill)) {
		if ts.ID == id {
			return ts
		}
	}
	t.Fatalf("target %q not reported", id)
	return TargetStatus{}
}

// testOptions allows replacing a modified copy, with a backup, when replace is set.
func testOptions(t *testing.T, replace bool) InstallOptions {
	t.Helper()
	return InstallOptions{
		AppVersion:      "0.1.0-test",
		ReplaceModified: replace,
		BackupModified:  replace,
		BackupDir:       filepath.Join(t.TempDir(), "skill-backups"),
	}
}

func installOne(skill fs.FS, home, id string, opts InstallOptions) (InstallResult, error) {
	results, err := InstallToTargets(skill, home, nil, []string{id}, opts)
	if err != nil {
		return InstallResult{}, err
	}
	return results[0], nil
}

func mustInstall(t *testing.T, skill fs.FS, home, id string) InstallResult {
	t.Helper()
	res, err := installOne(skill, home, id, testOptions(t, false))
	if err != nil {
		t.Fatalf("install %s: %v", id, err)
	}
	return res
}

func TestBundledSkill(t *testing.T) {
	bundled := os.DirFS(bundledSkillDir)

	if doc := readTestFile(t, filepath.Join(bundledSkillDir, "SKILL.md")); !strings.Contains(doc, Build123dVersion) {
		t.Fatalf("SKILL.md no longer mentions build123d %s; update Build123dVersion", Build123dVersion)
	}
	files, err := skillFiles(bundled)
	if err != nil {
		t.Fatalf("skillFiles: %v", err)
	}
	// The embed patterns in embed.go cover SKILL.md and references/*.md only.
	for _, rel := range files {
		if rel != "SKILL.md" && !(strings.HasPrefix(rel, "references/") && strings.HasSuffix(rel, ".md") && strings.Count(rel, "/") == 1) {
			t.Errorf("%s is in the skill folder but would not be embedded", rel)
		}
	}
}

func TestContentHash(t *testing.T) {
	skill := testSkill("v1")
	want := mustHash(t, skill)

	sum := sha256.Sum256([]byte("SKILL.md\x0011\x00# Skill\nv1\nreferences/api.md\x0014\x00api\nreference\n"))
	if want != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Fatalf("hash %s does not match the documented framing", want)
	}

	crlf := fstest.MapFS{}
	for name, f := range skill {
		crlf[name] = &fstest.MapFile{Data: bytes.ReplaceAll(f.Data, []byte("\n"), []byte("\r\n"))}
	}
	if got := mustHash(t, crlf); got != want {
		t.Fatalf("CRLF tree hashed to %s, LF tree to %s", got, want)
	}

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "SKILL.md"), "# Skill\r\nv1\r\n")
	writeTestFile(t, filepath.Join(dir, "references", "api.md"), "api\nreference\n")
	writeTestFile(t, filepath.Join(dir, ManifestName), "{}")
	writeTestFile(t, filepath.Join(dir, ".DS_Store"), "junk")
	writeTestFile(t, filepath.Join(dir, "references", "Thumbs.db"), "junk")
	if got := mustHash(t, os.DirFS(dir)); got != want {
		t.Fatalf("on-disk tree hashed to %s, want %s", got, want)
	}

	if got := mustHash(t, testSkill("v2")); got == want {
		t.Fatalf("expected different content to change the hash")
	}
}

func TestInstallLifecycle(t *testing.T) {
	home := t.TempDir()
	v1, v2 := testSkill("v1"), testSkill("v2")
	// The agent folder exists but its skills/ folder does not yet.
	mkdirAll(t, filepath.Join(home, ".claude"))

	before := statusFor(t, home, "claude", v1)
	if before.Status != StatusNotInstalled || !before.Detected {
		t.Fatalf("unexpected initial status: %+v", before)
	}

	res := mustInstall(t, v1, home, "claude")
	dest := filepath.Join(home, ".claude", "skills", SkillName)
	if res.Path != dest || res.BackupPath != "" {
		t.Fatalf("unexpected install result: %+v", res)
	}
	if got := readTestFile(t, filepath.Join(dest, "references", "api.md")); got != "api\nreference\n" {
		t.Fatalf("unexpected installed content %q", got)
	}

	var m Manifest
	if err := json.Unmarshal([]byte(readTestFile(t, filepath.Join(dest, ManifestName))), &m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if m.SchemaVersion != 1 || m.SkillName != SkillName || m.AppVersion != "0.1.0-test" ||
		m.ContentHash != mustHash(t, v1) || m.Build123dVersion != Build123dVersion {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if _, err := time.Parse(time.RFC3339, m.InstalledAt); err != nil {
		t.Fatalf("installed_at: %v", err)
	}

	if got := statusFor(t, home, "claude", v1).Status; got != StatusUpToDate {
		t.Fatalf("status after install = %s", got)
	}
	writeTestFile(t, filepath.Join(dest, ".DS_Store"), "junk")
	writeTestFile(t, filepath.Join(dest, "references", "Thumbs.db"), "junk")
	writeTestFile(t, filepath.Join(dest, "SKILL.md"), "# Skill\r\nv1\r\n")
	if got := statusFor(t, home, "claude", v1).Status; got != StatusUpToDate {
		t.Fatalf("OS junk and CRLF rewrites must not mark a copy modified, got %s", got)
	}

	if got := statusFor(t, home, "claude", v2).Status; got != StatusUpdateAvailable {
		t.Fatalf("status against newer skill = %s", got)
	}
	res = mustInstall(t, v2, home, "claude")
	if res.BackupPath != "" {
		t.Fatalf("unmodified update must not leave a backup: %+v", res)
	}
	if got := statusFor(t, home, "claude", v2).Status; got != StatusUpToDate {
		t.Fatalf("status after update = %s", got)
	}
	if names := dirNames(t, filepath.Dir(dest)); !slices.Equal(names, []string{SkillName}) {
		t.Fatalf("staging or old folders left behind: %v", names)
	}
}

func TestModifiedCopyProtection(t *testing.T) {
	skill := testSkill("v1")
	cases := map[string]func(t *testing.T, dest string){
		"edited file": func(t *testing.T, dest string) {
			writeTestFile(t, filepath.Join(dest, "SKILL.md"), "my edits\n")
		},
		"added file": func(t *testing.T, dest string) {
			writeTestFile(t, filepath.Join(dest, "notes.md"), "my notes\n")
		},
		"missing manifest": func(t *testing.T, dest string) {
			if err := os.Remove(filepath.Join(dest, ManifestName)); err != nil {
				t.Fatal(err)
			}
		},
		"invalid manifest": func(t *testing.T, dest string) {
			writeTestFile(t, filepath.Join(dest, ManifestName), "not json")
		},
		"other schema version": func(t *testing.T, dest string) {
			p := filepath.Join(dest, ManifestName)
			writeTestFile(t, p, strings.Replace(readTestFile(t, p), `"schema_version": 1`, `"schema_version": 2`, 1))
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			dest := mustInstall(t, skill, home, "codex").Path
			mutate(t, dest)
			before := dirNames(t, dest)
			doc := readTestFile(t, filepath.Join(dest, "SKILL.md"))

			if got := statusFor(t, home, "codex", skill).Status; got != StatusModified {
				t.Fatalf("status = %s, want modified", got)
			}
			if _, err := installOne(skill, home, "codex", testOptions(t, false)); !errors.Is(err, ErrModified) {
				t.Fatalf("expected ErrModified, got %v", err)
			}
			if !slices.Equal(dirNames(t, dest), before) || readTestFile(t, filepath.Join(dest, "SKILL.md")) != doc {
				t.Fatalf("refused install changed the folder")
			}
			if names := dirNames(t, filepath.Dir(dest)); len(names) != 1 {
				t.Fatalf("refused install left siblings: %v", names)
			}

			opts := testOptions(t, true)
			res, err := installOne(skill, home, "codex", opts)
			if err != nil {
				t.Fatalf("replace with backup: %v", err)
			}
			if filepath.Dir(res.BackupPath) != opts.BackupDir || !strings.HasPrefix(filepath.Base(res.BackupPath), "codex-") {
				t.Fatalf("unexpected backup path %q", res.BackupPath)
			}
			if names := dirNames(t, filepath.Dir(dest)); !slices.Equal(names, []string{SkillName}) {
				t.Fatalf("backup or old copy left in the skills folder: %v", names)
			}
			if !slices.Equal(dirNames(t, res.BackupPath), before) || readTestFile(t, filepath.Join(res.BackupPath, "SKILL.md")) != doc {
				t.Fatalf("backup does not preserve the modified copy")
			}
			if got := statusFor(t, home, "codex", skill).Status; got != StatusUpToDate {
				t.Fatalf("status after replace = %s", got)
			}
		})
	}
}

func TestReplaceModifiedWithoutBackup(t *testing.T) {
	home := t.TempDir()
	skill := testSkill("v1")
	dest := mustInstall(t, skill, home, "codex").Path
	writeTestFile(t, filepath.Join(dest, "SKILL.md"), "mine")

	opts := testOptions(t, true)
	opts.BackupModified = false
	res, err := installOne(skill, home, "codex", opts)
	if err != nil {
		t.Fatalf("replace without backup: %v", err)
	}
	if res.BackupPath != "" {
		t.Fatalf("backup made without being asked: %q", res.BackupPath)
	}
	if _, err := os.Stat(opts.BackupDir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("backup folder created without being asked")
	}
	if got := statusFor(t, home, "codex", skill).Status; got != StatusUpToDate {
		t.Fatalf("status after replace = %s", got)
	}
}

func TestBackupNamesDoNotCollide(t *testing.T) {
	dest, backups := filepath.Join(t.TempDir(), SkillName), t.TempDir()
	writeTestFile(t, filepath.Join(dest, "SKILL.md"), "mine")
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, want := range []string{"claude-20260102-030405", "claude-20260102-030405-2", "claude-20260102-030405-3"} {
		got, err := backUp(dest, backups, "claude", now)
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Join(backups, want) || readTestFile(t, filepath.Join(got, "SKILL.md")) != "mine" {
			t.Fatalf("backup = %q, want %q", got, want)
		}
	}
}

func TestFileInPlaceOfSkillFolder(t *testing.T) {
	home := t.TempDir()
	skill := testSkill("v1")
	dest := filepath.Join(home, ".cursor", "skills", SkillName)
	writeTestFile(t, dest, "a file")

	if got := statusFor(t, home, "cursor", skill).Status; got != StatusModified {
		t.Fatalf("status = %s, want modified", got)
	}
	if _, err := installOne(skill, home, "cursor", testOptions(t, false)); !errors.Is(err, ErrModified) {
		t.Fatalf("expected ErrModified, got %v", err)
	}
	res, err := installOne(skill, home, "cursor", testOptions(t, true))
	if err != nil {
		t.Fatalf("replace with backup: %v", err)
	}
	if got := readTestFile(t, filepath.Join(res.BackupPath, SkillName)); got != "a file" {
		t.Fatalf("backup content = %q", got)
	}
}

func TestBlockedTargetLeavesAllUntouched(t *testing.T) {
	home := t.TempDir()
	skill := testSkill("v1")
	dest := mustInstall(t, skill, home, "codex").Path
	writeTestFile(t, filepath.Join(dest, "SKILL.md"), "mine")

	_, err := InstallToTargets(skill, home, nil, []string{"claude", "codex"}, testOptions(t, false))
	if !errors.Is(err, ErrModified) {
		t.Fatalf("expected ErrModified, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an unblocked target was written")
	}

	results, err := InstallToTargets(skill, home, nil, []string{"claude", "claude"}, testOptions(t, false))
	if err != nil || len(results) != 1 || results[0].TargetID != "claude" {
		t.Fatalf("duplicate IDs: %+v %v", results, err)
	}
}

func TestTargetDetectionAndPaths(t *testing.T) {
	skill := testSkill("v1")
	skillsDir := func(root string) string { return root + "/skills/" + SkillName }
	cases := []struct {
		name     string
		dirs     []string
		id       string
		detected bool
		path     string
	}{
		{"claude", []string{".claude"}, "claude", true, skillsDir(".claude")},
		{"claude absent", nil, "claude", false, skillsDir(".claude")},
		{"antigravity config", []string{".gemini/config"}, "antigravity", true, skillsDir(".gemini/config")},
		{"antigravity dir", []string{".gemini/antigravity"}, "antigravity", true, skillsDir(".gemini/config")},
		{"bare gemini is not antigravity", []string{".gemini"}, "antigravity", false, skillsDir(".gemini/config")},
		{"codex", []string{".codex"}, "codex", true, skillsDir(".codex")},
		{"cursor", []string{".cursor"}, "cursor", true, skillsDir(".cursor")},
		{"copilot", []string{".copilot"}, "copilot", true, skillsDir(".copilot")},
		{"agents", []string{".agents"}, "agents", true, skillsDir(".agents")},
		{"windsurf global", []string{".codeium/windsurf"}, "windsurf", true, skillsDir(".codeium/windsurf")},
		{"windsurf dot folder only", []string{".windsurf"}, "windsurf", true, skillsDir(".windsurf")},
		{"windsurf both", []string{".windsurf", ".codeium/windsurf"}, "windsurf", true, skillsDir(".codeium/windsurf")},
		{"windsurf neither", []string{".codeium"}, "windsurf", false, skillsDir(".codeium/windsurf")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			for _, d := range tc.dirs {
				mkdirAll(t, filepath.Join(home, filepath.FromSlash(d)))
			}
			want := filepath.Join(home, filepath.FromSlash(tc.path))
			got := statusFor(t, home, tc.id, skill)
			if got.Detected != tc.detected || got.Path != want {
				t.Fatalf("got detected=%v path=%q, want detected=%v path=%q", got.Detected, got.Path, tc.detected, want)
			}
			if res := mustInstall(t, skill, home, tc.id); res.Path != want {
				t.Fatalf("installed to %q, want %q", res.Path, want)
			}
		})
	}
}

// The UI greys out agents that read the shared folder once it is selected, so
// the flag has to name exactly the agents that load skills from ~/.agents.
func TestReadsSharedFlag(t *testing.T) {
	want := map[string]bool{
		"claude":       false,
		"antigravity":  false,
		"codex":        true,
		"cursor":       true,
		"copilot":      true,
		"windsurf":     true,
		SharedTargetID: false,
	}
	home := t.TempDir()
	got := Inspect(home, mustHash(t, testSkill("v1")))
	if len(got) != len(want) {
		t.Fatalf("Inspect returned %d targets, want %d", len(got), len(want))
	}
	for _, ts := range got {
		expected, known := want[ts.ID]
		if !known {
			t.Fatalf("unexpected target %q", ts.ID)
		}
		if ts.ReadsShared != expected {
			t.Errorf("target %q: ReadsShared=%v, want %v", ts.ID, ts.ReadsShared, expected)
		}
	}
}

func TestUnknownTarget(t *testing.T) {
	home := t.TempDir()
	_, err := InstallToTargets(testSkill("v1"), home, nil, []string{"claude", "../escape"}, testOptions(t, false))
	if !errors.Is(err, ErrUnknownTarget) {
		t.Fatalf("expected ErrUnknownTarget, got %v", err)
	}
	if names := dirNames(t, home); len(names) != 0 {
		t.Fatalf("unknown target wrote to disk: %v", names)
	}
}

func TestInstallToDirNaming(t *testing.T) {
	skill := testSkill("v1")

	parent := t.TempDir()
	res, err := InstallToDir(skill, parent, testOptions(t, false))
	if err != nil {
		t.Fatalf("InstallToDir: %v", err)
	}
	if want := filepath.Join(parent, SkillName); res.Path != want {
		t.Fatalf("path = %q, want %q", res.Path, want)
	}

	// Choosing the skill folder itself must not nest another one inside it.
	again, err := InstallToDir(skill, res.Path, testOptions(t, false))
	if err != nil {
		t.Fatalf("InstallToDir on skill folder: %v", err)
	}
	if again.Path != res.Path {
		t.Fatalf("path = %q, want %q", again.Path, res.Path)
	}
	if _, err := os.Stat(filepath.Join(res.Path, SkillName)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("skill was nested inside itself")
	}

	writeTestFile(t, filepath.Join(res.Path, "SKILL.md"), "edited\n")
	if _, err := InstallToDir(skill, parent, testOptions(t, false)); !errors.Is(err, ErrModified) {
		t.Fatalf("expected ErrModified, got %v", err)
	}
	backed, err := InstallToDir(skill, parent, testOptions(t, true))
	if err != nil || !strings.HasPrefix(filepath.Base(backed.BackupPath), "custom-") {
		t.Fatalf("expected backup, got %+v err=%v", backed, err)
	}
}

// symlinkDir links link to the target directory, skipping where unsupported.
func symlinkDir(t *testing.T, targetDir, link string) {
	t.Helper()
	mkdirAll(t, filepath.Dir(link))
	if err := os.Symlink(targetDir, link); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}
}

// junctionDir creates a Windows junction, which needs no elevation.
func junctionDir(t *testing.T, targetDir, link string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows-only")
	}
	mkdirAll(t, filepath.Dir(link))
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, targetDir).CombinedOutput(); err != nil {
		t.Skipf("junctions unavailable: %v: %s", err, out)
	}
}

func TestLinkRejection(t *testing.T) {
	kinds := map[string]func(t *testing.T, targetDir, link string){
		"symlink":  symlinkDir,
		"junction": junctionDir,
	}
	for kind, makeLink := range kinds {
		t.Run(kind, func(t *testing.T) {
			skill := testSkill("v1")
			assertRejected := func(t *testing.T, err error, outside string, want []string) {
				t.Helper()
				if !errors.Is(err, ErrSymlink) {
					t.Fatalf("expected ErrSymlink, got %v", err)
				}
				if got := dirNames(t, outside); !slices.Equal(got, want) {
					t.Fatalf("link target changed: %v, want %v", got, want)
				}
			}

			t.Run("ancestor with existing target", func(t *testing.T) {
				home, outside := t.TempDir(), t.TempDir()
				existing := mustInstall(t, skill, t.TempDir(), "claude").Path
				if err := os.Rename(existing, filepath.Join(outside, SkillName)); err != nil {
					t.Fatal(err)
				}
				makeLink(t, outside, filepath.Join(home, ".claude", "skills"))

				if got := statusFor(t, home, "claude", skill).Status; got != StatusSymlink {
					t.Fatalf("status = %s, want symlink", got)
				}
				for _, backup := range []bool{false, true} {
					_, err := installOne(skill, home, "claude", testOptions(t, backup))
					assertRejected(t, err, outside, []string{SkillName})
				}
			})

			t.Run("ancestor with absent target", func(t *testing.T) {
				home, outside := t.TempDir(), t.TempDir()
				makeLink(t, outside, filepath.Join(home, ".claude"))

				if got := statusFor(t, home, "claude", skill).Status; got != StatusSymlink {
					t.Fatalf("status = %s, want symlink", got)
				}
				_, err := installOne(skill, home, "claude", testOptions(t, false))
				assertRejected(t, err, outside, []string{})
			})

			t.Run("target itself", func(t *testing.T) {
				home, outside := t.TempDir(), t.TempDir()
				makeLink(t, outside, filepath.Join(home, ".claude", "skills", SkillName))

				if got := statusFor(t, home, "claude", skill).Status; got != StatusSymlink {
					t.Fatalf("status = %s, want symlink", got)
				}
				_, err := installOne(skill, home, "claude", testOptions(t, true))
				assertRejected(t, err, outside, []string{})
			})

			t.Run("inside existing target", func(t *testing.T) {
				home, outside := t.TempDir(), t.TempDir()
				dest := mustInstall(t, skill, home, "claude").Path
				makeLink(t, outside, filepath.Join(dest, "linked"))

				if got := statusFor(t, home, "claude", skill).Status; got != StatusSymlink {
					t.Fatalf("status = %s, want symlink", got)
				}
				_, err := installOne(skill, home, "claude", testOptions(t, true))
				assertRejected(t, err, outside, []string{})
			})

			t.Run("chosen custom folder", func(t *testing.T) {
				outside := t.TempDir()
				chosen := filepath.Join(t.TempDir(), "chosen")
				makeLink(t, outside, chosen)

				_, err := InstallToDir(skill, chosen, testOptions(t, false))
				assertRejected(t, err, outside, []string{})
			})

			t.Run("custom folder child", func(t *testing.T) {
				outside, chosen := t.TempDir(), t.TempDir()
				makeLink(t, outside, filepath.Join(chosen, SkillName))

				_, err := InstallToDir(skill, chosen, testOptions(t, true))
				assertRejected(t, err, outside, []string{})
			})

			t.Run("links above home are allowed", func(t *testing.T) {
				home := filepath.Join(t.TempDir(), "home")
				makeLink(t, t.TempDir(), home)

				mustInstall(t, skill, home, "claude")
				if got := statusFor(t, home, "claude", skill).Status; got != StatusUpToDate {
					t.Fatalf("status = %s, want up_to_date", got)
				}
			})
		})
	}
}

func TestBuildZip(t *testing.T) {
	skill := testSkill("v1")
	data, err := BuildZip(skill, "0.1.0-test")
	if err != nil {
		t.Fatalf("BuildZip: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}

	var names []string
	contents := map[string][]byte{}
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		contents[f.Name] = body
	}
	want := []string{
		SkillName + "/SKILL.md",
		SkillName + "/references/api.md",
		SkillName + "/" + ManifestName,
	}
	if !slices.Equal(names, want) {
		t.Fatalf("zip entries = %v, want %v", names, want)
	}

	var m Manifest
	if err := json.Unmarshal(contents[SkillName+"/"+ManifestName], &m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if m.ContentHash != mustHash(t, skill) || m.AppVersion != "0.1.0-test" {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	// A hand-extracted zip is recognised as a clean install.
	home := t.TempDir()
	for name, body := range contents {
		writeTestFile(t, filepath.Join(home, ".claude", "skills", filepath.FromSlash(name)), string(body))
	}
	if got := statusFor(t, home, "claude", skill).Status; got != StatusUpToDate {
		t.Fatalf("extracted zip status = %s", got)
	}
}

func TestDisplayPath(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	sep := string(filepath.Separator)
	cases := map[string]string{
		filepath.Join(home, ".claude", "skills", SkillName):             "~" + sep + filepath.Join(".claude", "skills"),
		filepath.Join(home, SkillName):                                  "~",
		filepath.Join(filepath.Dir(home), "other", "skills", SkillName): filepath.Join(filepath.Dir(home), "other", "skills"),
		// A sibling whose name merely starts with "home" is not inside it.
		filepath.Join(home+"2", "skills", SkillName): filepath.Join(home+"2", "skills"),
	}
	for dest, want := range cases {
		if got := DisplayPath(home, dest); got != want {
			t.Errorf("DisplayPath(%q) = %q, want %q", dest, got, want)
		}
	}
	if got, want := DisplayPath("", filepath.Join(home, "x", SkillName)), filepath.Join(home, "x"); got != want {
		t.Errorf("DisplayPath without home = %q, want %q", got, want)
	}
}

func TestCustomHelpersAndInspectCustom(t *testing.T) {
	home := t.TempDir()
	parent := filepath.Join(t.TempDir(), "dotfiles", "skills")
	mkdirAll(t, parent)

	destFromParent := ResolveCustomDest(parent)
	destFromSkill := ResolveCustomDest(filepath.Join(parent, SkillName))
	if destFromParent != filepath.Join(parent, SkillName) || destFromSkill != destFromParent {
		t.Fatalf("ResolveCustomDest mismatch: %q vs %q", destFromParent, destFromSkill)
	}
	if CustomTargetID(destFromParent) != CustomTargetID(destFromSkill) {
		t.Fatalf("CustomTargetID is not deterministic")
	}
	if !strings.HasPrefix(CustomTargetID(destFromParent), CustomIDPrefix) {
		t.Fatalf("CustomTargetID missing prefix: %q", CustomTargetID(destFromParent))
	}
	if id, ok := MatchBuiltInTarget(home, filepath.Join(home, ".claude", "skills", SkillName)); !ok || id != "claude" {
		t.Fatalf("MatchBuiltInTarget = %q, %v", id, ok)
	}

	v1, v2 := testSkill("v1"), testSkill("v2")
	h1, h2 := mustHash(t, v1), mustHash(t, v2)

	// Not installed
	customDirs := []string{
		parent,
		destFromSkill, // duplicate should be collapsed
		filepath.Join(home, ".claude", "skills", SkillName), // built-in duplicate should be skipped
	}
	list := InspectCustom(customDirs, home, h1)
	if len(list) != 1 || !list[0].Custom || list[0].Status != StatusNotInstalled || list[0].Label != filepath.Dir(destFromParent) {
		t.Fatalf("unexpected initial InspectCustom: %+v", list)
	}

	// Up to date and update available
	if _, err := InstallToDir(v1, parent, testOptions(t, false)); err != nil {
		t.Fatal(err)
	}
	if got := InspectCustom(customDirs, home, h1)[0].Status; got != StatusUpToDate {
		t.Fatalf("status = %s, want up_to_date", got)
	}
	if got := InspectCustom(customDirs, home, h2)[0].Status; got != StatusUpdateAvailable {
		t.Fatalf("status = %s, want update_available", got)
	}

	// Modified
	writeTestFile(t, filepath.Join(destFromParent, "SKILL.md"), "edited\n")
	if got := InspectCustom(customDirs, home, h1)[0].Status; got != StatusModified {
		t.Fatalf("status = %s, want modified", got)
	}

	// Missing parent
	missingParent := filepath.Join(t.TempDir(), "gone")
	if got := InspectCustom([]string{missingParent}, home, h1)[0].Status; got != StatusMissing {
		t.Fatalf("status = %s, want missing", got)
	}

	// Symlinked parent and symlinked child
	outside := t.TempDir()
	linkedParent := filepath.Join(t.TempDir(), "linked-parent")
	symlinkDir(t, outside, linkedParent)
	if got := InspectCustom([]string{linkedParent}, home, h1)[0].Status; got != StatusSymlink {
		t.Fatalf("linked parent status = %s, want symlink", got)
	}
	normalParent := t.TempDir()
	symlinkDir(t, outside, filepath.Join(normalParent, SkillName))
	if got := InspectCustom([]string{normalParent}, home, h1)[0].Status; got != StatusSymlink {
		t.Fatalf("linked child status = %s, want symlink", got)
	}
}

func TestLinkTargets(t *testing.T) {
	home := t.TempDir()
	dotfiles := filepath.Join(t.TempDir(), "dotfiles", "skills")
	mkdirAll(t, dotfiles)
	skill := testSkill("v1")
	hash := mustHash(t, skill)
	if _, err := InstallToDir(skill, dotfiles, testOptions(t, false)); err != nil {
		t.Fatal(err)
	}
	symlinkDir(t, dotfiles, filepath.Join(home, ".claude", "skills"))
	symlinkDir(t, dotfiles, filepath.Join(home, ".agents", "skills"))
	// A link to a folder SliderCAD does not track stays unlinked.
	symlinkDir(t, t.TempDir(), filepath.Join(home, ".cursor", "skills"))

	statuses := append(Inspect(home, hash), InspectCustom([]string{dotfiles}, home, hash)...)
	LinkTargets(statuses)

	customID := CustomTargetID(ResolveCustomDest(dotfiles))
	got := map[string]string{}
	for _, s := range statuses {
		got[s.ID] = s.LinkedTo
	}
	if got["claude"] != customID || got["agents"] != customID {
		t.Fatalf("linked targets = %v, want claude and agents linked to %s", got, customID)
	}
	if got["cursor"] != "" || got["codex"] != "" || got[customID] != "" {
		t.Fatalf("unexpected links: %v", got)
	}
}

func TestLinkTargetsDetectsBuiltInAndUninstalledTargets(t *testing.T) {
	home := t.TempDir()
	hash := "unused"

	// Built-in -> built-in (~/.claude/skills -> ~/.agents/skills), before install.
	agentsSkills := filepath.Join(home, ".agents", "skills")
	mkdirAll(t, agentsSkills)
	mkdirAll(t, filepath.Join(home, ".claude"))
	symlinkDir(t, agentsSkills, filepath.Join(home, ".claude", "skills"))

	// Built-in -> custom folder, before install.
	customSkills := filepath.Join(t.TempDir(), "shared-custom", "skills")
	mkdirAll(t, customSkills)
	mkdirAll(t, filepath.Join(home, ".codex"))
	symlinkDir(t, customSkills, filepath.Join(home, ".codex", "skills"))

	customID := CustomTargetID(ResolveCustomDest(customSkills))
	check := func(phase string) {
		t.Helper()
		statuses := append(Inspect(home, hash), InspectCustom([]string{customSkills}, home, hash)...)
		LinkTargets(statuses)
		got := map[string]string{}
		for _, s := range statuses {
			got[s.ID] = s.LinkedTo
		}
		if got["claude"] != "agents" {
			t.Fatalf("%s: claude LinkedTo = %q, want %q", phase, got["claude"], "agents")
		}
		if got["codex"] != customID {
			t.Fatalf("%s: codex LinkedTo = %q, want %q", phase, got["codex"], customID)
		}
	}

	check("not installed")

	// After installing into both destinations, LinkedTo still resolves.
	v1 := testSkill("v1")
	if _, err := InstallToTargets(v1, home, []string{customSkills}, []string{"agents", customID}, testOptions(t, false)); err != nil {
		t.Fatalf("InstallToTargets: %v", err)
	}
	check("installed")
}

func TestInstallToTargetsWithCustomDirs(t *testing.T) {
	home := t.TempDir()
	customParent := filepath.Join(t.TempDir(), "custom-agent", "skills")
	mkdirAll(t, customParent)
	v1, v2 := testSkill("v1"), testSkill("v2")

	customDest := ResolveCustomDest(customParent)
	customID := CustomTargetID(customDest)
	customDirs := []string{customDest}

	// Mixed built-in + custom install
	results, err := InstallToTargets(v1, home, customDirs, []string{"claude", customID}, testOptions(t, false))
	if err != nil {
		t.Fatalf("InstallToTargets mixed: %v", err)
	}
	if len(results) != 2 || results[1].TargetID != customID || results[1].Path != customDest {
		t.Fatalf("unexpected mixed results: %+v", results)
	}

	// Modified custom target blocks the whole batch without touching built-in targets
	writeTestFile(t, filepath.Join(customDest, "SKILL.md"), "local edit\n")
	if _, err := InstallToTargets(v2, home, customDirs, []string{"codex", customID}, testOptions(t, false)); !errors.Is(err, ErrModified) {
		t.Fatalf("expected ErrModified, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("blocked custom target still wrote built-in target")
	}

	// Backup-enabled install succeeds for both
	results, err = InstallToTargets(v2, home, customDirs, []string{"codex", customID}, testOptions(t, true))
	if err != nil {
		t.Fatalf("InstallToTargets with backup: %v", err)
	}
	if !strings.HasPrefix(filepath.Base(results[1].BackupPath), "custom-") {
		t.Fatalf("unexpected custom backup path: %+v", results[1])
	}

	// Missing custom parent fails with ErrMissingDir
	missingID := CustomTargetID(ResolveCustomDest(filepath.Join(t.TempDir(), "missing")))
	missingDirs := []string{filepath.Join(t.TempDir(), "missing")}
	_, err = InstallToTargets(v2, home, missingDirs, []string{CustomTargetID(ResolveCustomDest(missingDirs[0]))}, testOptions(t, false))
	_ = missingID
	if !errors.Is(err, ErrMissingDir) {
		t.Fatalf("expected ErrMissingDir, got %v", err)
	}
}
