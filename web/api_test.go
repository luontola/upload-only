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
	"strings"
	"testing"
	"time"

	"github.com/luontola/upload-only/internal/proxy"
	"github.com/luontola/upload-only/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	require.NoError(t, err)
	trusted, err := proxy.Parse("10.0.0.0/8")
	require.NoError(t, err)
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
	r.Header.Set("Tus-Resumable", "1.0.0")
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
	require.Equal(a.t, http.StatusOK, resp.code, "create set: %s", resp.body)
	var upload struct {
		UploadID string `json:"uploadId"`
	}
	require.NoError(a.t, json.Unmarshal([]byte(resp.body), &upload))
	return upload.UploadID, resp
}

func (a *apiTest) patch(uploadID string, fileID, offset, data string, headers ...string) apiResponse {
	a.t.Helper()
	return a.request("PATCH", "/api/sets/"+uploadID+"/files/"+fileID, data,
		append([]string{"Upload-Offset: " + offset, "Content-Type: application/offset+octet-stream"}, headers...)...)
}

func (a *apiTest) head(uploadID string, fileID string, headers ...string) apiResponse {
	a.t.Helper()
	return a.request("HEAD", "/api/sets/"+uploadID+"/files/"+fileID, "", headers...)
}

// tusResult shows the status code and the tus headers of the response.
func tusResult(resp apiResponse) string {
	h := resp.rec.Header()
	result := fmt.Sprintf("%d", resp.code)
	for _, name := range []string{"Upload-Offset", "Upload-Length", "Upload-MD5"} {
		if v := h.Get(name); v != "" {
			result += fmt.Sprintf(" %s=%s", name, v)
		}
	}
	return result
}

func (a *apiTest) meta(uploadID string) store.Meta {
	a.t.Helper()
	data, err := os.ReadFile(filepath.Join(a.dir, uploadID, "meta.json"))
	require.NoError(a.t, err)
	var m store.Meta
	require.NoError(a.t, json.Unmarshal(data, &m))
	return m
}

func assertResponse(t *testing.T, resp apiResponse, expectedCode int, expectedBody string) {
	t.Helper()
	assert.Equal(t, fmt.Sprintf("%d %s", expectedCode, expectedBody), fmt.Sprintf("%d %s", resp.code, resp.body))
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

	assert.Regexp(t, `^2026-12-01_153012_John_Doe_[a-z0-9]{4}$`, id, "upload ID")
	assertResponse(t, resp, 200, `{"uploadId":"`+id+`","chunkSize":4,"files":[`+
		`{"id":0,"name":"video.mp4","offset":0,"complete":false},`+
		`{"id":1,"name":"empty.txt","offset":0,"complete":true}]}`)
	assert.Equal(t, "application/json", resp.rec.Header().Get("Content-Type"), "Content-Type")
	assert.Equal(t, "no-store", resp.rec.Header().Get("Cache-Control"), "Cache-Control")
}

func TestAPICreateSetSavesTheClientInformation(t *testing.T) {
	a := newAPITest(t)

	resp := a.request("POST", "/api/sets", createBody,
		"User-Agent: TestBrowser/1.0", "Accept-Language: fi-FI,fi;q=0.9")
	var upload struct {
		UploadID string `json:"uploadId"`
	}
	require.NoError(t, json.Unmarshal([]byte(resp.body), &upload))

	m := a.meta(upload.UploadID)
	expected := store.Client{IP: "192.0.2.1", UserAgent: "TestBrowser/1.0", AcceptLanguage: "fi-FI,fi;q=0.9", SessionHash: SessionHash(testSession)}
	assert.Equal(t, expected, m.Client)
	assert.Equal(t, "me", m.Page)
	assert.Equal(t, map[string]string{"name": "John Doe", "comments": "Hi"}, m.Form)
	require.NotEmpty(t, m.Files)
	assert.Equal(t, int64(1764590000000), m.Files[0].LastModified.UnixMilli(), "lastModified")
}

func TestAPICreateSetValidation(t *testing.T) {
	a := newAPITest(t)
	long := strings.Repeat("a", 1001)
	longEmoji := strings.Repeat("😀", 501) // 1002 UTF-16 code units, as the browser counts them
	tests := []struct {
		name, body, expectedMessage string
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
			assertResponse(t, resp, 400, `{"error":"invalid","message":"`+tt.expectedMessage+`"}`)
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
		assert.Equal(t, http.StatusForbidden, resp.code, "%s: %s", header, resp.body)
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

	assert.Equal(t, "204 Upload-Offset=4", tusResult(a.patch(id, "0", "0", "0123")))
	assert.Equal(t, "200 Upload-Offset=4 Upload-Length=10", tusResult(a.head(id, "0")))
	assert.Equal(t, "204 Upload-Offset=8", tusResult(a.patch(id, "0", "4", "4567")))
	assert.Equal(t, "204 Upload-Offset=10 Upload-MD5="+md5hex("0123456789"), tusResult(a.patch(id, "0", "8", "89")))
	assert.Equal(t, "200 Upload-Offset=10 Upload-Length=10 Upload-MD5="+md5hex("0123456789"), tusResult(a.head(id, "0")))

	data, err := os.ReadFile(filepath.Join(a.dir, id, "video.mp4"))
	require.NoError(t, err)
	assert.Equal(t, "0123456789", string(data))
}

func TestAPIPatchErrors(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.patch(id, "0", "0", "0123")

	assertResponse(t, a.patch(id, "0", "0", "0123"), 409,
		`{"error":"offset","message":"wrong offset: the upload continues from offset 4","offset":4}`)
	assertResponse(t, a.patch(id, "0", "", "4567"), 400,
		`{"error":"invalid","message":"The Upload-Offset header is missing or invalid."}`)
	assertResponse(t, a.patch(id, "0", "-1", "4567"), 400,
		`{"error":"invalid","message":"The Upload-Offset header is missing or invalid."}`)
	assertResponse(t, a.patch(id, "0", "4", "45678"), 413,
		`{"error":"too large","message":"A chunk can be at most 4 bytes."}`)
	assertResponse(t, a.patch(id, "x", "0", "0123"), 404,
		`{"error":"not found","message":"The upload set or file was not found."}`)
	assertResponse(t, a.patch(id, "9", "0", "0123"), 404,
		`{"error":"not found","message":"The upload set or file was not found."}`)
	assertResponse(t, a.patch("nope", "0", "0", "0123"), 404,
		`{"error":"not found","message":"The upload set or file was not found."}`)
	assertResponse(t, a.patch(id, "0", "4", "4567", "Content-Type: application/octet-stream"), 415,
		`{"error":"invalid","message":"The Content-Type header must be \"application/offset+octet-stream\"."}`)
}

func TestAPITusResumableHeader(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)

	resp := a.patch(id, "0", "0", "0123", "Tus-Resumable:")
	assertResponse(t, resp, 412, `{"error":"invalid","message":"The Tus-Resumable header must be \"1.0.0\"."}`)
	assert.Equal(t, "1.0.0", resp.rec.Header().Get("Tus-Version"))
	assertResponse(t, a.patch(id, "0", "0", "0123", "Tus-Resumable: 0.2.2"), 412,
		`{"error":"invalid","message":"The Tus-Resumable header must be \"1.0.0\"."}`)
	assert.Equal(t, "1.0.0", a.head(id, "0").rec.Header().Get("Tus-Resumable"))
}

func TestAPITusDiscovery(t *testing.T) {
	a := newAPITest(t)

	resp := a.request("OPTIONS", "/api/sets/x/files/0", "", "Tus-Resumable:", "Cookie:")

	assert.Equal(t, http.StatusNoContent, resp.code)
	assert.Equal(t, "1.0.0", resp.rec.Header().Get("Tus-Version"))
	assert.Equal(t, "termination", resp.rec.Header().Get("Tus-Extension"))
}

func TestAPIChunkLargerThanTheLimitWithoutContentLength(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	r := httptest.NewRequest("PATCH", origin+"/api/sets/"+id+"/files/0", strings.NewReader("012345"))
	r.ContentLength = -1 // chunked transfer encoding
	r.Header.Set("Origin", origin)
	r.Header.Set("Tus-Resumable", "1.0.0")
	r.Header.Set("Content-Type", "application/offset+octet-stream")
	r.Header.Set("Upload-Offset", "0")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: testSession})
	rec := httptest.NewRecorder()

	a.handler.ServeHTTP(rec, r)

	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, rec.Body.String())
}

func TestAPIOtherSessionCannotUseTheSet(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	other := "Cookie: " + sessionCookie + "=" + otherTestSession
	notFound := `{"error":"not found","message":"The upload set or file was not found."}`

	assertResponse(t, a.patch(id, "0", "0", "0123", other), 404, notFound)
	assert.Equal(t, "404", tusResult(a.head(id, "0", other)))
	assertResponse(t, a.request("POST", "/api/sets/"+id+"/files",
		`{"form": {"name": "John Doe", "comments": "Hi"}, "files": [{"name": "b", "size": 1}]}`, other), 404, notFound)
}

func TestAPIAddFiles(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.patch(id, "0", "0", "0123")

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
	r := httptest.NewRequest("PATCH", origin+"/api/sets/"+id+"/files/0", &failingBody{data: "01"})
	r.Header.Set("Origin", origin)
	r.Header.Set("Tus-Resumable", "1.0.0")
	r.Header.Set("Content-Type", "application/offset+octet-stream")
	r.Header.Set("Upload-Offset", "0")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: testSession})
	rec := httptest.NewRecorder()

	a.handler.ServeHTTP(rec, r)

	assertResponse(t, apiResponse{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}, 400,
		`{"error":"incomplete chunk","message":"The upload was interrupted."}`)
	assert.Equal(t, "200 Upload-Offset=2 Upload-Length=10", tusResult(a.head(id, "0")))
}

func TestAPICancelFile(t *testing.T) {
	a := newAPITest(t)
	id, _ := a.createSet(createBody)
	a.patch(id, "0", "0", "0123")

	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/0", ""), 204, ``)
	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/0", ""), 204, ``)
	assertResponse(t, a.patch(id, "0", "4", "4567"), 409,
		`{"error":"cancelled","message":"The upload of this file was cancelled."}`)
	assert.Equal(t, "410", tusResult(a.head(id, "0")))
	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/1", ""), 409,
		`{"error":"complete","message":"The file is uploaded already."}`)
	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/9", ""), 404,
		`{"error":"not found","message":"The upload set or file was not found."}`)
	assertResponse(t, a.request("DELETE", "/api/sets/"+id+"/files/0", "", "Origin:"), 403,
		`Forbidden: the request is not from this site`)
	assert.Equal(t, store.StatusCancelled, a.meta(id).Files[0].Status)
}

func TestAPIGivesUpOnAChunkWhenTheClientStopsSending(t *testing.T) {
	a := newAPITestWith(t, func(o *Options) { o.BodyReadTimeout = 200 * time.Millisecond })
	id, _ := a.createSet(createBody)
	server := httptest.NewServer(a.handler)
	defer server.Close()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	require.NoError(t, err)
	defer conn.Close()

	// 2 of the 4 bytes, and then nothing
	_, err = fmt.Fprintf(conn, "PATCH /api/sets/%s/files/0 HTTP/1.1\r\nHost: example.com\r\nOrigin: %s\r\n"+
		"Cookie: %s=%s\r\nTus-Resumable: 1.0.0\r\nContent-Type: application/offset+octet-stream\r\n"+
		"Upload-Offset: 0\r\nContent-Length: 4\r\n\r\n01", id, origin, sessionCookie, testSession)
	require.NoError(t, err)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	require.NoError(t, err, "the server did not give up")
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	// the received data is kept, and the file is not busy
	assert.Equal(t, "200 Upload-Offset=2 Upload-Length=10", tusResult(a.head(id, "0")))
	assert.Equal(t, "204 Upload-Offset=4", tusResult(a.patch(id, "0", "2", "23")))
}
