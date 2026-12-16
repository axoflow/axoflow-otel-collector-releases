// A stand-in for the journalctl of systemd, made for the journald receiver of the collector. The
// receiver runs a program named journalctl and reads its JSON output. This one reads the journal
// files itself, so the image needs neither systemd nor its libraries.
//
// It prints what `journalctl --output=json` prints, with these differences:
//   - without --directory it reads the journal of every machine under /var/log/journal and
//     /run/log/journal, not only the journal of this machine;
//   - an entry has no __MONOTONIC_TIMESTAMP, and its __CURSOR is shorter;
//   - entries of two journals that do not share their sequence numbers come in the order of their
//     time, journalctl orders them by boot;
//   - after a cursor an entry of its journal with a sequence number that is not higher but a later
//     time comes too, journalctl leaves it out;
//   - after a cursor that it cannot read it starts at the end of the journal, journalctl fails.
//
// It refuses an argument that it does not implement.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// The receiver logs the standard error as journalctl's: this tells our lines from systemd's.
const prefix = "journalctl stand-in:"

type journal struct {
	opts options
	out  *bufio.Writer
	errs io.Writer

	// What was reported already: the same trouble is found again every second.
	warned map[string]bool

	// Where the reading of a journal starts: after this sequence number, in each of its files.
	start map[string]uint64

	// The time of the cursor, for its own journal and for each journal that has no start.
	since time.Time

	cursor struct {
		seqnumID string
		seqnum   uint64
	}

	// How far each file is read, by the id of the file.
	read map[string]uint64

	// A directory or a file that we may not read is tried again only after this time.
	deniedUntil map[string]time.Time
	now         func() time.Time
}

func open(args []string, stdout, stderr io.Writer) (*journal, error) {
	opts, err := parseArgs(args)
	if err != nil {
		return nil, err
	}

	j := &journal{
		opts:   opts,
		out:    bufio.NewWriterSize(stdout, 1<<20),
		errs:   stderr,
		warned: map[string]bool{},

		start: map[string]uint64{},
		read:  map[string]uint64{},

		deniedUntil: map[string]time.Time{},
		now:         time.Now,
	}
	if len(j.files()) == 0 {
		fmt.Fprintln(stderr, prefix, "no journal file to read in", strings.Join(opts.directories, ", "))
	}

	switch {
	case opts.afterCursor != "":
		// journalctl fails here, and the receiver would start it with the same cursor for ever.
		if err := j.startAfter(opts.afterCursor); err != nil {
			fmt.Fprintln(stderr, prefix, err, "- starting at the end of the journal")
			j.startAtTheEnd()
		}
	case opts.fromTheEnd:
		j.startAtTheEnd()
	}
	return j, nil
}

func (j *journal) startAtTheEnd() {
	for _, file := range j.files() {
		j.start[file.seqnumID] = max(j.start[file.seqnumID], file.tail)
	}
}

// startAfter takes a cursor of journalctl or one of ours: both name the journal (s), the sequence
// number (i) and the time (t) of an entry.
func (j *journal) startAfter(cursor string) error {
	parts := map[string]string{}
	for _, part := range strings.Split(cursor, ";") {
		name, value, _ := strings.Cut(part, "=")
		parts[name] = value
	}

	seqnum, errSeqnum := strconv.ParseUint(parts["i"], 16, 64)
	at, errAt := strconv.ParseInt(parts["t"], 16, 64)
	if parts["s"] == "" || errSeqnum != nil || errAt != nil {
		return fmt.Errorf("cannot read the cursor %q", cursor)
	}

	j.cursor.seqnumID, j.cursor.seqnum = parts["s"], seqnum
	j.since = time.UnixMicro(at)
	return nil
}

// pass prints what the journal got since the last pass.
func (j *journal) pass() error {
	firstLook := j.files()
	if err := j.merge(j.toRead(firstLook, j.files())); err != nil {
		return err
	}
	return j.out.Flush()
}

// toRead picks what a pass reads of each file. The files of a journal share their sequence
// numbers, and journald finishes an entry before it gives out the next number. So every entry up
// to the newest of the first look is whole by the second look, in whichever file it is: a pass
// that stops there prints the entries of the journal in their order.
func (j *journal) toRead(firstLook, secondLook []journalFile) []journalFile {
	newest := map[string]uint64{}
	for _, file := range firstLook {
		newest[file.seqnumID] = max(newest[file.seqnumID], file.tail)
	}

	var files []journalFile
	for _, file := range secondLook {
		after, known := j.read[file.id]
		if !known {
			ofTheCursor := file.seqnumID == j.cursor.seqnumID
			// An entry above the number of the cursor comes whatever its time: the clock may have gone back.
			pastTheCursor := ofTheCursor && file.tail > j.cursor.seqnum
			// Only an entry from before a clock that went back could be newer, and the reader has it.
			if ofTheCursor && !pastTheCursor && !file.tailTime.After(j.since) {
				continue
			}

			var started bool
			if after, started = j.start[file.seqnumID]; !started && !pastTheCursor {
				file.since = j.since
			}
		}

		if upTo := min(file.tail, newest[file.seqnumID]); upTo > after {
			file.after, file.upTo = after, upTo
			files = append(files, file)
		}
	}
	return files
}

func (j *journal) warn(err error) {
	if j.warned[err.Error()] {
		return
	}
	j.warned[err.Error()] = true
	fmt.Fprintln(j.errs, prefix, err)
}

func journalctl(args []string, stdout, stderr io.Writer) error {
	j, err := open(args, stdout, stderr)
	if err != nil {
		return err
	}

	for {
		if err := j.pass(); err != nil || !j.opts.follow {
			return err
		}
		// A confined container may read the journal but not watch it, hence the polling.
		time.Sleep(time.Second)
	}
}

func main() {
	if err := journalctl(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, prefix, err)
		os.Exit(1)
	}
}
