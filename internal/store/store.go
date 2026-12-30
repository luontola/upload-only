// Package store keeps the upload sets on disk: one folder for each set, with meta.json and the files.
package store

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/luontola/upload-only/internal/names"
	"github.com/luontola/upload-only/internal/ratelog"
)

const (
	dirPerm  = 0o750
	filePerm = 0o640
	// maxOriginalNameBytes limits the file name from the client, which is saved in meta.json
	// and shown in the email. Browsers give names of at most about 255 bytes.
	maxOriginalNameBytes = 1024
	// activitySaveInterval limits how often a chunk upload writes lastActivityAt to meta.json.
	activitySaveInterval = 10 * time.Second
)

var (
	ErrNotFound  = errors.New("not found")
	ErrClosed    = errors.New("the upload set is closed")
	ErrNoSpace   = errors.New("not enough free disk space")
	ErrBusy      = errors.New("an upload of this file is already in progress")
	ErrTooLarge  = errors.New("the data is larger than the file")
	ErrInvalid   = errors.New("invalid request")
	ErrCancelled = errors.New("the file upload was cancelled")
	ErrComplete  = errors.New("the file is complete already")
)

// OffsetError tells that the client sent a chunk at the wrong offset.
// The client must continue from Offset.
type OffsetError struct {
	Offset int64
}

func (e *OffsetError) Error() string {
	return fmt.Sprintf("wrong offset: the upload continues from offset %d", e.Offset)
}

// TooManyFilesError tells that the set would have more than Max files.
type TooManyFilesError struct {
	Max int
}

func (e *TooManyFilesError) Error() string {
	return fmt.Sprintf("an upload set can have at most %d files", e.Max)
}

type Options struct {
	Dir                  string
	ChunkSize            int64
	MinFreeBytes         int64
	SetOpenDuration      time.Duration
	IncompleteSetTimeout time.Duration
	// MaxFiles is the maximum number of files in a set, cancelled files included.
	// It limits the work and the size of meta.json and the email.
	MaxFiles int
	// Now is the clock. The default is time.Now.
	Now func() time.Time
	// FreeBytes returns the free disk space. The default is DiskFree.
	FreeBytes func(dir string) (int64, error)
	// Logger is for the upload events. The default is log.Default().
	Logger *log.Logger
}

type Store struct {
	opts Options
	// noSpaceLog is for the uploads that are refused because the disk is almost full.
	noSpaceLog *ratelog.Logger

	mu        sync.Mutex
	sets      map[string]*set   // by upload ID
	bySession map[string][]*set // by session hash, oldest first
}

type set struct {
	dir string

	mu   sync.Mutex
	meta Meta
	// savedActivityAt is meta.LastActivityAt as it is in meta.json on disk.
	savedActivityAt time.Time
	// busy has the IDs of the files that have a chunk upload in progress.
	busy map[int]bool
	// startedAt has the times when the uploads of the files started, for the log. It is not saved.
	// StartedAt in meta.json is different: it includes the wait in the browser's queue.
	startedAt map[int]time.Time
}

// validate finds the options that a caller forgot to set, or set to an invalid value.
func (o *Options) validate() error {
	var errs []error
	if o.Dir == "" {
		errs = append(errs, errors.New("Dir is empty"))
	}
	if o.ChunkSize <= 0 {
		errs = append(errs, fmt.Errorf("ChunkSize must be > 0, got %d", o.ChunkSize))
	}
	if o.MinFreeBytes < 0 {
		errs = append(errs, fmt.Errorf("MinFreeBytes must be >= 0, got %d", o.MinFreeBytes))
	}
	if o.MaxFiles <= 0 {
		errs = append(errs, fmt.Errorf("MaxFiles must be > 0, got %d", o.MaxFiles))
	}
	if o.SetOpenDuration <= 0 {
		errs = append(errs, fmt.Errorf("SetOpenDuration must be > 0, got %s", o.SetOpenDuration))
	}
	if o.IncompleteSetTimeout <= 0 {
		errs = append(errs, fmt.Errorf("IncompleteSetTimeout must be > 0, got %s", o.IncompleteSetTimeout))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("store options: %w", err)
	}
	return nil
}

// Open reads the upload sets in opts.Dir, so that uploads can continue after a restart.
func Open(opts Options) (*Store, error) {
	if err := opts.validate(); err != nil {
		return nil, err
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.FreeBytes == nil {
		opts.FreeBytes = DiskFree
	}
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	s := &Store{
		opts:       opts,
		noSpaceLog: ratelog.New(opts.Logger, opts.Now),
		sets:       map[string]*set{},
		bySession:  map[string][]*set{},
	}
	if err := os.MkdirAll(opts.Dir, dirPerm); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(opts.Dir)
	if err != nil {
		return nil, err
	}
	var loaded []*set
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(opts.Dir, e.Name())
		m, err := readMeta(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue // not an upload set
		}
		if err != nil {
			opts.Logger.Printf("Skipping the upload set %s: %v", dir, err)
			continue
		}
		loaded = append(loaded, &set{dir: dir, meta: *m, savedActivityAt: m.LastActivityAt,
			busy: map[int]bool{}, startedAt: map[int]time.Time{}})
	}
	slices.SortFunc(loaded, func(a, b *set) int { return a.meta.CreatedAt.Compare(b.meta.CreatedAt) })
	for _, st := range loaded {
		s.add(st)
	}
	if err := s.CloseIdleSets(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) add(st *set) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sets[st.meta.UploadID] = st
	hash := st.meta.Client.SessionHash
	s.bySession[hash] = append(s.bySession[hash], st)
}

// now is the time to save in meta.json. Seconds are enough there.
func (s *Store) now() time.Time {
	return s.opts.Now().Truncate(time.Second)
}

func (s *Store) state(st *set) State {
	return st.meta.State(s.opts.Now(), s.opts.SetOpenDuration, s.opts.IncompleteSetTimeout)
}

// lookup returns the set if it exists and the session owns it.
func (s *Store) lookup(uploadID, sessionHash string) (*set, error) {
	s.mu.Lock()
	st := s.sets[uploadID]
	s.mu.Unlock()
	if st == nil || st.meta.Client.SessionHash != sessionHash {
		return nil, ErrNotFound
	}
	return st, nil
}

// NewFile is a file that the client wants to upload.
type NewFile struct {
	Name         string
	Size         int64
	LastModified time.Time
}

type CreateRequest struct {
	Page string
	Form map[string]string
	// FolderName is the value of the page's folderName field, not sanitized. It can be empty.
	FolderName string
	Files      []NewFile
	Client     Client
}

// Upload tells the client where to upload the files.
type Upload struct {
	UploadID  string       `json:"uploadId"`
	ChunkSize int64        `json:"chunkSize"`
	Files     []FileUpload `json:"files"`
}

type FileUpload struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Offset   int64  `json:"offset"`
	Complete bool   `json:"complete"`
}

func (s *Store) validateFiles(files []NewFile) (int64, error) {
	if len(files) == 0 {
		return 0, fmt.Errorf("%w: no files", ErrInvalid)
	}
	if len(files) > s.opts.MaxFiles {
		return 0, &TooManyFilesError{Max: s.opts.MaxFiles}
	}
	var total int64
	for _, f := range files {
		if f.Size < 0 || total+f.Size < total {
			return 0, fmt.Errorf("%w: invalid file size %d", ErrInvalid, f.Size)
		}
		if len(f.Name) > maxOriginalNameBytes {
			return 0, fmt.Errorf("%w: the file name is longer than %d bytes", ErrInvalid, maxOriginalNameBytes)
		}
		total += f.Size
	}
	return total, nil
}

func (s *Store) checkFreeSpace(needed int64) error {
	free, err := s.opts.FreeBytes(s.opts.Dir)
	if err != nil {
		return fmt.Errorf("check free disk space: %w", err)
	}
	if free-needed < s.opts.MinFreeBytes {
		s.logNoSpace(free, needed)
		return ErrNoSpace
	}
	return nil
}

// CreateSet makes a new upload set for the files.
func (s *Store) CreateSet(req CreateRequest) (*Upload, error) {
	total, err := s.validateFiles(req.Files)
	if err != nil {
		return nil, err
	}
	if err := s.checkFreeSpace(total); err != nil {
		return nil, err
	}

	now := s.now()
	uploadID, dir, err := s.makeSetDir(now, names.FolderName(req.FolderName))
	if err != nil {
		return nil, err
	}
	st := &set{
		dir: dir,
		meta: Meta{
			UploadID:       uploadID,
			Page:           req.Page,
			Form:           req.Form,
			CreatedAt:      now,
			LastActivityAt: now,
			Client:         req.Client,
			Files:          []File{},
		},
		savedActivityAt: now,
		busy:            map[int]bool{},
		startedAt:       map[int]time.Time{},
	}
	upload, err := s.addFiles(st, req.Files, now)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	s.logCreated(st, total)
	s.logEmptyFiles(st, upload)
	s.add(st)
	return upload, nil
}

// makeSetDir makes the folder of a new set. The folder name is the upload ID:
// <yyyy-mm-dd>_<HHMMSS>_<name>_<rand4>, or without the name part if it is empty.
func (s *Store) makeSetDir(now time.Time, name string) (uploadID, dir string, err error) {
	prefix := now.Format("2006-01-02_150405") + "_"
	if name != "" {
		prefix += name + "_"
	}
	for range 100 {
		uploadID = prefix + randomSuffix()
		dir = filepath.Join(s.opts.Dir, uploadID)
		err = os.Mkdir(dir, dirPerm)
		if !errors.Is(err, fs.ErrExist) {
			return uploadID, dir, err
		}
	}
	return "", "", fmt.Errorf("make a folder for %s: %w", prefix, err)
}

func randomSuffix() string {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 4)
	for i := range b {
		b[i] = chars[randIndex(len(chars))]
	}
	return string(b)
}

func randIndex(n int) int {
	var b [1]byte
	for {
		_, _ = rand.Read(b[:]) // never returns an error
		// reject the values that would make the distribution uneven
		if int(b[0]) < 256-256%n {
			return int(b[0]) % n
		}
	}
}

// AddFiles adds files to a set that is not closed. If a file matches an incomplete file
// in the set (same original name, size and last modified time), the upload of that file
// continues from where it was. If the set is closed, or the form values are different,
// the result is ErrClosed, and the client must make a new set.
func (s *Store) AddFiles(uploadID, sessionHash string, form map[string]string, files []NewFile) (*Upload, error) {
	if _, err := s.validateFiles(files); err != nil {
		return nil, err
	}
	st, err := s.lookup(uploadID, sessionHash)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if s.state(st) == StateClosed || !maps.Equal(st.meta.Form, form) {
		return nil, ErrClosed
	}
	upload, err := s.addFiles(st, files, s.now())
	if err != nil {
		return nil, err
	}
	s.logEmptyFiles(st, upload)
	return upload, nil
}

// addFiles adds the files to the set and saves meta.json. The caller must hold st.mu,
// or be the only user of st.
func (s *Store) addFiles(st *set, files []NewFile, now time.Time) (*Upload, error) {
	taken := names.NewSet(metaFile)
	for _, f := range st.meta.Files {
		taken.Add(f.Name)
	}

	upload := &Upload{UploadID: st.meta.UploadID, ChunkSize: s.opts.ChunkSize}
	var newFiles []File
	var needed int64
	resumed := map[int]bool{}
	for _, nf := range files {
		if f := st.findResumable(nf, resumed); f != nil {
			resumed[f.ID] = true
			ps, err := readPartial(st.dir, f.ID)
			if err != nil {
				return nil, err
			}
			needed += f.Size - ps.Offset
			upload.Files = append(upload.Files, FileUpload{ID: f.ID, Name: f.Name, Offset: ps.Offset})
			continue
		}
		f := File{
			ID:           len(st.meta.Files) + len(newFiles),
			OriginalName: nf.Name,
			Name:         taken.Add(names.FileName(nf.Name)),
			Size:         nf.Size,
			LastModified: nf.LastModified,
			Status:       StatusUploading,
			StartedAt:    now,
		}
		needed += f.Size
		newFiles = append(newFiles, f)
		upload.Files = append(upload.Files, FileUpload{ID: f.ID, Name: f.Name, Complete: f.Size == 0})
	}
	if len(st.meta.Files)+len(newFiles) > s.opts.MaxFiles {
		return nil, &TooManyFilesError{Max: s.opts.MaxFiles}
	}
	if err := s.checkFreeSpace(needed); err != nil {
		return nil, err
	}
	for i := range newFiles {
		if newFiles[i].Size == 0 {
			if err := completeEmptyFile(st.dir, &newFiles[i], now); err != nil {
				return nil, err
			}
		}
	}

	st.meta.Files = append(st.meta.Files, newFiles...)
	st.meta.LastActivityAt = now
	if err := writeMeta(st.dir, &st.meta); err != nil {
		st.meta.Files = st.meta.Files[:len(st.meta.Files)-len(newFiles)]
		return nil, err
	}
	st.savedActivityAt = now
	return upload, nil
}

// findResumable returns an incomplete file of the set that matches nf, and is not in skip.
func (st *set) findResumable(nf NewFile, skip map[int]bool) *File {
	for i := range st.meta.Files {
		f := &st.meta.Files[i]
		if f.Status == StatusUploading && !skip[f.ID] &&
			f.OriginalName == nf.Name && f.Size == nf.Size && f.LastModified.Equal(nf.LastModified) {
			return f
		}
	}
	return nil
}

// CloseIdleSets marks the incomplete files of closed sets as incomplete.
// Their partial data stays in the set's .partial folder.
func (s *Store) CloseIdleSets() error {
	s.mu.Lock()
	all := slices.Collect(maps.Values(s.sets))
	s.mu.Unlock()
	var errs []error
	for _, st := range all {
		st.mu.Lock()
		if s.state(st) == StateClosed {
			changed := false
			for i := range st.meta.Files {
				if st.meta.Files[i].Status == StatusUploading {
					st.meta.Files[i].Status = StatusIncomplete
					s.logIncomplete(st, &st.meta.Files[i])
					changed = true
				}
			}
			if changed {
				if err := writeMeta(st.dir, &st.meta); err != nil {
					errs = append(errs, err)
				}
			}
		}
		st.mu.Unlock()
	}
	return errors.Join(errs...)
}

// SetOpenDuration is how long a set with only complete files accepts more files.
func (s *Store) SetOpenDuration() time.Duration {
	return s.opts.SetOpenDuration
}

// IncompleteSetTimeout is how long a set with incomplete files stays open without activity.
func (s *Store) IncompleteSetTimeout() time.Duration {
	return s.opts.IncompleteSetTimeout
}

// ChunkSize is the upload chunk size that the server tells the client.
func (s *Store) ChunkSize() int64 {
	return s.opts.ChunkSize
}

// CancelFile cancels the upload of a file that is not complete, and deletes its partial data.
// Cancelling a cancelled file again is OK.
func (s *Store) CancelFile(uploadID, sessionHash string, fileID int) error {
	st, err := s.lookup(uploadID, sessionHash)
	if err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	f := st.meta.file(fileID)
	switch {
	case f == nil:
		return ErrNotFound
	case f.Status == StatusComplete:
		return ErrComplete
	case f.Status == StatusCancelled:
		return nil
	case st.busy[fileID]:
		return ErrBusy
	}
	for _, path := range []string{partPath(st.dir, fileID), statePath(st.dir, fileID)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	_ = os.Remove(filepath.Join(st.dir, partialDir)) // fails if other files are uploading, which is OK
	f.Status = StatusCancelled
	st.meta.LastActivityAt = s.now()
	if err := writeMeta(st.dir, &st.meta); err != nil {
		return err
	}
	st.savedActivityAt = st.meta.LastActivityAt
	s.logCancelled(st, f)
	return nil
}

// SetInfo is an upload set as the upload page shows it.
type SetInfo struct {
	UploadID  string
	Page      string
	Form      map[string]string
	CreatedAt time.Time
	State     State
	// ClosesAt is the time when the set closes, if it has no more activity.
	ClosesAt time.Time
	// ClosesIn is the time from now to ClosesAt, by the store's clock.
	ClosesIn time.Duration
	Files    []FileInfo
}

type FileInfo struct {
	ID           int
	OriginalName string
	Name         string
	Size         int64
	LastModified time.Time
	Status       string
	MD5          string
	// Offset is the number of bytes uploaded.
	Offset int64
}

// Sets returns the session's upload sets on the page, newest first.
func (s *Store) Sets(sessionHash, page string) []SetInfo {
	s.mu.Lock()
	sets := slices.Clone(s.bySession[sessionHash])
	s.mu.Unlock()
	var result []SetInfo
	for _, st := range slices.Backward(sets) {
		st.mu.Lock()
		if st.meta.Page == page {
			result = append(result, s.setInfo(st))
		}
		st.mu.Unlock()
	}
	return result
}

// setInfo describes the set. The caller must hold st.mu.
func (s *Store) setInfo(st *set) SetInfo {
	m := &st.meta
	info := SetInfo{
		UploadID:  m.UploadID,
		Page:      m.Page,
		Form:      maps.Clone(m.Form),
		CreatedAt: m.CreatedAt,
		State:     s.state(st),
		ClosesAt:  m.ClosesAt(s.opts.SetOpenDuration, s.opts.IncompleteSetTimeout),
	}
	info.ClosesIn = info.ClosesAt.Sub(s.opts.Now())
	for _, f := range m.Files {
		fi := FileInfo{ID: f.ID, OriginalName: f.OriginalName, Name: f.Name, Size: f.Size,
			LastModified: f.LastModified, Status: f.Status, MD5: f.MD5}
		if fi.Status == StatusUploading && info.State == StateClosed {
			fi.Status = StatusIncomplete // CloseIdleSets will save this soon
		}
		switch f.Status {
		case StatusComplete:
			fi.Offset = f.Size
		case StatusUploading, StatusIncomplete:
			if ps, err := readPartial(st.dir, f.ID); err == nil {
				fi.Offset = ps.Offset
			}
		}
		info.Files = append(info.Files, fi)
	}
	return info
}
