package web

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/luontola/upload-only/internal/proxy"
	"github.com/luontola/upload-only/internal/store"
)

const (
	testSession      = "AAECAwQFBgcICQoLDA0ODw"
	otherTestSession = "DwAOAQ0CDAMLBAoFCQYIBw"
	origin           = "http://example.com"
)

type apiTest struct {
	t       *testing.T
	dir     string
	now     time.Time
	free    int64
	handler http.Handler
}

const testMaxFiles = 10

func newAPITest(t *testing.T) *apiTest {
	t.Helper()
	return newAPITestWith(t, func(*Options) {})
}

func newAPITestWith(t *testing.T, configure func(*Options)) *apiTest {
	t.Helper()
	a := &apiTest{t: t, dir: t.TempDir(), now: time.Date(2026, 12, 1, 15, 30, 12, 0, time.Local), free: 1 << 40}
	st, err := store.Open(store.Options{
		Dir:                  a.dir,
		ChunkSize:            4,
		MinFreeBytes:         1000,
		MaxFiles:             testMaxFiles,
		SetOpenDuration:      time.Hour,
		IncompleteSetTimeout: 6 * time.Hour,
		Now:                  func() time.Time { return a.now },
		FreeBytes:            func(string) (int64, error) { return a.free, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	trusted, err := proxy.Parse("10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Pages: testPages(t), Store: st, TrustedProxies: trusted}
	configure(&opts)
	a.handler = NewHandler(opts)
	return a
}

type apiResponse struct {
	code int
	body string
	rec  *httptest.ResponseRecorder
}

// request sends a request with the test session and a same-origin Origin header.
// Each header is "Name: value"; "Cookie:" or "Origin:" without a value removes the default.
func (a *apiTest) request(method, path, body string, headers ...string) apiResponse {
	a.t.Helper()
	r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
	r.Header.Set("Origin", origin)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: testSession})
	for _, h := range headers {
		name, value, _ := strings.Cut(h, ":")
		value = strings.TrimSpace(value)
		if value == "" {
			r.Header.Del(name)
		} else {
			r.Header.Set(name, value)
		}
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, r)
	return apiResponse{code: rec.Code, body: strings.TrimSpace(rec.Body.String()), rec: rec}
}

func (a *apiTest) createSet(body string) (string, apiResponse) {
	a.t.Helper()
	resp := a.request("POST", "/api/sets", body)
	if resp.code != http.StatusOK {
		a.t.Fatalf("create set: %d %s", resp.code, resp.body)
	}
	var upload struct {
		UploadID string `json:"uploadId"`
	}
	if err := json.Unmarshal([]byte(resp.body), &upload); err != nil {
		a.t.Fatal(err)
	}
	return upload.UploadID, resp
}

func (a *apiTest) put(uploadID string, fileID, offset, data string, headers ...string) apiResponse {
	a.t.Helper()
	return a.request("PUT", "/api/sets/"+uploadID+"/files/"+fileID, data, append([]string{"Upload-Offset: " + offset}, headers...)...)
}

func (a *apiTest) meta(uploadID string) store.Meta {
	a.t.Helper()
	data, err := os.ReadFile(filepath.Join(a.dir, uploadID, "meta.json"))
	if err != nil {
		a.t.Fatal(err)
	}
	var m store.Meta
	if err := json.Unmarshal(data, &m); err != nil {
		a.t.Fatal(err)
	}
	return m
}

func assertResponse(t *testing.T, resp apiResponse, wantCode int, wantBody string) {
	t.Helper()
	if resp.code != wantCode || resp.body != wantBody {
		t.Errorf("got  %d %s\nwant %d %s", resp.code, resp.body, wantCode, wantBody)
	}
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

const createBody = `{"page": "me", "form": {"name": "John Doe", "comments": "Hi"},
	"files": [{"name": "video.mp4", "size": 10, "lastModified": 1764590000000}, {"name": "empty.txt", "size": 0, "lastModified": 1764590000000}]}`

func TestAPICreateSet(t *testing.T) {
	a := newAPITest(t)

	id, resp := a.createSet(createBody)

	if !regexp.MustCompile(`^2026-12-01_153012_John_Doe_[a-z0-9]{4}$`).MatchString(id) {
		t.Errorf("upload ID: got %q", id)
	}
	assertResponse(t, resp, 200, `{"uploadId":"`+id+`","chunkSize":4,"files":[`+
		`{"id":0,"name":"video.mp4","offset":0,"complete":false},`+
		`{"id":1,"name":"empty.txt","offset":0,"complete":true}]}`)
	if got := resp.rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q", got)
	}
	if got := resp.rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: got %q", got)
	}
}

func TestAPICreateSetSavesTheClientInformation(t *testing.T) {
	a := newAPITest(t)

	resp := a.request("POST", "/api/sets", createBody,
		"User-Agent: TestBrowser/1.0", "Accept-Language: fi-FI,fi;q=0.9")
	var upload struct {
		UploadID string `json:"uploadId"`
	}
	_ = json.Unmarshal([]byte(resp.body), &upload)

	m := a.meta(upload.UploadID)
	want := store.Client{IP: "192.0.2.1", UserAgent: "TestBrowser/1.0", AcceptLanguage: "fi-FI,fi;q=0.9", SessionHash: SessionHash(testSession)}
	if m.Client != want {
		t.Errorf("client\ngot  %+v\nwant %+v", m.Client, want)
	}
	if m.Page != "me" || m.Form["name"] != "John Doe" || m.Form["comments"] != "Hi" {
		t.Errorf("meta: got page %q, form %v", m.Page, m.Form)
	}
	if got := m.Files[0].LastModified.UnixMilli(); got != 1764590000000 {
		t.Errorf("lastModified: got %d", got)
	}
}

func TestAPICreateSetValidation(t *testing.T) {
	a := newAPITest(t)
	long := strings.Repeat("a", 1001)
	longEmoji := strings.Repeat("😀", 501) // 1002 UTF-16 code units, as the browser counts them
	tests := []struct {
		name, body, wantMessage string
	}{
		{"invalid JSON", `{`, `Invalid JSON: unexpected EOF`},
		{"unknown JSON field", `{"page": "me", "x": 1}`, `Invalid JSON: json: unknown field \"x\"`},
		{"unknown page", `{"page": "nope", "form": {}, "files": []}`, `Unknown page \"nope\".`},
		{"required field missing", `{"page": "me", "form": {}, "files": []}`, `\"Your name\" is required.`},
		{"required field is blank", `{"page": "me", "form": {"name": "  "}, "files": []}`, `\"Your name\" is required.`},
		{"unknown form field", `{"page": "me", "form": {"name": "x", "evil": "y"}, "files": []}`, `Unknown form field \"evil\".`},
		{"too long", `{"page": "me", "form": {"name": "` + long + `"}, "files": []}`, `\"Your name\" can be at most 1000 characters.`},
		{"too long in UTF-16", `{"page": "me", "form": {"name": "` + longEmoji + `"}, "files": []}`, `\"Your name\" can be at most 1000 characters.`},
		{"no files", `{"page": "me", "form": {"name": "x"}, "files": []}`, `invalid request: no files`},
		{"negative size", `{"page": "me", "form": {"name": "x"}, "files": [{"name": "a", "size": -1}]}`, `invalid request: invalid file size -1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := a.request("POST", "/api/sets", tt.body)
			assertResponse(t, resp, 400, `{"error":"invalid","message":"`+tt.wantMessage+`"}`)
		})
	}
}

func TestAPICreateSetWithTooManyFiles(t *testing.T) {
	a := newAPITest(t)
	files := strings.Repeat(`{"name": "a", "size": 1},`, testMaxFiles) + `{"name": "a", "size": 1}`

	resp := a.request("POST", "/api/sets", `{"page": "me", "form": {"name": "x"}, "files": [`+files+`]}`)

	assertResponse(t, resp, 400, `{"error":"too many files","message":"An upload set can have at most 10 files. Put the files into a zip file, and upload it."}`)
}

func TestAPICreateSetAtMaxLength(t *testing.T) {
	a := newAPITest(t)
	a.createSet(`{"page": "me", "form": {"name": "` + strings.Repeat("ä", 1000) + `"}, "files": [{"name": "a", "size": 1}]}`)
}

func TestAPIRequiresSession(t *testing.T) {
	a := newAPITest(t)
	for _, cookie := range []string{"Cookie:", "Cookie: " + sessionCookie + "=invalid"} {
		resp := a.request("POST", "/api/sets", createBody, cookie)
		assertResponse(t, resp, 403, `{"error":"no session","message":"Your session has ended. Reload the page."}`)
	}
}

func TestAPIRequiresSameOrigin(t *testing.T) {
	a := newAPITest(t)
	for _, header := range []string{"Origin:", "Origin: https://evil.example"} {
		resp := a.request("POST", "/api/sets", createBody, header)
		if resp.code != http.StatusForbidden {
			t.Errorf("%s: got %d %s", header, resp.code, resp.body)
		}
	}
}

func TestAPIRefusesWhenDiskIsFull(t *testing.T) {
	a := newAPITest(t)
	a.free = 1000 + 9

	resp := a.request("POST", "/api/sets", createBody)

	assertResponse(t, resp, 507, `{"error":"no space","message":"The server does not have enough free disk space for these files. Try again later, or contact the site owner."}`)
}

func TestAPIUploadChunks(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)

	assertResponse(t, a.put(id, "0", "0", "0123"), 200, `{"offset":4,"complete":false,"md5":""}`)
	assertResponse(t, a.request("GET", "/api/sets/"+id+"/files/0", ""), 200, `{"offset":4,"size":10,"complete":false,"md5":""}`)
	assertResponse(t, a.put(id, "0", "4", "4567"), 200, `{"offset":8,"complete":false,"md5":""}`)
	assertResponse(t, a.put(id, "0", "8", "89"), 200, `{"offset":10,"complete":true,"md5":"`+md5hex("0123456789")+`"}`)
	assertResponse(t, a.request("GET", "/api/sets/"+id+"/files/0", ""), 200, `{"offset":10,"size":10,"complete":true,"md5":"`+md5hex("0123456789")+`"}`)

	data, err := os.ReadFile(filepath.Join(a.dir, id, "video.mp4"))
	if err != nil || string(data) != "0123456789" {
		t.Errorf("file: got %q, %v", data, err)
	}
}

func TestAPIPutErrors(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.put(id, "0", "0", "0123")

	assertResponse(t, a.put(id, "0", "0", "0123"), 409,
		`{"error":"offset","message":"wrong offset: the upload continues from offset 4","offset":4}`)
	assertResponse(t, a.put(id, "0", "", "4567"), 400,
		`{"error":"invalid","message":"The Upload-Offset header is missing or invalid."}`)
	assertResponse(t, a.put(id, "0", "-1", "4567"), 400,
		`{"error":"invalid","message":"The Upload-Offset header is missing or invalid."}`)
	assertResponse(t, a.put(id, "0", "4", "45678"), 413,
		`{"error":"too large","message":"A chunk can be at most 4 bytes."}`)
	assertResponse(t, a.put(id, "x", "0", "0123"), 404,
		`{"error":"not found","message":"The upload set or file was not found."}`)
	assertResponse(t, a.put(id, "9", "0", "0123"), 404,
		`{"error":"not found","message":"The upload set or file was not found."}`)
	assertResponse(t, a.put("nope", "0", "0", "0123"), 404,
		`{"error":"not found","message":"The upload set or file was not found."}`)
}

func TestAPIChunkLargerThanTheLimitWithoutContentLength(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	r := httptest.NewRequest("PUT", origin+"/api/sets/"+id+"/files/0", strings.NewReader("012345"))
	r.ContentLength = -1 // chunked transfer encoding
	r.Header.Set("Origin", origin)
	r.Header.Set("Upload-Offset", "0")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: testSession})
	rec := httptest.NewRecorder()

	a.handler.ServeHTTP(rec, r)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestAPIOtherSessionCannotUseTheSet(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	other := "Cookie: " + sessionCookie + "=" + otherTestSession
	notFound := `{"error":"not found","message":"The upload set or file was not found."}`

	assertResponse(t, a.put(id, "0", "0", "0123", other), 404, notFound)
	assertResponse(t, a.request("GET", "/api/sets/"+id+"/files/0", "", other), 404, notFound)
	assertResponse(t, a.request("POST", "/api/sets/"+id+"/files",
		`{"form": {"name": "John Doe", "comments": "Hi"}, "files": [{"name": "b", "size": 1}]}`, other), 404, notFound)
}

func TestAPIAddFiles(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.put(id, "0", "0", "0123")

	resp := a.request("POST", "/api/sets/"+id+"/files", `{"form": {"name": "John Doe", "comments": "Hi"},
		"files": [{"name": "video.mp4", "size": 10, "lastModified": 1764590000000}, {"name": "video.mp4", "size": 3, "lastModified": 1764590000000}]}`)

	assertResponse(t, resp, 200, `{"uploadId":"`+id+`","chunkSize":4,"files":[`+
		`{"id":0,"name":"video.mp4","offset":4,"complete":false},`+
		`{"id":2,"name":"video (1).mp4","offset":0,"complete":false}]}`)
}

func TestAPIAddFilesToClosedSet(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	files := `"files": [{"name": "b", "size": 1}]`
	closed := `{"error":"closed","message":"The upload set is closed. Upload the files to a new set."}`

	assertResponse(t, a.request("POST", "/api/sets/"+id+"/files", `{"form": {"name": "Jane Doe", "comments": "Hi"}, `+files+`}`), 409, closed)
	assertResponse(t, a.request("POST", "/api/sets/"+id+"/files", `{"form": {"name": "John Doe"}, `+files+`}`), 409, closed)

	a.now = a.now.Add(6 * time.Hour)
	assertResponse(t, a.request("POST", "/api/sets/"+id+"/files", `{"form": {"name": "John Doe", "comments": "Hi"}, `+files+`}`), 409, closed)
}

func TestAPIUnknownPath(t *testing.T) {
	a := newAPITest(t)

	assertResponse(t, a.request("GET", "/api/nope", ""), 404, `{"error":"not found","message":"There is no such API."}`)
	assertResponse(t, a.request("DELETE", "/api/sets", ""), 404, `{"error":"not found","message":"There is no such API."}`)
}

type failingBody struct{ data string }

func (f *failingBody) Read(p []byte) (int, error) {
	if f.data == "" {
		return 0, errors.New("connection reset")
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

func TestAPIInterruptedChunkKeepsTheReceivedData(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	r := httptest.NewRequest("PUT", origin+"/api/sets/"+id+"/files/0", &failingBody{data: "01"})
	r.Header.Set("Origin", origin)
	r.Header.Set("Upload-Offset", "0")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: testSession})
	rec := httptest.NewRecorder()

	a.handler.ServeHTTP(rec, r)

	assertResponse(t, apiResponse{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}, 400,
		`{"error":"incomplete chunk","message":"The upload was interrupted."}`)
	assertResponse(t, a.request("GET", "/api/sets/"+id+"/files/0", ""), 200, `{"offset":2,"size":10,"complete":false,"md5":""}`)
}

func TestAPICancelFile(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.put(id, "0", "0", "0123")

	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/0", ""), 204, ``)
	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/0", ""), 204, ``)
	assertResponse(t, a.put(id, "0", "4", "4567"), 409,
		`{"error":"cancelled","message":"The upload of this file was cancelled."}`)
	assertResponse(t, a.request("GET", "/api/sets/"+id+"/files/0", ""), 409,
		`{"error":"cancelled","message":"The upload of this file was cancelled."}`)
	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/1", ""), 409,
		`{"error":"complete","message":"The file is uploaded already."}`)
	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/9", ""), 404,
		`{"error":"not found","message":"The upload set or file was not found."}`)
	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/0", "", "Origin:"), 403,
		`Forbidden: the request is not from this site`)
	if got := a.meta(id).Files[0].Status; got != store.StatusCancelled {
		t.Errorf("status: got %q", got)
	}
}

func TestAPIGivesUpOnAChunkWhenTheClientStopsSending(t *testing.T) {
	a := newAPITestWith(t, func(o *Options) { o.BodyReadTimeout = 200 * time.Millisecond })
	id, _ := a.createSet(createBody)
	server := httptest.NewServer(a.handler)
	defer server.Close()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// 2 of the 4 bytes, and then nothing
	_, err = fmt.Fprintf(conn, "PUT /api/sets/%s/files/0 HTTP/1.1\r\nHost: example.com\r\nOrigin: %s\r\n"+
		"Cookie: %s=%s\r\nUpload-Offset: 0\r\nContent-Length: 4\r\n\r\n01", id, origin, sessionCookie, testSession)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("the server did not give up: %v", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status: got %d", resp.StatusCode)
	}

	// the received data is kept, and the file is not busy
	assertResponse(t, a.request("GET", "/api/sets/"+id+"/files/0", ""), 200, `{"offset":2,"size":10,"complete":false,"md5":""}`)
	assertResponse(t, a.put(id, "0", "2", "23"), 200, `{"offset":4,"complete":false,"md5":""}`)
}
