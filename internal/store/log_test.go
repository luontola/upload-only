package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// assertLog checks the log lines since the last call. In want, ID is the upload ID.
func (e *env) assertLog(uploadID string, want ...string) {
	e.t.Helper()
	got := strings.ReplaceAll(e.log.String(), uploadID, "ID")
	e.log.Reset()
	wantText := ""
	for _, line := range want {
		wantText += line + "\n"
	}
	if got != wantText {
		e.t.Errorf("log\ngot:\n%swant:\n%s", got, wantText)
	}
}

func TestLogUpload(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 6), file("b.bin", 2000)).UploadID
	e.assertLog(id, `Upload set ID: created, 2 files, 2.0 kB, from 203.0.113.1`)

	e.now = e.now.Add(time.Minute) // the file waits in the browser's queue
	e.put(id, 0, 0, "0123")
	e.assertLog(id, `Upload set ID: file 0 "a.bin" started, 6 B`)

	e.now = e.now.Add(90 * time.Second)
	e.put(id, 0, 4, "45")
	e.assertLog(id, `Upload set ID: file 0 "a.bin" completed, 6 B in 1m30s`)

	e.put(id, 0, 6, "") // the client did not get the response, and tries again
	e.assertLog(id)
}

func TestLogEmptyFiles(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.txt", 0)).UploadID
	e.assertLog(id,
		`Upload set ID: created, 1 file, 0 B, from 203.0.113.1`,
		`Upload set ID: file 0 "a.txt" completed, 0 B`)

	_, err := e.store.AddFiles(id, sessionA, map[string]string{"name": "x", "comments": ""}, []NewFile{file("b.txt", 0)})
	if err != nil {
		t.Fatal(err)
	}
	e.assertLog(id, `Upload set ID: file 1 "b.txt" completed, 0 B`)
}

func TestLogStartedOnlyOnceWhenTheFirstChunkIsTriedAgain(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 4)).UploadID
	e.log.Reset()

	_, err := e.store.WriteChunk(id, sessionA, 0, 0, &failingReader{})
	if err == nil {
		t.Fatal("no error")
	}
	e.assertLog(id, `Upload set ID: file 0 "a.bin" started, 4 B`)

	e.put(id, 0, 0, "0123")
	e.assertLog(id, `Upload set ID: file 0 "a.bin" completed, 4 B in 0s`)
}

func TestLogCompletedAfterRestartHasNoDuration(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 6)).UploadID
	e.put(id, 0, 0, "0123")
	e.restart()
	e.log.Reset()

	e.put(id, 0, 4, "45")

	e.assertLog(id, `Upload set ID: file 0 "a.bin" completed, 6 B`)
}

func TestLogCancelled(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 6)).UploadID
	e.log.Reset()

	for range 2 { // cancelling again does nothing
		if err := e.store.CancelFile(id, sessionA, 0); err != nil {
			t.Fatal(err)
		}
	}

	e.assertLog(id, `Upload set ID: file 0 "a.bin" cancelled`)
}

func TestLogIncomplete(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 6), file("b.bin", 4), file("c.bin", 8)).UploadID
	e.put(id, 0, 0, "0123")
	e.put(id, 1, 0, "0123")
	e.log.Reset()

	e.now = e.now.Add(6 * time.Hour)
	for range 2 { // each file is logged only once
		if err := e.store.CloseIdleSets(); err != nil {
			t.Fatal(err)
		}
	}

	e.assertLog(id,
		`Upload set ID: file 0 "a.bin" incomplete, 4 / 6 B`,
		`Upload set ID: file 2 "c.bin" incomplete, 0 / 8 B`)
}

func TestInvalidSetIsNotLoggedAsCreated(t *testing.T) {
	e := newEnv(t)
	_, err := e.store.CreateSet(CreateRequest{Page: "me"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("got %v", err)
	}
	e.assertLog("ID")
}

func TestLogNotEnoughDiskSpace(t *testing.T) {
	e := newEnv(t)
	id := e.create("x", file("a.bin", 6)).UploadID
	e.log.Reset()
	req := CreateRequest{Page: "me", Files: []NewFile{file("b.bin", 2000)}}

	e.free = 2500
	for range 3 {
		if _, err := e.store.CreateSet(req); !errors.Is(err, ErrNoSpace) {
			t.Fatalf("got %v", err)
		}
	}
	e.assertLog(id, `WARNING: upload refused, not enough disk space: 2.5 kB free, 2.0 kB needed, MIN_FREE_BYTES is 1.0 kB`)

	e.now = e.now.Add(time.Minute)
	e.free = 900
	if _, err := e.store.WriteChunk(id, sessionA, 0, 0, strings.NewReader("0123")); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("got %v", err)
	}
	e.assertLog(id, `WARNING: upload refused, not enough disk space: 900 B free, MIN_FREE_BYTES is 1.0 kB`+
		` (similar warnings not logged since the last one: 2)`)
}
