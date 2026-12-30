package diagnostics

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRedactor(t *testing.T) {
	tests := []struct {
		name     string
		homes    []string
		foldCase bool
		in, want string
	}{
		{"path below home", []string{"/home/luke"}, false, "open /home/luke/models/a.py", "open ~/models/a.py"},
		{"home itself", []string{"/home/luke"}, false, "HOME=/home/luke", "HOME=~"},
		{"another user", []string{"/home/luke"}, false, "/home/lukewarm /home/luke2 /home/luke-old /home/luke_x", "/home/lukewarm /home/luke2 /home/luke-old /home/luke_x"},
		{"a folder with a suffix", []string{"/home/luke"}, false, "/home/luke.bak/a", "/home/luke.bak/a"},
		{"punctuation after", []string{"/home/luke"}, false, `in /home/luke. ('/home/luke') "/home/luke": /home/luke, (/home/luke)`, `in ~. ('~') "~": ~, (~)`},
		{"twice and skipped", []string{"/home/luke"}, false, "/home/lukex:/home/luke:/home/luke", "/home/lukex:~:~"},
		{"file URL", []string{"/home/luke"}, false, "file:///home/luke/a", "file://~/a"},
		{"case matters", []string{"/home/luke"}, false, "/home/Luke", "/home/Luke"},
		{"linked home", []string{"/home/luke", "/var/home/luke"}, false, "/var/home/luke/a and /home/luke/b", "~/a and ~/b"},
		{"spaces and non-ASCII", []string{"/home/José Núñez"}, false,
			`/home/José Núñez/a file:///home/Jos%C3%A9%20N%C3%BA%C3%B1ez/b "/home/Jos\u00e9 N\u00fa\u00f1ez/c"`,
			`~/a file://~/b "~/c"`},
		{"root home is left alone", []string{"/"}, false, "/usr/bin/python3", "/usr/bin/python3"},
		{"drive root is left alone", []string{`C:\`}, true, `C:\Python\python.exe`, `C:\Python\python.exe`},

		{"backslashes", []string{`C:\Users\x`}, true, `C:\Users\x\models`, `~\models`},
		{"doubled backslashes", []string{`C:\Users\x`}, true, `{"path":"C:\\Users\\x\\models"}`, `{"path":"~\\models"}`},
		{"quadrupled backslashes", []string{`C:\Users\x`}, true, `'C:\\\\Users\\\\x'`, `'~'`},
		{"forward slashes", []string{`C:\Users\x`}, true, `C:/Users/x/a.py`, `~/a.py`},
		{"Windows file URL", []string{`C:\Users\x`}, true, `file:///C:/Users/x/a`, `file:///~/a`},
		{"encoded drive colon", []string{`C:\Users\x`}, true, `file:///c%3A/Users/x/a`, `file:///~/a`},
		{"any case", []string{`C:\Users\Luke`}, true, `c:\users\LUKE\a`, `~\a`},
		{"other Windows user", []string{`C:\Users\x`}, true, `C:\Users\xavier\a`, `C:\Users\xavier\a`},
		{"short form", []string{`C:\Users\Luke Covalt`, `C:\Users\LUKECO~1`}, true,
			`C:\Users\LUKECO~1\AppData\Local\Temp\x and C:\Users\Luke Covalt`, `~\AppData\Local\Temp\x and ~`},
		{"network share", []string{`\\server\homes\x`}, true, `\\server\homes\x\a \\\\server\\homes\\x`, `~\a ~`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := newRedactor(tc.homes, tc.foldCase)(tc.in); got != tc.want {
				t.Errorf("redact(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestHomeSpellingsFollowLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a symlink")
	}
	base := t.TempDir()
	real, link := filepath.Join(base, "real"), filepath.Join(base, "link")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	homes := homeSpellings()
	if !slices.Contains(homes, link) || !slices.Contains(homes, resolved) {
		t.Fatalf("homeSpellings = %v", homes)
	}
	if got := RedactHome(link + "/bin/codex and " + resolved + "/bin/claude"); got != "~/bin/codex and ~/bin/claude" {
		t.Errorf("RedactHome gave %q", got)
	}
	report := (*Diagnostics)(nil).Report([]Field{{"Python", link + "/venv"}}, resolved+"/models")
	if !strings.Contains(report, "Python: ~/venv\n") || !strings.Contains(report, "~/models\n") {
		t.Fatalf("report = %s", report)
	}
}
