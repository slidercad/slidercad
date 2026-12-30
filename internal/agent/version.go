package agent

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/slidercad/slidercad/internal/proctree"
)

const (
	// versionTimeout is how long an agent may take to say its version. All are asked at once.
	versionTimeout = 3 * time.Second
	// versionOutputLimit is how much of what it prints is kept, and maxVersionLength how much is shown.
	versionOutputLimit = 4 << 10
	maxVersionLength   = 80
)

// probeVersions asks each agent for its version, and leaves it out for those that do not say.
func probeVersions(ctx context.Context, agents []installed, folders []string) {
	var probes sync.WaitGroup
	for i := range agents {
		probes.Go(func() { agents[i].version = probeAgentVersion(ctx, agents[i].path, folders) })
	}
	probes.Wait()
}

// probeAgentVersion returns the version an agent's program prints, or "" when it prints none in time.
func probeAgentVersion(ctx context.Context, path string, folders []string) string {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := quietCommand(ctx, path, []string{"--version"})
	cmd.Env = environment(os.Environ(), folders)
	// Something it left running may hold the output open.
	cmd.WaitDelay = 500 * time.Millisecond
	output := &headBuffer{}
	cmd.Stdout = output
	err := cmd.Start()
	if err == nil {
		tree := proctree.Attach(cmd.Process)
		err = cmd.Wait()
		tree.Close()
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		log.Printf("Could not read the version of %s: %v", path, err)
		return ""
	}
	return parseVersion(output.String())
}

// headBuffer keeps the start of what is written to it.
type headBuffer struct{ strings.Builder }

func (b *headBuffer) Write(data []byte) (int, error) {
	b.Builder.Write(data[:min(len(data), versionOutputLimit-b.Len())])
	return len(data), nil
}

// escapeSequence matches what sets colours and the like in a terminal.
var escapeSequence = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

// parseVersion returns the first line with a number in it, as agents print their name and tips too.
func parseVersion(output string) string {
	for line := range strings.Lines(escapeSequence.ReplaceAllString(output, "")) {
		line = strings.ToValidUTF8(strings.TrimSpace(line), "")
		line = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, line)
		if !strings.ContainsFunc(line, unicode.IsDigit) {
			continue
		}
		if runes := []rune(line); len(runes) > maxVersionLength {
			line = strings.TrimSpace(string(runes[:maxVersionLength-1])) + "…"
		}
		return line
	}
	return ""
}
