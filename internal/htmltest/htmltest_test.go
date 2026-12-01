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
