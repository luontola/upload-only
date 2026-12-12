// Package htmltest makes HTML easy to check in tests: Visualize turns HTML into the text
// that a user sees, so a test can compare a whole page with one equality check.
//
// Ported from https://github.com/luontola/html-utils (src/html-testing2.ts)
package htmltest

import (
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Visualize parses an HTML document or fragment and returns its visible text.
// Block elements are replaced with whitespace, and whitespace is normalized.
//
// Elements with the hidden attribute are not shown, nor the content of <template> elements.
// Headings are prefixed with "# ", "## " etc. and list items with "* ".
// Text fields and text areas are shown as "[value]" ("[***]" for a password).
//
// To show something that has no text (e.g. a checkbox), give the element a
// data-test-icon attribute: its value is shown before the element's content.
// A data-test-content attribute replaces the element's content.
func Visualize(s string) string {
	if s == "" {
		return ""
	}
	// Like the original, parse everything into <body>, so <title> etc. are visible too.
	doc, err := html.Parse(strings.NewReader("<body>" + s))
	if err != nil {
		panic(err) // html.Parse fails only on read errors, and a strings.Reader has none
	}
	return VisualizeNode(doc)
}

// VisualizeNode is like Visualize, but for an already parsed node.
func VisualizeNode(n *html.Node) string {
	var sb strings.Builder
	visit(&sb, n)
	return NormalizeWhitespace(sb.String())
}

var hiddenTags = set("style", "script", "noscript", "template")
var inlineTags = set("a", "abbr", "b", "big", "cite", "code", "em", "i", "small", "span", "strong", "tt")

func set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, item := range items {
		m[item] = true
	}
	return m
}

func visit(sb *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.DocumentNode:
		visitChildren(sb, n)

	case html.TextNode:
		sb.WriteString(n.Data)

	case html.ElementNode:
		if hiddenTags[n.Data] {
			return
		}
		if _, hidden := attr(n, "hidden"); hidden {
			return
		}

		// custom visualization using data-test-icon attribute
		if testIcon, _ := attr(n, "data-test-icon"); testIcon != "" {
			sb.WriteString(" " + testIcon + " ")
		}

		isBlock := !inlineTags[n.Data]
		if isBlock {
			sb.WriteString(" ")
		}

		sb.WriteString(prefix(n))

		// custom visualization using data-test-content attribute
		if testContent, ok := attr(n, "data-test-content"); ok {
			sb.WriteString(testContent)
		} else if value, ok := textFieldValue(n); ok {
			sb.WriteString("[" + NormalizeWhitespace(value) + "]")
		} else {
			visitChildren(sb, n)
		}

		if isBlock {
			sb.WriteString(" ")
		}
	}
}

// prefix returns a Markdown-like marker for headings and list items.
func prefix(n *html.Node) string {
	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return strings.Repeat("#", int(n.Data[1]-'0')) + " "
	case "li":
		return "* "
	}
	return ""
}

// notTextInputs are the input types that are not text fields. Browsers use
// a text field for every other type, also for unknown types.
var notTextInputs = set("hidden", "checkbox", "radio", "file", "submit", "image", "reset", "button",
	"color", "date", "datetime-local", "month", "time", "week", "range")

// textFieldValue returns the value of a text field or a text area,
// or false if the node is not one of them.
func textFieldValue(n *html.Node) (string, bool) {
	switch n.Data {
	case "textarea":
		var sb strings.Builder
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.TextNode {
				sb.WriteString(child.Data)
			}
		}
		return sb.String(), true
	case "input":
		inputType, _ := attr(n, "type")
		inputType = strings.ToLower(strings.TrimSpace(inputType))
		value, _ := attr(n, "value")
		if inputType == "password" && value != "" {
			return "***", true
		}
		if notTextInputs[inputType] {
			return "", false
		}
		return value, true
	}
	return "", false
}

func visitChildren(sb *strings.Builder, n *html.Node) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		visit(sb, child)
	}
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// NormalizeWhitespace replaces every run of whitespace with one space, and trims both ends.
func NormalizeWhitespace(s string) string {
	return strings.Join(strings.FieldsFunc(s, isJSWhitespace), " ")
}

// isJSWhitespace matches the same characters as \s in JavaScript regular expressions.
// It includes non-breaking spaces, so "1&nbsp;000" becomes "1 000".
func isJSWhitespace(r rune) bool {
	return unicode.IsSpace(r) || r == '\uFEFF'
}
