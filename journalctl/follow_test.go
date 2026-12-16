package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	journaldsJournal = "544c3a9353144d019a7994349b319b8b"
	remoteJournal    = "1949fe6caba544f4a24c5106b4acd615"
)

func TestPrintsNothingOfWhatIsThereWithLinesZero(t *testing.T) {
	stdout, _ := run(t, testJournal(t), "--follow", "--lines=0")

	assert.Empty(t, stdout)
}

func TestPrintsEveryEntryOnceAsTheJournalGrows(t *testing.T) {
	cases := map[string]struct {
		args []string
		want func(everything string) string
	}{
		"from the start": {[]string{"--no-tail"}, func(everything string) string { return everything }},
		"from the end": {[]string{"--lines=0"}, func(everything string) string {
			return keep(t, everything, func(entry map[string]any) bool {
				return number(t, entry, "__SEQNUM") >= 75 && entry["__SEQNUM_ID"] == journaldsJournal
			})
		}},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			directory := testJournal(t)
			// journald wrote these two after the rotation.
			bringBack := takeAway(t, directory, "system.journal", "user-1000.journal")

			j, stdout, _ := follow(t, directory, c.args...)
			require.NoError(t, j.pass())
			bringBack()
			require.NoError(t, j.pass())
			require.NoError(t, j.pass())

			assertSameEntries(t, c.want(golden(t, "everything")), stdout.String())
		})
	}
}

func TestPrintsAnEntryOnceJournaldHasWrittenAllOfIt(t *testing.T) {
	directory := testJournal(t)
	path := filepath.Join(directory, "system.journal")
	whole, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, withUnfinishedLastEntry(whole), 0o600))

	j, stdout, _ := follow(t, directory, "--no-tail")
	require.NoError(t, j.pass())
	require.NoError(t, os.WriteFile(path, whole, 0o600))
	require.NoError(t, j.pass())

	assertSameEntries(t, golden(t, "everything"), stdout.String())
}

func TestContinuesAfterACursor(t *testing.T) {
	cases := map[string]struct {
		journal string
		seqnum  int
	}{
		"before the entries of the other journal": {journaldsJournal, 68},
		"after the entries of the other journal":  {journaldsJournal, 80},
		"in the other journal":                    {remoteJournal, 3},
	}

	for name, c := range cases {
		everything := golden(t, "everything")
		ours, _ := run(t, testJournal(t))

		for source, printed := range map[string]string{"of journalctl": everything, "of its own": ours} {
			t.Run(name+", a cursor "+source, func(t *testing.T) {
				at := one(t, printed, c.journal, c.seqnum)

				stdout, stderr := run(t, testJournal(t), "--follow", "--lines=0", "--after-cursor", at["__CURSOR"].(string))

				// What follows the entry: higher numbers in its own journal, and what is not older in another.
				want := keep(t, everything, func(entry map[string]any) bool {
					if entry["__SEQNUM_ID"] == c.journal {
						return number(t, entry, "__SEQNUM") > c.seqnum
					}
					return number(t, entry, "__REALTIME_TIMESTAMP") >= number(t, at, "__REALTIME_TIMESTAMP")
				})
				assertSameEntries(t, want, stdout)
				assert.Empty(t, stderr)
			})
		}
	}
}

func TestStartsAtTheEndAfterACursorItCannotRead(t *testing.T) {
	stdout, stderr := run(t, testJournal(t), "--follow", "--no-tail", "--after-cursor", "s=nothing")

	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "s=nothing")
}

// The files of one journal share their sequence numbers, and a pass looks at the files one after
// the other. What it reads has to end at a number below which every file is whole: an entry that
// it printed out of order would be lost if the collector started again from the cursor just then.
func TestReadsAJournalOnlyUpToWhatEveryFileHasWhole(t *testing.T) {
	system := journalFile{path: "system.journal", id: "s", seqnumID: "a"}
	user := journalFile{path: "user-1000.journal", id: "u", seqnumID: "a"}
	tail := func(file journalFile, tail uint64) journalFile { file.tail = tail; return file }

	cases := map[string]struct {
		firstLook, secondLook []journalFile
		upTo                  map[string]uint64
	}{
		"an entry that came between the two looks is read": {
			[]journalFile{tail(user, 52), tail(system, 55)},
			[]journalFile{tail(user, 54), tail(system, 55)},
			map[string]uint64{"user-1000.journal": 54, "system.journal": 55},
		},
		"what is above the newest of the first look waits": {
			[]journalFile{tail(user, 52), tail(system, 55)},
			[]journalFile{tail(user, 56), tail(system, 57)},
			map[string]uint64{"user-1000.journal": 55, "system.journal": 55},
		},
		"a journal that the first look did not see waits": {
			nil,
			[]journalFile{tail(system, 55)},
			map[string]uint64{},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			j := &journal{start: map[string]uint64{"a": 50}, read: map[string]uint64{"u": 51}}

			upTo, after := map[string]uint64{}, map[string]uint64{}
			for _, file := range j.toRead(c.firstLook, c.secondLook) {
				upTo[file.path], after[file.path] = file.upTo, file.after
			}

			assert.Equal(t, c.upTo, upTo)
			for path, number := range after {
				assert.Equal(t, map[string]uint64{"user-1000.journal": 51, "system.journal": 50}[path], number, path)
			}
		})
	}
}

// journald rotates the journal while a pass is at work: the files that the pass has looked at
// but not opened yet have other names now.
func TestReadsAFileThatJournaldRenamesDuringAPass(t *testing.T) {
	cases := map[string]bool{
		"nothing has its old name yet": false,
		"a new file has its old name":  true,
	}

	for name, newFile := range cases {
		t.Run(name, func(t *testing.T) {
			directory := testJournal(t)
			j, stdout, stderr := follow(t, directory, "--no-tail")

			files := j.toRead(j.files(), j.files())
			for _, live := range []string{"system", "user-1000"} {
				path := filepath.Join(directory, live+".journal")
				require.NoError(t, os.Rename(path, filepath.Join(directory, live+"@rotated.journal")))
				if newFile {
					other, err := os.ReadFile(filepath.Join(directory, "remote.journal"))
					require.NoError(t, err)
					require.NoError(t, os.WriteFile(path, other, 0o600))
				}
			}
			require.NoError(t, j.merge(files))
			require.NoError(t, j.pass())

			assertSameEntries(t, golden(t, "everything"), stdout.String())
			assert.Empty(t, stderr)
		})
	}
}

// The file of the user cannot be read for one pass. Its entries are late then, but none is lost
// for the higher numbers that the pass has printed from the other file.
func TestReadsAFileLaterThatItCouldNotReadAtFirst(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads a file of any mode")
	}
	directory := testJournal(t)
	path := filepath.Join(directory, "user-1000.journal")
	require.NoError(t, os.Chmod(path, 0))

	j, stdout, stderr := follow(t, directory, "--no-tail")
	require.NoError(t, j.pass())
	require.NoError(t, os.Chmod(path, 0o600))
	require.NoError(t, j.pass())
	early := len(entries(t, stdout.String()))

	inAMinute := time.Now().Add(time.Minute)
	j.now = func() time.Time { return inAMinute }
	require.NoError(t, j.pass())

	want, got := entries(t, golden(t, "everything")), entries(t, stdout.String())
	assert.Less(t, early, len(want), "it tried the file again within the minute")
	assert.ElementsMatch(t, keys(want), keys(got))
	assert.Equal(t, 1, strings.Count(stderr.String(), "user-1000.journal"), stderr)
}

// Each look at a directory that we may not read is a denial in the audit log of the node.
func TestLooksOnlyOnceAMinuteAtADirectoryItMayNotRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads a directory of any mode")
	}
	directory := testJournal(t)
	require.NoError(t, os.Chmod(directory, 0))
	t.Cleanup(func() { _ = os.Chmod(directory, 0o700) })

	j, stdout, _ := follow(t, directory, "--no-tail")
	now := time.Now()
	j.now = func() time.Time { return now }

	// a minute after the look at the start it looks again, and is denied again
	now = now.Add(time.Minute)
	require.NoError(t, j.pass())
	require.NoError(t, os.Chmod(directory, 0o700))

	require.NoError(t, j.pass())
	assert.Empty(t, stdout.String(), "it looked again within the minute")

	now = now.Add(time.Minute)
	require.NoError(t, j.pass())
	assertSameEntries(t, golden(t, "everything"), stdout.String())
}

func keys(entries []map[string]any) []string {
	var keys []string
	for _, entry := range entries {
		keys = append(keys, entry["__SEQNUM_ID"].(string)+" "+entry["__SEQNUM"].(string))
	}
	return keys
}

// A cursor names an entry by its number, so the time of the cursor must not decide what follows
// it in its own journal.
func TestContinuesAfterACursorWhenTheClockWentBack(t *testing.T) {
	directory := testJournal(t)
	at := one(t, golden(t, "everything"), journaldsJournal, 80)
	setClockBack(t, directory, 89)

	stdout, _ := run(t, directory, "--follow", "--lines=0", "--after-cursor", at["__CURSOR"].(string))

	want := keep(t, golden(t, "everything"), func(entry map[string]any) bool {
		return entry["__SEQNUM_ID"] == journaldsJournal && number(t, entry, "__SEQNUM") > 80
	})
	assert.Equal(t, seqnums(t, want), seqnums(t, stdout))
}

// After a power cut journald gives out again the numbers of the entries that did not reach the
// disk: the number of the cursor is one that the journal has not reached, or reached with others.
func TestContinuesAfterACursorWhoseNumberJournaldGaveOutAgain(t *testing.T) {
	cases := map[string]struct {
		journal string
		seqnum  int
	}{
		"a number above the journal: what is newer than the cursor":                     {journaldsJournal, 200},
		"a number in the journal: also what is below it and newer than it":              {journaldsJournal, 85},
		"a number of the other journal: what is not older than the cursor, in this one": {remoteJournal, 200},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			at := number(t, one(t, golden(t, "everything"), journaldsJournal, 70), "__REALTIME_TIMESTAMP")
			cursor := fmt.Sprintf("s=%s;i=%x;t=%x", c.journal, c.seqnum, at)

			j, stdout, stderr := follow(t, testJournal(t), "--lines=0", "--after-cursor", cursor)
			require.NoError(t, j.pass())
			require.NoError(t, j.pass())

			want := keep(t, golden(t, "everything"), func(entry map[string]any) bool {
				if entry["__SEQNUM_ID"] == c.journal {
					return number(t, entry, "__REALTIME_TIMESTAMP") > at
				}
				return number(t, entry, "__REALTIME_TIMESTAMP") >= at
			})
			assertSameEntries(t, want, stdout.String())
			assert.Empty(t, stderr)
		})
	}
}

// A file that ends before the cursor, in number and in time, has nothing new: a pass does not open it.
func TestLeavesOutAFileThatEndsBeforeTheCursor(t *testing.T) {
	cases := map[string]struct {
		seqnum, timeOf int
		read           []string
	}{
		"the cursor at the last entry: no file of its journal": {95, 95, nil},
		"a number above the journal: the files with an entry newer than the cursor": {
			200, 70, []string{
				"system.journal", "user-1000.journal",
				"user-1000@544c3a9353144d019a7994349b319b8b-000000000000003d-00066249ea5c311e.journal",
			},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			at := number(t, one(t, golden(t, "everything"), journaldsJournal, c.timeOf), "__REALTIME_TIMESTAMP")
			cursor := fmt.Sprintf("s=%s;i=%x;t=%x", journaldsJournal, c.seqnum, at)
			j, _, _ := follow(t, testJournal(t), "--lines=0", "--after-cursor", cursor)

			var read []string
			for _, file := range j.toRead(j.files(), j.files()) {
				if file.seqnumID == journaldsJournal {
					read = append(read, filepath.Base(file.path))
				}
			}
			assert.ElementsMatch(t, c.read, read)
		})
	}
}

// follow opens the journal as the receiver does, to print it in several passes.
func follow(t *testing.T, directory string, args ...string) (j *journal, stdout, stderr *bytes.Buffer) {
	t.Helper()

	return start(t, directory, append([]string{"--follow"}, args...)...)
}

func takeAway(t *testing.T, directory string, names ...string) (bringBack func()) {
	t.Helper()

	aside := t.TempDir()
	for _, name := range names {
		require.NoError(t, os.Rename(filepath.Join(directory, name), filepath.Join(aside, name)))
	}
	return func() {
		for _, name := range names {
			require.NoError(t, os.Rename(filepath.Join(aside, name), filepath.Join(directory, name)))
		}
	}
}

func keep(t *testing.T, lines string, wanted func(entry map[string]any) bool) string {
	t.Helper()

	var kept strings.Builder
	parsed := entries(t, lines)
	for i, line := range strings.SplitAfter(strings.TrimSuffix(lines, "\n"), "\n") {
		if wanted(parsed[i]) {
			kept.WriteString(line)
		}
	}
	return kept.String()
}

func one(t *testing.T, lines, journal string, seqnum int) map[string]any {
	t.Helper()

	for _, entry := range entries(t, lines) {
		if entry["__SEQNUM_ID"] == journal && number(t, entry, "__SEQNUM") == seqnum {
			return entry
		}
	}
	require.Failf(t, "no such entry", "%s %d", journal, seqnum)
	return nil
}

func number(t *testing.T, entry map[string]any, field string) int {
	t.Helper()

	value, err := strconv.Atoi(entry[field].(string))
	require.NoError(t, err)
	return value
}
