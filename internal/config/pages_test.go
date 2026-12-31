package config

import (
	"slices"
	"strings"
	"testing"
)

func TestLoadPagesExample(t *testing.T) {
	pages, err := LoadPages("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}

	page, ok := pages.Page("tdd")
	if !ok {
		t.Fatal("page tdd not found")
	}
	if page.Title != "Upload to TDD MOOC" {
		t.Errorf("title: got %q", page.Title)
	}
	if len(page.Fields) != 2 || !page.Fields[1].FolderName || !page.Fields[1].Required {
		t.Errorf("fields: got %+v", page.Fields)
	}
	if page.Unlisted {
		t.Error("page tdd is unlisted")
	}
	if page, ok := pages.Page("private-7f3k9q2x"); !ok || !page.Unlisted {
		t.Errorf("the unlisted page: got %+v, %v", page, ok)
	}
	if _, ok := pages.Page("nope"); ok {
		t.Error("unknown page was found")
	}
}

func TestLoadPagesMissingFile(t *testing.T) {
	_, err := LoadPages("no-such-file.json")
	if err == nil || !strings.Contains(err.Error(), "no-such-file.json") {
		t.Errorf("got %v, want an error that names the file", err)
	}
}

func TestParsePagesErrors(t *testing.T) {
	tests := []struct {
		name, json, wantErr string
	}{
		{"invalid JSON", `{`, "parse JSON"},
		{"unknown key", `{"pages": [{"path": "a", "title": "A", "fieldz": []}]}`, `unknown field "fieldz"`},
		{"trailing data", `{"pages": [{"path": "a", "title": "A"}]} {}`, "unexpected data"},
		{"no pages", `{"pages": []}`, "no pages"},
		{"empty path", `{"pages": [{"path": "", "title": "A"}]}`, `path "" must match`},
		{"upper case path", `{"pages": [{"path": "Me", "title": "A"}]}`, `path "Me" must match`},
		{"path with slash", `{"pages": [{"path": "a/b", "title": "A"}]}`, `path "a/b" must match`},
		{"path with dots", `{"pages": [{"path": "..", "title": "A"}]}`, `path ".." must match`},
		{"reserved path api", `{"pages": [{"path": "api", "title": "A"}]}`, `path "api" is reserved`},
		{"reserved path assets", `{"pages": [{"path": "assets", "title": "A"}]}`, `path "assets" is reserved`},
		{"duplicate path", `{"pages": [{"path": "a", "title": "A"}, {"path": "a", "title": "B"}]}`, `path "a" is used more than once`},
		{"missing title", `{"pages": [{"path": "a"}]}`, `page "a": title is missing`},
		{"invalid field name", `{"pages": [{"path": "a", "title": "A", "fields": [
			{"name": "x y", "label": "X", "type": "text"}]}]}`, `page "a": fields[0]: name "x y" must match`},
		{"duplicate field name", `{"pages": [{"path": "a", "title": "A", "fields": [
			{"name": "x", "label": "X", "type": "text"},
			{"name": "x", "label": "X2", "type": "text"}]}]}`, `field "x": name is used more than once`},
		{"missing label", `{"pages": [{"path": "a", "title": "A", "fields": [
			{"name": "x", "type": "text"}]}]}`, `field "x": label is missing`},
		{"unknown type", `{"pages": [{"path": "a", "title": "A", "fields": [
			{"name": "x", "label": "X", "type": "email"}]}]}`, `field "x": unknown type "email"`},
		{"missing type", `{"pages": [{"path": "a", "title": "A", "fields": [
			{"name": "x", "label": "X"}]}]}`, `field "x": unknown type ""`},
		{"two folderName fields", `{"pages": [{"path": "a", "title": "A", "fields": [
			{"name": "x", "label": "X", "type": "text", "folderName": true},
			{"name": "y", "label": "Y", "type": "text", "folderName": true}]}]}`, "more than one field has folderName"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParsePages([]byte(tt.json))
			if err == nil {
				t.Fatalf("got no error, want %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("got error %q, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestParsePagesSameFieldNameOnDifferentPages(t *testing.T) {
	_, err := ParsePages([]byte(`{"pages": [
		{"path": "a", "title": "A", "fields": [{"name": "x", "label": "X", "type": "text"}]},
		{"path": "b", "title": "B", "fields": [{"name": "x", "label": "X", "type": "textarea"}]}]}`))
	if err != nil {
		t.Error(err)
	}
}

func TestListedPages(t *testing.T) {
	pages, err := ParsePages([]byte(`{"pages": [
		{"path": "a", "title": "A"},
		{"path": "b", "title": "B", "unlisted": true},
		{"path": "c", "title": "C", "unlisted": false}]}`))
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, page := range pages.ListedPages() {
		got = append(got, page.Path)
	}
	if want := []string{"a", "c"}; !slices.Equal(got, want) {
		t.Errorf("listed pages: got %v, want %v", got, want)
	}
	if page, ok := pages.Page("b"); !ok || !page.Unlisted {
		t.Errorf("an unlisted page must still be found: got %+v, %v", page, ok)
	}
}

func TestListedPagesWhenAllAreUnlisted(t *testing.T) {
	pages, err := ParsePages([]byte(`{"pages": [{"path": "a", "title": "A", "unlisted": true}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if got := pages.ListedPages(); len(got) != 0 {
		t.Errorf("listed pages: got %+v, want none", got)
	}
}
