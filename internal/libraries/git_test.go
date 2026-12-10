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
