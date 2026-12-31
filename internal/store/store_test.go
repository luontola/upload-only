package store

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sessionA = "session-a-hash"
	sessionB = "session-b-hash"
	minFree  = 1000
	maxFiles = 6
)

type env struct {
	t     *testing.T
	dir   string
	now   time.Time
	free  int64
	log   bytes.Buffer
	store *Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		t:    t,
		dir:  t.TempDir(),
		now:  time.Date(2026, 12, 1, 15, 30, 12, 0, time.Local),
		free: 1 << 40,
	}
	e.restart()
	return e
}

// restart opens a new store on the same folder, like after a server restart.
func (e *env) restart() {
	e.t.Helper()
	s, err := Open(Options{
		Dir:                  e.dir,
		ChunkSize:            4,
		MinFreeBytes:         minFree,
		SetOpenDuration:      time.Hour,
		IncompleteSetTimeout: 6 * time.Hour,
		MaxFiles:             maxFiles,
		Now:                  func() time.Time { return e.now },
		FreeBytes:            func(string) (int64, error) { return e.free, nil },
		Logger:               log.New(&e.log, "", 0),
	})
	require.NoError(e.t, err)
	e.store = s
}

var lastModified = time.UnixMilli(1764590000000)

func file(name string, size int64) NewFile {
	return NewFile{Name: name, Size: size, LastModified: lastModified}
}

func (e *env) create(folderName string, files ...NewFile) *Upload {
	e.t.Helper()
	upload, err := e.store.CreateSet(CreateRequest{
		Page:       "me",
		Form:       map[string]string{"name": folderName, "comments": ""},
		FolderName: folderName,
		Files:      files,
		Client:     Client{IP: "203.0.113.1", UserAgent: "Test", AcceptLanguage: "fi", SessionHash: sessionA},
	})
	require.NoError(e.t, err)
	return upload
}

func (e *env) meta(uploadID string) *Meta {
	e.t.Helper()
	m, err := readMeta(filepath.Join(e.dir, uploadID))
	require.NoError(e.t, err)
	return m
}

func (e *env) put(uploadID string, fileID int, offset int64, data string) *ChunkResult {
	e.t.Helper()
	result, err := e.store.WriteChunk(uploadID, sessionA, fileID, offset, strings.NewReader(data))
	require.NoError(e.t, err)
	return result
}

func (e *env) readFile(uploadID, name string) string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.dir, uploadID, name))
	require.NoError(e.t, err)
	return string(data)
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func assertOffsetError(t *testing.T, err error, expected int64) {
	t.Helper()
	var oe *OffsetError
	require.ErrorAs(t, err, &oe)
	assert.Equal(t, expected, oe.Offset, "offset")
}

// Creating sets

func TestOpenValidatesTheOptions(t *testing.T) {
	_, err := Open(Options{MinFreeBytes: -1})
	expected := "store options: Dir is empty\n" +
		"ChunkSize must be > 0, got 0\n" +
		"MinFreeBytes must be >= 0, got -1\n" +
		"MaxFiles must be > 0, got 0\n" +
		"SetOpenDuration must be > 0, got 0s\n" +
		"IncompleteSetTimeout must be > 0, got 0s"
	assert.EqualError(t, err, expected)
}

func TestCreateSet(t *testing.T) {
	e := newEnv(t)

	upload := e.create("John Doe", file("video1.mp4", 10), file("video2.mp4", 5))

	assert.Regexp(t, `^2026-12-01_153012_John_Doe_[a-z0-9]{4}$`, upload.UploadID)
	assert.Equal(t, int64(4), upload.ChunkSize)
	assert.Equal(t, []FileUpload{{ID: 0, Name: "video1.mp4"}, {ID: 1, Name: "video2.mp4"}}, upload.Files)

	m := e.meta(upload.UploadID)
	assert.Equal(t, upload.UploadID, m.UploadID)
	assert.Equal(t, "me", m.Page)
	assert.Equal(t, "John Doe", m.Form["name"])
	assert.WithinDuration(t, e.now, m.CreatedAt, 0)
	assert.WithinDuration(t, e.now, m.LastActivityAt, 0)
	assert.Equal(t, Client{IP: "203.0.113.1", UserAgent: "Test", AcceptLanguage: "fi", SessionHash: sessionA}, m.Client)
	require.Len(t, m.Files, 2)
	f := m.Files[0]
	assert.WithinDuration(t, lastModified, f.LastModified, 0)
	assert.WithinDuration(t, e.now, f.StartedAt, 0)
	f.LastModified, f.StartedAt = time.Time{}, time.Time{} // checked above; the time zone can differ after JSON
	assert.Equal(t, File{ID: 0, OriginalName: "video1.mp4", Name: "video1.mp4", Size: 10, Status: StatusUploading}, f)
}

func TestCreateSetWithoutFolderName(t *testing.T) {
	e := newEnv(t)

	upload := e.create("", file("a.txt", 1))

	assert.Regexp(t, `^2026-12-01_153012_[a-z0-9]{4}$`, upload.UploadID)
}

func TestCreateSetSanitizesTheFolderName(t *testing.T) {
	e := newEnv(t)

	upload := e.create("../../etc", file("a.txt", 1))

	assert.Regexp(t, `^2026-12-01_153012_etc_[a-z0-9]{4}$`, upload.UploadID)
}

func TestCreateSetFileNames(t *testing.T) {
	e := newEnv(t)

	upload := e.create("x",
		file("a.txt", 1), file("a.txt", 1), file("A.TXT", 1),
		file("meta.json", 1), file("../.partial", 1), file("", 1))

	var actual []string
	for _, f := range upload.Files {
		actual = append(actual, f.Name)
	}
	assert.Equal(t, []string{"a.txt", "a (1).txt", "A (2).TXT", "meta (1).json", "partial", "file"}, actual)
	assert.Equal(t, "../.partial", e.meta(upload.UploadID).Files[4].OriginalName)
}

func TestCreateSetWithEmptyFile(t *testing.T) {
	e := newEnv(t)

	upload := e.create("x", file("empty.txt", 0))

	assert.True(t, upload.Files[0].Complete, "the empty file is not complete")
	f := e.meta(upload.UploadID).Files[0]
	assert.Equal(t, StatusComplete, f.Status)
	assert.Equal(t, md5hex(""), f.MD5)
	assert.NotNil(t, f.CompletedAt)
	assert.Empty(t, e.readFile(upload.UploadID, "empty.txt"), "content")
}

func TestCreateSetValidation(t *testing.T) {
	e := newEnv(t)
	for name, files := range map[string][]NewFile{
		"no files":      nil,
		"negative size": {file("a", -1)},
		"size overflow": {file("a", 1<<62), file("b", 1<<62)},
		"long name":     {file(strings.Repeat("a", 1025), 1)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.store.CreateSet(CreateRequest{Files: files, Client: Client{SessionHash: sessionA}})
			assert.ErrorIs(t, err, ErrInvalid)
		})
	}
}

func TestCreateSetRefusesWhenDiskIsFull(t *testing.T) {
	e := newEnv(t)
	e.free = minFree + 15

	_, err := e.store.CreateSet(CreateRequest{Files: []NewFile{file("a", 10), file("b", 6)}, Client: Client{SessionHash: sessionA}})
	assert.ErrorIs(t, err, ErrNoSpace)
	entries, _ := os.ReadDir(e.dir)
	assert.Empty(t, entries, "a folder was made")

	e.create("x", file("a", 10), file("b", 5)) // exactly at the limit
}

func TestCreateSetAcceptsLongOriginalName(t *testing.T) {
	e := newEnv(t)
	upload := e.create("x", file(strings.Repeat("a", 1024), 1))
	assert.Len(t, e.meta(upload.UploadID).Files[0].OriginalName, 1024)
}

func TestCreateSetRefusesTooManyFiles(t *testing.T) {
	e := newEnv(t)
	files := make([]NewFile, maxFiles+1)
	for i := range files {
		files[i] = file("a", 1)
	}

	_, err := e.store.CreateSet(CreateRequest{Files: files, Client: Client{SessionHash: sessionA}})
	var tooMany *TooManyFilesError
	if assert.ErrorAs(t, err, &tooMany) {
		assert.Equal(t, maxFiles, tooMany.Max)
	}
	entries, _ := os.ReadDir(e.dir)
	assert.Empty(t, entries, "a folder was made")

	e.create("x", files[:maxFiles]...) // exactly at the limit
}

// Uploading chunks

func TestUploadInChunks(t *testing.T) {
	e := newEnv(t)
	upload := e.create("x", file("data.bin", 10))
	id := upload.UploadID

	assert.Equal(t, ChunkResult{Offset: 4}, *e.put(id, 0, 0, "0123"), "chunk 1")
	assert.Equal(t, ChunkResult{Offset: 8}, *e.put(id, 0, 4, "4567"), "chunk 2")
	_, err := os.Stat(filepath.Join(e.dir, id, ".partial", "0.part"))
	assert.NoError(t, err, "no partial file during the upload")
	assert.Equal(t, ChunkResult{Offset: 10, Complete: true, MD5: md5hex("0123456789")}, *e.put(id, 0, 8, "89"), "chunk 3")

	assert.Equal(t, "0123456789", e.readFile(id, "data.bin"))
	f := e.meta(id).Files[0]
	assert.Equal(t, StatusComplete, f.Status)
	assert.Equal(t, md5hex("0123456789"), f.MD5)
	assert.NotNil(t, f.CompletedAt)
	_, err = os.Stat(filepath.Join(e.dir, id, ".partial"))
	assert.ErrorIs(t, err, fs.ErrNotExist, "the .partial folder was not removed")
	status, err := e.store.FileStatus(id, sessionA, 0)
	require.NoError(t, err)
	assert.Equal(t, FileStatus{Offset: 10, Size: 10, Complete: true, MD5: md5hex("0123456789")}, *status)
}

func TestFileStatusDuringUpload(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 10)).UploadID
	e.put(id, 0, 0, "0123")

	status, err := e.store.FileStatus(id, sessionA, 0)
	require.NoError(t, err)
	assert.Equal(t, FileStatus{Offset: 4, Size: 10}, *status)
}

func TestWrongOffset(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 10)).UploadID
	e.put(id, 0, 0, "0123")

	_, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123"))
	assertOffsetError(t, err, 4)
	_, err = e.store.WriteChunk(id, sessionA, 0, 8, strings.NewReader("89"))
	assertOffsetError(t, err, 4)
}

func TestChunkAfterComplete(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 2)).UploadID
	e.put(id, 0, 0, "01")

	// a retry of the last chunk, e.g. after the response was lost
	_, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("01"))
	assertOffsetError(t, err, 2)

	assert.Equal(t, ChunkResult{Offset: 2, Complete: true, MD5: md5hex("01")}, *e.put(id, 0, 2, ""))
}

func TestChunkLargerThanTheFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 5)).UploadID
	e.put(id, 0, 0, "0123")

	_, err := e.store.WriteChunk(id, sessionA, 0, 4, strings.NewReader("45"))
	assert.ErrorIs(t, err, ErrTooLarge)
	assert.True(t, e.put(id, 0, 4, "4").Complete)
	assert.Equal(t, "01234", e.readFile(id, "data.bin"))
}

// failingReader returns data and then an error, like a client that disconnects.
type failingReader struct {
	data string
}

func (f *failingReader) Read(p []byte) (int, error) {
	if f.data == "" {
		return 0, errors.New("connection reset")
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

func TestReadErrorKeepsTheReceivedData(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 10)).UploadID

	r, err := e.store.WriteChunk(id, sessionA, 0, 0, &failingReader{data: "012"})
	assert.EqualError(t, err, "connection reset")
	require.NotNil(t, r)
	require.Equal(t, int64(3), r.Offset)

	e.put(id, 0, 3, "3456")
	r = e.put(id, 0, 7, "789")
	assert.Equal(t, md5hex("0123456789"), r.MD5)
	assert.Equal(t, "0123456789", e.readFile(id, "data.bin"))
}

func TestOneChunkAtATimeForEachFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 8), file("b.bin", 8)).UploadID
	pr, pw := io.Pipe()
	done := make(chan error)
	go func() {
		_, err := e.store.WriteChunk(id, sessionA, 0, 0, pr)
		done <- err
	}()
	_, err := pw.Write([]byte("01")) // the first upload has started
	require.NoError(t, err)

	_, err = e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123"))
	assert.ErrorIs(t, err, ErrBusy, "same file")
	e.put(id, 1, 0, "0123") // another file is OK

	_, err = pw.Write([]byte("23"))
	require.NoError(t, err)
	pw.Close()
	require.NoError(t, <-done)
	e.put(id, 0, 4, "4567") // the file is not busy anymore
}

func TestResumeAfterRestart(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 10)).UploadID
	e.put(id, 0, 0, "0123")

	e.restart()

	status, err := e.store.FileStatus(id, sessionA, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(4), status.Offset, "offset after restart")
	e.put(id, 0, 4, "4567")
	assert.Equal(t, md5hex("0123456789"), e.put(id, 0, 8, "89").MD5)
}

func TestPartFileLongerThanTheOffsetIsTruncated(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	// an earlier upload wrote data, but its state was not saved
	part, err := os.OpenFile(filepath.Join(e.dir, id, ".partial", "0.part"), os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	_, _ = part.WriteString("garbage")
	part.Close()

	r := e.put(id, 0, 4, "4567")

	assert.Equal(t, "01234567", e.readFile(id, "data.bin"))
	assert.Equal(t, md5hex("01234567"), r.MD5)
}

func TestPartFileShorterThanTheOffsetStartsAgain(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	require.NoError(t, os.Truncate(filepath.Join(e.dir, id, ".partial", "0.part"), 2))

	_, err := e.store.WriteChunk(id, sessionA, 0, 4, strings.NewReader("4567"))
	assertOffsetError(t, err, 0)

	e.put(id, 0, 0, "0123")
	assert.Equal(t, md5hex("01234567"), e.put(id, 0, 4, "4567").MD5)
}

func TestChunkRefusedWhenDiskIsFull(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.free = minFree - 1

	_, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123"))
	assert.ErrorIs(t, err, ErrNoSpace)
}

func TestLastActivityIsSavedAtMostEvery10Seconds(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 100)).UploadID
	created := e.now

	e.now = created.Add(5 * time.Second)
	e.put(id, 0, 0, "0123")
	assert.WithinDuration(t, created, e.meta(id).LastActivityAt, 0, "after 5 s")

	e.now = created.Add(10 * time.Second)
	e.put(id, 0, 4, "4567")
	assert.WithinDuration(t, e.now, e.meta(id).LastActivityAt, 0, "after 10 s")
}

// Sessions

func TestOtherSessionsCannotSeeTheSet(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID

	_, err := e.store.WriteChunk(id, sessionB, 0, 0, strings.NewReader("0123"))
	assert.ErrorIs(t, err, ErrNotFound, "WriteChunk")
	_, err = e.store.FileStatus(id, sessionB, 0)
	assert.ErrorIs(t, err, ErrNotFound, "FileStatus")
	_, err = e.store.AddFiles(id, sessionB, e.meta(id).Form, []NewFile{file("b", 1)})
	assert.ErrorIs(t, err, ErrNotFound, "AddFiles")
}

func TestUnknownSetOrFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID

	for name, err := range map[string]error{
		"unknown set":          second(e.store.FileStatus("nope", sessionA, 0)),
		"unknown file":         second(e.store.FileStatus(id, sessionA, 1)),
		"negative file ID":     second(e.store.FileStatus(id, sessionA, -1)),
		"path as set":          second(e.store.FileStatus("../"+id, sessionA, 0)),
		"chunk to unknown set": second(e.store.WriteChunk("nope", sessionA, 0, 0, strings.NewReader("x"))),
		"chunk to unknown ID":  second(e.store.WriteChunk(id, sessionA, 5, 0, strings.NewReader("x"))),
	} {
		assert.ErrorIs(t, err, ErrNotFound, name)
	}
}

func second[T any](_ T, err error) error {
	return err
}

// Set lifecycle

func (e *env) state(id string) State {
	e.t.Helper()
	return e.store.sets[id].meta.State(e.now, time.Hour, 6*time.Hour)
}

func TestSetStates(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 4)).UploadID
	created := e.now

	assert.Equal(t, StateUploading, e.state(id), "after create")
	e.now = created.Add(time.Minute)
	e.put(id, 0, 0, "0123")
	assert.Equal(t, StateOpen, e.state(id), "after complete")
	e.now = created.Add(time.Minute + time.Hour - time.Second)
	assert.Equal(t, StateOpen, e.state(id), "just before 1 h")
	e.now = created.Add(time.Minute + time.Hour)
	assert.Equal(t, StateClosed, e.state(id), "at 1 h")
}

func TestIncompleteSetClosesAfter6Hours(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	created := e.now

	e.now = created.Add(6*time.Hour - time.Second)
	assert.Equal(t, StateUploading, e.state(id), "before 6 h")
	e.now = created.Add(6 * time.Hour)
	assert.Equal(t, StateClosed, e.state(id), "at 6 h")

	_, err := e.store.WriteChunk(id, sessionA, 0, 4, strings.NewReader("4567"))
	assert.ErrorIs(t, err, ErrClosed, "chunk to a closed set")
	require.NoError(t, e.store.CloseIdleSets())
	assert.Equal(t, StatusIncomplete, e.meta(id).Files[0].Status)
}

func TestIdleSetsAreClosedAtStartup(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	e.now = e.now.Add(7 * time.Hour)

	e.restart()

	assert.Equal(t, StatusIncomplete, e.meta(id).Files[0].Status)
}

func TestStartupSkipsOtherFolders(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("data.bin", 8)).UploadID
	for _, dir := range []string{".upload-only", "not-a-set", "broken"} {
		require.NoError(t, os.Mkdir(filepath.Join(e.dir, dir), 0o750))
	}
	require.NoError(t, os.WriteFile(filepath.Join(e.dir, "broken", "meta.json"), []byte("{"), 0o640))

	e.restart()

	_, err := e.store.FileStatus(id, sessionA, 0)
	assert.NoError(t, err, "the set is not found after restart")
}

// Adding files to a set

func TestAddFilesToOpenSet(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2)).UploadID
	e.put(id, 0, 0, "01")
	e.now = e.now.Add(30 * time.Minute)

	upload, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, []NewFile{file("a.txt", 3), file("b.txt", 3)})
	require.NoError(t, err)

	assert.Equal(t, id, upload.UploadID)
	assert.Equal(t, []FileUpload{{ID: 1, Name: "a (1).txt"}, {ID: 2, Name: "b.txt"}}, upload.Files)
	m := e.meta(id)
	assert.Len(t, m.Files, 3)
	assert.WithinDuration(t, e.now, m.LastActivityAt, 0)
	assert.Equal(t, StateUploading, e.state(id))
}

func TestAddFilesToClosedSet(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2)).UploadID
	e.put(id, 0, 0, "01")
	e.now = e.now.Add(time.Hour)

	_, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, []NewFile{file("b.txt", 3)})
	assert.ErrorIs(t, err, ErrClosed)
}

func TestAddFilesWithChangedForm(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2)).UploadID

	_, err := e.store.AddFiles(id, sessionA, map[string]string{"name": "y", "comments": ""}, []NewFile{file("b.txt", 3)})
	assert.ErrorIs(t, err, ErrClosed)
}

func TestAddFilesRefusesWhenDiskIsFull(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2)).UploadID
	e.free = minFree + 2

	_, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, []NewFile{file("b.txt", 3)})
	assert.ErrorIs(t, err, ErrNoSpace)
	assert.Len(t, e.meta(id).Files, 1)
}

func TestAddFilesRefusesTooManyFiles(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 2), file("b.txt", 2), file("c.txt", 2)).UploadID
	require.NoError(t, e.store.CancelFile(id, sessionA, 2))
	newFiles := func(n int) []NewFile {
		files := make([]NewFile, n)
		for i := range files {
			files[i] = file("new.txt", 1)
		}
		return files
	}

	// cancelled files count too
	_, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, newFiles(maxFiles-3+1))
	var tooMany *TooManyFilesError
	assert.ErrorAs(t, err, &tooMany)
	assert.Len(t, e.meta(id).Files, 3)

	// a resumed file is not a new file
	_, err = e.store.AddFiles(id, sessionA, e.meta(id).Form, append(newFiles(maxFiles-3), file("a.txt", 2)))
	require.NoError(t, err)
	assert.Len(t, e.meta(id).Files, maxFiles)
}

func TestAddFilesResumesMatchingIncompleteFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("video.mp4", 10), file("other.mp4", 4)).UploadID
	e.put(id, 0, 0, "0123")

	// after a page reload, the user selects the same files again
	changed := file("video.mp4", 10)
	changed.LastModified = lastModified.Add(time.Second)
	upload, err := e.store.AddFiles(id, sessionA, e.meta(id).Form,
		[]NewFile{file("video.mp4", 10), file("video.mp4", 10), changed})
	require.NoError(t, err)

	expected := []FileUpload{
		{ID: 0, Name: "video.mp4", Offset: 4}, // resumed
		{ID: 2, Name: "video (1).mp4"},        // the incomplete file was resumed already
		{ID: 3, Name: "video (2).mp4"},        // a different lastModified is a different file
	}
	assert.Equal(t, expected, upload.Files)
	assert.Equal(t, int64(8), e.put(id, 0, 4, "4567").Offset, "continued upload")
}

// Cancelling files

func TestCancelFile(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 8), file("b.bin", 4)).UploadID
	e.put(id, 0, 0, "0123")
	e.put(id, 1, 0, "0123")
	e.now = e.now.Add(time.Minute)

	require.NoError(t, e.store.CancelFile(id, sessionA, 0))

	m := e.meta(id)
	assert.Equal(t, StatusCancelled, m.Files[0].Status)
	assert.WithinDuration(t, e.now, m.LastActivityAt, 0)
	_, err := os.Stat(filepath.Join(e.dir, id, ".partial"))
	assert.ErrorIs(t, err, fs.ErrNotExist, "the partial data was not deleted")
	assert.Equal(t, StateOpen, e.state(id), "a cancelled file must not keep the set uploading")
	assert.NoError(t, e.store.CancelFile(id, sessionA, 0), "cancelling again")
	_, err = e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123"))
	assert.ErrorIs(t, err, ErrCancelled, "chunk to a cancelled file")
}

func TestCancelFileErrors(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 4), file("b.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")

	assert.ErrorIs(t, e.store.CancelFile(id, sessionA, 0), ErrComplete, "complete file")
	assert.ErrorIs(t, e.store.CancelFile(id, sessionB, 1), ErrNotFound, "other session")
	assert.ErrorIs(t, e.store.CancelFile(id, sessionA, 9), ErrNotFound, "unknown file")

	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		_, _ = e.store.WriteChunk(id, sessionA, 1, 0, pr)
		close(done)
	}()
	_, _ = pw.Write([]byte("01"))
	assert.ErrorIs(t, e.store.CancelFile(id, sessionA, 1), ErrBusy, "upload in progress")
	pw.CloseWithError(errors.New("aborted"))
	<-done
	assert.NoError(t, e.store.CancelFile(id, sessionA, 1), "after the upload stopped")
}

func TestCancelledFileIsNotResumed(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 8)).UploadID
	require.NoError(t, e.store.CancelFile(id, sessionA, 0))

	upload, err := e.store.AddFiles(id, sessionA, e.meta(id).Form, []NewFile{file("a.bin", 8)})
	require.NoError(t, err)
	assert.Equal(t, []FileUpload{{ID: 1, Name: "a (1).bin"}}, upload.Files)
}

func TestCancelIncompleteFileOfClosedSet(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	e.now = e.now.Add(7 * time.Hour)
	require.NoError(t, e.store.CloseIdleSets())

	require.NoError(t, e.store.CancelFile(id, sessionA, 0))
	assert.Equal(t, StatusCancelled, e.meta(id).Files[0].Status)
}

// Listing the sets

func TestSets(t *testing.T) {
	e := newEnv(t)
	first := e.create("x", file("a.bin", 4)).UploadID
	e.put(first, 0, 0, "0123")
	e.now = e.now.Add(time.Minute)
	second := e.create("y", file("b.bin", 8), file("c.bin", 4)).UploadID
	e.put(second, 0, 0, "0123")
	_, err := e.store.CreateSet(CreateRequest{Page: "other", Files: []NewFile{file("d", 1)}, Client: Client{SessionHash: sessionA}})
	require.NoError(t, err)
	_, err = e.store.CreateSet(CreateRequest{Page: "me", Files: []NewFile{file("e", 1)}, Client: Client{SessionHash: sessionB}})
	require.NoError(t, err)
	e.now = e.now.Add(time.Minute)

	sets := e.store.Sets(sessionA, "me")

	require.Equal(t, []string{second, first}, uploadIDs(sets), "the sets of this session and page, newest first")
	s := sets[0]
	assert.Equal(t, StateUploading, s.State)
	assert.Equal(t, "y", s.Form["name"])
	assert.Equal(t, e.now.Add(-time.Minute).Add(6*time.Hour), s.ClosesAt)
	assert.Equal(t, []FileInfo{
		{ID: 0, OriginalName: "b.bin", Name: "b.bin", Size: 8, LastModified: lastModified, Status: StatusUploading, Offset: 4},
		{ID: 1, OriginalName: "c.bin", Name: "c.bin", Size: 4, LastModified: lastModified, Status: StatusUploading},
	}, s.Files)
	old := sets[1]
	assert.Equal(t, StateOpen, old.State, "old set")
	assert.Equal(t, e.now.Add(-2*time.Minute).Add(time.Hour), old.ClosesAt, "old set")
	f := old.Files[0]
	assert.Equal(t, StatusComplete, f.Status)
	assert.Equal(t, md5hex("0123"), f.MD5)
	assert.Equal(t, int64(4), f.Offset)
}

func TestSetsShowsIncompleteFilesOfClosedSetsBeforeCloseIdleSets(t *testing.T) {
	e := newEnv(t)
	e.create("x", file("a.bin", 8))
	e.now = e.now.Add(6 * time.Hour)

	sets := e.store.Sets(sessionA, "me")

	assert.Equal(t, StatusIncomplete, sets[0].Files[0].Status)
}
