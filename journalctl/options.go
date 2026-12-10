package main

import (
	"flag"
	"fmt"
	"io"
)

type options struct {
	directories []string
	all         bool
}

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
