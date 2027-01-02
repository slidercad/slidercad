package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/remote"
)

const recentCommits = "20"

// FileStatus is what happened to a file since the last commit.
//
//ts:export GitFileStatus
type FileStatus string

const (
	Modified   FileStatus = "modified"
	Added      FileStatus = "added"
	Deleted    FileStatus = "deleted"
	Renamed    FileStatus = "renamed"
	Untracked  FileStatus = "untracked"
	Conflicted FileStatus = "conflicted"
)

// FileChange is a file of the library that differs from the last commit.
//
//ts:export GitFileChange
type FileChange struct {
	// Path is relative to the library, with forward slashes.
	Path string `json:"path"`
	// OrigPath is where a renamed file was, also when it was deleted after that. It is empty when that is
	// outside the library.
	OrigPath string `json:"orig_path,omitempty"`
	// MovedFrom is where an untracked file was that was moved without telling git. The old path is a
	// deleted file of its own.
	MovedFrom string     `json:"moved_from,omitempty"`
	Status    FileStatus `json:"status"`
	// Staged and Unstaged say where the change is. It can be in both.
	Staged   bool `json:"staged"`
	Unstaged bool `json:"unstaged"`
	// Fingerprint identifies the working file and the versions in HEAD and the index.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// Commit is one commit that touched the library.
//
//ts:export GitCommit
type Commit struct {
	SHA      string `json:"sha"`
	ShortSHA string `json:"short_sha"`
	Subject  string `json:"subject"`
	Author   string `json:"author"`
	// Date is when it was written, in RFC 3339.
	Date string `json:"date"`
	// Unpushed is set when the upstream branch does not have it.
	Unpushed bool `json:"unpushed"`
}

// Status is the state of a library's repository, with the changes and commits inside the library.
type Status struct {
	IsGitRepo bool `json:"is_git_repo"`
	// GitAvailable is false when git is not installed or cannot be found.
	GitAvailable bool `json:"git_available"`
	// NestedInRepo is set when the library is a folder inside the repository, not all of it.
	NestedInRepo bool `json:"nested_in_repo"`
	// Branch is the current branch, or the short commit when detached.
	Branch   string `json:"branch"`
	Detached bool   `json:"detached"`
	// Unborn is set until the branch has its first commit.
	Unborn bool `json:"unborn"`
	// Head is the last commit's SHA.
	Head string `json:"head,omitempty"`
	// Upstream is the remote branch this one tracks, such as "origin/main".
	Upstream string `json:"upstream,omitempty"`
	// Ahead and Behind count the whole branch's commits, not only the library's.
	Ahead  int `json:"ahead"`
	Behind int `json:"behind"`
	// Remote is the origin's address, without credentials.
	Remote string `json:"remote,omitempty"`
	// BranchURL and PullRequestsURL are pages on GitHub, for an origin there. Only a branch that tracks
	// one on the origin has a page.
	BranchURL       string `json:"branch_url,omitempty"`
	PullRequestsURL string `json:"pull_requests_url,omitempty"`
	// LastFetchedAt is when the remote was last asked, in RFC 3339.
	LastFetchedAt string       `json:"last_fetched_at,omitempty"`
	Changes       []FileChange `json:"changes"`
	// Commits are the latest that touched the library, the newest first. Only a library's own status
	// lists them.
	Commits []Commit `json:"commits"`
	// ErrorCode and Error say why the rest is missing.
	ErrorCode string `json:"error_code,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Status describes the repository a library is in. Being in none, or git being missing, is part of the
// answer and not an error. With an error, the answer still has it and what is known without git.
func (s *Service) Status(ctx context.Context, library string, includeLog bool) (Status, error) {
	without := func(code string, err error) Status {
		st := Status{
			IsGitRepo: true, GitAvailable: code != CodeGitNotFound, ErrorCode: code, Error: err.Error(),
			Changes: []FileChange{}, Commits: []Commit{},
		}
		st.Remote, st.Branch = libraries.GitInfo(library)
		return st
	}
	repo, release, err := s.open(ctx, library)
	switch {
	case errors.Is(err, ErrNotGitRepo):
		return Status{Changes: []FileChange{}, Commits: []Commit{}}, nil
	case errors.Is(err, ErrGitNotFound):
		return without(CodeGitNotFound, err), nil
	case err != nil:
		return without(CodeGitError, err), err
	}
	defer release()

	st, err := repo.status(ctx)
	if err != nil {
		return without(CodeGitError, err), err
	}
	st.Remote, _ = libraries.GitInfo(library)
	st.addLinks()
	st.LastFetchedAt = repo.lastFetched()
	if includeLog && !st.Unborn {
		if st.Commits, err = repo.log(ctx, st); err != nil {
			return without(CodeGitError, err), err
		}
	}
	return st, nil
}

// addLinks fills in the repository's pages on GitHub. A link that is not safe to open stays empty.
func (st *Status) addLinks() {
	owner, repo, ok := remote.ParseGitHubSource(st.Remote)
	if !ok {
		return
	}
	st.PullRequestsURL, _ = remote.StrictGitHubURL(remote.PullRequestsURL(owner, repo))
	if branch, ok := strings.CutPrefix(st.Upstream, "origin/"); ok && !st.Detached && !st.Unborn {
		st.BranchURL, _ = remote.StrictGitHubURL(remote.BranchURL(owner, repo, branch))
	}
}

// status reads the branch and the library's changes.
func (r *repository) status(ctx context.Context) (Status, error) {
	out, err := r.run(ctx, command{readsOnly: true, args: []string{
		"status", "--porcelain=v2", "--branch", "--ahead-behind", "-z", "--untracked-files=all", "--", r.pathspec(""),
	}})
	if err != nil {
		return Status{}, err
	}
	st := r.parseStatus(out.stdout)
	for i := range st.Changes {
		file := &st.Changes[i]
		file.Fingerprint = r.fingerprint(file.Path) + ":" + file.Fingerprint
	}
	r.addMoves(ctx, &st)
	return st, nil
}

// fingerprint tells one state of a file on disk from another without reading it, "" when it is not there.
func (r *repository) fingerprint(rel string) string {
	info, err := os.Lstat(r.onDisk(rel))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", info.Size(), info.ModTime().UnixNano())
}

// diskFingerprint is the part we can check again just before discard without another git command.
func diskFingerprint(fingerprint string) string {
	disk, _, _ := strings.Cut(fingerprint, ":")
	return disk
}

// parseStatus reads git's porcelain v2 format with -z (see git-status(1)).
func (r *repository) parseStatus(text string) Status {
	st := Status{
		IsGitRepo: true, GitAvailable: true, NestedInRepo: r.scope != "",
		Changes: []FileChange{}, Commits: []Commit{},
	}
	// tracked is how many changes come before the untracked files, which git lists last.
	tracked := -1
	entries := strings.Split(text, "\x00")
	for i := 0; i < len(entries); i++ {
		kind, rest, _ := strings.Cut(entries[i], " ")
		switch kind {
		case "#":
			name, value, _ := strings.Cut(rest, " ")
			switch name {
			case "branch.oid":
				if value == "(initial)" {
					st.Unborn = true
				} else {
					st.Head = value
				}
			case "branch.head":
				st.Branch = value
			case "branch.upstream":
				st.Upstream = value
			case "branch.ab":
				ahead, behind, _ := strings.Cut(value, " ")
				st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(ahead, "+"))
				st.Behind, _ = strconv.Atoi(strings.TrimPrefix(behind, "-"))
			}
		case "1": // XY sub mH mI mW hH hI path
			if fields := strings.SplitN(rest, " ", 8); len(fields) == 8 {
				r.addChange(&st, fields, "")
			}
		case "2": // XY sub mH mI mW hH hI score path, then the path it was
			i++
			if fields := strings.SplitN(rest, " ", 9); len(fields) == 9 && i < len(entries) {
				from := entries[i]
				if strings.HasPrefix(fields[7], "C") {
					from = "" // A copy leaves the file it was made from alone.
				}
				r.addChange(&st, fields, from)
			}
		case "u": // XY sub m1 m2 m3 mW h1 h2 h3 path
			if fields := strings.SplitN(rest, " ", 10); len(fields) == 10 {
				fields[0] = "UU" // Every unmerged state is a conflict.
				r.addChange(&st, fields, "")
			}
		case "?":
			if tracked < 0 {
				tracked = len(st.Changes)
			}
			r.addUntracked(&st, rest, tracked)
		}
	}
	if st.Branch == "(detached)" {
		st.Detached = true
		st.Branch = st.Head[:min(len(st.Head), 7)]
	}
	return st
}

// addUntracked adds a file git does not know, unless it is among the first changes, the tracked ones: a
// file taken out of git but kept on disk is listed twice, first as deleted.
func (r *repository) addUntracked(st *Status, name string, tracked int) {
	rel, ok := r.inLibrary(name)
	// Git lists a repository inside this one as a folder. Its files are its own.
	if !ok || strings.HasSuffix(rel, "/") {
		return
	}
	if i := slices.IndexFunc(st.Changes[:tracked], func(c FileChange) bool { return c.Path == rel }); i >= 0 {
		st.Changes[i].Unstaged = true
		return
	}
	st.Changes = append(st.Changes, FileChange{Path: rel, Status: Untracked, Unstaged: true})
}

// addChange adds a file whose state git gives as two letters: staged, then not staged.
func (r *repository) addChange(st *Status, fields []string, from string) {
	state := fields[0]
	rel, ok := r.inLibrary(fields[len(fields)-1])
	if !ok || len(state) != 2 {
		return
	}
	change := FileChange{Path: rel, Staged: state[0] != '.', Unstaged: state[1] != '.'}
	if state != "UU" {
		// The three file modes and two object IDs change even when only the index changed.
		change.Fingerprint = strings.Join(fields[2:7], " ")
	}
	if orig, ok := r.inLibrary(from); ok {
		change.OrigPath = orig
	}
	switch {
	case state == "UU":
		change.Status, change.Staged = Conflicted, false
	case strings.Contains(state, "D"):
		change.Status = Deleted
	case from != "":
		change.Status = Renamed
	case strings.ContainsAny(state, "AC"):
		change.Status = Added
	default:
		change.Status = Modified
	}
	st.Changes = append(st.Changes, change)
}

// log lists the latest commits that touched the library.
func (r *repository) log(ctx context.Context, st Status) ([]Commit, error) {
	out, err := r.run(ctx, command{readsOnly: true, args: []string{
		"log", "-n", recentCommits, "--no-show-signature", "--format=%H%x1f%h%x1f%s%x1f%an%x1f%aI", "--", r.pathspec(""),
	}})
	if err != nil {
		return nil, err
	}
	unpushed := map[string]bool{}
	if st.Upstream != "" {
		// It fails when the upstream branch is gone, and then nothing says what was pushed.
		if ahead, err := r.run(ctx, command{readsOnly: true, args: []string{"rev-list", "@{upstream}..HEAD"}}); err == nil {
			for sha := range strings.FieldsSeq(ahead.stdout) {
				unpushed[sha] = true
			}
		}
	}
	commits := []Commit{}
	for line := range strings.Lines(out.stdout) {
		fields := strings.Split(strings.TrimRight(line, "\r\n"), "\x1f")
		if len(fields) != 5 {
			continue
		}
		commits = append(commits, Commit{
			SHA: fields[0], ShortSHA: fields[1], Subject: fields[2], Author: fields[3], Date: fields[4],
			Unpushed: unpushed[fields[0]],
		})
	}
	return commits, nil
}

// lastFetched is when the remote was last asked, by SliderCAD or any other git command.
func (r *repository) lastFetched() string {
	r.service.mu.Lock()
	at := r.service.fetched[r.key()]
	r.service.mu.Unlock()
	// A fetch that fails leaves the file empty.
	if info, err := os.Stat(filepath.Join(r.gitDir, "FETCH_HEAD")); err == nil && info.Size() > 0 && info.ModTime().After(at) {
		at = info.ModTime()
	}
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}
