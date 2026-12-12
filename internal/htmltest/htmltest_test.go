package htmltest

import (
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Ported from https://github.com/luontola/html-utils (src/html-testing2.test.ts)

type testCase struct {
	name, input, want string
}

func run(t *testing.T, tests []testCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Visualize(tt.input); got != tt.want {
				t.Errorf("Visualize(%q)\ngot  %q\nwant %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestEmptyInput(t *testing.T) {
	run(t, []testCase{
		{"empty", "", ""},
	})
}

func TestNormalizesWhitespace(t *testing.T) {
	run(t, []testCase{
		{"whitespace", " a\n\t\rb    c ", "a b c"},
	})
}

func TestReplacesHTMLTagsWithWhitespace(t *testing.T) {
	run(t, []testCase{
		{"paragraphs", "<p>one</p><p>two</p>", "one two"},
	})
}

func TestInlineElementsWillNotAddSpacingToText(t *testing.T) {
	run(t, []testCase{
		{"a", "x<a>y</a>z", "xyz"},
		{"all inline tags", "x<a><abbr><b><big><cite><code><em><i><small><span><strong><tt>y</tt></strong></span></small></i></em></code></cite></big></b></abbr></a>z", "xyz"},
		{"works with newlines between attributes", "x<a\nhref=\"\"\n>y</a>z", "xyz"},
	})
}

func TestHidesStyleElements(t *testing.T) {
	run(t, []testCase{
		{"style", `
            <style>
                p { color: red; }
            </style>`, ""},
		{"with type attribute", `
            <style type="text/css">
                p { color: red; }
            </style>`, ""},
	})
}

func TestHidesScriptElements(t *testing.T) {
	run(t, []testCase{
		{"script", `<script>foo()</script>`, ""},
	})
}

func TestHidesNoscriptElements(t *testing.T) {
	run(t, []testCase{
		{"noscript", `<noscript>foo</noscript>`, ""},
	})
}

func TestHidesTemplateElements(t *testing.T) {
	run(t, []testCase{
		{"template", `x<template><li>foo</li></template>z`, "xz"},
	})
}

func TestHidesComments(t *testing.T) {
	run(t, []testCase{
		{"comment", "<!-- foo -->", ""},
		{"comment between text", "foo<!-- 666 -->bar", "foobar"},
		{"matches until the end of comment, instead of the first > character", "<!-- > -->", ""},
		{"works with newlines in the comment", "<!--\n>\n-->", ""},
	})
}

func TestReplacesHTMLCharacterEntities(t *testing.T) {
	run(t, []testCase{
		{"nbsp", "1&nbsp;000", "1 000"},
		{"lt", "&lt;", "<"},
		{"gt", "&gt;", ">"},
		{"amp", "&amp;", "&"},
		{"quot", "&quot;", "\""},
		{"apos", "&apos;", "'"},
		{"numeric", "&#39;", "'"},
	})
}

func TestDataTestIconIsShownBeforeTheElement(t *testing.T) {
	run(t, []testCase{
		{"checkbox", `<input type="checkbox" data-test-icon="☑️" checked value="true">`, "☑️"},
		{"spacing, block elements", `x<div data-test-icon="🟢">y</div>z`, "x 🟢 y z"},
		{"spacing, inline elements", `x<span data-test-icon="🟢">y</span>z`, "x 🟢 yz"},
		{"works with newlines between attributes", "<div\ndata-test-icon=\"🟢\"\n></div>", "🟢"},
	})
}

func TestDataTestContentReplacesTheElementsContent(t *testing.T) {
	run(t, []testCase{
		{"textarea", `<textarea data-test-content="[foo]">foo</textarea>`, "[foo]"},
		{"spacing, block elements", `x<div data-test-content="🟢">y</div>z`, "x 🟢 z"},
		{"spacing, inline elements", `x<span data-test-content="🟢">y</span>z`, "x🟢z"},
		{"empty value hides the element content", `x<span data-test-content="">y</span>z`, "xz"},
	})
}

func TestDataTestIconAndDataTestContentCanCoexist(t *testing.T) {
	run(t, []testCase{
		{"spacing, block elements", `x<div data-test-icon="A" data-test-content="B">y</div>z`, "x A B z"},
		{"spacing, inline elements", `x<span data-test-icon="A" data-test-content="B">y</span>z`, "x A Bz"},
	})
}

func TestWorksForFullDocuments(t *testing.T) {
	run(t, []testCase{
		{"document", `<!DOCTYPE html><html><head><title>Title</title><style>p {}</style></head><body><p>Body</p></body></html>`, "Title Body"},
	})
}

func TestWorksForNodes(t *testing.T) {
	p := &html.Node{Type: html.ElementNode, Data: "p", DataAtom: atom.P}
	p.AppendChild(&html.Node{Type: html.TextNode, Data: "foo"})
	if got := VisualizeNode(p); got != "foo" {
		t.Errorf("got %q, want %q", got, "foo")
	}

	p.Attr = append(p.Attr, html.Attribute{Key: "data-test-icon", Val: "🟢"})
	if got := VisualizeNode(p); got != "🟢 foo" {
		t.Errorf("uses the element's attributes: got %q, want %q", got, "🟢 foo")
	}
}

// Custom visualizations that are not in the original html-utils

func TestHeadingsArePrefixedWithHashes(t *testing.T) {
	run(t, []testCase{
		{"all levels", "<h1>a</h1><h2>b</h2><h3>c</h3><h4>d</h4><h5>e</h5><h6>f</h6>",
			"# a ## b ### c #### d ##### e ###### f"},
		{"spacing", "x<h2>y</h2>z", "x ## y z"},
		{"data-test-icon comes before the prefix", `<h1 data-test-icon="A">b</h1>`, "A # b"},
		{"data-test-content keeps the prefix", `<h1 data-test-content="C">b</h1>`, "# C"},
	})
}

func TestListItemsArePrefixedWithAsterisks(t *testing.T) {
	run(t, []testCase{
		{"unordered list", "<ul><li>a</li><li>b</li></ul>", "* a * b"},
		{"ordered list", "<ol><li>a</li><li>b</li></ol>", "* a * b"},
		{"nested list", "<ul><li>a<ul><li>b</li></ul></li></ul>", "* a * b"},
	})
}

func TestTextFieldsAreShownInBrackets(t *testing.T) {
	run(t, []testCase{
		{"empty", `<input type="text">`, "[]"},
		{"with value", `<input type="text" value="foo">`, "[foo]"},
		{"spacing", `x<input value="y">z`, "x [y] z"},
		{"value is trimmed and whitespace is normalized", "<input value=\"  foo \n bar  \">", "[foo bar]"},
		{"value with an entity", `<input value="a&amp;b">`, "[a&b]"},
		{"no type is a text field", `<input value="foo">`, "[foo]"},
		{"unknown type is a text field", `<input type="foo" value="foo">`, "[foo]"},
		{"type is case-insensitive", `<input type="TEXT" value="foo">`, "[foo]"},
		{"search", `<input type="search" value="foo">`, "[foo]"},
		{"email", `<input type="email" value="foo@example.com">`, "[foo@example.com]"},
		{"url", `<input type="url" value="https://example.com">`, "[https://example.com]"},
		{"tel", `<input type="tel" value="123">`, "[123]"},
		{"number", `<input type="number" value="123">`, "[123]"},
		{"empty password", `<input type="password">`, "[]"},
		{"password hides the value", `<input type="password" value="secret">`, "[***]"},
		{"hidden is not shown", `<input type="hidden" value="foo">`, ""},
		{"checkbox is not a text field", `<input type="checkbox" value="foo">`, ""},
		{"file is not a text field", `<input type="file">`, ""},
		{"submit is not a text field", `<input type="submit" value="Send">`, ""},
		{"data-test-icon comes before the brackets", `<input data-test-icon="A" value="b">`, "A [b]"},
		{"data-test-content replaces the brackets", `<input data-test-content="C" value="b">`, "C"},
	})
}

func TestTextAreasAreShownInBrackets(t *testing.T) {
	run(t, []testCase{
		{"empty", `<textarea></textarea>`, "[]"},
		{"with text", `<textarea>foo</textarea>`, "[foo]"},
		{"spacing", `x<textarea>y</textarea>z`, "x [y] z"},
		{"text is trimmed and whitespace is normalized", "<textarea>\n  foo\n\n  bar  \n</textarea>", "[foo bar]"},
		{"text is not parsed as HTML", `<textarea><b>foo</b></textarea>`, "[<b>foo</b>]"},
		{"data-test-icon comes before the brackets", `<textarea data-test-icon="A">b</textarea>`, "A [b]"},
		{"data-test-content replaces the brackets", `<textarea data-test-content="C">b</textarea>`, "C"},
	})
}

func TestHidesElementsWithHiddenAttribute(t *testing.T) {
	run(t, []testCase{
		{"hidden block element", `x<div hidden>y</div>z`, "xz"},
		{"hidden with a value", `x<span hidden="until-found">y</span>z`, "xz"},
		{"not hidden", `x<div>y</div>z`, "x y z"},
		{"data-test-icon of a hidden element is not shown", `<div hidden data-test-icon="A">y</div>`, ""},
	})
}
