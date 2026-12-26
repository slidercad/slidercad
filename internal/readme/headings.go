package readme

import (
	"strings"

	"github.com/yuin/goldmark/ast"
)

// Heading is a heading of a rendered README.
//
//ts:export ReadmeHeading
type Heading struct {
	Text string `json:"text"`
	// ID is the heading's anchor in the HTML.
	ID string `json:"id"`
}

// parameterHeadings lists the ### headings under "## Parameters", where a model's README explains
// single parameters. The frontend links each one from the parameter it names.
func parameterHeadings(doc ast.Node, source []byte) []Heading {
	headings := []Heading{}
	inParameters := false
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok {
			continue
		}
		title := strings.TrimSpace(plainText(h, source))
		switch {
		case h.Level <= 2:
			inParameters = h.Level == 2 && strings.EqualFold(title, "Parameters")
		case h.Level == 3 && inParameters:
			if id, ok := h.AttributeString("id"); ok {
				if b, ok := id.([]byte); ok {
					headings = append(headings, Heading{Text: title, ID: string(b)})
				}
			}
		}
	}
	return headings
}

// plainText is a node's text without its formatting.
func plainText(n ast.Node, source []byte) string {
	var b strings.Builder
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		switch node := child.(type) {
		case *ast.Text:
			b.Write(node.Segment.Value(source))
		case *ast.String:
			b.Write(node.Value)
		default:
			b.WriteString(plainText(child, source))
		}
	}
	return b.String()
}
