package store

import (
	"crypto/md5"
	"encoding"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const partialDir = ".partial"

// partialState is saved in .partial/<id>.state while a file is being uploaded.
// The MD5 state makes it possible to continue the hash after a restart.
type partialState struct {
	Offset   int64  `json:"offset"`
	MD5State []byte `json:"md5State"`
}

func partPath(dir string, id int) string {
	return filepath.Join(dir, partialDir, strconv.Itoa(id)+".part")
}

func statePath(dir string, id int) string {
	return filepath.Join(dir, partialDir, strconv.Itoa(id)+".state")
}

func readPartial(dir string, id int) (*partialState, error) {
	data, err := os.ReadFile(statePath(dir, id))
	if errors.Is(err, fs.ErrNotExist) {
		return &partialState{}, nil
	}
	if err != nil {
		return nil, err
	}
	var ps partialState
	if err := json.Unmarshal(data, &ps); err != nil {
		return nil, fmt.Errorf("%s: %w", statePath(dir, id), err)
	}
	return &ps, nil
}

func writePartial(dir string, id int, ps *partialState) error {
	data, err := json.Marshal(ps)
	if err != nil {
		return err
	}
	return writeFileAtomic(statePath(dir, id), data)
}

func (ps *partialState) hash() (hash.Hash, error) {
	h := md5.New()
	if len(ps.MD5State) > 0 {
		if err := h.(encoding.BinaryUnmarshaler).UnmarshalBinary(ps.MD5State); err != nil {
			return nil, err
		}
	}
	return h, nil
}

func completeEmptyFile(dir string, f *File, now time.Time) error {
	if err := os.WriteFile(filepath.Join(dir, f.Name), nil, filePerm); err != nil {
		return err
	}
	f.Status = StatusComplete
	f.MD5 = hex.EncodeToString(md5.New().Sum(nil))
	f.CompletedAt = &now
	return nil
}

type ChunkResult struct {
	Offset   int64  `json:"offset"`
	Complete bool   `json:"complete"`
	MD5      string `json:"md5"`
}

type FileStatus struct {
	Offset   int64  `json:"offset"`
	Size     int64  `json:"size"`
	Complete bool   `json:"complete"`
	MD5      string `json:"md5"`
}

// FileStatus tells how much of a file has been uploaded.
func (s *Store) FileStatus(uploadID, sessionHash string, fileID int) (*FileStatus, error) {
	st, err := s.lookup(uploadID, sessionHash)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	f := st.meta.file(fileID)
	if f == nil {
		return nil, ErrNotFound
	}
	if f.Status == StatusComplete {
		return &FileStatus{Offset: f.Size, Size: f.Size, Complete: true, MD5: f.MD5}, nil
	}
	if f.Status == StatusCancelled {
		return nil, ErrCancelled
	}
	ps, err := readPartial(st.dir, f.ID)
	if err != nil {
		return nil, err
	}
	return &FileStatus{Offset: ps.Offset, Size: f.Size}, nil
}

// WriteChunk appends the body to the file at the offset. The offset must be the current
// offset of the file, or the result is an *OffsetError. The data is streamed to disk,
// and the set's lock is not held meanwhile.
//
// If reading the body fails, the data that was received is kept, and the result has the new
// offset together with the error. The client can then continue from that offset.
func (s *Store) WriteChunk(uploadID, sessionHash string, fileID int, offset int64, body io.Reader) (*ChunkResult, error) {
	st, err := s.lookup(uploadID, sessionHash)
	if err != nil {
		return nil, err
	}
	f, err := s.startChunk(st, fileID, offset)
	if err != nil {
		return nil, err
	}
	if f.Status == StatusComplete {
		return &ChunkResult{Offset: f.Size, Complete: true, MD5: f.MD5}, nil
	}
	defer func() {
		st.mu.Lock()
		delete(st.busy, fileID)
		st.mu.Unlock()
	}()

	ps, err := readPartial(st.dir, fileID)
	if err != nil {
		return nil, err
	}
	if offset != ps.Offset {
		return nil, &OffsetError{Offset: ps.Offset}
	}
	if err := s.checkFreeSpace(0); err != nil {
		return nil, err
	}

	if offset == 0 {
		s.logStarted(st, &f)
	}
	newOffset, md5State, readErr, err := appendChunk(st.dir, f, ps, body)
	if err != nil {
		return nil, err
	}

	now := s.now()
	if newOffset == f.Size {
		h, err := (&partialState{MD5State: md5State}).hash()
		if err != nil {
			return nil, err
		}
		sum := hex.EncodeToString(h.Sum(nil))
		if err := s.completeFile(st, f, sum, now); err != nil {
			return nil, err
		}
		return &ChunkResult{Offset: newOffset, Complete: true, MD5: sum}, readErr
	}

	if err := writePartial(st.dir, fileID, &partialState{Offset: newOffset, MD5State: md5State}); err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.meta.LastActivityAt = now
	if now.Sub(st.savedActivityAt) >= activitySaveInterval {
		if err := writeMeta(st.dir, &st.meta); err != nil {
			return nil, err
		}
		st.savedActivityAt = now
	}
	return &ChunkResult{Offset: newOffset}, readErr
}

// startChunk checks that a chunk can be written, and marks the file as busy.
// For a file that is complete already, it returns the file without marking it,
// or an *OffsetError if the offset is not at the end of the file.
func (s *Store) startChunk(st *set, fileID int, offset int64) (File, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	f := st.meta.file(fileID)
	if f == nil {
		return File{}, ErrNotFound
	}
	if f.Status == StatusComplete {
		if offset != f.Size {
			return *f, &OffsetError{Offset: f.Size}
		}
		return *f, nil
	}
	if f.Status == StatusCancelled {
		return File{}, ErrCancelled
	}
	if s.state(st) == StateClosed {
		return File{}, ErrClosed
	}
	if st.busy[fileID] {
		return File{}, ErrBusy
	}
	st.busy[fileID] = true
	return *f, nil
}

// appendChunk writes the body to the .part file at ps.Offset and returns the new offset
// and MD5 state. A read error is returned as readErr; then the data before it is kept.
// Other errors leave the file as it was.
func appendChunk(dir string, f File, ps *partialState, body io.Reader) (newOffset int64, md5State []byte, readErr, err error) {
	h, err := ps.hash()
	if err != nil {
		return 0, nil, nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, partialDir), dirPerm); err != nil {
		return 0, nil, nil, err
	}
	file, err := os.OpenFile(partPath(dir, f.ID), os.O_RDWR|os.O_CREATE, filePerm)
	if err != nil {
		return 0, nil, nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return 0, nil, nil, err
	}
	if info.Size() < ps.Offset {
		// The data that the state file says we have is missing. Start the file again.
		if err := os.Remove(statePath(dir, f.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, nil, nil, err
		}
		if err := file.Truncate(0); err != nil {
			return 0, nil, nil, err
		}
		return 0, nil, nil, &OffsetError{Offset: 0}
	}
	// The file can be longer than the offset, if an earlier upload failed after a write.
	if err := file.Truncate(ps.Offset); err != nil {
		return 0, nil, nil, err
	}
	if _, err := file.Seek(ps.Offset, io.SeekStart); err != nil {
		return 0, nil, nil, err
	}

	remaining := f.Size - ps.Offset
	src := &errorRecorder{r: io.LimitReader(body, remaining)}
	n, copyErr := io.Copy(io.MultiWriter(file, h), src)
	if copyErr != nil && src.err == nil {
		// a write error: do not keep anything
		_ = file.Truncate(ps.Offset)
		return 0, nil, nil, copyErr
	}
	readErr = src.err
	if readErr == nil && n == remaining {
		// the body must end where the file ends
		var extra [1]byte
		if m, _ := body.Read(extra[:]); m > 0 {
			_ = file.Truncate(ps.Offset)
			return 0, nil, nil, ErrTooLarge
		}
	}
	if err := file.Sync(); err != nil {
		return 0, nil, nil, err
	}
	md5State, err = h.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return 0, nil, nil, err
	}
	return ps.Offset + n, md5State, readErr, nil
}

// errorRecorder remembers the error of the reader, so that read errors
// can be told apart from write errors after io.Copy.
type errorRecorder struct {
	r   io.Reader
	err error
}

func (e *errorRecorder) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && err != io.EOF {
		e.err = err
	}
	return n, err
}

// completeFile moves the uploaded file to its final name and saves the MD5 in meta.json.
func (s *Store) completeFile(st *set, f File, md5sum string, now time.Time) error {
	if err := os.Rename(partPath(st.dir, f.ID), filepath.Join(st.dir, f.Name)); err != nil {
		return err
	}
	if err := os.Remove(statePath(st.dir, f.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_ = os.Remove(filepath.Join(st.dir, partialDir)) // fails if other files are uploading, which is OK

	st.mu.Lock()
	defer st.mu.Unlock()
	mf := st.meta.file(f.ID)
	mf.Status = StatusComplete
	mf.MD5 = md5sum
	mf.CompletedAt = &now
	st.meta.LastActivityAt = now
	if err := writeMeta(st.dir, &st.meta); err != nil {
		return err
	}
	st.savedActivityAt = now
	s.logCompleted(st, mf)
	return nil
}
