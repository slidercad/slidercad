package diagnostics

import (
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The most the report holds of each part, which keeps the whole well under 1 MiB.
const (
	maxSettingsBytes = 64 << 10
	maxCrashBytes    = 128 << 10
	maxLogBytes      = 256 << 10
	// maxCrashFileRead bounds how much of a dump of every goroutine is read.
	maxCrashFileRead = 1 << 20
)

// Field is one line of the report's header.
type Field struct {
	Name, Value string
}

// Report builds the text a user shares with a bug report: header, settings, the crash before this
// run with its log or else the run before's, and this run's log. The home folder shows as "~".
func (d *Diagnostics) Report(header []Field, settings string) string {
	redact := newRedactor(homeSpellings(), runtime.GOOS == "windows" || runtime.GOOS == "darwin")
	return d.report(header, settings, redact)
}

// report redacts each part before it is cut, so that a cut never leaves part of the home folder.
func (d *Diagnostics) report(header []Field, settings string, redact func(string) string) string {
	var b strings.Builder
	b.WriteString("SliderCAD diagnostics\n\n")
	for _, field := range header {
		b.WriteString(redact(field.Name+": "+field.Value) + "\n")
	}
	section := func(title, body string) {
		if body == "" {
			body = "(empty)"
		}
		b.WriteString("\n===== " + title + " =====\n" + body)
		if !strings.HasSuffix(body, "\n") {
			b.WriteString("\n")
		}
	}
	clean := func(text string) string { return redact(strings.ToValidUTF8(text, "\uFFFD")) }

	section("Settings (config.json)", keepStart(clean(settings), maxSettingsBytes))
	if d == nil || d.dir == "" {
		section("Log", "No log is being saved.")
		return b.String()
	}
	logOf := func(title, stem string) {
		text := readHead(filePath(d.dir, stem, oldLogSuffix), 2*maxLogPartBytes) +
			readHead(filePath(d.dir, stem, logSuffix), 2*maxLogPartBytes)
		section(title, keepEnd(clean(text), maxLogBytes))
	}

	if d.previous != nil {
		crash := readHead(filePath(d.dir, d.previous.stem, crashedSuffix), maxCrashFileRead)
		// The reason comes first in a crash dump, so its start is what is kept.
		section("Previous crash ("+d.previous.time.Format(time.RFC1123Z)+")", keepStart(clean(crash), maxCrashBytes))
		logOf("Log of the run that crashed", d.previous.stem)
	}
	logOf("Log of this run", d.stem)
	if d.previous == nil {
		if stem, ok := d.runBefore(); ok {
			title := "Log of the previous run"
			if stem == d.killed {
				title += ", which stopped without quitting"
			}
			logOf(title, stem)
		}
	}
	return b.String()
}

// runBefore is the latest run that started before this one and left a log.
func (d *Diagnostics) runBefore() (string, bool) {
	for _, stem := range slices.Backward(runs(d.dir)) {
		if stem >= d.stem {
			continue
		}
		if _, err := os.Stat(filePath(d.dir, stem, logSuffix)); err == nil {
			return stem, true
		}
	}
	return "", false
}

// readHead returns up to limit bytes from the start of a file, or nothing when it cannot be read.
func readHead(path string, limit int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, limit))
	return string(data)
}

// keepStart cuts text to about limit bytes from its start, at the end of a line.
func keepStart(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	end := strings.LastIndexByte(text[:limit], '\n') + 1
	if end == 0 {
		for end = limit; !utf8.RuneStart(text[end]); end-- {
		}
	}
	return text[:end] + "\n(the rest is left out)\n"
}

// keepEnd cuts text to about limit bytes from its end, at the start of a line.
func keepEnd(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	start := len(text) - limit
	if text[start-1] != '\n' {
		if i := strings.IndexByte(text[start:], '\n'); i >= 0 && start+i+1 < len(text) {
			start += i + 1
		} else {
			for start < len(text) && !utf8.RuneStart(text[start]) {
				start++
			}
		}
	}
	return "(earlier lines are left out)\n" + text[start:]
}
