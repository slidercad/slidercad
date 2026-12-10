package libraries

import (
	"bufio"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/remote"
)

// GitInfo describes a git checkout for display: its origin remote (with any
// credentials removed, and in the short "github.com/<owner>/<repo>" form when
// it is a GitHub repository) and its current branch, or the short commit when
// detached. It reads .git directly and never runs git; unknown parts are empty.
func GitInfo(root string) (remoteURL, branch string) {
	gitDir := filepath.Join(root, ".git")
	if data, err := os.ReadFile(gitDir); err == nil {
		// A worktree or submodule: ".git" is a file naming the real git folder.
		line := strings.TrimSpace(string(data))
		if dir, ok := strings.CutPrefix(line, "gitdir:"); ok {
			dir = strings.TrimSpace(dir)
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(root, dir)
			}
			gitDir = dir
		}
	}
	if head, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err == nil {
		h := strings.TrimSpace(string(head))
		if ref, ok := strings.CutPrefix(h, "ref: refs/heads/"); ok {
			branch = ref
		} else if remote.ValidCommitSHA(h) {
			branch = h[:7]
		}
	}
	// A worktree's config lives in the main repository ("commondir").
	configDir := gitDir
	if common, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		dir := strings.TrimSpace(string(common))
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(gitDir, dir)
		}
		configDir = dir
	}
	return originURL(filepath.Join(configDir, "config")), branch
}

func originURL(configPath string) string {
	f, err := os.Open(configPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	inOrigin := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			inOrigin = line == `[remote "origin"]`
			continue
		}
		if !inOrigin {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "url" {
			return displayRemote(strings.TrimSpace(value))
		}
	}
	return ""
}

// displayRemote shortens a GitHub remote and drops credentials from any URL.
func displayRemote(raw string) string {
	if short, ok := remote.NormalizeGitHubSource(raw); ok {
		return short
	}
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
		u.User = nil
		return u.String()
	}
	if strings.Contains(raw, "://") {
		return ""
	}
	return raw // scp-like "host:path" carries no password
}
