package readme

import (
	"slices"
	"strings"
	"testing"
)

func render(t *testing.T, src string) string {
	t.Helper()
	out, err := Render([]byte(src), Options{
		Dir:      "gridfinity_bin",
		ImageURL: func(p string) string { return "/img?path=" + p },
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(out.HTML)
}

func assertHas(t *testing.T, html string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in:\n%s", want, html)
		}
	}
}

func assertLacks(t *testing.T, html string, unwanted ...string) {
	t.Helper()
	for _, bad := range unwanted {
		if strings.Contains(html, bad) {
			t.Errorf("unexpected %q in:\n%s", bad, html)
		}
	}
}

func TestRenderDropsRawHTMLAndUnsafeLinks(t *testing.T) {
	html := render(t, "<script>alert(1)</script>\n\n"+
		"[js](javascript:alert(1)) [http](http://example.com) [mail](mailto:a@b.c) [up](../../etc/passwd) "+
		"<http://example.com/auto> www.example.com a@b.c [proto](//example.com/x)")
	assertLacks(t, html, "<script", "javascript:", "mailto:", "etc/passwd", "<a ")
	assertHas(t, html, "js", "http", "mail", "up", "proto", "http://example.com/auto", "www.example.com", "a@b.c")
}

func TestRenderKeepsHTTPSLinks(t *testing.T) {
	html := render(t, "[Printables](https://www.printables.com/model/1) and https://slidercad.com")
	assertHas(t, html,
		`<a href="https://www.printables.com/model/1">Printables</a>`,
		`<a href="https://slidercad.com">https://slidercad.com</a>`)
	assertLacks(t, render(t, "[x](https://user:pw@example.com)"), "<a ")
}

func TestRenderPointsRelativeLinksIntoTheLibrary(t *testing.T) {
	html := render(t, "[src](gridfinity_bin.py) [base](../components/gridfinity_base/) [root](/library.json) [here](./#usage)")
	assertHas(t, html,
		`href="library:gridfinity_bin/gridfinity_bin.py"`,
		`href="library:components/gridfinity_base"`,
		`href="library:library.json"`,
		`href="library:gridfinity_bin"`)
}

func TestRenderPrefixesHeadingIDsAndTheirLinks(t *testing.T) {
	html := render(t, "# Parameters Reference (`Params`)\n\n## Usage\n\n## Usage\n\n[see](#usage) [ref](#parameters-reference-params)")
	assertHas(t, html,
		`id="readme-parameters-reference-params"`,
		`id="readme-usage"`, `id="readme-usage-1"`,
		`href="#readme-usage"`, `href="#readme-parameters-reference-params"`)
}

func TestRenderListsTheHeadingsUnderParameters(t *testing.T) {
	page, err := Render([]byte("# Bin\n\n### Intro\n\n## Parameters\n\n### Label *Holder*\n\n#### Detail\n\n"+
		"```\n### Code\n```\n\n### `wall_count`\n\n## Printing\n\n### Label Holder\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []Heading{
		{Text: "Label Holder", ID: "readme-label-holder"},
		{Text: "wall_count", ID: "readme-wall_count"},
	}
	if !slices.Equal(page.Parameters, want) {
		t.Errorf("Parameters = %+v, want %+v", page.Parameters, want)
	}
}

func TestRenderImages(t *testing.T) {
	html := render(t, "![photo](photo.png) ![remote](https://example.com/a.png) ![escape](../../x.png) "+
		"![js](javascript:x) ![dot](data:image/png;base64,AAAA)")
	assertHas(t, html,
		`<img src="/img?path=gridfinity_bin/photo.png" alt="photo">`,
		`<a href="https://example.com/a.png">remote</a>`,
		`escape`, `js`,
		`src="data:image/png;base64,AAAA"`)
	assertLacks(t, html, `src="https://`, "x.png", "javascript:")
}

func TestRenderKeepsMathAsWritten(t *testing.T) {
	html := render(t, `Pitch $0.8\,\text{mm}$ at $45^\circ$ for $grid_x$, costs $5 or $10, $<b>$.`)
	assertHas(t, html,
		`<code class="math">0.8\,\text{mm}</code>`,
		`<code class="math">45^\circ</code>`,
		`<code class="math">grid_x</code>`,
		`costs $5 or $10`,
		`<code class="math">&lt;b&gt;</code>`)
}

func TestRenderGFMTables(t *testing.T) {
	assertHas(t, render(t, "| a | b |\n| :- | -: |\n| 1 | 2 |"), "<table>", `<td style="text-align:right">2</td>`)
}

func TestRenderRefusesOversizeREADMEs(t *testing.T) {
	if _, err := Render(make([]byte, MaxSize+1), Options{}); err != ErrTooLarge {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestResolveLibraryPath(t *testing.T) {
	cases := []struct {
		dir, ref, want string
		ok             bool
	}{
		{"a", "b.py", "a/b.py", true},
		{"a", "../c/", "c", true},
		{"", "../x", "", false},
		{"a/b", "../../..", "", false},
		{"a", "/top.md", "top.md", true},
		{"a", "..", "", true},
	}
	for _, c := range cases {
		got, ok := ResolveLibraryPath(c.dir, c.ref)
		if got != c.want || ok != c.ok {
			t.Errorf("ResolveLibraryPath(%q, %q) = %q, %v; want %q, %v", c.dir, c.ref, got, ok, c.want, c.ok)
		}
	}
}
