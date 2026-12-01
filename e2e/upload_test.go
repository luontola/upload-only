package e2e

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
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
)

const timeout = 20 * time.Second

// Helpers

func navigate(t *testing.T, s *webdriver.Session, url string) {
	t.Helper()
	if err := s.Navigate(url); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(`return document.documentElement.dataset.appReady === "true"`, 5*time.Second); err != nil {
		t.Fatal(err)
	}
}

func find(t *testing.T, s *webdriver.Session, css string) *webdriver.Element {
	t.Helper()
	e, err := s.FindElement(css)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// click clicks the element like a user. If the layout changes during the click (e.g. htmx
// replaces the "Your uploads" list), Chrome says "element click intercepted": then try again.
// If safaridriver says "element not interactable", scroll the element into view and try again.
func click(t *testing.T, s *webdriver.Session, css string) {
	t.Helper()
	var err error
	for range 10 {
		err = find(t, s, css).Click()
		var wdErr *webdriver.Error
		if !errors.As(err, &wdErr) {
			break
		}
		switch wdErr.Code {
		case "element click intercepted":
		case "element not interactable":
			script[any](t, s, `document.querySelector(arguments[0]).scrollIntoView({block: "center"})`, css)
		default:
			t.Fatalf("click %s: %v", css, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("click %s: %v\n%s", css, err, describeElement(t, s, css))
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
	if err := find(t, s, css).SendKeys(text); err != nil {
		t.Fatalf("type into %s: %v", css, err)
	}
}

// selectFiles selects files with the file input, like a user.
func selectFiles(t *testing.T, s *webdriver.Session, paths ...string) {
	t.Helper()
	typeText(t, s, "#files", strings.Join(paths, "\n"))
}

func script[T any](t *testing.T, s *webdriver.Session, js string, args ...any) T {
	t.Helper()
	var result T
	if err := s.ExecuteScript(js, args, &result); err != nil {
		t.Fatalf("script %q: %v", js, err)
	}
	return result
}

// eventually calls get until it returns want, or fails the test after the timeout.
func eventually[T comparable](t *testing.T, what string, get func() T, want T) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		got := get()
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s\ngot  %v\nwant %v", what, got, want)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// fileStatuses returns the status column of the file list, e.g. "a.bin: Complete|b.bin: Uploading".
func fileStatuses(t *testing.T, s *webdriver.Session) string {
	t.Helper()
	return script[string](t, s, `return [...document.querySelectorAll("#file-list tbody tr")]
		.map(tr => tr.cells[0].textContent + ": " + tr.cells[5].textContent).join("|")`)
}

func isDisabled(t *testing.T, s *webdriver.Session, css string) bool {
	t.Helper()
	return script[bool](t, s, `return document.querySelector(arguments[0]).disabled`, css)
}

func isHidden(t *testing.T, s *webdriver.Session, css string) bool {
	t.Helper()
	return script[bool](t, s, `return document.querySelector(arguments[0]).hidden`, css)
}

// testFile writes a file with random content under the project's tmp folder,
// which is at the same path on the macOS host, so that Safari can read it too.
func testFile(t *testing.T, name string, size int) (path string, content []byte) {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "tmp", "e2e", strings.ReplaceAll(t.Name(), "/", "_")))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content = make([]byte, size)
	r := rand.NewChaCha8([32]byte([]byte(fmt.Sprintf("%-32s", name))))
	_, _ = r.Read(content)
	path = filepath.Join(dir, name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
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
	if err != nil {
		t.Fatal(err)
	}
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
	if err != nil {
		t.Fatal(err)
	}
	var m store.Meta
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func assertUploadedFile(t *testing.T, app *testApp, uploadID, name string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(app.DataDir, uploadID, name))
	if err != nil {
		t.Fatal(err)
	}
	if md5hex(got) != md5hex(want) {
		t.Errorf("%s: the uploaded file is different (%d bytes, want %d)", name, len(got), len(want))
	}
}

// Tests

func TestUploadFiles(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		pathA, contentA := testFile(t, "a.bin", 300_000)
		pathB, contentB := testFile(t, "b.bin", 150_000)
		pathC, _ := testFile(t, "c.bin", 1000)
		navigate(t, s, app.URL+"/me")

		if !isDisabled(t, s, "#upload-button") {
			t.Error("the Upload button is enabled before any files are added")
		}
		selectFiles(t, s, pathA, pathB)
		selectFiles(t, s, pathC)
		if got := fileStatuses(t, s); got != "a.bin: Ready|b.bin: Ready|c.bin: Ready" {
			t.Errorf("files: got %q", got)
		}
		if !isDisabled(t, s, "#upload-button") {
			t.Error("the Upload button is enabled before the required fields are filled")
		}
		click(t, s, "#file-list tbody tr:nth-child(3) button") // Remove c.bin
		typeText(t, s, "#field-name", "John Doe")
		if isDisabled(t, s, "#upload-button") {
			t.Fatal("the Upload button is disabled after the files and the required fields")
		}

		click(t, s, "#upload-button")

		eventually(t, "file statuses", func() string { return fileStatuses(t, s) }, "a.bin: Complete|b.bin: Complete")
		ids := uploadIDs(t, app)
		if len(ids) != 1 {
			t.Fatalf("upload sets: got %v", ids)
		}
		id := ids[0]
		assertUploadedFile(t, app, id, "a.bin", contentA)
		assertUploadedFile(t, app, id, "b.bin", contentB)
		m := readMeta(t, app, id)
		if m.Form["name"] != "John Doe" || m.Form["comments"] != "" || len(m.Files) != 2 {
			t.Errorf("meta.json: got form %v and %d files", m.Form, len(m.Files))
		}
		if !isDisabled(t, s, "#form-fields") {
			t.Error("the form fields are not disabled during the upload set")
		}

		// "Your uploads" is refreshed with htmx when the files are complete
		eventually(t, "Your uploads has the MD5", func() bool {
			return strings.Contains(script[string](t, s, `return document.getElementById("your-uploads").textContent`), md5hex(contentB))
		}, true)
		got := pageContent(t, s)
		want := htmltest.NormalizeWhitespace("Upload to Me " +
			"# Upload to Me " +
			"Your name [John Doe] " +
			"Comments (optional) [] " +
			"Drop files here, or select them: [files] " +
			"File Size Progress Speed Time left Status " +
			"a.bin 300.0 kB 100% Complete " +
			"b.bin 150.0 kB 100% Complete " +
			"Total 450.0 kB 100% Complete " +
			"New upload " +
			"## Your uploads " +
			"Upload ID: " + id + " Copy upload ID " +
			"File Size Status MD5 " +
			"a.bin 300.0 kB Complete " + md5hex(contentA) + " " +
			"b.bin 150.0 kB Complete " + md5hex(contentB) + " " +
			"To check the MD5 of a file on your computer, use the command " +
			"md5sum FILE (Linux), md5 FILE (macOS) or certutil -hashfile FILE MD5 (Windows). " +
			footer)
		if got != want {
			t.Errorf("page content\ngot  %q\nwant %q", got, want)
		}

		// "Copy upload ID": reading the clipboard needs permissions, so record what is written to it.
		script[any](t, s, `window.copied = []; navigator.clipboard.writeText = async text => { window.copied.push(text) }`)
		// (htmx can replace the list during a WebDriver click, so click with JavaScript)
		script[any](t, s, `document.querySelector("#your-uploads button.copy").click()`)
		eventually(t, "copied text", func() string {
			return strings.Join(script[[]string](t, s, `return window.copied`), "|")
		}, "Upload ID: "+id)
		if got := find(t, s, "#your-uploads button.copy"); got != nil {
			text, _ := got.Text()
			if text != "Copied" {
				t.Errorf("copy button: got %q", text)
			}
		}
	})
}

func TestUploadWithDragAndDrop(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		navigate(t, s, app.URL+"/me")
		typeText(t, s, "#field-name", "Dropper")

		script[any](t, s, `
			const dataTransfer = new DataTransfer();
			dataTransfer.items.add(new File(["hello world"], "hello.txt", {lastModified: 1764590000000}));
			document.getElementById("drop-zone").dispatchEvent(
				new DragEvent("drop", {dataTransfer, bubbles: true, cancelable: true}));`)
		click(t, s, "#upload-button")

		eventually(t, "file statuses", func() string { return fileStatuses(t, s) }, "hello.txt: Complete")
		assertUploadedFile(t, app, uploadIDs(t, app)[0], "hello.txt", []byte("hello world"))
	})
}

func TestUploadContinuesAfterErrors(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		path, content := testFile(t, "data.bin", 5*chunkSize)
		puts := 0
		app.setIntercept(func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPut {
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
				if err != nil {
					t.Error(err)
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
		typeText(t, s, "#field-name", "Unlucky")
		selectFiles(t, s, path)

		click(t, s, "#upload-button")

		eventually(t, "file statuses", func() string { return fileStatuses(t, s) }, "data.bin: Complete")
		id := uploadIDs(t, app)[0]
		assertUploadedFile(t, app, id, "data.bin", content)
		statusChecks := 0
		for _, r := range app.Requests() {
			if strings.HasPrefix(r, "GET /api/sets/") {
				statusChecks++
			}
		}
		if statusChecks != 2 {
			t.Errorf("the client must ask for the offset after each error: got %d GETs in %q", statusChecks, app.Requests())
		}
	})
}

// holdUploads makes the uploads stop after `allowed` chunks: the next PUT requests
// get no response until the client gives up, or the test ends.
func holdUploads(t *testing.T, app *testApp, allowed int) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) }) // before the server is closed
	puts := 0
	app.setIntercept(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPut {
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
		typeText(t, s, "#field-name", "Canceller")
		selectFiles(t, s, path)
		click(t, s, "#upload-button")
		eventually(t, "a PUT is held", func() int { return app.countPuts() }, 3)

		click(t, s, "#file-list tbody tr button") // Cancel

		eventually(t, "file list", func() string { return fileStatuses(t, s) }, "")
		id := uploadIDs(t, app)[0]
		eventually(t, "status in meta.json", func() string { return readMeta(t, app, id).Files[0].Status }, store.StatusCancelled)
		if _, err := os.Stat(filepath.Join(app.DataDir, id, ".partial")); !os.IsNotExist(err) {
			t.Errorf("the partial data was not deleted: %v", err)
		}
		eventually(t, "Your uploads", func() bool {
			return strings.Contains(script[string](t, s, `return document.getElementById("your-uploads").textContent`), "Cancelled")
		}, true)
	})
}

func TestResumeAfterPageReload(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		path, content := testFile(t, "movie.bin", 6*chunkSize)
		holdUploads(t, app, 2)
		navigate(t, s, app.URL+"/me")
		typeText(t, s, "#field-name", "Reloader")
		selectFiles(t, s, path)
		click(t, s, "#upload-button")
		eventually(t, "a PUT is held", func() int { return app.countPuts() }, 3)
		id := uploadIDs(t, app)[0]
		eventually(t, "a PUT is held", func() int { return app.countPuts() }, 3)

		// the beforeunload warning must not stop the test's navigation
		navigate(t, s, app.URL+"/me")
		app.setIntercept(nil)

		if got := fileStatuses(t, s); got != "movie.bin: Add this file again to continue the upload." {
			t.Errorf("after reload: got %q", got)
		}
		if !isDisabled(t, s, "#form-fields") || !isHidden(t, s, "#upload-button") {
			t.Error("after reload, the form must be disabled and the Upload button hidden")
		}
		before := len(app.Requests())
		selectFiles(t, s, path)

		eventually(t, "file statuses", func() string { return fileStatuses(t, s) }, "movie.bin: Complete")
		assertUploadedFile(t, app, id, "movie.bin", content)
		var firstPut string
		for _, r := range app.Requests()[before:] {
			if strings.HasPrefix(r, "PUT ") {
				firstPut = r
				break
			}
		}
		if want := fmt.Sprintf("PUT /api/sets/%s/files/0 %d", id, 2*chunkSize); firstPut != want {
			t.Errorf("the upload did not continue from the offset: got %q, want %q", firstPut, want)
		}
		if got := len(uploadIDs(t, app)); got != 1 {
			t.Errorf("upload sets: got %d, want 1", got)
		}
	})
}

func TestNewUpload(t *testing.T) {
	eachBrowser(t, func(t *testing.T, s *webdriver.Session, app *testApp) {
		pathA, contentA := testFile(t, "first.bin", 1000)
		pathB, contentB := testFile(t, "second.bin", 2000)
		navigate(t, s, app.URL+"/me")
		typeText(t, s, "#field-name", "John")
		selectFiles(t, s, pathA)
		click(t, s, "#upload-button")
		eventually(t, "file statuses", func() string { return fileStatuses(t, s) }, "first.bin: Complete")

		click(t, s, "#new-upload")

		if isDisabled(t, s, "#form-fields") || isHidden(t, s, "#upload-button") {
			t.Fatal("after New upload, the form must be enabled and the Upload button visible")
		}
		if got := script[string](t, s, `return document.getElementById("field-name").value`); got != "John" {
			t.Errorf("the form values must stay: got %q", got)
		}
		script[any](t, s, `document.getElementById("field-name").value = ""`)
		typeText(t, s, "#field-name", "Jane")
		selectFiles(t, s, pathB)
		click(t, s, "#upload-button")
		eventually(t, "file statuses", func() string { return fileStatuses(t, s) }, "first.bin: Complete|second.bin: Complete")

		// both sets can be made in the same second, so find them by name, not by time
		ids := uploadIDs(t, app)
		johns := slices.IndexFunc(ids, func(id string) bool { return strings.Contains(id, "_John_") })
		janes := slices.IndexFunc(ids, func(id string) bool { return strings.Contains(id, "_Jane_") })
		if len(ids) != 2 || johns < 0 || janes < 0 {
			t.Fatalf("upload sets: got %v", ids)
		}
		assertUploadedFile(t, app, ids[johns], "first.bin", contentA)
		assertUploadedFile(t, app, ids[janes], "second.bin", contentB)
	})
}

func TestDropZoneIsHiddenWhenTheSetCloses(t *testing.T) {
	eachBrowserWith(t, appOptions{setOpenDuration: 2 * time.Second}, func(t *testing.T, s *webdriver.Session, app *testApp) {
		path, _ := testFile(t, "a.bin", 1000)
		navigate(t, s, app.URL+"/me")
		typeText(t, s, "#field-name", "Closer")
		selectFiles(t, s, path)
		click(t, s, "#upload-button")
		eventually(t, "file statuses", func() string { return fileStatuses(t, s) }, "a.bin: Complete")
		if isHidden(t, s, "#drop-zone") {
			t.Fatal("the drop zone is hidden while the set is open")
		}

		eventually(t, "drop zone hidden", func() bool { return isHidden(t, s, "#drop-zone") }, true)

		click(t, s, "#new-upload")
		if isHidden(t, s, "#drop-zone") {
			t.Error("the drop zone is hidden after New upload")
		}
	})
}

func (app *testApp) countPuts() int {
	n := 0
	for _, r := range app.Requests() {
		if strings.HasPrefix(r, "PUT ") {
			n++
		}
	}
	return n
}
