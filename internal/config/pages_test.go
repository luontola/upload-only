package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadPagesExample(t *testing.T) {
	pages, err := LoadPages("../../config.example.json")
	require.NoError(t, err)

	page, ok := pages.Page("tdd")
	require.True(t, ok, "page tdd not found")
	assert.Equal(t, "Upload to TDD MOOC", page.Title, "title")
	require.Len(t, page.Fields, 2, "fields")
	assert.True(t, page.Fields[1].FolderName, "fields[1].FolderName")
	assert.True(t, page.Fields[1].Required, "fields[1].Required")
	assert.False(t, page.Unlisted, "page tdd is unlisted")

	unlisted, ok := pages.Page("private-7f3k9q2x")
	assert.True(t, ok, "the unlisted page was not found")
	assert.True(t, unlisted.Unlisted, "the unlisted page is listed")

	_, ok = pages.Page("nope")
	assert.False(t, ok, "unknown page was found")
}

func TestLoadPagesMissingFile(t *testing.T) {
	_, err := LoadPages("no-such-file.json")
	assert.ErrorContains(t, err, "no-such-file.json", "expected an error that names the file")
}

func TestParsePagesErrors(t *testing.T) {
	tests := []struct {
		name, json, expectedErr string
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
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.expectedErr)
		})
	}
}

func TestParsePagesSameFieldNameOnDifferentPages(t *testing.T) {
	_, err := ParsePages([]byte(`{"pages": [
		{"path": "a", "title": "A", "fields": [{"name": "x", "label": "X", "type": "text"}]},
		{"path": "b", "title": "B", "fields": [{"name": "x", "label": "X", "type": "textarea"}]}]}`))
	assert.NoError(t, err)
}

func TestListedPages(t *testing.T) {
	pages, err := ParsePages([]byte(`{"pages": [
		{"path": "a", "title": "A"},
		{"path": "b", "title": "B", "unlisted": true},
		{"path": "c", "title": "C", "unlisted": false}]}`))
	require.NoError(t, err)

	var actual []string
	for _, page := range pages.ListedPages() {
		actual = append(actual, page.Path)
	}
	assert.Equal(t, []string{"a", "c"}, actual, "listed pages")
	page, ok := pages.Page("b")
	assert.True(t, ok, "an unlisted page must still be found")
	assert.True(t, page.Unlisted, "page b is listed")
}

func TestListedPagesWhenAllAreUnlisted(t *testing.T) {
	pages, err := ParsePages([]byte(`{"pages": [{"path": "a", "title": "A", "unlisted": true}]}`))
	require.NoError(t, err)

	assert.Empty(t, pages.ListedPages(), "listed pages")
}
