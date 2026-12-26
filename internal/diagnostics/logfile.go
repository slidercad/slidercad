package diagnostics

import (
	"io"
	"os"
	"sync"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// tee writes the log to the file and then to stderr. The file comes first and stderr's errors are
// dropped: a Windows GUI program has no stderr, and io.MultiWriter would stop at its error.
type tee struct {
	file, stderr io.Writer
}

func (t tee) Write(p []byte) (int, error) {
	_, _ = t.file.Write(p)
	_, _ = t.stderr.Write(p)
	return len(p), nil
}

// rotatingFile is a log that starts over once it reaches limit, keeping the full part as oldPath.
type rotatingFile struct {
	mu            sync.Mutex
	path, oldPath string
	limit, size   int64
	f             *os.File // nil once closed, or if it could not be reopened
}

func openRotating(path, oldPath string, limit int64) (*rotatingFile, error) {
	r := &rotatingFile{path: path, oldPath: oldPath, limit: limit}
	if err := r.open(os.O_APPEND); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *rotatingFile) open(flag int) error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|flag, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	r.f, r.size = f, info.Size()
	return nil
}

func (r *rotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return 0, os.ErrClosed
	}
	written := len(p)
	// Only the end of an entry larger than a whole part fits.
	p = p[max(0, len(p)-int(r.limit)):]
	if r.size > 0 && r.size+int64(len(p)) > r.limit {
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	if err != nil {
		return n, err
	}
	return written, nil
}

// rotate closes the file before renaming it, as Windows requires.
func (r *rotatingFile) rotate() error {
	_ = r.f.Close()
	r.f = nil
	flag := os.O_APPEND
	// Losing the full part is better than a log that grows without end.
	if fsutil.RenameWithRetry(r.path, r.oldPath) != nil {
		flag = os.O_TRUNC
	}
	return r.open(flag)
}

func (r *rotatingFile) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f != nil {
		_ = r.f.Close()
		r.f = nil
	}
}
