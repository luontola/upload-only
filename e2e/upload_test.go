package e2e

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luontola/upload-only/internal/htmltest"
	"github.com/luontola/upload-only/internal/store"
	"github.com/luontola/upload-only/internal/webdriver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const timeout = 20 * time.Second

// Helpers

func navigate(t *testing.T, s *webdriver.Session, url string) {
	t.Helper()
	require.NoError(t, s.Navigate(url))
	require.NoError(t, s.WaitFor(`return document.documentElement.dataset.appReady === "true"`, 5*time.Second))
}

func find(t *testing.T, s *webdriver.Session, css string) *webdriver.Element {
	t.Helper()
	e, err := s.FindElement(css)
	require.NoError(t, err)
	return e
}

// click clicks the element like a user.
func click(t *testing.T, s *webdriver.Session, css string) {
	t.Helper()
	if err := find(t, s, css).Click(); err != nil {
		// describeElement runs a script, so call it only after a failure
		require.NoError(t, err, "click %s\n%s", css, describeElement(t, s, css))
	}
}

// describeElement tells why an element may not be clickable.
func describeElement(t *testing.T, s *webdriver.Session, css string) string {
	t.Helper()
	return script[string](t, s, `
		const e = document.querySelector(arguments[0]);
		const r = e.getBoundingClientRect();
		const style = getComputedStyle(e);
		const x = r.left + r.width / 2, y = r.top + r.height / 2;
		const atCenter = document.elementFromPoint(x, y);
		return [
			"element: " + e.outerHTML.slice(0, 200),
			"disabled: " + e.disabled + ", hidden: " + e.hidden + ", display: " + style.display +
				", visibility: " + style.visibility + ", pointer-events: " + style.pointerEvents,
			"rect: " + JSON.stringify(r),
			"window: " + innerWidth + "x" + innerHeight + ", scroll: " + scrollX + "," + scrollY,
			"at the center point: " + (atCenter ? atCenter.outerHTML.slice(0, 200) : "nothing"),
		].join("\n");`, css)
}

func typeText(t *testing.T, s *webdriver.Session, css, text string) {
	t.Helper()
	require.NoError(t, find(t, s, css).SendKeys(text), "type into %s", css)
}

// card returns the CSS selector of the n:th upload set card (1 = the first).
func card(n int) string {
	return fmt.Sprintf("#upload-sets > .upload-set:nth-of-type(%d)", n)
}

// selectFiles selects files with the file input of the card, like a user.
func selectFiles(t *testing.T, s *webdriver.Session, card string, paths ...string) {
	t.Helper()
	typeText(t, s, card+" input[type=file]", strings.Join(paths, "\n"))
}

func script[T any](t *testing.T, s *webdriver.Session, js string, args ...any) T {
	t.Helper()
	var result T
	require.NoError(t, s.ExecuteScript(js, args, &result), "script %q", js)
	return result
}

// eventually calls get until it returns expected, or fails the test after the timeout.
func eventually[T comparable](t *testing.T, what string, get func() T, expected T) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		actual := get()
		if actual == expected {
			return
		}
		if time.Now().After(deadline) {
			require.Equal(t, expected, actual, what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// fileStatuses returns the statuses of the files in the card, e.g. "a.bin: Complete|b.bin: Uploading".
func fileStatuses(t *testing.T, s *webdriver.Session, card string) string {
	t.Helper()
	return script[string](t, s, `return [...document.querySelectorAll(arguments[0] + " .file")]
		.map(li => li.querySelector(".file-name").textContent + ": " +
			(li.querySelector(".status-text") ?? li.querySelector(".status")).textContent).join("|")`, card)
}

func isDisabled(t *testing.T, s *webdriver.Session, css string) bool {
	t.Helper()
	return script[bool](t, s, `return document.querySelector(arguments[0]).disabled`, css)
}

// isShown tells whether the element exists and is not hidden.
func isShown(t *testing.T, s *webdriver.Session, css string) bool {
	t.Helper()
	return script[bool](t, s, `const e = document.querySelector(arguments[0]);
		return e !== null && getComputedStyle(e).display !== "none" && !e.closest("[hidden]")`, css)
}

// testFile writes a file with random content under the project's tmp folder,
// which is at the same path on the macOS host, so that Safari can read it too.
func testFile(t *testing.T, name string, size int) (path string, content []byte) {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "tmp", "e2e", strings.ReplaceAll(t.Name(), "/", "_")))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	content = make([]byte, size)
	r := rand.NewChaCha8([32]byte([]byte(fmt.Sprintf("%-32s", name))))
	_, _ = r.Read(content)
	path = filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, content, 0o644))
	return path, content
}

func md5hex(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

// uploadIDs returns the upload set folders, oldest first.
func uploadIDs(t *testing.T, app *testApp) []string {
	t.Helper()
	entries, err := os.ReadDir(app.DataDir)
	require.NoError(t, err)
	var ids []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			ids = append(ids, e.Name())
		}
	}
	slices.Sort(ids)
	return ids
}

func readMeta(t *testing.T, app *testApp, uploadID string) store.Meta {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(app.DataDir, uploadID, "meta.json"))
	require.NoError(t, err)
	var m store.Meta
	require.NoError(t, json.Unmarshal(data, &m))
	return m
}

func assertUploadedFile(t *testing.T, app *testApp, uploadID, name string, expected []byte) {
	t.Helper()
	actual, err := os.ReadFile(filepath.Join(app.DataDir, uploadID, name))
	require.NoError(t, err)
	// compare the MD5s, so that a failure does not print the whole file
	assert.Equal(t, md5hex(expected), md5hex(actual), "%s: the uploaded file is different (actual %d bytes, expected %d)", name, len(actual), len(expected))
}

func hasFocus(t *testing.T, s *webdriver.Session, selector string) bool {
	t.Helper()
	return script[bool](t, s, `return document.activeElement === document.querySelector(arguments[0])`, selector)
}

// Tests

func TestUploadFiles(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		pathA, contentA := testFile(t, "a.bin", 300_000)
		pathB, contentB := testFile(t, "b.bin", 150_000)
		pathC, _ := testFile(t, "c.bin", 1000)
		navigate(t, s, app.URL+"/me")
		c := card(1)

		assert.False(t, isShown(t, s, c+" .upload-button"), "the Start uploading button is shown before any files are added")
		// A click on "Add files" is a click on the file input, which opens the browser's file dialog.
		atCenter := script[string](t, s, `const r = document.querySelector(arguments[0]).getBoundingClientRect();
			return document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)?.outerHTML`, c+" .add-files")
		assert.Equal(t, `<input type="file" multiple="">`, atCenter, "the element at the center of Add files")
		selectFiles(t, s, c, pathA, pathB)
		selectFiles(t, s, c, pathC)
		assert.Equal(t, "a.bin: Ready|b.bin: Ready|c.bin: Ready", fileStatuses(t, s, c))
		assert.True(t, hasFocus(t, s, c+" .upload-button"), "the Start uploading button does not have the focus after adding files")
		click(t, s, c+" .file:nth-child(3) .cancel") // Remove c.bin

		// the browser's form validation shows the required field that is not filled
		click(t, s, c+" .upload-button")
		assert.True(t, hasFocus(t, s, c+" [name=name]"), "the empty required field does not have the focus after Start uploading")
		requests := app.Requests()
		assert.False(t, slices.ContainsFunc(requests, func(r string) bool { return strings.HasPrefix(r, "POST ") }),
			"the set must not be made before the required fields are filled: actual %q", requests)
		typeText(t, s, c+" [name=name]", "John Doe")

		click(t, s, c+" .upload-button")

		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "a.bin: Complete|b.bin: Complete")
		ids := uploadIDs(t, app)
		require.Len(t, ids, 1, "upload sets")
		id := ids[0]
		assertUploadedFile(t, app, id, "a.bin", contentA)
		assertUploadedFile(t, app, id, "b.bin", contentB)
		m := readMeta(t, app, id)
		assert.Equal(t, "John Doe", m.Form["name"], "meta.json form")
		assert.Empty(t, m.Form["comments"], "meta.json form")
		assert.Len(t, m.Files, 2, "meta.json files")

		expected := htmltest.NormalizeWhitespace("Upload to Me " +
			"# Upload to Me " +
			"## Upload set 1 " +
			"Complete " +
			"Upload ID: " + id + " Copy upload ID " +
			"Your name John Doe " +
			"* a.bin Complete MD5 " + md5hex(contentA) + " 300.0 kB " +
			"* b.bin Complete MD5 " + md5hex(contentB) + " 150.0 kB " +
			"Total: 2 files Complete 450.0 kB " +
			"Add more files to this set: Add files " +
			"To check the MD5 of a file on your computer, use the command " +
			"md5sum FILE (Linux), md5 FILE (macOS) or certutil -hashfile FILE MD5 (Windows). " +
			"Upload another set of files " +
			footer)
		eventually(t, "page content", func() string { return pageContent(t, s) }, expected)

		// the server renders the same page after a reload
		navigate(t, s, app.URL+"/me")
		assert.Equal(t, expected, pageContent(t, s), "page content after reload")

		// "Copy upload ID": reading the clipboard needs permissions, so record what is written to it.
		script[any](t, s, `window.copied = []; navigator.clipboard.writeText = async text => { window.copied.push(text) }`)
		click(t, s, c+" button.copy")
		eventually(t, "copied text", func() string {
			return strings.Join(script[[]string](t, s, `return window.copied`), "|")
		}, "Upload ID: "+id)
		text, _ := find(t, s, c+" .copy-status").Text()
		assert.Equal(t, "Copied to clipboard", text, "copy status")
		text, _ = find(t, s, c+" button.copy").Text()
		assert.Equal(t, "Copy upload ID", text, "copy button")
	})
}

func TestUploadWithDragAndDrop(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		navigate(t, s, app.URL+"/me")
		c := card(1)
		typeText(t, s, c+" [name=name]", "Dropper")

		script[any](t, s, `
			const dataTransfer = new DataTransfer();
			dataTransfer.items.add(new File(["hello world"], "hello.txt", {lastModified: 1764590000000}));
			document.querySelector(arguments[0] + " .drop-zone").dispatchEvent(
				new DragEvent("drop", {dataTransfer, bubbles: true, cancelable: true}));`, c)
		assert.True(t, hasFocus(t, s, c+" .upload-button"), "the Start uploading button does not have the focus after adding a file")
		click(t, s, c+" .upload-button")

		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "hello.txt: Complete")
		assertUploadedFile(t, app, uploadIDs(t, app)[0], "hello.txt", []byte("hello world"))
	})
}

func TestUploadContinuesAfterErrors(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		path, content := testFile(t, "data.bin", 5*chunkSize)
		puts := 0
		app.setIntercept(func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPatch {
				return false
			}
			puts++
			switch puts {
			case 2:
				http.Error(w, "server error", http.StatusInternalServerError)
				return true
			case 4:
				// A network error: the response is cut. (If the connection is closed before
				// the response, browsers send the request again by themselves.)
				_, _ = io.Copy(io.Discard, r.Body)
				conn, buf, err := w.(http.Hijacker).Hijack()
				if !assert.NoError(t, err) { // not require: this runs in the server's goroutine
					return false
				}
				_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n{")
				_ = buf.Flush()
				_ = conn.Close()
				return true
			}
			return false
		})
		navigate(t, s, app.URL+"/me")
		c := card(1)
		typeText(t, s, c+" [name=name]", "Unlucky")
		selectFiles(t, s, c, path)

		click(t, s, c+" .upload-button")

		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "data.bin: Complete")
		id := uploadIDs(t, app)[0]
		assertUploadedFile(t, app, id, "data.bin", content)
		statusChecks := 0
		for _, r := range app.Requests() {
			if strings.HasPrefix(r, "HEAD /api/sets/") {
				statusChecks++
			}
		}
		assert.Equal(t, 2, statusChecks, "the client must ask for the offset after each error: HEADs in %q", app.Requests())
	})
}

// holdUploads makes the uploads stop after `allowed` chunks: the next PATCH requests
// get no response until the client gives up, or the test ends.
func holdUploads(t *testing.T, app *testApp, allowed int) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) }) // before the server is closed
	puts := 0
	app.setIntercept(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPatch {
			return false
		}
		puts++
		if puts <= allowed {
			return false
		}
		// The server notices a closed connection only after the body is read.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-release:
		}
		return true
	})
}

func TestCancelUpload(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		path, _ := testFile(t, "big.bin", 10*chunkSize)
		holdUploads(t, app, 2)
		navigate(t, s, app.URL+"/me")
		c := card(1)
		typeText(t, s, c+" [name=name]", "Canceller")
		selectFiles(t, s, c, path)
		click(t, s, c+" .upload-button")
		eventually(t, "a PATCH is held", func() int { return app.countPatches() }, 3)
		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "big.bin: Uploading")

		click(t, s, c+" .file .cancel")

		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "big.bin: Cancelled")
		id := uploadIDs(t, app)[0]
		eventually(t, "status in meta.json", func() string { return readMeta(t, app, id).Files[0].Status }, store.StatusCancelled)
		_, err := os.Stat(filepath.Join(app.DataDir, id, ".partial"))
		assert.ErrorIs(t, err, os.ErrNotExist, "the partial data was not deleted")
	})
}

func TestResumeAfterPageReload(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		path, content := testFile(t, "movie.bin", 6*chunkSize)
		holdUploads(t, app, 2)
		navigate(t, s, app.URL+"/me")
		c := card(1)
		typeText(t, s, c+" [name=name]", "Reloader")
		selectFiles(t, s, c, path)
		click(t, s, c+" .upload-button")
		eventually(t, "a PATCH is held", func() int { return app.countPatches() }, 3)
		id := uploadIDs(t, app)[0]

		// the beforeunload warning must not stop the test's navigation
		navigate(t, s, app.URL+"/me")
		app.setIntercept(nil)

		assert.Equal(t, "movie.bin: Add this file again to continue the upload.", fileStatuses(t, s, c), "after reload")
		assert.Equal(t, 1, script[int](t, s, `return document.querySelectorAll(".upload-set").length`),
			"after reload, the page must have only the card of the open set")
		before := len(app.Requests())
		selectFiles(t, s, c, path)
		assert.Equal(t, "movie.bin: Add this file again to continue the upload.|movie.bin: Ready", fileStatuses(t, s, c),
			"after adding the file again")

		click(t, s, c+" .upload-button")

		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "movie.bin: Complete")
		assertUploadedFile(t, app, id, "movie.bin", content)
		var firstPut string
		for _, r := range app.Requests()[before:] {
			if strings.HasPrefix(r, "PATCH ") {
				firstPut = r
				break
			}
		}
		assert.Equal(t, fmt.Sprintf("PATCH /api/sets/%s/files/0 %d", id, 2*chunkSize), firstPut,
			"the upload did not continue from the offset")
		assert.Len(t, uploadIDs(t, app), 1, "upload sets")
	})
}

func TestUploadAnotherSet(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		pathA, contentA := testFile(t, "first.bin", 1000)
		pathB, contentB := testFile(t, "second.bin", 2000)
		pathC, contentC := testFile(t, "third.bin", 3000)
		navigate(t, s, app.URL+"/me")
		typeText(t, s, card(1)+" [name=name]", "John")
		selectFiles(t, s, card(1), pathA)
		click(t, s, card(1)+" .upload-button")
		eventually(t, "card 1", func() string { return fileStatuses(t, s, card(1)) }, "first.bin: Complete")

		click(t, s, "#add-set")

		eventually(t, "card 2 is added", func() bool { return isShown(t, s, card(2)+" .drop-zone") }, true)
		assert.Equal(t, "John", script[string](t, s, `return document.querySelector(arguments[0]).value`, card(2)+" [name=name]"),
			"the new card must have the form values of the newest set")
		script[any](t, s, `document.querySelector(arguments[0]).value = ""`, card(2)+" [name=name]")
		typeText(t, s, card(2)+" [name=name]", "Jane")
		selectFiles(t, s, card(2), pathB)
		click(t, s, card(2)+" .upload-button")
		eventually(t, "card 2", func() string { return fileStatuses(t, s, card(2)) }, "second.bin: Complete")

		// the first set is still open, so it accepts more files
		assert.False(t, isShown(t, s, card(1)+" .upload-button"), "card 1 shows the Start uploading button before files are added")
		before := len(app.Requests())
		selectFiles(t, s, card(1), pathC)
		assert.Equal(t, "first.bin: Complete|third.bin: Ready", fileStatuses(t, s, card(1)), "card 1 after adding a file")
		assert.True(t, isShown(t, s, card(1)+" .pending-files h3"), "card 1 does not show the Draft heading after adding a file")
		assert.True(t, hasFocus(t, s, card(1)+" .upload-button"),
			"the Start uploading button of card 1 does not have the focus after adding a file")
		requests := app.Requests()[before:]
		assert.False(t, slices.ContainsFunc(requests, func(r string) bool { return strings.HasPrefix(r, "POST ") }),
			"the file must not be added to the set before the user clicks Start uploading: actual %q", requests)
		click(t, s, card(1)+" .upload-button")
		eventually(t, "card 1", func() string { return fileStatuses(t, s, card(1)) }, "first.bin: Complete|third.bin: Complete")
		assert.False(t, isShown(t, s, card(1)+" .upload-button"), "card 1 shows the Start uploading button after the upload")
		assert.False(t, isShown(t, s, card(1)+" .pending-files h3"), "card 1 shows the Draft heading after the upload")
		assert.Equal(t, "second.bin: Complete", fileStatuses(t, s, card(2)), "card 2")

		// both sets can be made in the same second, so find them by name, not by time
		ids := uploadIDs(t, app)
		johns := slices.IndexFunc(ids, func(id string) bool { return strings.Contains(id, "_John_") })
		janes := slices.IndexFunc(ids, func(id string) bool { return strings.Contains(id, "_Jane_") })
		require.Len(t, ids, 2, "upload sets")
		require.True(t, johns >= 0 && janes >= 0, "upload sets: actual %v", ids)
		assertUploadedFile(t, app, ids[johns], "first.bin", contentA)
		assertUploadedFile(t, app, ids[johns], "third.bin", contentC)
		assertUploadedFile(t, app, ids[janes], "second.bin", contentB)
	})
}

// Files that the user adds while the set is being made wait until the user clicks
// "Start uploading" again.
func TestFilesAddedWhileTheSetIsMadeWaitForTheButton(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		pathA, contentA := testFile(t, "a.bin", 1000)
		pathB, contentB := testFile(t, "b.bin", 2000)
		releaseCreate := make(chan struct{})
		release := make(chan struct{})
		t.Cleanup(func() { close(release) }) // before the server is closed
		app.setIntercept(func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method == http.MethodPost && r.URL.Path == "/api/sets" {
				select {
				case <-releaseCreate:
				case <-release:
				}
			}
			return false
		})
		navigate(t, s, app.URL+"/me")
		c := card(1)
		typeText(t, s, c+" [name=name]", "Waiter")
		selectFiles(t, s, c, pathA)
		click(t, s, c+" .upload-button")
		eventually(t, "the set is being made", func() bool { return slices.Contains(app.Requests(), "POST /api/sets") }, true)

		selectFiles(t, s, c, pathB)
		close(releaseCreate)

		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "a.bin: Complete|b.bin: Ready")
		click(t, s, c+" .upload-button")
		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "a.bin: Complete|b.bin: Complete")
		ids := uploadIDs(t, app)
		require.Len(t, ids, 1, "upload sets")
		assertUploadedFile(t, app, ids[0], "a.bin", contentA)
		assertUploadedFile(t, app, ids[0], "b.bin", contentB)
	})
}

func TestFormatDuration(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		navigate(t, s, app.URL+"/me")
		actual := script[[]string](t, s, `
			const src = document.querySelector("script[type=module]").src;
			return import(new URL("upload.js", src)).then(m =>
				[0.2, 59, 60, 299.5, 300, 301, 359, 3599, 3600, 7260, -1, Infinity].map(m.formatDuration));`)
		expected := []string{"1 s", "59 s", "1 min 0 s", "5 min 0 s", "5 min 0 s", "5 min", "5 min", "59 min", "1 h 0 min", "2 h 1 min", "", ""}
		assert.Equal(t, expected, actual)
	})
}

// When the loaded bytes go down (a file is cancelled, or a chunk is sent again),
// the speed is not negative: the measurement starts again.
func TestMeasureSpeed(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		navigate(t, s, app.URL+"/me")
		actual := script[[]string](t, s, `
			const src = document.querySelector("script[type=module]").src;
			return import(new URL("upload.js", src)).then(m => {
				const samples = [];
				return [[0, 0], [1000, 1000], [3000, 2000], [2000, 3000], [4000, 4000], [24000, 14000]]
					.map(([loaded, now]) => String(m.measureSpeed(samples, loaded, now)));
			});`)
		expected := []string{"null", "1000", "1500", "null", "2000", "2000"}
		assert.Equal(t, expected, actual)
	})
}

// A refresh of a card from the server must not replace the elements that upload.js
// updates for a file that is still uploading.
func TestRefreshKeepsTheLiveElements(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		pathBig, _ := testFile(t, "big.bin", 10*chunkSize)
		pathSmall, _ := testFile(t, "small.bin", 1000)
		releaseSmall := make(chan struct{})
		release := make(chan struct{})
		t.Cleanup(func() { close(release) }) // before the server is closed
		app.setIntercept(func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPatch {
				return false
			}
			if strings.HasSuffix(r.URL.Path, "/files/1") { // small.bin waits until the test lets it go
				select {
				case <-releaseSmall:
				case <-release:
				}
				return false
			}
			if r.Header.Get("Upload-Offset") != "0" { // big.bin stops after the first chunk
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-r.Context().Done():
				case <-release:
				}
				return true
			}
			return false
		})
		navigate(t, s, app.URL+"/me")
		c := card(1)
		typeText(t, s, c+" [name=name]", "Refresher")
		selectFiles(t, s, c, pathBig, pathSmall)
		click(t, s, c+" .upload-button")
		big := c + `[data-upload-id] .file[data-file-id="0"]`
		eventually(t, "the card of the set", func() bool { return isShown(t, s, big+" .status.live") }, true)
		script[any](t, s, `document.querySelectorAll(arguments[0]).forEach(e => e.marked = true)`,
			big+" [hx-morph-skip]")

		close(releaseSmall)

		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "big.bin: Uploading|small.bin: Complete")
		marked := script[[]bool](t, s, `return [...document.querySelectorAll(arguments[0])].map(e => e.marked === true)`,
			big+" [hx-morph-skip]")
		assert.Equal(t, []bool{true, true, true, true}, marked, "the refresh replaced the live elements")
		click(t, s, big+" .cancel")
		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "big.bin: Cancelled|small.bin: Complete")
	})
}

func TestDropZoneIsHiddenWhenTheSetCloses(t *testing.T) {
	eachBrowserWith(t, appOptions{setOpenDuration: 2 * time.Second}, func(t *testing.T, s *webdriver.Session, app *testApp) {
		path, _ := testFile(t, "a.bin", 1000)
		navigate(t, s, app.URL+"/me")
		c := card(1)
		typeText(t, s, c+" [name=name]", "Closer")
		selectFiles(t, s, c, path)
		click(t, s, c+" .upload-button")
		eventually(t, "file statuses", func() string { return fileStatuses(t, s, c) }, "a.bin: Complete")
		require.True(t, isShown(t, s, c+" .drop-zone"), "the drop zone is hidden while the set is open")

		eventually(t, "drop zone shown", func() bool { return isShown(t, s, c+" .drop-zone") }, false)

		click(t, s, "#add-set")
		eventually(t, "drop zone of card 2", func() bool { return isShown(t, s, card(2)+" .drop-zone") }, true)
	})
}

func (app *testApp) countPatches() int {
	n := 0
	for _, r := range app.Requests() {
		if strings.HasPrefix(r, "PATCH ") {
			n++
		}
	}
	return n
}
