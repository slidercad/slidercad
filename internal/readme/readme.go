// Package readme renders a library's or model's README.md as HTML that is safe
// to put in the page. Raw HTML is dropped and every link and image is checked:
//
//   - an https link stays as it is, and the frontend opens it in the browser;
//   - a heading link becomes #readme-<slug>, matching the heading IDs, which
//     carry the same prefix so they cannot clash with the app's own IDs;
//   - a relative link becomes library:<path>, the slash path of the file or
//     folder from the library root, which the frontend resolves to a model or
//     a file;
//   - any other link (http, mailto, one leaving the library) keeps only its
//     text.
//
// A relative image loads through Options.ImageURL; an https image becomes a
// link to it, because the app fetches nothing from the internet on its own.
package readme

import (
	"bytes"
	"errors"
	"net/url"
	"path"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// FileName is the README a library or model folder may hold.
const FileName = "README.md"

// MaxSize is the largest README rendered; anything bigger is not documentation.
const MaxSize = 1 << 20

// ErrTooLarge reports a README over MaxSize.
var ErrTooLarge = errors.New("README.md is larger than 1 MiB")

// LibraryLinkPrefix starts a link to a file or folder in the same library.
const LibraryLinkPrefix = "library:"

const headingIDPrefix = "readme-"

// Options places the README in its library.
type Options struct {
	// Dir is the README's folder as a slash path from the library root; "" is the root.
	Dir string
	// ImageURL returns the URL that serves the library file at a slash path from the root.
	ImageURL func(libraryPath string) string
}

// Page is a rendered README.
type Page struct {
	HTML []byte
	// Parameters are the headings that each explain a parameter; see parameterHeadings.
	Parameters []Heading
}

// Render converts README source to HTML.
func Render(src []byte, opts Options) (*Page, error) {
	if len(src) > MaxSize {
		return nil, ErrTooLarge
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
			parser.WithInlineParsers(util.Prioritized(mathParser{}, 150)),
			parser.WithASTTransformers(util.Prioritized(&linkTransformer{opts: opts}, 100)),
		),
		goldmark.WithRendererOptions(
			renderer.WithNodeRenderers(util.Prioritized(mathRenderer{}, 500)),
		),
	)
	ctx := parser.NewContext(parser.WithIDs(&headingIDs{seen: map[string]bool{}}))
	doc := md.Parser().Parse(text.NewReader(src), parser.WithContext(ctx))
	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, src, doc); err != nil {
		return nil, err
	}
	return &Page{HTML: buf.Bytes(), Parameters: parameterHeadings(doc, src)}, nil
}

// ResolveLibraryPath joins a relative link to the README's folder, giving a
// slash path from the library root, or false when it leaves the library.
// A leading "/" means the library root, as it means the repository root on GitHub.
func ResolveLibraryPath(dir, ref string) (string, bool) {
	var joined string
	if strings.HasPrefix(ref, "/") {
		joined = path.Clean(strings.TrimLeft(ref, "/"))
	} else {
		joined = path.Clean(path.Join(dir, ref))
	}
	if joined == ".." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") {
		return "", false
	}
	if joined == "." {
		return "", true
	}
	return joined, true
}

type linkTransformer struct {
	opts Options
}

func (t *linkTransformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	// Collected first: replacing nodes while walking would skip their siblings.
	var links []*ast.Link
	var images []*ast.Image
	var autoLinks []*ast.AutoLink
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			links = append(links, node)
		case *ast.Image:
			images = append(images, node)
		case *ast.AutoLink:
			autoLinks = append(autoLinks, node)
		}
		return ast.WalkContinue, nil
	})
	for _, link := range links {
		if dest, ok := t.linkDestination(string(link.Destination)); ok {
			link.Destination = []byte(dest)
		} else {
			unwrap(link)
		}
	}
	for _, image := range images {
		t.placeImage(image)
	}
	for _, autoLink := range autoLinks {
		if autoLink.AutoLinkType != ast.AutoLinkURL || !IsHTTPS(string(autoLink.URL(source))) {
			label := ast.NewString(autoLink.Label(source))
			autoLink.Parent().ReplaceChild(autoLink.Parent(), autoLink, label)
		}
	}
}

// linkDestination rewrites a link's destination, or reports false when the link should keep only its text.
func (t *linkTransformer) linkDestination(dest string) (string, bool) {
	if strings.HasPrefix(dest, "#") {
		return "#" + headingIDPrefix + strings.ToLower(dest[1:]), len(dest) > 1
	}
	u, err := url.Parse(dest)
	if err != nil {
		return "", false
	}
	if u.Scheme != "" || u.Host != "" {
		return dest, IsHTTPS(dest)
	}
	rel, ok := ResolveLibraryPath(t.opts.Dir, u.Path)
	if !ok || u.Path == "" {
		return "", false
	}
	return LibraryLinkPrefix + rel, true
}

func (t *linkTransformer) placeImage(image *ast.Image) {
	dest := string(image.Destination)
	if strings.HasPrefix(dest, "data:") {
		return // goldmark keeps only PNG, GIF, JPEG and WebP data, which the page's CSP allows
	}
	if IsHTTPS(dest) {
		link := ast.NewLink()
		link.Destination = image.Destination
		moveChildren(image, link)
		image.Parent().ReplaceChild(image.Parent(), image, link)
		return
	}
	u, err := url.Parse(dest)
	if err == nil && u.Scheme == "" && u.Host == "" && u.Path != "" && t.opts.ImageURL != nil {
		if rel, ok := ResolveLibraryPath(t.opts.Dir, u.Path); ok && rel != "" {
			image.Destination = []byte(t.opts.ImageURL(rel))
			return
		}
	}
	unwrap(image)
}

// IsHTTPS reports whether raw is an https link with a host and no credentials: the only links SliderCAD opens.
func IsHTTPS(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// unwrap replaces a node with its children, keeping a link's or image's text.
func unwrap(n ast.Node) {
	parent := n.Parent()
	for child := n.FirstChild(); child != nil; {
		next := child.NextSibling()
		parent.InsertBefore(parent, n, child)
		child = next
	}
	parent.RemoveChild(parent, n)
}

func moveChildren(from, to ast.Node) {
	for child := from.FirstChild(); child != nil; {
		next := child.NextSibling()
		to.AppendChild(to, child)
		child = next
	}
}
