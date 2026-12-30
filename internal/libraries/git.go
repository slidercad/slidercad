package libraries

import (
	"bufio"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/remote"
)

const (
	// maxPointerBytes caps the small files read to locate a checkout: a ".git"
	// pointer file, HEAD and commondir. A library folder is untrusted input.
	maxPointerBytes = 4 << 10
	maxConfigBytes  = 1 << 20
)

// readCapped reads at most limit bytes of a file.
func readCapped(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// FindGitRoot returns the nearest folder, root itself or one above it, that holds a ".git" folder or
// file (a worktree's or submodule's), or "" when there is none.
func FindGitRoot(root string) string {
	dir, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// GitInfo describes the git checkout that is or holds root, for display: its origin remote (with any
// credentials removed, and in the short "github.com/<owner>/<repo>" form when
// it is a GitHub repository) and its current branch, or the short commit when
// detached. It reads .git directly and never runs git; unknown parts are empty.
func GitInfo(root string) (remoteURL, branch string) {
	repo := FindGitRoot(root)
	if repo == "" {
		return "", ""
	}
	gitDir := filepath.Join(repo, ".git")
	if data, err := readCapped(gitDir, maxPointerBytes); err == nil {
		// A worktree or submodule: ".git" is a file naming the real git folder.
		line := strings.TrimSpace(string(data))
		if dir, ok := strings.CutPrefix(line, "gitdir:"); ok {
			dir = strings.TrimSpace(dir)
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(repo, dir)
			}
			gitDir = dir
		}
	}
	if head, err := readCapped(filepath.Join(gitDir, "HEAD"), maxPointerBytes); err == nil {
		h := strings.TrimSpace(string(head))
		if ref, ok := strings.CutPrefix(h, "ref: refs/heads/"); ok {
			branch = ref
		} else if remote.ValidCommitSHA(h) {
			branch = h[:7]
		}
	}
	// A worktree's config lives in the main repository ("commondir").
	configDir := gitDir
	if common, err := readCapped(filepath.Join(gitDir, "commondir"), maxPointerBytes); err == nil {
		dir := strings.TrimSpace(string(common))
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(gitDir, dir)
		}
		configDir = dir
	}
	return originURL(filepath.Join(configDir, "config")), branch
}

// originURL returns the url of [remote "origin"] in a git config file. Like git
// it matches section keywords and keys case-insensitively, and ignores trailing
// ";" or "#" comments.
func originURL(configPath string) string {
	f, err := os.Open(configPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	inOrigin := false
	sc := bufio.NewScanner(io.LimitReader(f, maxConfigBytes))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			inOrigin = isOriginSection(line)
			continue
		}
		if !inOrigin {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "url") {
			return displayRemote(strings.TrimSpace(stripComment(value)))
		}
	}
	return ""
}

// isOriginSection reports whether a config line is the header [remote "origin"],
// which may be followed by a comment. The subsection name is case-sensitive.
func isOriginSection(line string) bool {
	end := strings.IndexByte(line, ']')
	if end < 0 {
		return false
	}
	keyword, name, found := strings.Cut(strings.TrimSpace(line[1:end]), " ")
	return found && strings.EqualFold(keyword, "remote") && strings.TrimSpace(name) == `"origin"`
}

// stripComment cuts a value at the first ";" or "#" outside double quotes.
func stripComment(value string) string {
	quoted := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '"':
			quoted = !quoted
		case ';', '#':
			if !quoted {
				return value[:i]
			}
		}
	}
	return value
}

// displayRemote shortens a GitHub remote and drops credentials from any URL.
func displayRemote(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
		// Credentials go before anything else sees the URL, so none can reach the UI.
		u.User = nil
		if short, ok := remote.NormalizeGitHubSource(u.String()); ok {
			return short
		}
		return u.String()
	}
	if short, ok := remote.NormalizeGitHubSource(raw); ok {
		return short
	}
	if strings.Contains(raw, "://") {
		return ""
	}
	return raw // scp-like "host:path" carries no password
}
