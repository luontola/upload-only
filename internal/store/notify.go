package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The data for the daily notification email (Phase 5 in docs/plan.md).

// Unnotified returns the closed sets that were not in a daily email, oldest first, and tells
// whether some set is active (uploading or open). It skips the sets whose folder was deleted.
func (s *Store) Unnotified() (sets []SetInfo, active bool) {
	for _, st := range s.allSets() {
		st.mu.Lock()
		if folderExists(st.dir) {
			switch {
			case s.state(st) != StateClosed:
				active = true
			case st.meta.Notification == nil:
				sets = append(sets, s.setInfo(st))
			}
		}
		st.mu.Unlock()
	}
	return sets, active
}

// MarkNotified saves in meta.json that the sets were in the daily email sent at the time at.
// It skips the sets that do not exist, or whose folder was deleted.
func (s *Store) MarkNotified(uploadIDs []string, at time.Time) error {
	s.mu.Lock()
	var sets []*set
	for _, id := range uploadIDs {
		if st := s.sets[id]; st != nil {
			sets = append(sets, st)
		}
	}
	s.mu.Unlock()
	var errs []error
	for _, st := range sets {
		st.mu.Lock()
		if folderExists(st.dir) {
			old := st.meta.Notification
			st.meta.Notification = &Notification{SentAt: at.Truncate(time.Second)}
			if err := writeMeta(st.dir, &st.meta); err != nil {
				st.meta.Notification = old
				errs = append(errs, err)
			}
		}
		st.mu.Unlock()
	}
	return errors.Join(errs...)
}

// allSets returns all sets, oldest first.
func (s *Store) allSets() []*set {
	s.mu.Lock()
	all := slices.Collect(maps.Values(s.sets))
	s.mu.Unlock()
	slices.SortFunc(all, func(a, b *set) int {
		return cmp.Or(a.meta.CreatedAt.Compare(b.meta.CreatedAt), strings.Compare(a.meta.UploadID, b.meta.UploadID))
	})
	return all
}

// folderExists tells whether the set's folder is still on disk. The owner can delete
// a set's folder after they took the files.
func folderExists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, metaFile))
	return !errors.Is(err, fs.ErrNotExist)
}

// FreeBytes returns the free disk space of the data folder.
func (s *Store) FreeBytes() (int64, error) {
	return s.opts.FreeBytes(s.opts.Dir)
}

// Usage is the disk space that the upload sets use.
type Usage struct {
	// Total is the size of all files in the set folders.
	Total int64
	// Sets has each set folder, by name (the upload ID).
	Sets []SetUsage
}

type SetUsage struct {
	UploadID string
	// Bytes is the size of all files in the folder.
	Bytes int64
	// PartialBytes is the size of the data of incomplete files (the .partial folder).
	PartialBytes int64
}

// DiskUsage reads the sizes of the files in the set folders on disk. Other files in the
// data folder, e.g. the app's own .upload-only folder, are not counted.
func (s *Store) DiskUsage() (Usage, error) {
	var u Usage
	entries, err := os.ReadDir(s.opts.Dir)
	if err != nil {
		return u, err
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		su := SetUsage{UploadID: e.Name()}
		dir := filepath.Join(s.opts.Dir, e.Name())
		partial := filepath.Join(dir, partialDir)
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // e.g. a .part file that was renamed when its upload was complete
			}
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			} else if err != nil {
				return err
			}
			su.Bytes += info.Size()
			if strings.HasPrefix(path, partial+string(filepath.Separator)) {
				su.PartialBytes += info.Size()
			}
			return nil
		})
		if err != nil {
			return u, err
		}
		u.Total += su.Bytes
		u.Sets = append(u.Sets, su)
	}
	return u, nil
}

const (
	appStateDir  = ".upload-only"
	appStateFile = "state.json"
)

// AppState is the app's own state, in .upload-only/state.json in the data folder.
type AppState struct {
	// LastSummaryDate is the date (yyyy-mm-dd, server time zone) of the last daily email.
	LastSummaryDate string `json:"lastSummaryDate,omitempty"`
}

// ReadAppState reads the app state. If there is none yet, the result is empty.
func (s *Store) ReadAppState() (AppState, error) {
	var state AppState
	data, err := os.ReadFile(filepath.Join(s.opts.Dir, appStateDir, appStateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	} else if err != nil {
		return state, err
	}
	err = json.Unmarshal(data, &state)
	return state, err
}

// WriteAppState saves the app state.
func (s *Store) WriteAppState(state AppState) error {
	dir := filepath.Join(s.opts.Dir, appStateDir)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, appStateFile), append(data, '\n'))
}
