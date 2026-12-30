package store

import (
	"fmt"
	"time"

	"github.com/luontola/upload-only/internal/bytesize"
)

// The log has the names that are used on disk, not the original names from the client.
// They are sanitized, so they cannot contain line breaks.

func (s *Store) logSet(st *set, format string, args ...any) {
	s.opts.Logger.Printf("Upload set %s: %s", st.meta.UploadID, fmt.Sprintf(format, args...))
}

func (s *Store) logFile(st *set, f *File, format string, args ...any) {
	s.logSet(st, "file %d %q %s", f.ID, f.Name, fmt.Sprintf(format, args...))
}

func (s *Store) logCreated(st *set, size int64) {
	files := "files"
	if len(st.meta.Files) == 1 {
		files = "file"
	}
	s.logSet(st, "created, %d %s, %s, from %s", len(st.meta.Files), files, bytesize.Format(size), st.meta.Client.IP)
}

// logEmptyFiles logs the files that are complete without any chunks.
func (s *Store) logEmptyFiles(st *set, upload *Upload) {
	for _, f := range upload.Files {
		if f.Complete {
			s.logCompleted(st, st.meta.file(f.ID))
		}
	}
}

// logStarted logs the first chunk of a file, but not when the client tries the chunk again.
// The caller must not hold st.mu.
func (s *Store) logStarted(st *set, f *File) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, ok := st.startedAt[f.ID]; ok {
		return
	}
	st.startedAt[f.ID] = s.opts.Now()
	s.logFile(st, f, "started, %s", bytesize.Format(f.Size))
}

// logCompleted, logCancelled and logIncomplete log the end of a file upload.
// The caller must hold st.mu, or be the only user of st.

func (s *Store) logCompleted(st *set, f *File) {
	duration := "" // not known if the server was restarted during the upload
	if startedAt, ok := st.startedAt[f.ID]; ok {
		duration = " in " + s.opts.Now().Sub(startedAt).Round(100*time.Millisecond).String()
	}
	delete(st.startedAt, f.ID)
	s.logFile(st, f, "completed, %s%s", bytesize.Format(f.Size), duration)
}

func (s *Store) logCancelled(st *set, f *File) {
	delete(st.startedAt, f.ID)
	s.logFile(st, f, "cancelled")
}

func (s *Store) logIncomplete(st *set, f *File) {
	delete(st.startedAt, f.ID)
	ps, err := readPartial(st.dir, f.ID)
	if err != nil {
		s.logFile(st, f, "incomplete, %s, reading the offset failed: %v", bytesize.Format(f.Size), err)
		return
	}
	s.logFile(st, f, "incomplete, %s", bytesize.FormatOf(ps.Offset, f.Size))
}

// logNoSpace logs a refused upload. For a chunk, needed is 0.
func (s *Store) logNoSpace(free, needed int64) {
	neededText := ""
	if needed > 0 {
		neededText = fmt.Sprintf(" %s needed,", bytesize.Format(needed))
	}
	s.noSpaceLog.Printf("WARNING: upload refused, not enough disk space: %s free,%s MIN_FREE_BYTES is %s",
		bytesize.Format(free), neededText, bytesize.Format(s.opts.MinFreeBytes))
}
