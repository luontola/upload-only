// Package e2e has browser tests. They run in every browser whose WebDriver server is on PATH,
// or in the browsers listed in E2E_BROWSERS (for example "chrome,firefox").
package e2e

import (
	"cmp"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/luontola/upload-only/internal/config"
	"github.com/luontola/upload-only/internal/htmltest"
	"github.com/luontola/upload-only/internal/store"
	"github.com/luontola/upload-only/internal/webdriver"
	"github.com/luontola/upload-only/web"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func browsers(t *testing.T) []webdriver.Browser {
	t.Helper()
	wanted := os.Getenv("E2E_BROWSERS")
	var result []webdriver.Browser
	for _, b := range webdriver.Browsers {
		if wanted != "" {
			if slices.Contains(strings.Split(wanted, ","), b.Name) {
				require.Truef(t, b.Available(), "%s is in E2E_BROWSERS, but %s is not on PATH", b.Name, b.Driver)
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

// testApp is the app server of one test.
type testApp struct {
	URL     string
	DataDir string

	mu        sync.Mutex
	requests  []string
	intercept func(w http.ResponseWriter, r *http.Request) bool
}

type appOptions struct {
	setOpenDuration time.Duration
}

const chunkSize = 64 * 1024

func startApp(t *testing.T, opts appOptions) *testApp {
	t.Helper()
	pages, err := config.LoadPages("../config.example.json")
	require.NoError(t, err)
	app := &testApp{DataDir: t.TempDir()}
	st, err := store.Open(store.Options{
		Dir:                  app.DataDir,
		ChunkSize:            chunkSize,
		MaxFiles:             1000,
		SetOpenDuration:      cmp.Or(opts.setOpenDuration, time.Hour),
		IncompleteSetTimeout: 6 * time.Hour,
	})
	require.NoError(t, err)
	handler := web.NewHandler(web.Options{Pages: pages, Store: st})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app.mu.Lock()
		app.requests = append(app.requests, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+r.Header.Get("Upload-Offset")))
		intercept := app.intercept
		app.mu.Unlock()
		if intercept != nil && intercept(w, r) {
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	app.URL = server.URL
	return app
}

// setIntercept sets a function that sees every request first. If it returns true,
// it has handled the request, and the app does not see it.
func (app *testApp) setIntercept(f func(w http.ResponseWriter, r *http.Request) bool) {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.intercept = f
}

// Requests returns the requests so far, as "METHOD path Upload-Offset".
func (app *testApp) Requests() []string {
	app.mu.Lock()
	defer app.mu.Unlock()
	return slices.Clone(app.requests)
}

// testTimeout is the maximum time for one test in one browser, including its cleanup.
const testTimeout = time.Minute

// failAfterTimeout stops the test binary with a goroutine dump if the test hangs.
// (go test -timeout is for the whole binary, 10 minutes by default.)
func failAfterTimeout(t *testing.T) {
	timer := time.AfterFunc(testTimeout, func() {
		buf := make([]byte, 1<<20)
		n := runtime.Stack(buf, true)
		panic(fmt.Sprintf("%s did not finish in %v. The goroutines:\n\n%s", t.Name(), testTimeout, buf[:n]))
	})
	t.Cleanup(func() { timer.Stop() }) // the first cleanup runs last, after the server is closed
}

// eachBrowser runs the test in each browser, with a fresh app server and browser session.
func eachBrowser(t *testing.T, test func(t *testing.T, s *webdriver.Session, app *testApp)) {
	eachBrowserWith(t, appOptions{}, test)
}

func eachBrowserWith(t *testing.T, opts appOptions, test func(t *testing.T, s *webdriver.Session, app *testApp)) {
	for _, b := range browsers(t) {
		t.Run(b.Name, func(t *testing.T) {
			failAfterTimeout(t)
			app := startApp(t, opts)

			driver, err := webdriver.Start(b)
			require.NoError(t, err)
			t.Cleanup(driver.Stop)

			session, err := driver.NewSession()
			require.NoError(t, err)
			t.Cleanup(func() { _ = session.Quit() })

			test(t, session, app)
		})
	}
}

func TestSmoke(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		require.NoError(t, s.Navigate(app.URL+"/"))

		title, err := s.Title()
		require.NoError(t, err)
		assert.Equal(t, "Upload Only", title)

		// app.js (an ES module that imports htmx) has run
		assert.NoError(t, s.WaitFor(`return document.documentElement.dataset.appReady === "true"`, 5*time.Second))

		// simple.css is applied
		var accent string
		err = s.ExecuteScript(`return getComputedStyle(document.documentElement).getPropertyValue("--accent").trim()`, nil, &accent)
		require.NoError(t, err)
		assert.NotEmpty(t, accent, "simple.css is not applied: --accent is not set")
	})
}

// pageContent returns the visible content of the page in the browser, as htmltest.Visualize shows it.
// The current values of the form fields are DOM properties, not attributes, so outerHTML
// does not show them. The script copies them to a clone of the page, and leaves the page as it is.
func pageContent(t *testing.T, s *webdriver.Session) string {
	t.Helper()
	var page string
	err := s.ExecuteScript(`
		const clone = document.documentElement.cloneNode(true);
		const fields = document.querySelectorAll("input, textarea");
		const clonedFields = clone.querySelectorAll("input, textarea");
		fields.forEach((field, i) => {
			if (field.tagName === "TEXTAREA") {
				clonedFields[i].textContent = field.value;
			} else {
				clonedFields[i].setAttribute("value", field.value);
			}
		});
		return clone.outerHTML;`, nil, &page)
	require.NoError(t, err)
	assertHiddenElementsAreNotShown(t, s)
	return htmltest.Visualize(page)
}

// assertHiddenElementsAreNotShown checks that the browser does not show elements with the hidden
// attribute. A CSS rule that sets display (e.g. Simple.css for buttons) can make them visible,
// and htmltest.Visualize would not notice it.
func assertHiddenElementsAreNotShown(t *testing.T, s *webdriver.Session) {
	t.Helper()
	var shown []string
	err := s.ExecuteScript(`return [...document.querySelectorAll("[hidden]")]
		.filter(e => getComputedStyle(e).display !== "none")
		.map(e => e.outerHTML.slice(0, 100))`, nil, &shown)
	require.NoError(t, err)
	assert.Empty(t, shown, "elements with the hidden attribute are shown")
}

const footer = "Powered by Upload Only"

func TestFrontPageLinksToUploadPages(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		require.NoError(t, s.Navigate(app.URL+"/"))

		actual := pageContent(t, s)
		expected := htmltest.NormalizeWhitespace("Upload Only " +
			"# Upload Only " +
			"Web app for uploading large files. There is no download. " +
			"## Upload pages " +
			"* Upload to Me " +
			"* Upload to TDD MOOC " +
			footer)
		assert.Equal(t, expected, actual, "front page")

		link, err := s.FindElement(`#pages a[href="/tdd"]`)
		require.NoError(t, err)
		require.NoError(t, link.Click())
		require.NoError(t, s.WaitFor(`return document.title === "Upload to TDD MOOC"`, 5*time.Second))
		field, err := s.FindElement("[name=studentNumber]")
		require.NoError(t, err)
		require.NoError(t, field.SendKeys("12345"))

		actual = pageContent(t, s)
		expected = htmltest.NormalizeWhitespace("Upload to TDD MOOC " +
			"# Upload to TDD MOOC " +
			"## Upload set 1 " +
			"New " +
			"Student number [12345] " +
			"GitHub username [] " +
			"Drop files here, or select them: Add files " +
			"Upload another set of files " +
			footer)
		assert.Equal(t, expected, actual, "upload page")
	})
}
