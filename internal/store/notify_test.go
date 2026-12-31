package store

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

	require.Equal(t, []string{closed, abandoned}, uploadIDs(sets))
	require.Equal(t, 1, active, "active")
	s := sets[1]
	assert.Equal(t, "me", s.Page, "abandoned set")
	require.Len(t, s.Files, 1, "abandoned set")
	assert.Equal(t, StatusIncomplete, s.Files[0].Status, "abandoned set")
	assert.Equal(t, int64(4), s.Files[0].Offset, "abandoned set")

	e.now = e.now.Add(time.Hour)
	_, active = e.store.Unnotified()
	assert.Equal(t, 0, active, "no set is active after the open set closes")
}

func TestMarkNotified(t *testing.T) {
	e := newEnv(t)
	first := e.create("first", file("a.bin", 0)).UploadID
	second := e.create("second", file("b.bin", 0)).UploadID
	e.now = e.now.Add(time.Hour)
	sentAt := e.now.Add(1500 * time.Millisecond)

	require.NoError(t, e.store.MarkNotified([]string{first, "unknown"}, sentAt))

	sets, _ := e.store.Unnotified()
	assert.Equal(t, []string{second}, uploadIDs(sets), "unnotified")
	n := e.meta(first).Notification
	require.NotNil(t, n, "meta.json")
	assert.WithinDuration(t, sentAt.Truncate(time.Second), n.SentAt, 0, "meta.json")
	e.restart()
	sets, _ = e.store.Unnotified()
	assert.Equal(t, []string{second}, uploadIDs(sets), "after a restart")
}

func TestDeletedSetFolderIsSkipped(t *testing.T) {
	e := newEnv(t)
	deleted := e.create("deleted", file("a.bin", 4)).UploadID // active
	kept := e.create("kept", file("b.bin", 0)).UploadID
	e.now = e.now.Add(time.Hour)
	require.NoError(t, os.RemoveAll(filepath.Join(e.dir, deleted)))

	sets, active := e.store.Unnotified()
	assert.Equal(t, []string{kept}, uploadIDs(sets))
	assert.Equal(t, 0, active, "active")
	assert.NoError(t, e.store.MarkNotified([]string{deleted, kept}, e.now), "no error for a deleted folder")
	_, err := os.Stat(filepath.Join(e.dir, deleted))
	assert.ErrorIs(t, err, fs.ErrNotExist, "the deleted folder was made again")
}

func TestDiskUsage(t *testing.T) {
	e := newEnv(t)
	complete := e.create("complete", file("a.bin", 4)).UploadID
	e.put(complete, 0, 0, "0123")
	partial := e.create("partial", file("b.bin", 8), file("c.bin", 8)).UploadID
	e.put(partial, 0, 0, "0123")
	e.put(partial, 1, 0, "01234567")
	require.NoError(t, e.store.WriteAppState(AppState{LastSentAt: e.now}))
	metaSize := func(id string) int64 {
		info, err := os.Stat(filepath.Join(e.dir, id, metaFile))
		require.NoError(t, err)
		return info.Size()
	}
	partialStateSize := func() int64 {
		info, err := os.Stat(statePath(filepath.Join(e.dir, partial), 0))
		require.NoError(t, err)
		return info.Size()
	}

	u, err := e.store.DiskUsage()
	require.NoError(t, err)

	expected := []SetUsage{
		{UploadID: complete, Bytes: metaSize(complete) + 4},
		{UploadID: partial, Bytes: metaSize(partial) + 8 + 4 + partialStateSize(), PartialBytes: 4 + partialStateSize()},
	}
	slices.SortFunc(expected, func(a, b SetUsage) int { return strings.Compare(a.UploadID, b.UploadID) })
	assert.Equal(t, Usage{Sets: expected, Total: expected[0].Bytes + expected[1].Bytes}, u)
}

func TestAppState(t *testing.T) {
	e := newEnv(t)
	state, err := e.store.ReadAppState()
	require.NoError(t, err)
	require.Equal(t, AppState{}, state, "at first")

	sentAt := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	require.NoError(t, e.store.WriteAppState(AppState{LastSentAt: sentAt}))
	e.restart()

	state, err = e.store.ReadAppState()
	assert.NoError(t, err)
	assert.Equal(t, AppState{LastSentAt: sentAt}, state)
	assert.Equal(t, "{\n  \"lastSentAt\": \"2026-12-01T08:00:00Z\"\n}\n", e.readFile(".upload-only", "state.json"), "state.json")
}
