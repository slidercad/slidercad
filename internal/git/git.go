// Package git runs the user's own git on the repository a library is in, for the Source Control pane.
// Git keeps its sign-in, settings and hooks: SliderCAD never asks for or stores credentials.
//
// A library may be a folder inside a repository. Every path here is relative to the library, with
// forward slashes, and nothing outside the library is listed or committed. Fetch, Pull and Push act on
// the whole branch, as git does.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/proctree"
	"github.com/slidercad/slidercad/internal/shellpath"
)

var (
	ErrGitNotFound = errors.New("Git was not found on PATH.")
	ErrNotGitRepo  = errors.New("this library is not in a git repository")
	// ErrIndexLocked: another git command holds the repository. A CommandError with CodeIndexLocked is one.
	ErrIndexLocked = errors.New("another program is using this git repository; try again in a moment")
	// ErrInvalidPath: a path that is not one of a file inside the library.
	ErrInvalidPath = errors.New("not a file in this library")
	errNoFiles     = fmt.Errorf("choose at least one file: %w", ErrInvalidPath)
	// ErrFilesChanged: the files are not as the user was shown them.
	ErrFilesChanged = errors.New("The files have changed. Check them again.")
	// ErrNoCommit: the branch has nothing to go back to or compare with.
	ErrNoCommit = errors.New("there is no commit yet")
	// ErrNotInLastCommit: the last commit does not have the file.
	ErrNotInLastCommit = errors.New("the file is not in the last commit")
	// ErrEmptyMessage: a commit needs a message.
	ErrEmptyMessage = errors.New("enter a commit message")
)

// The codes of failures, as the page gets them.
const (
	CodeGitNotFound = "git_not_found"
	CodeIndexLocked = "index_locked"
	CodeGitError    = "git_error"
)

const (
	localTimeout  = 20 * time.Second
	remoteTimeout = 60 * time.Second
	// commitTimeout leaves time for the repository's hooks, which may run its tests.
	commitTimeout = 2 * time.Minute
	// snapshotTimeout leaves time to write out a repository with large files.
	snapshotTimeout = 2 * time.Minute
	// loginPATHAge is how long the login shell's PATH is reused while git is missing, as asking for it
	// starts the shell.
	loginPATHAge = time.Minute
	// maxOutputBytes caps what git printed when it is passed on. The end says what went wrong.
	maxOutputBytes = 64 << 10
)

// lockRetryDelays are the waits before trying again when another git command holds the repository: an
// agent's or editor's is usually over in a moment.
var lockRetryDelays = []time.Duration{200 * time.Millisecond, 500 * time.Millisecond}

// CommandError is a git command that did not do what it was asked.
type CommandError struct {
	// Op is the git command, such as "pull".
	Op string
	// Output says why, in git's own words where it gave any.
	Output string
	Code   string
}

func (e *CommandError) Error() string { return e.Output }

func (e *CommandError) Is(target error) bool {
	return target == ErrIndexLocked && e.Code == CodeIndexLocked
}

// ActionOutput is what git printed.
type ActionOutput struct {
	Output string
}

// Service runs git, one command at a time in each repository.
type Service struct {
	// loginPATH and folders are where git is looked for when it is not on SliderCAD's own PATH.
	loginPATH func(context.Context) string
	folders   []string

	findMu      sync.Mutex
	program     string
	shellPATH   string
	shellPATHAt time.Time

	mu sync.Mutex
	// locks and fetched are kept by repository root.
	locks   map[string]*sync.Mutex
	fetched map[string]time.Time
}

func New() *Service {
	return &Service{
		loginPATH: shellpath.LoginPATH,
		folders:   usualFolders(),
		locks:     make(map[string]*sync.Mutex),
		fetched:   make(map[string]time.Time),
	}
}

// usualFolders are where installers put git. An app opened from the desktop may not have them on PATH.
func usualFolders() []string {
	if runtime.GOOS != "windows" {
		return []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"}
	}
	var folders []string
	for _, place := range []struct{ variable, folder string }{
		{"ProgramFiles", `Git\cmd`},
		{"ProgramFiles(x86)", `Git\cmd`},
		{"LocalAppData", `Programs\Git\cmd`},
	} {
		if base := os.Getenv(place.variable); base != "" {
			folders = append(folders, filepath.Join(base, place.folder))
		}
	}
	return folders
}

// find returns the git program. Only a found one is remembered, so installing git needs no restart.
func (s *Service) find(ctx context.Context) (string, error) {
	s.findMu.Lock()
	defer s.findMu.Unlock()
	if s.program != "" {
		if _, err := os.Stat(s.program); err == nil {
			return s.program, nil
		}
		s.program = ""
	}
	if program, err := exec.LookPath("git"); err == nil {
		s.program = program
		return program, nil
	}
	if s.shellPATHAt.IsZero() || time.Since(s.shellPATHAt) > loginPATHAge {
		s.shellPATH, s.shellPATHAt = s.loginPATH(ctx), time.Now()
	}
	for _, folder := range append(filepath.SplitList(s.shellPATH), s.folders...) {
		if !filepath.IsAbs(folder) {
			continue
		}
		if program, err := exec.LookPath(filepath.Join(folder, "git")); err == nil {
			s.program = program
			return program, nil
		}
	}
	return "", ErrGitNotFound
}

// redirecting are the variables that point git at another repository or change what a path means. They
// are set when SliderCAD was itself started by git, as from a hook.
var redirecting = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_NAMESPACE",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS",
}

// environment is what git starts with: SliderCAD's own environment, with the folders git itself was
// looked for in added to PATH, for the hooks and credential helpers it runs.
func (s *Service) environment() []string {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(redirecting, strings.ToUpper(name))
	})
	s.findMu.Lock()
	shellPATH := s.shellPATH
	s.findMu.Unlock()
	folders := slices.Concat(filepath.SplitList(os.Getenv("PATH")), filepath.SplitList(shellPATH), s.folders)
	return append(env,
		"PATH="+strings.Join(folders, string(os.PathListSeparator)),
		// Fail instead of waiting for a sign-in that nobody can type.
		"GIT_TERMINAL_PROMPT=0",
		// Lock errors are recognised by their English text.
		"LANGUAGE=en",
	)
}

// repository is the repository a library is in.
type repository struct {
	service *Service
	program string
	// library is the library's folder.
	library string
	root    string
	gitDir  string
	// scope is the library's place in the repository, "" when it is the repository.
	scope string
}

// open finds the library's repository and holds it, so that no other git command of SliderCAD's runs
// there until release is called.
func (s *Service) open(ctx context.Context, library string) (repo *repository, release func(), err error) {
	repo, err = s.locate(ctx, library)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	lock := s.locks[repo.key()]
	if lock == nil {
		lock = &sync.Mutex{}
		s.locks[repo.key()] = lock
	}
	s.mu.Unlock()
	lock.Lock()
	return repo, lock.Unlock, nil
}

// locate finds the library's repository without holding it.
func (s *Service) locate(ctx context.Context, library string) (*repository, error) {
	// A library folder that is gone may still have a repository above it.
	if info, err := os.Stat(library); err != nil || !info.IsDir() || libraries.FindGitRoot(library) == "" {
		return nil, ErrNotGitRepo
	}
	program, err := s.find(ctx)
	if err != nil {
		return nil, err
	}
	// Until its root is known, it stands for itself.
	repo := &repository{service: s, program: program, library: library, root: library}
	out, err := repo.run(ctx, command{
		args: []string{"rev-parse", "--show-toplevel", "--git-dir", "--show-prefix"}, readsOnly: true,
	})
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return nil, ErrNotGitRepo
		}
		return nil, err
	}
	lines := strings.Split(strings.ReplaceAll(out.stdout, "\r\n", "\n"), "\n")
	if len(lines) < 3 {
		return nil, &CommandError{Op: "rev-parse", Output: "git did not say where the repository is", Code: CodeGitError}
	}
	repo.root = filepath.FromSlash(lines[0])
	repo.gitDir = filepath.FromSlash(lines[1])
	if !filepath.IsAbs(repo.gitDir) {
		repo.gitDir = filepath.Join(library, repo.gitDir)
	}
	repo.scope = strings.TrimSuffix(lines[2], "/")
	return repo, nil
}

func (r *repository) key() string { return fsutil.PathKey(r.root) }

// pathspec names one file or folder of the library to git, "" being the library itself.
func (r *repository) pathspec(rel string) string {
	return literalPathspec(path.Join(r.scope, rel))
}

// literalPathspec names a file or folder of the repository to git, "" being all of it. The name is
// taken as it is: without that, git would read "*" and "[1]" in it as patterns.
func literalPathspec(name string) string {
	if name == "" {
		return "."
	}
	return ":(literal)" + name
}

func (r *repository) pathspecs(rels []string) []string {
	specs := make([]string, len(rels))
	for i, rel := range rels {
		specs[i] = r.pathspec(rel)
	}
	return specs
}

// inLibrary turns a path in the repository into one in the library, if it is there.
func (r *repository) inLibrary(name string) (string, bool) {
	if r.scope == "" {
		return name, true
	}
	return strings.CutPrefix(name, r.scope+"/")
}

// validatePath accepts the path of a file inside the library, spelled as git spells it.
func validatePath(rel string) error {
	invalid := rel == "" || rel == "." || path.Clean(rel) != rel || strings.ContainsRune(rel, 0) ||
		!filepath.IsLocal(filepath.FromSlash(rel)) ||
		runtime.GOOS == "windows" && strings.ContainsAny(rel, `\:`) ||
		slices.ContainsFunc(strings.Split(rel, "/"), func(name string) bool { return strings.EqualFold(name, ".git") })
	if invalid {
		return fmt.Errorf("%q: %w", rel, ErrInvalidPath)
	}
	return nil
}

type command struct {
	args  []string
	stdin string
	// env is added to what git starts with.
	env []string
	// timeout is localTimeout when not set.
	timeout time.Duration
	// limit caps how much of the output is kept, when set.
	limit int
	// readsOnly keeps git from taking the index lock to save what it learned, which would get in the
	// way of an agent's or editor's git.
	readsOnly bool
}

type output struct {
	stdout string
	// truncated is set when stdout went over the limit.
	truncated bool
	// text is everything git printed, cleaned for display.
	text string
}

// run runs git in the repository's root, again after a short wait when the repository is locked.
func (r *repository) run(ctx context.Context, c command) (output, error) {
	for _, delay := range lockRetryDelays {
		out, err := r.runOnce(ctx, c)
		if !errors.Is(err, ErrIndexLocked) {
			return out, err
		}
		select {
		case <-ctx.Done():
			return out, err
		case <-time.After(delay):
		}
	}
	return r.runOnce(ctx, c)
}

func (r *repository) runOnce(ctx context.Context, c command) (output, error) {
	timeout := c.timeout
	if timeout == 0 {
		timeout = localTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"-c", "core.quotepath=false"}
	if c.readsOnly {
		args = append(args, "--no-optional-locks")
	}
	cmd := exec.CommandContext(ctx, r.program, append(args, c.args...)...)
	cmd.Dir = r.root
	cmd.Env = append(r.service.environment(), c.env...)
	cmd.Stdin = strings.NewReader(c.stdin)
	stdout := cappedBuffer{limit: c.limit}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Without a terminal, ssh fails instead of asking. Told to stop, git removes its lock files.
	proctree.Detach(cmd, syscall.SIGTERM)
	// A helper that git leaves running, such as a credential cache, may hold the output open.
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()

	out := output{stdout: stdout.kept.String(), truncated: stdout.truncated}
	out.text = cleanOutput(out.stdout + "\n" + stderr.String())
	if err == nil || errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
		return out, nil
	}
	failed := &CommandError{Op: c.args[0], Output: out.text, Code: CodeGitError}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		failed.Output = fmt.Sprintf("git %s did not finish within %s, so it was stopped", failed.Op, timeout)
	case ctx.Err() != nil:
		return out, ctx.Err()
	case isLocked(out.text):
		failed.Code, failed.Output = CodeIndexLocked, ErrIndexLocked.Error()
	case failed.Output == "":
		failed.Output = fmt.Sprintf("git %s failed: %v", failed.Op, err)
	}
	return out, failed
}

// isLocked recognises git's complaint about a lock file another command holds.
func isLocked(text string) bool {
	return strings.Contains(text, "Another git process seems to be running") ||
		strings.Contains(text, "index.lock") && strings.Contains(text, "File exists")
}

var (
	urlCredentials = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^\s/@'"]+@`)
	escapeSequence = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\))")
)

// cleanOutput makes what git and its hooks printed fit to show: no credentials from a remote's URL, no
// colours, and only what a terminal would be left with of a line that was written over.
func cleanOutput(text string) string {
	text = escapeSequence.ReplaceAllString(text, "")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, "\r ")
		line = line[strings.LastIndexByte(line, '\r')+1:]
		lines[i] = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\t' {
				return -1
			}
			return r
		}, line)
	}
	text = urlCredentials.ReplaceAllString(strings.TrimSpace(strings.Join(lines, "\n")), "$1")
	if len(text) > maxOutputBytes {
		text = "…" + strings.ToValidUTF8(text[len(text)-maxOutputBytes:], "")
	}
	return text
}

// cappedBuffer keeps the first limit bytes written to it, or all of them when limit is 0.
type cappedBuffer struct {
	kept      bytes.Buffer
	limit     int
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	keep := p
	if b.limit > 0 && b.kept.Len()+len(p) > b.limit {
		keep = p[:b.limit-b.kept.Len()]
		b.truncated = true
	}
	b.kept.Write(keep)
	return len(p), nil
}
