package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type options struct {
	directories []string
	all         bool

	// The filters: one that is empty lets every entry through.
	units       []string
	identifiers []string
	priorities  []string
}

var (
	priorityNames = []string{"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug"}
	unitTypes     = []string{".service", ".socket", ".device", ".mount", ".automount", ".swap", ".target", ".path", ".timer", ".slice", ".scope"}
)

// parseArgs takes the command line that the journald receiver builds.
func parseArgs(args []string) (options, error) {
	var opts options

	flags := flag.NewFlagSet("journalctl", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&opts.all, "all", false, "")
	directory := flags.String("directory", "", "")
	output := flags.String("output", "json", "")
	// These two change nothing here: the timestamps of the JSON output have no time zone, and
	// every journal of the directories is read anyway.
	flags.Bool("utc", false, "")
	flags.Bool("merge", false, "")

	flags.Func("unit", "", func(unit string) error {
		if strings.ContainsAny(unit, "*?[") {
			return errors.New("a pattern of unit names is not supported")
		}
		if !slices.Contains(unitTypes, filepath.Ext(unit)) {
			unit += ".service"
		}
		opts.units = append(opts.units, unit)
		return nil
	})
	flags.Func("identifier", "", func(identifier string) error {
		opts.identifiers = append(opts.identifiers, identifier)
		return nil
	})
	flags.Func("priority", "", func(priority string) error {
		highest := slices.Index(priorityNames, priority)
		if number, err := strconv.Atoi(priority); err == nil && number < len(priorityNames) {
			highest = number
		}
		if highest < 0 {
			return errors.New("not the name or the number of a priority")
		}
		// The priorities are numbers in the journal, and a lower number is more urgent.
		opts.priorities = nil
		for number := 0; number <= highest; number++ {
			opts.priorities = append(opts.priorities, strconv.Itoa(number))
		}
		return nil
	})

	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() > 0 {
		return opts, fmt.Errorf("%q is not supported", flags.Arg(0))
	}
	if *output != "json" {
		return opts, fmt.Errorf("--output=%s is not supported, only json", *output)
	}

	opts.directories = []string{"/var/log/journal", "/run/log/journal"}
	if *directory != "" {
		opts.directories = []string{*directory}
	}
	return opts, nil
}
