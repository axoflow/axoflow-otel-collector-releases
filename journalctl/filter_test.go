package main

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFiltersAsJournalctlDoes(t *testing.T) {
	cases := map[string]struct {
		args   []string
		golden string
	}{
		"a priority by name":          {[]string{"--priority", "err"}, "priority-err"},
		"a priority by number":        {[]string{"--priority=3"}, "priority-err"},
		"a unit":                      {[]string{"--unit", "fixture-a.service"}, "unit-a"},
		"a unit without its suffix":   {[]string{"--unit", "fixture-a"}, "unit-a"},
		"either of two units":         {[]string{"--unit", "fixture-a.service", "--unit", "fixture-user.service"}, "two-units"},
		"the units of a slice":        {[]string{"--unit", "fixture.slice"}, "slice"},
		"an identifier":               {[]string{"--identifier", "native"}, "identifier-native"},
		"a unit and a priority, both": {[]string{"--unit", "fixture-b.service", "--priority", "warning"}, "unit-and-priority"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			stdout, _ := run(t, testJournal(t), c.args...)

			assertSameEntries(t, golden(t, c.golden), stdout)
		})
	}
}

func TestRefusesAFilterItCannotApply(t *testing.T) {
	cases := map[string][]string{
		"a priority that is none": {"--priority", "loud"},
		"a range of priorities":   {"--priority", "err..warning"},
		"a pattern of unit names": {"--unit", "fixture-*"},
	}

	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := open(args, io.Discard, io.Discard)

			assert.Error(t, err)
		})
	}
}
