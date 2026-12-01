// Package e2e has browser tests. They run in every browser whose WebDriver server is on PATH,
// or in the browsers listed in E2E_BROWSERS (for example "chrome,firefox").
package e2e

import (
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/webdriver"
	"github.com/luontola/upload-only/web"
)

func browsers(t *testing.T) []webdriver.Browser {
	t.Helper()
	wanted := os.Getenv("E2E_BROWSERS")
	var result []webdriver.Browser
	for _, b := range webdriver.Browsers {
		if wanted != "" {
			if slices.Contains(strings.Split(wanted, ","), b.Name) {
				if !b.Available() {
					t.Fatalf("%s is in E2E_BROWSERS, but %s is not on PATH", b.Name, b.Driver)
				}
				result = append(result, b)
			}
		} else if b.Available() {
			result = append(result, b)
		}
	}
	if len(result) == 0 {
		t.Skip("no WebDriver servers on PATH")
	}
	return result
}

// eachBrowser runs the test in each browser, with a fresh app server and browser session.
func eachBrowser(t *testing.T, test func(t *testing.T, s *webdriver.Session, baseURL string)) {
	for _, b := range browsers(t) {
		t.Run(b.Name, func(t *testing.T) {
			pages, err := config.LoadPages("../config.example.json")
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(web.NewHandler(web.Options{Pages: pages}))
			t.Cleanup(server.Close)

			driver, err := webdriver.Start(b)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(driver.Stop)

			session, err := driver.NewSession()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = session.Quit() })

			test(t, session, server.URL)
		})
	}
}

func TestSmoke(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, baseURL string) {
		if err := s.Navigate(baseURL + "/"); err != nil {
			t.Fatal(err)
		}

		title, err := s.Title()
		if err != nil {
			t.Fatal(err)
		}
		if title != "Upload Only" {
			t.Errorf("title: got %q, want %q", title, "Upload Only")
		}

		// app.js (an ES module that imports htmx) has run
		if err := s.WaitFor(`return document.documentElement.dataset.appReady === "true"`, 5*time.Second); err != nil {
			t.Error(err)
		}

		// simple.css is applied
		var accent string
		if err := s.ExecuteScript(`return getComputedStyle(document.documentElement).getPropertyValue("--accent").trim()`, nil, &accent); err != nil {
			t.Fatal(err)
		}
		if accent == "" {
			t.Error("simple.css is not applied: --accent is not set")
		}
	})
}

func TestFrontPageLinksToUploadPages(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, baseURL string) {
		if err := s.Navigate(baseURL + "/"); err != nil {
			t.Fatal(err)
		}

		// Not Element.Text(), because safaridriver does not put line breaks between the list items.
		var pages []string
		err := s.ExecuteScript(`return [...document.querySelectorAll("#pages a")].map(a => a.textContent)`, nil, &pages)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"Upload to Me", "Upload to TDD MOOC"}; !slices.Equal(pages, want) {
			t.Errorf("pages: got %q, want %q", pages, want)
		}

		link, err := s.FindElement(`#pages a[href="/tdd"]`)
		if err != nil {
			t.Fatal(err)
		}
		if err := link.Click(); err != nil {
			t.Fatal(err)
		}
		if err := s.WaitFor(`return document.title === "Upload to TDD MOOC"`, 5*time.Second); err != nil {
			t.Fatal(err)
		}

		var fields []string
		err = s.ExecuteScript(`return [...document.querySelectorAll("#upload-form label")]
			.map(label => label.textContent + " -> " + document.getElementById(label.htmlFor).outerHTML)`, nil, &fields)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{
			`Student number -> <input type="text" id="field-studentNumber" name="studentNumber" maxlength="1000" required="">`,
			`GitHub username -> <input type="text" id="field-githubUsername" name="githubUsername" maxlength="1000" required="">`,
			`Drop files here, or select them: -> <input type="file" id="files" name="files" multiple="">`,
		}
		if !slices.Equal(fields, want) {
			t.Errorf("fields:\ngot  %q\nwant %q", fields, want)
		}
	})
}
