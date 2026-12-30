package store

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func uploadIDs(sets []SetInfo) []string {
	var ids []string
	for _, s := range sets {
		ids = append(ids, s.UploadID)
	}
	return ids
}

func TestUnnotified(t *testing.T) {
	e := newEnv(t)
	closed := e.create("closed", file("a.bin", 4)).UploadID
	e.put(closed, 0, 0, "0123")
	e.now = e.now.Add(time.Second)
	abandoned := e.create("abandoned", file("b.bin", 8)).UploadID
	e.put(abandoned, 0, 0, "0123")
	e.now = e.now.Add(6 * time.Hour)
	open := e.create("open", file("c.bin", 4)).UploadID
	e.put(open, 0, 0, "0123")

	sets, active := e.store.Unnotified()

	if want := []string{closed, abandoned}; !slices.Equal(uploadIDs(sets), want) || active != 1 {
		t.Fatalf("got %v, active %d; want %v, active 1", uploadIDs(sets), active, want)
	}
	if s := sets[1]; s.Page != "me" || s.Files[0].Status != StatusIncomplete || s.Files[0].Offset != 4 {
		t.Errorf("abandoned set: got %+v", s)
	}

	e.now = e.now.Add(time.Hour)
	if _, active := e.store.Unnotified(); active != 0 {
		t.Error("no set is active after the open set closes")
	}
}

func TestMarkNotified(t *testing.T) {
	e := newEnv(t)
	first := e.create("first", file("a.bin", 0)).UploadID
	second := e.create("second", file("b.bin", 0)).UploadID
	e.now = e.now.Add(time.Hour)
	sentAt := e.now.Add(1500 * time.Millisecond)

	if err := e.store.MarkNotified([]string{first, "unknown"}, sentAt); err != nil {
		t.Fatal(err)
	}

	if sets, _ := e.store.Unnotified(); !slices.Equal(uploadIDs(sets), []string{second}) {
		t.Errorf("unnotified: got %v, want only %s", uploadIDs(sets), second)
	}
	if n := e.meta(first).Notification; n == nil || !n.SentAt.Equal(sentAt.Truncate(time.Second)) {
		t.Errorf("meta.json: got notification %+v", n)
	}
	e.restart()
	if sets, _ := e.store.Unnotified(); !slices.Equal(uploadIDs(sets), []string{second}) {
		t.Errorf("after a restart: got %v, want only %s", uploadIDs(sets), second)
	}
}

func TestDeletedSetFolderIsSkipped(t *testing.T) {
	e := newEnv(t)
	deleted := e.create("deleted", file("a.bin", 4)).UploadID // active
	kept := e.create("kept", file("b.bin", 0)).UploadID
	e.now = e.now.Add(time.Hour)
	if err := os.RemoveAll(filepath.Join(e.dir, deleted)); err != nil {
		t.Fatal(err)
	}

	sets, active := e.store.Unnotified()
	if !slices.Equal(uploadIDs(sets), []string{kept}) || active != 0 {
		t.Errorf("got %v, active %d; want only %s, active 0", uploadIDs(sets), active, kept)
	}
	if err := e.store.MarkNotified([]string{deleted, kept}, e.now); err != nil {
		t.Errorf("got %v, want no error for a deleted folder", err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, deleted)); !os.IsNotExist(err) {
		t.Errorf("the deleted folder was made again: %v", err)
	}
}

func TestDiskUsage(t *testing.T) {
	e := newEnv(t)
	complete := e.create("complete", file("a.bin", 4)).UploadID
	e.put(complete, 0, 0, "0123")
	partial := e.create("partial", file("b.bin", 8), file("c.bin", 8)).UploadID
	e.put(partial, 0, 0, "0123")
	e.put(partial, 1, 0, "01234567")
	if err := e.store.WriteAppState(AppState{LastSentAt: e.now}); err != nil {
		t.Fatal(err)
	}
	metaSize := func(id string) int64 {
		info, err := os.Stat(filepath.Join(e.dir, id, metaFile))
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	partialStateSize := func() int64 {
		info, err := os.Stat(statePath(filepath.Join(e.dir, partial), 0))
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}

	u, err := e.store.DiskUsage()
	if err != nil {
		t.Fatal(err)
	}

	want := []SetUsage{
		{UploadID: complete, Bytes: metaSize(complete) + 4},
		{UploadID: partial, Bytes: metaSize(partial) + 8 + 4 + partialStateSize(), PartialBytes: 4 + partialStateSize()},
	}
	slices.SortFunc(want, func(a, b SetUsage) int { return strings.Compare(a.UploadID, b.UploadID) })
	if !slices.Equal(u.Sets, want) || u.Total != want[0].Bytes+want[1].Bytes {
		t.Errorf("got %+v\nwant %+v", u, want)
	}
}

func TestAppState(t *testing.T) {
	e := newEnv(t)
	if state, err := e.store.ReadAppState(); err != nil || state != (AppState{}) {
		t.Fatalf("at first: got %+v, %v; want empty", state, err)
	}

	sentAt := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	if err := e.store.WriteAppState(AppState{LastSentAt: sentAt}); err != nil {
		t.Fatal(err)
	}
	e.restart()

	if state, err := e.store.ReadAppState(); err != nil || !state.LastSentAt.Equal(sentAt) {
		t.Errorf("got %+v, %v", state, err)
	}
	if got := e.readFile(".upload-only", "state.json"); got != "{\n  \"lastSentAt\": \"2026-12-01T08:00:00Z\"\n}\n" {
		t.Errorf("state.json: got %q", got)
	}
}
