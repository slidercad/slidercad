package remote

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	githubSegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	commitSHA     = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// ParseGitHubSource reads a library source in any form the worker's
// _source_id accepts for GitHub ("https://", "http://", "ssh://" and
// "git://" prefixes, "git@github.com:owner/repo", a trailing ".git" or "/"),
// plus bare "github.com/owner/repo" and "owner/repo". Like the worker it is
// case-insensitive and returns lowercase names, so both sides agree on which
// library a source names.
func ParseGitHubSource(raw string) (owner, repo string, ok bool) {
	s := strings.TrimSpace(raw)
	lower := strings.ToLower(s)
	// A scheme or "git@" names a host, so the two-segment shorthand below must
	// not match "https://gitea/models" or "git@gitserver:models.git".
	hasHost := false
	for _, prefix := range []string{"https://", "http://", "ssh://", "git://"} {
		if strings.HasPrefix(lower, prefix) {
			s = s[len(prefix):]
			hasHost = true
			break
		}
	}
	if len(s) >= 4 && strings.EqualFold(s[:4], "git@") {
		rest := s[4:]
		hasHost = true
		if host, path, colon := strings.Cut(rest, ":"); colon && !strings.Contains(host, "/") {
			rest = host + "/" + path
		}
		s = rest
	}
	s = strings.TrimRight(s, "/")
	if strings.HasSuffix(strings.ToLower(s), ".git") {
		s = s[:len(s)-4]
	}
	s = strings.ToLower(strings.TrimRight(s, "/"))

	parts := strings.Split(s, "/")
	switch {
	case len(parts) == 3 && parts[0] == "github.com":
		parts = parts[1:]
	case len(parts) == 2 && !hasHost && !strings.Contains(parts[0], "."):
		// owner/repo; a dotted first segment is a host, and only github.com is supported.
	default:
		return "", "", false
	}
	for _, seg := range parts {
		if !ValidGitHubName(seg) {
			return "", "", false
		}
	}
	return parts[0], parts[1], true
}

// ValidGitHubName reports whether s is usable as a GitHub owner or repository
// name in a URL path: the characters GitHub allows, and not "." or "..".
func ValidGitHubName(s string) bool {
	return s != "." && s != ".." && githubSegment.MatchString(s)
}

// NormalizeGitHubSource returns the canonical "github.com/<owner>/<repo>" form.
func NormalizeGitHubSource(raw string) (string, bool) {
	owner, repo, ok := ParseGitHubSource(raw)
	if !ok {
		return "", false
	}
	return SourceFor(owner, repo), true
}

// SourceFor is the canonical source string for a repository.
func SourceFor(owner, repo string) string {
	return "github.com/" + owner + "/" + repo
}

// ValidCommitSHA reports whether sha is a full 40-character lowercase hex
// commit ID, the only form SliderCAD puts into a URL or config.json.
func ValidCommitSHA(sha string) bool {
	return commitSHA.MatchString(sha)
}

// ArchiveURL is the zip of a repository at ref: a commit SHA, or "HEAD" for
// the default branch.
func ArchiveURL(owner, repo, ref string) string {
	return fmt.Sprintf("https://github.com/%s/%s/archive/%s.zip", owner, repo, ref)
}

// CompareURL is GitHub's page of commits and changed files between two commits.
func CompareURL(owner, repo, from, to string) string {
	return fmt.Sprintf("https://github.com/%s/%s/compare/%s...%s", owner, repo, from, to)
}

// PullRequestsURL is GitHub's list of a repository's pull requests.
func PullRequestsURL(owner, repo string) string {
	return fmt.Sprintf("https://github.com/%s/%s/pulls", owner, repo)
}

// BranchURL is GitHub's page of a branch. The name is put in as it is, so that StrictGitHubURL refuses
// one that a link cannot hold.
func BranchURL(owner, repo, branch string) string {
	return fmt.Sprintf("https://github.com/%s/%s/tree/%s", owner, repo, branch)
}
