package diagnostics

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// homeSpellings returns the ways the home folder is written: as set, with its links followed, and
// on Windows in the short 8.3 form that temporary paths use.
func homeSpellings() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	homes := []string{home}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		homes = append(homes, real)
		// Fedora's atomic desktops link /home to /var/home, and paths are written both ways.
		if rest, ok := strings.CutPrefix(real, "/var/home/"); ok {
			homes = append(homes, "/home/"+rest)
		}
	}
	for _, h := range slices.Clone(homes) {
		if short := shortPath(h); short != "" {
			homes = append(homes, short)
		}
	}
	return homes
}

// RedactHome writes the user's home folder in a text as "~".
func RedactHome(text string) string { return homeRedactor()(text) }

// homeRedactor returns the redactor for the home folder of the user SliderCAD runs as.
func homeRedactor() func(string) string {
	return newRedactor(homeSpellings(), runtime.GOOS == "windows" || runtime.GOOS == "darwin")
}

// newRedactor returns a function that writes each of the home folders in a text as "~". It finds
// them with either separator, doubled as JSON and Python write backslashes, or percent-encoded as in
// a file URL, and only as whole folder names: /home/luke is not part of /home/lukewarm.
func newRedactor(homes []string, foldCase bool) func(string) string {
	// The longest first, as one spelling can hold another.
	homes = slices.Clone(homes)
	slices.SortStableFunc(homes, func(a, b string) int { return len(b) - len(a) })
	var patterns []*regexp.Regexp
	for _, home := range slices.Compact(homes) {
		if pattern := homePattern(home, foldCase); pattern != nil {
			patterns = append(patterns, pattern)
		}
	}
	return func(text string) string {
		for _, pattern := range patterns {
			text = replaceHome(text, pattern)
		}
		return text
	}
}

func isSeparator(r rune) bool { return r == '/' || r == '\\' }

// homePattern matches the home folder, or is nil when it is a root, which would match every path.
func homePattern(home string, foldCase bool) *regexp.Regexp {
	names := strings.FieldsFunc(home, isSeparator)
	if len(names) == 0 || (len(names) == 1 && strings.HasSuffix(names[0], ":")) {
		return nil
	}
	var b strings.Builder
	if foldCase {
		b.WriteString("(?i)")
	}
	switch leading := len(home) - len(strings.TrimLeftFunc(home, isSeparator)); {
	case leading >= 2: // a network share
		b.WriteString(`[\\/]{2,}`)
	case leading == 1:
		// One only, so that file:///home/luke keeps the slashes of its scheme.
		b.WriteString(`[\\/]`)
	}
	for i, name := range names {
		if i > 0 {
			b.WriteString(`[\\/]+`)
		}
		b.WriteString("(?:" + strings.Join(nameSpellings(name), "|") + ")")
	}
	return regexp.MustCompile(b.String())
}

// nameSpellings returns patterns for one folder's name: itself, percent-encoded, and with the \u
// escapes of JSON written by Python.
func nameSpellings(name string) []string {
	spellings := []string{name}
	if escaped := url.PathEscape(name); escaped != name {
		spellings = append(spellings, escaped)
	}
	if drive, ok := strings.CutSuffix(name, ":"); ok {
		spellings = append(spellings, drive+"%3A")
	}
	var ascii strings.Builder
	for _, r := range name {
		switch {
		case r < utf8.RuneSelf:
			ascii.WriteRune(r)
		case r <= 0xFFFF:
			fmt.Fprintf(&ascii, `\u%04x`, r)
		default:
			r -= 0x10000
			fmt.Fprintf(&ascii, `\u%04x\u%04x`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
		}
	}
	if ascii.String() != name {
		spellings = append(spellings, ascii.String())
	}
	for i := range spellings {
		spellings[i] = regexp.QuoteMeta(spellings[i])
	}
	return spellings
}

func replaceHome(text string, pattern *regexp.Regexp) string {
	var b strings.Builder
	for {
		found := pattern.FindStringIndex(text)
		if found == nil {
			b.WriteString(text)
			return b.String()
		}
		start, end := found[0], found[1]
		if continuesName(text[end:]) {
			b.WriteString(text[:start+1])
			text = text[start+1:]
			continue
		}
		b.WriteString(text[:start] + "~")
		text = text[end:]
	}
}

// continuesName reports whether rest goes on with the folder name before it, as in "luke.bak" but
// not in a sentence that ends "in /home/luke.".
func continuesName(rest string) bool {
	r, size := utf8.DecodeRuneInString(rest)
	if r == '.' {
		r, _ = utf8.DecodeRuneInString(rest[size:])
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || strings.ContainsRune("_-@+#$~", r)
}
