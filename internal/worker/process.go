package worker

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/proctree"
)

const workerStartupTimeout = 30 * time.Second

// workerPackage is the Python package the worker runs as (`python -m slidercad_worker`).
// It is a unique top-level name because model libraries share the worker's sys.path:
// a generic name such as `worker` would shadow a library's own module of that name.
const workerPackage = "slidercad_worker"

func generateWorkerToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func envWithWorkerToken(token string) []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if strings.HasPrefix(entry, "SLIDERCAD_WORKER_TOKEN=") {
			continue
		}
		out = append(out, entry)
	}
	out = append(out, "SLIDERCAD_WORKER_TOKEN="+token)
	return out
}

// ensureExtracted writes the worker package (and the slidercad SDK, if configured) to a
// private temp directory and returns it. The worker is started with that directory as its
// working directory: `python -m` puts the working directory first on sys.path, so it must
// hold nothing but these two trees.
func (m *Manager) ensureExtracted() (string, error) {
	if m.extractDir != "" {
		if _, err := os.Stat(filepath.Join(m.extractDir, workerPackage, "__main__.py")); err == nil {
			return m.extractDir, nil
		}
	}
	m.cleanupExtractDirLocked()

	dir, err := os.MkdirTemp("", "slidercad-worker-*")
	if err != nil {
		return "", err
	}
	if err := extractTree(m.workerFS, workerPackage, dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("extract worker package: %w", err)
	}
	if m.sdkFS != nil {
		sdkDir := filepath.Join(dir, "sdk")
		if err := extractTree(m.sdkFS, "slidercad", sdkDir); err != nil {
			_ = os.RemoveAll(dir)
			return "", fmt.Errorf("extract bundled slidercad package: %w", err)
		}
		m.sdkDir = sdkDir
	}
	m.extractDir = dir
	return dir, nil
}

// extractTree copies the directory root of fsys, minus any __pycache__, into dstDir/root.
func extractTree(fsys fs.FS, root, dstDir string) error {
	return fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		dst := filepath.Join(dstDir, filepath.FromSlash(p))
		if d.IsDir() {
			if d.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return os.MkdirAll(dst, 0o700)
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o600)
	})
}

func (m *Manager) cleanupExtractDirLocked() {
	if m.extractDir != "" {
		_ = os.RemoveAll(m.extractDir)
		m.extractDir = ""
	}
	m.sdkDir = ""
}

func formatLogSnippet(line string) string {
	const maxLogBytes = 512
	if len(line) <= maxLogBytes {
		return line
	}
	return fmt.Sprintf("%s... (%d bytes)", line[:maxLogBytes], len(line))
}

func (m *Manager) startLocked(ctx context.Context, pythonPath string, libraries []LibrarySpec) error {
	m.stopLocked()

	libsCopy := cloneLibraries(libraries)
	m.stateMu.Lock()
	m.pythonPath = pythonPath
	m.libraries = libsCopy
	m.workerGen++
	m.starting = true
	m.lastErr = ""
	m.stateMu.Unlock()

	defer func() {
		m.stateMu.Lock()
		m.starting = false
		m.stateMu.Unlock()
	}()

	if err := ctx.Err(); err != nil {
		m.setErr(err.Error())
		return err
	}

	workDir, err := m.ensureExtracted()
	if err != nil {
		m.setErr(err.Error())
		return err
	}

	token, err := generateWorkerToken()
	if err != nil {
		m.setErr(err.Error())
		return err
	}

	args := []string{"-u", "-m", workerPackage, "--port", "0"}
	if m.sdkDir != "" {
		args = append(args, "--sdk-dir", m.sdkDir)
	}
	if len(libsCopy) > 0 {
		if b, merr := json.Marshal(libsCopy); merr == nil {
			args = append(args, "--libraries-json", string(b))
		}
	}

	cmd := exec.Command(pythonPath, args...)
	cmd.Dir = workDir
	proctree.Configure(cmd)
	cmd.Env = envWithWorkerToken(token)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.setErr(err.Error())
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.setErr(err.Error())
		return err
	}

	if err := cmd.Start(); err != nil {
		msg := fmt.Sprintf("failed to start python (%s): %v", pythonPath, err)
		m.setErr(msg)
		return errors.New(msg)
	}

	proc := proctree.Attach(cmd.Process)
	doneCh := make(chan struct{})
	var ioWG sync.WaitGroup
	ioWG.Add(2)

	// Drain stderr with unbounded bufio.Reader so long lines (>128 KB) never deadlock.
	go func() {
		defer ioWG.Done()
		br := bufio.NewReaderSize(stderr, 64*1024)
		for {
			line, rerr := br.ReadString('\n')
			if len(line) > 0 {
				trimmed := strings.TrimRight(line, "\r\n")
				if trimmed != "" {
					log.Printf("[python] %s", formatLogSnippet(trimmed))
				}
			}
			if rerr != nil {
				break
			}
		}
	}()

	readyCh := make(chan int, 1)
	errCh := make(chan error, 1)

	// Drain stdout with unbounded bufio.Reader and capture READY <port>.
	go func() {
		defer ioWG.Done()
		br := bufio.NewReaderSize(stdout, 64*1024)
		signaled := false
		for {
			line, rerr := br.ReadString('\n')
			if len(line) > 0 {
				trimmed := strings.TrimSpace(line)
				if !signaled && strings.HasPrefix(trimmed, "READY ") {
					portStr := strings.TrimPrefix(trimmed, "READY ")
					port, perr := strconv.Atoi(strings.TrimSpace(portStr))
					if perr != nil {
						signaled = true
						errCh <- fmt.Errorf("invalid READY port %q: %w", portStr, perr)
					} else {
						signaled = true
						readyCh <- port
					}
				} else if trimmed != "" {
					log.Printf("[python:out] %s", formatLogSnippet(trimmed))
				}
			}
			if rerr != nil {
				if !signaled {
					if errors.Is(rerr, io.EOF) {
						errCh <- errors.New("python worker exited before READY signal")
					} else {
						errCh <- rerr
					}
				}
				break
			}
		}
	}()

	// Single waiter goroutine reaps the child once pipe readers finish.
	go func() {
		ioWG.Wait()
		waitErr := cmd.Wait()
		proc.Close()
		// Recorded before doneCh closes: send waits on doneCh and then expects the manager to
		// know the worker is gone.
		m.onProcessExited(cmd, waitErr)
		close(doneCh)
	}()

	timer := time.NewTimer(workerStartupTimeout)
	defer timer.Stop()

	select {
	case port := <-readyCh:
		m.stateMu.Lock()
		select {
		case <-doneCh:
			m.stateMu.Unlock()
			err := errors.New("python worker exited immediately after READY signal")
			m.setErr(err.Error())
			return err
		default:
		}
		m.cmd = cmd
		m.proc = proc
		m.doneCh = doneCh
		m.baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
		m.authToken = token
		m.stateMu.Unlock()
		log.Printf("Python worker started (%s) on http://127.0.0.1:%d", pythonPath, port)
		return nil

	case err := <-errCh:
		proc.Kill()
		<-doneCh
		m.setErr(err.Error())
		return err

	case <-ctx.Done():
		proc.Kill()
		<-doneCh
		m.setErr(ctx.Err().Error())
		return ctx.Err()

	case <-timer.C:
		proc.Kill()
		<-doneCh
		msg := "timed out waiting for python worker startup (30s)"
		m.setErr(msg)
		return errors.New(msg)
	}
}

func (m *Manager) onProcessExited(cmd *exec.Cmd, waitErr error) {
	var cb func(string)
	var errMsg string

	m.stateMu.Lock()
	if m.cmd == cmd {
		m.cmd = nil
		m.proc = nil
		m.doneCh = nil
		m.baseURL = ""
		m.authToken = ""
		m.workerGen++
		if waitErr != nil {
			errMsg = fmt.Sprintf("python worker exited unexpectedly: %v", waitErr)
		} else {
			errMsg = "python worker exited unexpectedly"
		}
		m.lastErr = errMsg
		cb = m.onUnexpectedExit
	}
	m.stateMu.Unlock()
	m.schemas.clear()

	if cb != nil && errMsg != "" {
		cb(errMsg)
	}
}

func (m *Manager) setErr(msg string) {
	m.stateMu.Lock()
	m.lastErr = msg
	m.stateMu.Unlock()
}

func (m *Manager) stopLocked() {
	m.stateMu.Lock()
	cmd := m.cmd
	proc := m.proc
	doneCh := m.doneCh
	m.cmd = nil
	m.proc = nil
	m.doneCh = nil
	m.baseURL = ""
	m.authToken = ""
	m.workerGen++
	m.stateMu.Unlock()
	m.schemas.clear()

	if proc != nil {
		proc.Kill()
	} else if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if doneCh != nil {
		<-doneCh
	}
}
