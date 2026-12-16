package main

import (
	"bytes"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// LIVE_JOURNAL names a copy of the journal of the system that runs the test, and the journalctl
// of that system reads it too: a journal as a whole system writes it, and another systemd than
// the ones that wrote the test journals.
func TestPrintsWhatTheJournalctlOfThisSystemPrints(t *testing.T) {
	directory := os.Getenv("LIVE_JOURNAL")
	if directory == "" {
		t.Skip("LIVE_JOURNAL is not set")
	}

	version, err := exec.Command("journalctl", "--version").Output()
	require.NoError(t, err)
	t.Logf("%s", bytes.SplitN(version, []byte("\n"), 2)[0])

	cases := map[string][]string{
		"as the receiver asks":    nil,
		"with --all, every value": {"--all"},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			system := exec.Command("journalctl",
				append([]string{"--utc", "--output=json", "--directory", directory}, args...)...)
			var theirErrs bytes.Buffer
			system.Stderr = &theirErrs
			theirs, err := system.Output()
			require.NoError(t, err, theirErrs.String())
			if theirErrs.Len() > 0 {
				t.Logf("journalctl says: %s", &theirErrs)
			}
			want := entriesByJournal(t, string(theirs))
			require.NotEmpty(t, want)

			stdout, stderr := run(t, directory, args...)
			got := entriesByJournal(t, stdout)

			assert.Empty(t, stderr)
			for journal, entries := range want {
				t.Logf("journal %s: %d entries", journal, len(entries))
				// one entry that differs says more than all of them
				for i := range min(len(entries), len(got[journal])) {
					require.Equalf(t, entries[i], got[journal][i], "entry %d of journal %s", i, journal)
				}
				assert.Lenf(t, got[journal], len(entries), "journal %s", journal)
			}
			assert.Len(t, got, len(want))
		})
	}
}
