package worker

import (
	"bytes"
	"io"
	"os"
	"strings"
)

// outputFile is where the worker keeps what the render under way has printed, in its working directory.
// See RenderOutput in slidercad_worker/build_output.py, which writes it and says why it is a file.
const outputFile = "build-output"

// maxOutputBytes is more than the worker writes: it keeps 16,000 characters of each of the few calls
// that a render makes to the model.
const maxOutputBytes = 256 << 10

// buildOutput is what a build printed, with the ID that the page gave the build.
type buildOutput struct {
	buildID string
	text    string
}

// readBuildOutput reads the worker's output file. It is empty when there is none to read.
func readBuildOutput(path string) buildOutput {
	f, err := os.Open(path)
	if err != nil {
		return buildOutput{}
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxOutputBytes))
	if err != nil {
		return buildOutput{}
	}
	buildID, text, ok := bytes.Cut(raw, []byte("\n"))
	if !ok {
		return buildOutput{}
	}
	// The worker may have begun another build while this was read. An ID that is still there was there all along.
	now := make([]byte, len(buildID)+1)
	if _, err := f.ReadAt(now, 0); err != nil || !bytes.Equal(now, raw[:len(now)]) {
		return buildOutput{}
	}
	// A character that is only half written is there the next time.
	return buildOutput{buildID: string(buildID), text: strings.ToValidUTF8(string(text), "")}
}

// BuildOutput returns what the build that the page calls buildID has printed so far, and "" when that is
// nothing or the worker has gone on to another build. It asks nothing of the worker, which a build may keep
// from answering, and still knows the last output of a worker that was stopped or that crashed.
func (m *Manager) BuildOutput(buildID string) string {
	if buildID == "" {
		return ""
	}
	m.stateMu.RLock()
	proc := m.running
	m.stateMu.RUnlock()
	// The running worker comes first: it may be on the second half of a build whose first half ended with
	// the worker before it.
	if proc != nil {
		if output := readBuildOutput(proc.outputPath); output.buildID == buildID {
			return output.text
		}
	}
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	if m.endedOutput.buildID == buildID {
		return m.endedOutput.text
	}
	return ""
}
