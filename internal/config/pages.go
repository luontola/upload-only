package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
)

// Pages is the page config. It defines the upload pages and their form fields.
type Pages struct {
	Pages []Page `json:"pages"`
}

type Page struct {
	Path   string  `json:"path"`
	Title  string  `json:"title"`
	Fields []Field `json:"fields"`
	// Unlisted pages are not shown on the home page, and search engines are asked not to index them.
	// It is not access control: anybody who knows the path can open the page.
	Unlisted bool `json:"unlisted"`
}

type Field struct {
	Name       string `json:"name"`
	Label      string `json:"label"`
	Type       string `json:"type"`
	Required   bool   `json:"required"`
	FolderName bool   `json:"folderName"`
}

const (
	FieldText     = "text"
	FieldTextarea = "textarea"
)

var (
	pathPattern      = regexp.MustCompile(`^[a-z0-9-]+$`)
	fieldNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	// reservedPaths are used by the app's own routes.
	reservedPaths = map[string]bool{"api": true, "assets": true}
)

// Page returns the page with the path, or false if there is no such page.
func (p *Pages) Page(path string) (*Page, bool) {
	for i := range p.Pages {
		if p.Pages[i].Path == path {
			return &p.Pages[i], true
		}
	}
	return nil, false
}

// ListedPages returns the pages that are shown on the home page.
func (p *Pages) ListedPages() []Page {
	var listed []Page
	for _, page := range p.Pages {
		if !page.Unlisted {
			listed = append(listed, page)
		}
	}
	return listed
}

func LoadPages(file string) (*Pages, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read page config: %w", err)
	}
	pages, err := ParsePages(data)
	if err != nil {
		return nil, fmt.Errorf("page config %s: %w", file, err)
	}
	return pages, nil
}

func ParsePages(data []byte) (*Pages, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var pages Pages
	if err := dec.Decode(&pages); err != nil {
		return nil, fmt.Errorf("parse JSON: %w", err)
	}
	if dec.More() {
		return nil, errors.New("parse JSON: unexpected data after the top-level object")
	}
	if err := pages.validate(); err != nil {
		return nil, err
	}
	return &pages, nil
}

func (p *Pages) validate() error {
	if len(p.Pages) == 0 {
		return errors.New("no pages")
	}
	paths := map[string]bool{}
	for i, page := range p.Pages {
		if !pathPattern.MatchString(page.Path) {
			return fmt.Errorf("pages[%d]: path %q must match %s", i, page.Path, pathPattern)
		}
		if reservedPaths[page.Path] {
			return fmt.Errorf("pages[%d]: path %q is reserved", i, page.Path)
		}
		if paths[page.Path] {
			return fmt.Errorf("pages[%d]: path %q is used more than once", i, page.Path)
		}
		paths[page.Path] = true
		if page.Title == "" {
			return fmt.Errorf("page %q: title is missing", page.Path)
		}
		if err := page.validateFields(); err != nil {
			return fmt.Errorf("page %q: %w", page.Path, err)
		}
	}
	return nil
}

func (page *Page) validateFields() error {
	names := map[string]bool{}
	folderNames := 0
	for i, f := range page.Fields {
		if !fieldNamePattern.MatchString(f.Name) {
			return fmt.Errorf("fields[%d]: name %q must match %s", i, f.Name, fieldNamePattern)
		}
		if names[f.Name] {
			return fmt.Errorf("field %q: name is used more than once", f.Name)
		}
		names[f.Name] = true
		if f.Label == "" {
			return fmt.Errorf("field %q: label is missing", f.Name)
		}
		if f.Type != FieldText && f.Type != FieldTextarea {
			return fmt.Errorf("field %q: unknown type %q (use %q or %q)", f.Name, f.Type, FieldText, FieldTextarea)
		}
		if f.FolderName {
			folderNames++
		}
	}
	if folderNames > 1 {
		return errors.New("more than one field has folderName")
	}
	return nil
}
