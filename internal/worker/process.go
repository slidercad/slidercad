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
	"slices"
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

// process is a Python worker process.
type process struct {
	cmd  *exec.Cmd
	tree *proctree.Tree
	// done closes once the process has exited and the manager knows it.
	done    chan struct{}
	baseURL string
	token   string
	// outputPath is the file with what the render under way has printed.
	outputPath string
}

func generateWorkerToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// ensureExtracted writes the worker package (and the slidercad SDK, if configured) to a
// private temp directory and returns it. The worker is started with that directory as its
// working directory: `python -m` puts the working directory first on sys.path, so it must
// hold nothing to import but these two trees. The worker's outputFile goes there too.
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

// startLocked replaces any running worker with a new one, and records why when it cannot.
func (m *Manager) startLocked(ctx context.Context, pythonPath string, libraries []LibrarySpec) error {
	m.stopLocked()

	libraries = slices.Clone(libraries)
	m.stateMu.Lock()
	m.pythonPath = pythonPath
	m.libraries = libraries
	m.lastErr = ""
	m.stateMu.Unlock()

	err := m.launchLocked(ctx, pythonPath, libraries)

	m.stateMu.Lock()
	if err != nil {
		m.lastErr = err.Error()
	}
	m.stateMu.Unlock()
	return err
}

// launchLocked starts a worker and waits until it is ready to answer requests.
func (m *Manager) launchLocked(ctx context.Context, pythonPath string, libraries []LibrarySpec) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	workDir, err := m.ensureExtracted()
	if err != nil {
		return err
	}
	token, err := generateWorkerToken()
	if err != nil {
		return err
	}

	outputPath := filepath.Join(workDir, outputFile)
	cmd := exec.Command(pythonPath, m.workerArgs(libraries, outputPath)...)
	cmd.Dir = workDir
	proctree.Configure(cmd)
	cmd.Env = append(os.Environ(), "SLIDERCAD_WORKER_TOKEN="+token)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start python (%s): %w", pythonPath, err)
	}
	proc := &process{
		cmd: cmd, tree: proctree.Attach(cmd.Process), done: make(chan struct{}), token: token, outputPath: outputPath,
	}

	ready := make(chan readiness, 1)
	var readers sync.WaitGroup
	readers.Go(func() { logStderr(stderr) })
	readers.Go(func() { watchStdout(stdout, ready) })

	// A single goroutine reaps the child once the pipe readers finish.
	go func() {
		readers.Wait()
		waitErr := cmd.Wait()
		proc.tree.Close()
		// Recorded before done closes: send waits on done and then expects the manager to
		// know the worker is gone.
		m.onProcessExited(proc, waitErr)
		close(proc.done)
	}()

	timer := time.NewTimer(workerStartupTimeout)
	defer timer.Stop()

	select {
	case r := <-ready:
		if r.err == nil {
			proc.baseURL = fmt.Sprintf("http://127.0.0.1:%d", r.port)
			if err := m.adopt(proc); err != nil {
				return err
			}
			log.Printf("Python worker started (%s) on %s", pythonPath, proc.baseURL)
			return nil
		}
		err = r.err
	case <-ctx.Done():
		err = ctx.Err()
	case <-timer.C:
		err = errors.New("timed out waiting for python worker startup (30s)")
	}
	proc.tree.Kill()
	<-proc.done
	return err
}

func (m *Manager) workerArgs(libraries []LibrarySpec, outputPath string) []string {
	args := []string{"-u", "-m", workerPackage, "--port", "0", "--output-file", outputPath}
	if m.sdkDir != "" {
		args = append(args, "--sdk-dir", m.sdkDir)
	}
	if len(libraries) > 0 {
		if b, err := json.Marshal(libraries); err == nil {
			args = append(args, "--libraries-json", string(b))
		}
	}
	return args
}

// adopt makes proc the worker that requests go to, unless it has exited already.
func (m *Manager) adopt(proc *process) error {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	select {
	case <-proc.done:
		return errors.New("python worker exited immediately after READY signal")
	default:
		m.running = proc
		return nil
	}
}

// readiness is the port a worker says it listens on, or why it never said.
type readiness struct {
	port int
	err  error
}

// watchStdout logs the worker's output and sends its "READY <port>" line to ready.
func watchStdout(stdout io.Reader, ready chan<- readiness) {
	signaled := false
	err := eachLine(stdout, func(line string) {
		line = strings.TrimSpace(line)
		portText, isReady := strings.CutPrefix(line, "READY ")
		if signaled || !isReady {
			if line != "" {
				log.Printf("[python:out] %s", formatLogSnippet(line))
			}
			return
		}
		signaled = true
		port, err := strconv.Atoi(strings.TrimSpace(portText))
		if err != nil {
			err = fmt.Errorf("invalid READY port %q: %w", portText, err)
		}
		ready <- readiness{port: port, err: err}
	})
	if signaled {
		return
	}
	if errors.Is(err, io.EOF) {
		err = errors.New("python worker exited before READY signal")
	}
	ready <- readiness{err: err}
}

func logStderr(stderr io.Reader) {
	_ = eachLine(stderr, func(line string) {
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			log.Printf("[python] %s", formatLogSnippet(line))
		}
	})
}

// eachLine passes every line of r to fn and returns the error that ended r, io.EOF included. It takes
// lines of any length: giving up on a long one would leave the worker stuck writing to a full pipe.
func eachLine(r io.Reader, fn func(line string)) error {
	br := bufio.NewReaderSize(r, 64*1024)
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			fn(line)
		}
		if err != nil {
			return err
		}
	}
}

func formatLogSnippet(line string) string {
	const maxLogBytes = 512
	if len(line) <= maxLogBytes {
		return line
	}
	return fmt.Sprintf("%s... (%d bytes)", line[:maxLogBytes], len(line))
}

// onProcessExited records that proc is gone, and what its last build printed before the next worker writes
// over that. One that built nothing, as when it failed to start, leaves what is known of the one before it. It
// is a crash when proc was the running worker: stopLocked and a failed start both let go of theirs first.
func (m *Manager) onProcessExited(proc *process, waitErr error) {
	var onCrash func(string)
	msg := "python worker exited unexpectedly"
	if waitErr != nil {
		msg = fmt.Sprintf("python worker exited unexpectedly: %v", waitErr)
	}

	output := readBuildOutput(proc.outputPath)

	m.stateMu.Lock()
	if output.buildID != "" {
		m.endedOutput = output
	}
	if m.running == proc {
		m.running = nil
		m.lastErr = msg
		onCrash = m.onUnexpectedExit
	}
	m.stateMu.Unlock()
	m.schemas.clear()

	if onCrash != nil {
		onCrash(msg)
	}
}

func (m *Manager) stopLocked() {
	m.stateMu.Lock()
	proc := m.running
	m.running = nil
	m.stateMu.Unlock()
	m.schemas.clear()

	if proc != nil {
		proc.tree.Kill()
		<-proc.done
	}
}
