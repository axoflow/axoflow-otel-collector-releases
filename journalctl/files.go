package main

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Where the fields are in a journal file, from journal-def.h of systemd.
const (
	signature = "LPKSHHRH"

	incompatibleFlagsOffset = 12
	fileIDOffset            = 24
	seqnumIDOffset          = 72
	headerSizeOffset        = 88
	tailEntrySeqnumOffset   = 160
	headEntrySeqnumOffset   = 168
	headEntryRealtimeOffset = 184
	tailEntryRealtimeOffset = 192
	tailEntryOffsetOffset   = 264

	// The header grew with systemd: this is its size in the oldest files, and since systemd 254.
	oldestHeaderSize = 208
	headerSize       = 272
	maxHeaderSize    = 4096

	// What a file can need of its reader today: xz, lz4, keyed hashes, zstd and compact offsets.
	knownIncompatibleFlags = 1<<5 - 1

	// An object starts with its type, and an entry has its sequence number after 16 bytes.
	objectTypeEntry   = 3
	entrySeqnumOffset = 16
)

// journalFile is what the header of a journal file says about it.
type journalFile struct {
	path string

	// journald gives every file an id, and the file keeps it when journald renames the file.
	id string

	// The files that one journald writes share one row of sequence numbers, and this is its name.
	seqnumID string

	// The first entry.
	head     uint64
	headTime time.Time

	// The last entry that is whole.
	tail     uint64
	tailTime time.Time

	// What a pass reads of the file: the entries after one number and up to another, and none
	// that is older than the time.
	after, upTo uint64
	since       time.Time
}

func readHeader(path string) (journalFile, error) {
	fd, err := os.Open(path)
	if err != nil {
		return journalFile{}, err
	}
	defer fd.Close()

	return headerOf(fd)
}

func headerOf(fd *os.File) (journalFile, error) {
	file := journalFile{path: fd.Name()}

	header := make([]byte, headerSize)
	if _, err := fd.ReadAt(header, 0); err != nil {
		return file, err
	}
	number := func(offset int) uint64 { return binary.LittleEndian.Uint64(header[offset:]) }

	size := number(headerSizeOffset)
	if string(header[:len(signature)]) != signature || size < oldestHeaderSize || size > maxHeaderSize {
		return file, fmt.Errorf("%s is not a journal file", file.path)
	}
	if unknown := binary.LittleEndian.Uint32(header[incompatibleFlagsOffset:]) &^ knownIncompatibleFlags; unknown != 0 {
		return file, fmt.Errorf("%s needs a feature that this journalctl does not know: incompatible flags %#x", file.path, unknown)
	}

	file.id = hex.EncodeToString(header[fileIDOffset : fileIDOffset+16])
	file.seqnumID = hex.EncodeToString(header[seqnumIDOffset : seqnumIDOffset+16])
	file.head = number(headEntrySeqnumOffset)
	file.headTime = time.UnixMicro(int64(number(headEntryRealtimeOffset)))
	file.tail = number(tailEntrySeqnumOffset)
	file.tailTime = time.UnixMicro(int64(number(tailEntryRealtimeOffset)))

	// journald sets the tail number before it writes the entry, and the tail offset after it.
	// A file of a systemd before 254 has no tail offset.
	if size >= headerSize {
		last, err := entrySeqnum(fd, number(tailEntryOffsetOffset))
		if err != nil || last != 0 && (last < file.head || last > file.tail) {
			return file, fmt.Errorf("%s is damaged: its header does not lead to its last entry", file.path)
		}
		file.tail = last
	}
	return file, nil
}

// entrySeqnum reads the sequence number of the entry at the offset. An offset of 0 is no entry.
func entrySeqnum(fd *os.File, offset uint64) (uint64, error) {
	if offset == 0 {
		return 0, nil
	}

	object := make([]byte, entrySeqnumOffset+8)
	if _, err := fd.ReadAt(object, int64(offset)); err != nil {
		return 0, err
	}
	if object[0] != objectTypeEntry {
		return 0, errors.New("not an entry")
	}
	return binary.LittleEndian.Uint64(object[entrySeqnumOffset:]), nil
}

// files lists the journal files of the directories: journald keeps them one level below
// /var/log/journal, in a directory named after the machine.
func (j *journal) files() []journalFile {
	maps.DeleteFunc(j.deniedUntil, func(_ string, until time.Time) bool { return !j.now().Before(until) })

	var files []journalFile
	for _, directory := range j.opts.directories {
		files = append(files, j.filesIn(directory, true)...)
	}
	return files
}

// journalctl reads a directory below only if it is named as a machine id: no namespace, no remote.
func isMachineID(name string) bool {
	id, err := hex.DecodeString(name)
	return err == nil && len(id) == 16
}

// Each try at a path that we may not read can be a denial in the audit log of the node: the next comes a minute later.
func (j *journal) noteDenied(path string, err error) {
	if errors.Is(err, fs.ErrPermission) {
		j.deniedUntil[path] = j.now().Add(time.Minute)
	}
}

func (j *journal) filesIn(directory string, andBelow bool) []journalFile {
	if _, denied := j.deniedUntil[directory]; denied {
		return nil
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		j.noteDenied(directory, err)
		if !errors.Is(err, fs.ErrNotExist) {
			j.warn(err)
		}
		return nil
	}

	var files []journalFile
	for _, entry := range entries {
		path := filepath.Join(directory, entry.Name())
		switch {
		case entry.IsDir():
			if andBelow && isMachineID(entry.Name()) {
				files = append(files, j.filesIn(path, false)...)
			}

		case strings.HasSuffix(path, ".journal"), strings.HasSuffix(path, ".journal~"):
			if _, denied := j.deniedUntil[path]; denied {
				continue
			}
			file, err := readHeader(path)
			// journald is just creating the file, or it has just renamed or removed it.
			if errors.Is(err, io.EOF) || errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				j.noteDenied(path, err)
				j.warn(err)
				continue
			}
			files = append(files, file)
		}
	}
	return files
}
