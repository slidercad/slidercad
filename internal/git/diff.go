package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxDiffBytes = 512 << 10
	// binaryProbeBytes is how far into a file a NUL byte makes it binary, as in git.
	binaryProbeBytes = 8 << 10
)

// DiffResult is how one file differs from the last commit.
type DiffResult struct {
	// Path is relative to the library, with forward slashes.
	Path string `json:"path"`
	// Diff is in unified format, and empty when the file is binary or did not change.
	Diff   string `json:"diff"`
	Binary bool   `json:"binary"`
	// Truncated is set when the diff was too long and only its start is here.
	Truncated bool `json:"truncated"`
}

// Diff compares a file of the library with the last commit, staged or not.
func (s *Service) Diff(ctx context.Context, library, rel string) (DiffResult, error) {
	if err := validatePath(rel); err != nil {
		return DiffResult{}, err
	}
	repo, release, err := s.open(ctx, library)
	if err != nil {
		return DiffResult{}, err
	}
	defer release()
	st, err := repo.status(ctx)
	if err != nil {
		return DiffResult{}, err
	}
	i := slices.IndexFunc(st.Changes, func(c FileChange) bool { return c.Path == rel })
	if i < 0 {
		return DiffResult{Path: rel}, nil
	}
	change := st.Changes[i]
	if change.Status == Untracked {
		return untrackedDiff(library, rel)
	}

	args := []string{"diff", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", "-M"}
	if repo.scope != "" {
		args = append(args, "--relative="+repo.scope+"/")
	}
	if st.Unborn {
		args = append(args, "--cached")
	} else {
		args = append(args, "HEAD")
	}
	args = append(args, "--")
	if change.OrigPath != "" {
		args = append(args, repo.pathspec(change.OrigPath))
	}
	out, err := repo.run(ctx, command{readsOnly: true, limit: maxDiffBytes, args: append(args, repo.pathspec(rel))})
	if err != nil {
		return DiffResult{}, err
	}
	if isBinaryDiff(out.stdout) {
		return DiffResult{Path: rel, Binary: true}, nil
	}
	diff := out.stdout
	if out.truncated {
		diff = string(wholeLines([]byte(diff)))
	}
	return DiffResult{Path: rel, Diff: strings.ToValidUTF8(diff, "\uFFFD"), Truncated: out.truncated}, nil
}

// isBinaryDiff reports whether git only said that the file's versions differ.
func isBinaryDiff(diff string) bool {
	for line := range strings.Lines(diff) {
		if strings.HasPrefix(line, "@@") {
			return false
		}
		if strings.HasPrefix(line, "Binary files ") {
			return true
		}
	}
	return false
}

// wholeLines drops a last line that was cut short, unless it is the only one.
func wholeLines(content []byte) []byte {
	if end := bytes.LastIndexByte(content, '\n'); end >= 0 {
		return content[:end+1]
	}
	return content
}

// untrackedDiff shows a file git does not know yet as all new.
func untrackedDiff(library, rel string) (DiffResult, error) {
	content, err := readInside(library, rel)
	if err != nil {
		return DiffResult{}, err
	}
	result := DiffResult{Path: rel}
	if bytes.IndexByte(content[:min(len(content), binaryProbeBytes)], 0) >= 0 {
		result.Binary = true
		return result, nil
	}
	if len(content) > maxDiffBytes {
		content = wholeLines(content[:maxDiffBytes])
		result.Truncated = true
	}
	var diff strings.Builder
	fmt.Fprintf(&diff, "--- /dev/null\n+++ b/%s\n", rel)
	if len(content) > 0 {
		lines := bytes.Count(content, []byte("\n"))
		endsInNewline := content[len(content)-1] == '\n'
		if !endsInNewline {
			lines++
		}
		fmt.Fprintf(&diff, "@@ -0,0 +1,%d @@\n", lines)
		for line := range bytes.Lines(content) {
			diff.WriteByte('+')
			diff.Write(line)
		}
		if !endsInNewline {
			diff.WriteByte('\n')
			if !result.Truncated {
				diff.WriteString("\\ No newline at end of file\n")
			}
		}
	}
	result.Diff = strings.ToValidUTF8(diff.String(), "\uFFFD")
	return result, nil
}

// readInside reads the start of a file, one byte past the most a diff shows. A link that leads out of
// the library is refused.
func readInside(library, rel string) ([]byte, error) {
	root, err := os.OpenRoot(library)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := filepath.FromSlash(rel)
	info, err := root.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &CommandError{Op: "diff", Output: rel + " is no longer there", Code: CodeGitError}
	}
	// Opening anything but a file, such as a pipe, could wait forever.
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q: %w", rel, ErrInvalidPath)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxDiffBytes+1))
}
