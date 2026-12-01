package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const metaFile = "meta.json"

// Meta is the content of meta.json in an upload set's folder.
type Meta struct {
	UploadID       string            `json:"uploadId"`
	Page           string            `json:"page"`
	Form           map[string]string `json:"form"`
	CreatedAt      time.Time         `json:"createdAt"`
	LastActivityAt time.Time         `json:"lastActivityAt"`
	Client         Client            `json:"client"`
	Files          []File            `json:"files"`
	Notification   *Notification     `json:"notification,omitempty"`
}

// Client is information about the uploader.
type Client struct {
	IP             string `json:"ip"`
	UserAgent      string `json:"userAgent"`
	AcceptLanguage string `json:"acceptLanguage"`
	// SessionHash is the SHA-256 of the session ID. The raw session ID is never saved.
	SessionHash string `json:"sessionHash"`
}

const (
	StatusUploading  = "uploading"
	StatusComplete   = "complete"
	StatusIncomplete = "incomplete"
	StatusCancelled  = "cancelled"
)

type File struct {
	ID           int        `json:"id"`
	OriginalName string     `json:"originalName"`
	Name         string     `json:"name"`
	Size         int64      `json:"size"`
	LastModified time.Time  `json:"lastModified"`
	Status       string     `json:"status"`
	MD5          string     `json:"md5"`
	StartedAt    time.Time  `json:"startedAt"`
	CompletedAt  *time.Time `json:"completedAt,omitempty"`
}

type Notification struct {
	SentAt time.Time `json:"sentAt"`
}

// State is the state of an upload set. It is calculated from meta.json and the clock.
type State string

const (
	// StateUploading: some file is not complete, and the set has had activity recently.
	StateUploading State = "uploading"
	// StateOpen: all files are complete, and the set accepts more files for a while.
	StateOpen State = "open"
	// StateClosed: the set accepts no more files.
	StateClosed State = "closed"
)

// State calculates the state of the set at the time now.
func (m *Meta) State(now time.Time, openDuration, incompleteTimeout time.Duration) State {
	if now.Before(m.ClosesAt(openDuration, incompleteTimeout)) {
		if m.allDone() {
			return StateOpen
		}
		return StateUploading
	}
	return StateClosed
}

// ClosesAt is the time when the set closes, if it has no more activity.
func (m *Meta) ClosesAt(openDuration, incompleteTimeout time.Duration) time.Time {
	if m.allDone() {
		return m.LastActivityAt.Add(openDuration)
	}
	return m.LastActivityAt.Add(incompleteTimeout)
}

// allDone tells whether every file is complete or cancelled.
func (m *Meta) allDone() bool {
	for _, f := range m.Files {
		if f.Status != StatusComplete && f.Status != StatusCancelled {
			return false
		}
	}
	return true
}

func (m *Meta) file(id int) *File {
	if id < 0 || id >= len(m.Files) {
		return nil
	}
	return &m.Files[id]
}

func readMeta(dir string) (*Meta, error) {
	data, err := os.ReadFile(filepath.Join(dir, metaFile))
	if err != nil {
		return nil, err
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func writeMeta(dir string, m *Meta) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, metaFile), append(data, '\n'))
}

// writeFileAtomic writes a temporary file in the same folder, syncs it to disk and renames it,
// so that a reader never sees a half-written file, even after a crash.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails after the rename, which is OK
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(filePerm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
