package libraries

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestGitInfo(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		".git/HEAD":   "ref: refs/heads/main\n",
		".git/config": "[core]\n\turl = nope\n[remote \"upstream\"]\n\turl = https://github.com/other/repo\n[remote \"origin\"]\n\turl = git@github.com:SliderCAD/models.git\n",
	})
	if remoteURL, branch := GitInfo(root); remoteURL != "github.com/slidercad/models" || branch != "main" {
		t.Fatalf("got %q, %q", remoteURL, branch)
	}

	detached := t.TempDir()
	writeTree(t, detached, map[string]string{
		".git/HEAD":   strings.Repeat("a", 40) + "\n",
		".git/config": "[remote \"origin\"]\n\turl = https://user:secret-token@gitlab.example.com/team/lib.git\n",
	})
	remoteURL, branch := GitInfo(detached)
	if branch != "aaaaaaa" || strings.Contains(remoteURL, "secret") || remoteURL != "https://gitlab.example.com/team/lib.git" {
		t.Fatalf("got %q, %q", remoteURL, branch)
	}

	// A worktree: .git is a file pointing at the real folder, config in commondir.
	main := t.TempDir()
	writeTree(t, main, map[string]string{
		".git/config":                 "[remote \"origin\"]\n\turl = https://github.com/me/lib\n",
		".git/worktrees/wt/HEAD":      "ref: refs/heads/feature\n",
		".git/worktrees/wt/commondir": "../..\n",
	})
	wt := t.TempDir()
	writeTree(t, wt, map[string]string{".git": "gitdir: " + filepath.Join(main, ".git", "worktrees", "wt") + "\n"})
	if remoteURL, branch := GitInfo(wt); remoteURL != "github.com/me/lib" || branch != "feature" {
		t.Fatalf("worktree: %q, %q", remoteURL, branch)
	}

	if remoteURL, branch := GitInfo(t.TempDir()); remoteURL != "" || branch != "" {
		t.Fatal("not a checkout")
	}
}

func TestGitInfoReadsConfigLikeGit(t *testing.T) {
	for name, config := range map[string]string{
		"case-insensitive keyword": "[Remote \"origin\"]\n\tURL = https://github.com/me/lib\n",
		"comment after header":     "[remote \"origin\"] ; the main one\n\turl = https://github.com/me/lib\n",
		"inline comment":           "[remote \"origin\"]\n\turl = https://github.com/me/lib ; mirror\n",
		"hash comment":             "[remote \"origin\"]\n\turl = https://github.com/me/lib # mirror\n",
	} {
		root := t.TempDir()
		writeTree(t, root, map[string]string{".git/HEAD": "ref: refs/heads/main\n", ".git/config": config})
		if remoteURL, _ := GitInfo(root); remoteURL != "github.com/me/lib" {
			t.Errorf("%s: remote = %q", name, remoteURL)
		}
	}

	// The subsection name is case-sensitive, as in git.
	root := t.TempDir()
	writeTree(t, root, map[string]string{".git/config": "[remote \"Origin\"]\n\turl = https://github.com/me/lib\n"})
	if remoteURL, _ := GitInfo(root); remoteURL != "" {
		t.Errorf("matched remote \"Origin\": %q", remoteURL)
	}
}

func TestGitInfoNeverShowsCredentials(t *testing.T) {
	for _, raw := range []string{
		"https://ghp_secret@github.com/me/lib.git",
		"https://user:secret@github.com/me/lib",
		"ssh://secret@github.com/me/lib",
	} {
		root := t.TempDir()
		writeTree(t, root, map[string]string{".git/config": "[remote \"origin\"]\n\turl = " + raw + "\n"})
		if remoteURL, _ := GitInfo(root); remoteURL != "github.com/me/lib" {
			t.Errorf("%s: remote = %q", raw, remoteURL)
		}
	}
}

func TestGitInfoCapsPointerFile(t *testing.T) {
	main := t.TempDir()
	writeTree(t, main, map[string]string{
		".git/HEAD":   "ref: refs/heads/main\n",
		".git/config": "[remote \"origin\"]\n\turl = https://github.com/me/lib\n",
	})
	// The pointer sits past the read cap, so it is never seen.
	wt := t.TempDir()
	writeTree(t, wt, map[string]string{".git": strings.Repeat(" ", maxPointerBytes) + "gitdir: " + filepath.Join(main, ".git") + "\n"})
	if remoteURL, branch := GitInfo(wt); remoteURL != "" || branch != "" {
		t.Fatalf("read past the cap: %q, %q", remoteURL, branch)
	}
}

func TestGitRootAboveTheLibrary(t *testing.T) {
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{
		".git/HEAD":        "ref: refs/heads/main\n",
		".git/config":      "[remote \"origin\"]\n\turl = https://github.com/me/lib\n",
		"cad/models/a.py":  "",
		"wt/.git":          "gitdir: ../.git/worktrees/wt\n",
		"wt/cad/models/.x": "",

		".git/worktrees/wt/HEAD":      "ref: refs/heads/feature\n",
		".git/worktrees/wt/commondir": "../..\n",
	})
	for _, tc := range []struct{ library, root, branch string }{
		{filepath.Join(repo, "cad", "models"), repo, "main"},
		{filepath.Join(repo, "wt", "cad", "models"), filepath.Join(repo, "wt"), "feature"},
		{repo, repo, "main"},
		{filepath.Join(repo, "wt"), filepath.Join(repo, "wt"), "feature"},
	} {
		if got := FindGitRoot(tc.library); got != tc.root || IsGitRepo(tc.library) != (tc.library == tc.root) {
			t.Errorf("%s: root = %q, want %q", tc.library, got, tc.root)
		}
		if remoteURL, branch := GitInfo(tc.library); remoteURL != "github.com/me/lib" || branch != tc.branch {
			t.Errorf("%s: %q, %q", tc.library, remoteURL, branch)
		}
	}

	plain := t.TempDir()
	if got := FindGitRoot(plain); got != "" || IsGitRepo(plain) {
		t.Errorf("a folder outside any checkout has root %q", got)
	}
}
