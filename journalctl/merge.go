package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/Velocidex/go-journalctl/parser"
	"github.com/Velocidex/ordereddict"
	ntfs "www.velocidex.com/golang/go-ntfs/parser"
)

// stream is a file that is being read: its next entry, and the rest.
type stream struct {
	file journalFile
	next *ordereddict.Dict
	rows chan *ordereddict.Dict
	stop func()
}

var errRenamed = errors.New("the file has another name now")

func openStream(file journalFile) (*stream, error) {
	fd, err := os.Open(file.path)
	if err != nil {
		return nil, err
	}

	// journald renames a file to rotate the journal, and starts a new file under the old name.
	if now, err := headerOf(fd); err != nil || now.id != file.id {
		fd.Close()
		return nil, errRenamed
	}

	// The parser reads a few bytes at a time: without pages every read is a system call.
	pages, err := ntfs.NewPagedReader(fd, 64*1024, 64)
	if err != nil {
		fd.Close()
		return nil, fmt.Errorf("%s: %w", file.path, err)
	}
	parsed, err := parser.OpenFile(pages)
	if err != nil {
		fd.Close()
		return nil, fmt.Errorf("%s: %w", file.path, err)
	}
	parsed.RawLogs = true
	parsed.MinSeq = file.after
	parsed.MinTime = file.since
	parsed.MaxSeq = file.upTo

	ctx, cancel := context.WithCancel(context.Background())
	s := &stream{file: file, rows: parsed.GetLogs(ctx)}
	s.stop = func() {
		cancel()
		for range s.rows {
		}
		parsed.Close()
		fd.Close()
	}
	s.next = <-s.rows
	return s, nil
}

func seqnum(row *ordereddict.Dict) uint64 {
	seq, _ := row.Get("Seq")
	number, _ := seq.(uint64)
	return number
}

func realtime(row *ordereddict.Dict) time.Time {
	timestamp, _ := row.Get("Timestamp")
	at, _ := timestamp.(time.Time)
	return at
}

// beforeTheCursor needs the time too: after a power cut journald gives out lost numbers again.
func (j *journal) beforeTheCursor(file journalFile, row *ordereddict.Dict) bool {
	return file.seqnumID == j.cursor.seqnumID && seqnum(row) <= j.cursor.seqnum && !realtime(row).After(j.since)
}

// first picks the stream whose entry is printed next. The entries of a journal go by their
// sequence numbers, whatever the clock did. Between two journals the earlier entry goes first.
func first(streams []*stream) *stream {
	var first *stream
	for _, s := range streams {
		lowerInItsJournal := slices.ContainsFunc(streams, func(other *stream) bool {
			return other.file.seqnumID == s.file.seqnumID && seqnum(other.next) < seqnum(s.next)
		})
		if !lowerInItsJournal && (first == nil || realtime(s.next).Before(realtime(first.next))) {
			first = s
		}
	}
	return first
}

func (file journalFile) mayStartBefore(s *stream) bool {
	if file.seqnumID == s.file.seqnumID {
		return file.head < seqnum(s.next)
	}
	return file.headTime.Before(realtime(s.next))
}

// merge prints the entries of the files in one order. It opens a file only when its first entry
// may be the next one, so a long history is never open all at once.
func (j *journal) merge(files []journalFile) error {
	slices.SortFunc(files, func(a, b journalFile) int { return a.headTime.Compare(b.headTime) })

	var streams []*stream
	defer func() {
		for _, s := range streams {
			s.stop()
		}
	}()
	finish := func(s *stream) {
		s.stop()
		streams = slices.DeleteFunc(streams, func(other *stream) bool { return other == s })
		j.read[s.file.id] = s.file.upTo
	}

	for {
		next := first(streams)

		toOpen := slices.IndexFunc(files, func(file journalFile) bool {
			return next == nil || file.mayStartBefore(next)
		})
		if toOpen >= 0 {
			file := files[toOpen]
			files = slices.Delete(files, toOpen, toOpen+1)

			s, err := openStream(file)
			switch {
			// The next pass finds the file under its new name.
			case errors.Is(err, errRenamed), errors.Is(err, os.ErrNotExist):
			case err != nil:
				j.warn(err)
			case s.next == nil:
				finish(s)
			default:
				streams = append(streams, s)
			}
			continue
		}
		if next == nil {
			return nil
		}

		if !j.beforeTheCursor(next.file, next.next) && j.wanted(next.next) {
			if err := j.print(next.file, next.next); err != nil {
				return err
			}
		}
		if next.next = <-next.rows; next.next == nil {
			finish(next)
		}
	}
}
