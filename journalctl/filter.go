package main

import (
	"slices"
	"strings"

	"github.com/Velocidex/ordereddict"
)

// SD_MESSAGE_COREDUMP of systemd.
const coredumpMessageID = "fc2e22bc6ee647b6b90729ab34a250b1"

// wanted applies the filters as journalctl does: an entry has to pass each one that is set.
func (j *journal) wanted(row *ordereddict.Dict) bool {
	return anyOf(j.opts.priorities, func(priority string) bool { return has(row, "PRIORITY", priority) }) &&
		anyOf(j.opts.identifiers, func(identifier string) bool { return has(row, "SYSLOG_IDENTIFIER", identifier) }) &&
		anyOf(j.opts.units, func(unit string) bool { return isAbout(row, unit) })
}

func anyOf(filter []string, matches func(string) bool) bool {
	return len(filter) == 0 || slices.ContainsFunc(filter, matches)
}

// isAbout is the rule of journalctl --unit. Any process can put a unit's name into its own entry,
// so only the fields that journald sets itself decide who is believed.
func isAbout(row *ordereddict.Dict, unit string) bool {
	return has(row, "_SYSTEMD_UNIT", unit) ||
		has(row, "_PID", "1") && has(row, "UNIT", unit) ||
		has(row, "_UID", "0") && has(row, "OBJECT_SYSTEMD_UNIT", unit) ||
		has(row, "MESSAGE_ID", coredumpMessageID) && has(row, "COREDUMP_UNIT", unit) ||
		strings.HasSuffix(unit, ".slice") && has(row, "_SYSTEMD_SLICE", unit)
}

// has also finds the value of a field that is in the entry more than once.
func has(row *ordereddict.Dict, field, value string) bool {
	got, _ := row.Get(field)
	switch got := got.(type) {
	case string:
		return got == value
	case []string:
		return slices.Contains(got, value)
	}
	return false
}
