package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrintsWhatJournalctlPrints(t *testing.T) {
	cases := map[string]struct {
		args   []string
		golden string
	}{
		"everything":                  {nil, "everything"},
		"with --all, long values too": {[]string{"--all"}, "whole-values"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			stdout, stderr := run(t, testJournal(t), c.args...)

			assertSameEntries(t, golden(t, c.golden), stdout)
			assert.Empty(t, stderr)
		})
	}
}

// The header of a file had no offset of the last entry before systemd 254.
func TestReadsAFileOfAnOlderSystemd(t *testing.T) {
	stdout, stderr := run(t, unpack(t, "testdata/journal-systemd-252"))

	assertSameEntries(t, golden(t, "systemd-252"), stdout)
	assert.Empty(t, stderr)
}

// An older systemd compressed the fields with xz or lz4, and its files say so in their header.
func TestReadsAFileWhoseHeaderNamesXZAndLZ4(t *testing.T) {
	directory := testJournal(t)
	path := filepath.Join(directory, "remote.journal")
	journal, err := os.ReadFile(path)
	require.NoError(t, err)
	journal[incompatibleFlagsOffset] |= 1<<0 | 1<<1
	require.NoError(t, os.WriteFile(path, journal, 0o600))

	stdout, stderr := run(t, directory)

	assertSameEntries(t, golden(t, "everything"), stdout)
	assert.Empty(t, stderr)
}

func TestOrdersTheEntriesOfTwoJournalsByTime(t *testing.T) {
	stdout, _ := run(t, testJournal(t))

	var times []int
	journals := map[string]bool{}
	for _, entry := range entries(t, stdout) {
		at, err := strconv.Atoi(entry["__REALTIME_TIMESTAMP"].(string))
		require.NoError(t, err)
		times = append(times, at)
		journals[entry["__SEQNUM_ID"].(string)] = true
	}

	assert.Len(t, journals, 2)
	assert.IsNonDecreasing(t, times)
}

func TestLeavesOutAnEntryThatJournaldIsStillWriting(t *testing.T) {
	directory := testJournal(t)
	path := filepath.Join(directory, "system.journal")
	whole, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, withUnfinishedLastEntry(whole), 0o600))

	stdout, _ := run(t, directory)

	everything := strings.SplitAfter(golden(t, "everything"), "\n")
	assertSameEntries(t, strings.Join(everything[:len(everything)-2], ""), stdout)
}

// journald fills a file up to its size limit, and then the last entry ends with the file.
func TestPrintsTheLastEntryOfAFullFile(t *testing.T) {
	directory := testJournal(t)
	path := filepath.Join(directory, "remote.journal")
	journal, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, withoutFreeSpace(journal), 0o600))

	stdout, stderr := run(t, directory)

	assertSameEntries(t, golden(t, "everything"), stdout)
	assert.Empty(t, stderr)
}

func TestRefusesWhatItCannotDo(t *testing.T) {
	cases := map[string][]string{
		"another output format":        {"--output=short"},
		"an argument it does not know": {"--grep", "error"},
		"a match":                      {"_UID=0"},
		"the last lines":               {"--lines=10"},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := open(args, io.Discard, io.Discard)

			assert.Error(t, err)
		})
	}
}

func TestLeavesOutAFileThatIsNotAJournal(t *testing.T) {
	cases := map[string]struct {
		damage func(journal []byte) []byte
		named  bool
	}{
		"other content": {func([]byte) []byte { return bytes.Repeat([]byte("not a journal "), 100) }, true},
		"a header of a size that cannot be": {func(journal []byte) []byte {
			binary.LittleEndian.PutUint64(journal[headerSizeOffset:], ^uint64(7))
			return journal
		}, true},
		"a header that leads to no entry": {func(journal []byte) []byte {
			binary.LittleEndian.PutUint64(journal[tailEntryOffsetOffset:], headerSize)
			return journal
		}, true},
		"a header that leads to an entry with another number": {func(journal []byte) []byte {
			binary.LittleEndian.PutUint64(journal[tailEntrySeqnumOffset:], 1)
			return journal
		}, true},
		"a feature of a newer systemd": {func(journal []byte) []byte {
			journal[incompatibleFlagsOffset] |= 1 << 5
			return journal
		}, true},
		"a file that journald is just creating": {func([]byte) []byte { return nil }, false},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			directory := testJournal(t)
			journal, err := os.ReadFile(filepath.Join(directory, "remote.journal"))
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(directory, "other.journal"), c.damage(journal), 0o600))

			j, stdout, stderr := start(t, directory)
			require.NoError(t, j.pass())
			require.NoError(t, j.pass())

			assertSameEntries(t, golden(t, "everything"), stdout.String())
			if c.named {
				assert.Equal(t, 1, strings.Count(stderr.String(), "other.journal"), stderr)
			} else {
				assert.Empty(t, stderr)
			}
		})
	}
}

// journald keeps the journal of a machine in a directory of its own, /var/log/journal/<machine id>.
func TestReadsTheJournalOneDirectoryBelow(t *testing.T) {
	directory := testJournal(t)
	files, err := filepath.Glob(filepath.Join(directory, "*"))
	require.NoError(t, err)
	machine := filepath.Join(directory, "5c6352b0d7984342a580451151685ffe")
	require.NoError(t, os.Mkdir(machine, 0o700))
	for _, file := range files {
		require.NoError(t, os.Rename(file, filepath.Join(machine, filepath.Base(file))))
	}

	stdout, _ := run(t, directory)

	assertSameEntries(t, golden(t, "everything"), stdout)
}

// journalctl reads a directory below only if its name is the id of a machine.
func TestLeavesOutADirectoryThatIsNotOfAMachine(t *testing.T) {
	cases := map[string]string{
		"the journal of a namespace":           "5c6352b0d7984342a580451151685ffe.fixture",
		"what systemd-journal-remote received": "remote",
	}

	for name, below := range cases {
		t.Run(name, func(t *testing.T) {
			directory := testJournal(t)
			require.NoError(t, os.Mkdir(filepath.Join(directory, below), 0o700))
			require.NoError(t, os.Rename(
				filepath.Join(directory, "remote.journal"), filepath.Join(directory, below, "remote.journal")))

			stdout, stderr := run(t, directory)

			journals := seqnums(t, stdout)
			assert.Contains(t, journals, journaldsJournal)
			assert.NotContains(t, journals, remoteJournal)
			assert.Empty(t, stderr)
		})
	}
}

// The clock of journald's journal goes back an hour here, to before the entries of the other
// journal: its entries still have to come by their sequence numbers.
func TestKeepsTheOrderOfAJournalWhenItsClockGoesBack(t *testing.T) {
	directory := testJournal(t)
	setClockBack(t, directory, 89)

	stdout, _ := run(t, directory)

	assert.Equal(t, seqnums(t, golden(t, "everything")), seqnums(t, stdout))
}

func TestSaysThatADirectoryHasNoJournal(t *testing.T) {
	directory := t.TempDir()

	stdout, stderr := run(t, directory)

	assert.Empty(t, stdout)
	assert.Contains(t, stderr, directory)
}

// start opens the journal in the directory, with the arguments that the receiver always passes.
func start(t *testing.T, directory string, args ...string) (j *journal, stdout, stderr *bytes.Buffer) {
	t.Helper()

	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	j, err := open(append([]string{"--utc", "--output=json", "--directory", directory}, args...), stdout, stderr)
	require.NoError(t, err)
	return j, stdout, stderr
}

// run prints the journal in the directory once.
func run(t *testing.T, directory string, args ...string) (stdout, stderr string) {
	t.Helper()

	j, out, errs := start(t, directory, args...)
	require.NoError(t, j.pass())
	return out.String(), errs.String()
}

// testJournal unpacks testdata/journal, see testdata/make-fixture.sh for what is in it.
func testJournal(t *testing.T) string {
	t.Helper()

	return unpack(t, "testdata/journal")
}

func unpack(t *testing.T, testdata string) string {
	t.Helper()

	directory := t.TempDir()
	packed, err := filepath.Glob(filepath.Join(testdata, "*.gz"))
	require.NoError(t, err)
	require.NotEmpty(t, packed)

	for _, path := range packed {
		in, err := os.Open(path)
		require.NoError(t, err)
		unpacked, err := gzip.NewReader(in)
		require.NoError(t, err)
		content, err := io.ReadAll(unpacked)
		require.NoError(t, err)
		require.NoError(t, in.Close())

		name := strings.TrimSuffix(filepath.Base(path), ".gz")
		require.NoError(t, os.WriteFile(filepath.Join(directory, name), content, 0o600))
	}
	return directory
}

func golden(t *testing.T, name string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join("testdata", "golden", name+".jsonl"))
	require.NoError(t, err)
	return string(content)
}

// assertSameEntries compares the entries of each journal in their order. It leaves out the cursor,
// which is ours, the monotonic timestamp, which we do not print, and the order between two journals.
func assertSameEntries(t *testing.T, want, got string) {
	t.Helper()

	wantEntries, gotEntries := entriesByJournal(t, want), entriesByJournal(t, got)
	assert.Equal(t, wantEntries, gotEntries)
}

func entriesByJournal(t *testing.T, lines string) map[string][]map[string]any {
	t.Helper()

	byJournal := map[string][]map[string]any{}
	for _, entry := range entries(t, lines) {
		require.Contains(t, entry, "__CURSOR")
		delete(entry, "__CURSOR")
		delete(entry, "__MONOTONIC_TIMESTAMP")

		journal, _ := entry["__SEQNUM_ID"].(string)
		byJournal[journal] = append(byJournal[journal], entry)
	}
	return byJournal
}

func entries(t *testing.T, lines string) []map[string]any {
	t.Helper()

	var entries []map[string]any
	for line := range strings.Lines(lines) {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		entries = append(entries, entry)
	}
	return entries
}

// withUnfinishedLastEntry is the file as journald leaves it for a moment: the header has the number
// of the new entry and the entry is there, but none of its fields yet.
func withUnfinishedLastEntry(whole []byte) []byte {
	file := bytes.Clone(whole)
	offsets := entryOffsets(file)
	last, before := offsets[len(offsets)-1], offsets[len(offsets)-2]

	binary.LittleEndian.PutUint64(file[tailEntryOffsetOffset:], uint64(before))
	clear(file[last+entryItemsOffset : last+int(binary.LittleEndian.Uint64(file[last+objectSizeOffset:]))])
	return file
}

// withoutFreeSpace cuts the file after its last object.
func withoutFreeSpace(whole []byte) []byte {
	file := bytes.Clone(whole)
	header := int(binary.LittleEndian.Uint64(file[headerSizeOffset:]))

	end := header
	for end < len(file) {
		size := int(binary.LittleEndian.Uint64(file[end+objectSizeOffset:]))
		if size == 0 {
			break
		}
		end += (size + 7) &^ 7
	}
	binary.LittleEndian.PutUint64(file[arenaSizeOffset:], uint64(end-header))
	return file[:end]
}

// seqnums lists the sequence numbers of each journal in the order of the lines.
func seqnums(t *testing.T, lines string) map[string][]string {
	t.Helper()

	numbers := map[string][]string{}
	for _, entry := range entries(t, lines) {
		journal := entry["__SEQNUM_ID"].(string)
		numbers[journal] = append(numbers[journal], entry["__SEQNUM"].(string))
	}
	return numbers
}

// setClockBack moves the time of journald's entries from a sequence number on back by an hour.
func setClockBack(t *testing.T, directory string, fromSeqnum uint64) {
	t.Helper()

	for _, name := range []string{"system.journal", "user-1000.journal"} {
		path := filepath.Join(directory, name)
		file, err := os.ReadFile(path)
		require.NoError(t, err)

		for _, entry := range entryOffsets(file) {
			if binary.LittleEndian.Uint64(file[entry+entrySeqnumOffset:]) >= fromSeqnum {
				at := binary.LittleEndian.Uint64(file[entry+entryRealtimeOffset:])
				binary.LittleEndian.PutUint64(file[entry+entryRealtimeOffset:], at-uint64(time.Hour.Microseconds()))
			}
		}
		require.NoError(t, os.WriteFile(path, file, 0o600))
	}
}

// Where the type and the size of an object are, and the time and the fields of an entry. The
// header has the size of the space for the objects.
const (
	arenaSizeOffset = 96

	objectTypeOffset    = 0
	objectSizeOffset    = 8
	entryRealtimeOffset = 24
	entryItemsOffset    = 64
)

// entryOffsets walks the objects of a journal file, which follow the header one after the other.
func entryOffsets(file []byte) []int {
	var offsets []int
	offset := int(binary.LittleEndian.Uint64(file[headerSizeOffset:]))
	for offset < len(file) {
		size := int(binary.LittleEndian.Uint64(file[offset+objectSizeOffset:]))
		if size == 0 {
			break
		}
		if file[offset+objectTypeOffset] == objectTypeEntry {
			offsets = append(offsets, offset)
		}
		offset += (size + 7) &^ 7
	}
	return offsets
}
