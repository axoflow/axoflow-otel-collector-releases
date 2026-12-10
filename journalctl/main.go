// A stand-in for the journalctl of systemd, made for the journald receiver of the collector. The
// receiver runs a program named journalctl and reads its JSON output. This one reads the journal
// files itself, so the image needs neither systemd nor its libraries.
//
// It prints what `journalctl --output=json` prints, with these differences:
//   - without --directory it reads every journal under /var/log/journal and /run/log/journal, not
//     only the journal of this machine;
//   - an entry has no __MONOTONIC_TIMESTAMP, and its __CURSOR is shorter;
//   - entries of two journals that do not share their sequence numbers come in the order of their
//     time, journalctl orders them by boot.
//
// It refuses an argument that it does not implement.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// The receiver logs the standard error as journalctl's: this tells our lines from systemd's.
const prefix = "journalctl stand-in:"

type journal struct {
	opts options
	out  *bufio.Writer
	errs io.Writer

	// What was reported already: the same trouble is found again every second.
	warned map[string]bool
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
	}
	if len(j.files()) == 0 {
		fmt.Fprintln(stderr, prefix, "no journal files in", strings.Join(opts.directories, ", "))
	}
	return j, nil
}

// pass prints the entries of the journal.
func (j *journal) pass() error {
	if err := j.merge(j.files()); err != nil {
		return err
	}
	return j.out.Flush()
}

func (j *journal) warn(err error) {
	if j.warned[err.Error()] {
		return
	}
	j.warned[err.Error()] = true
	fmt.Fprintln(j.errs, prefix, err)
}

func main() {
	j, err := open(os.Args[1:], os.Stdout, os.Stderr)
	if err == nil {
		err = j.pass()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, prefix, err)
		os.Exit(1)
	}
}
