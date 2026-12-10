package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/Velocidex/ordereddict"
)

// journalctl prints null for a field of this size or more, unless --all asks for all of it.
const longField = 4096

// print writes an entry as journalctl --output=json does.
func (j *journal) print(file journalFile, row *ordereddict.Dict) error {
	entry := map[string]any{}
	for _, name := range row.Keys() {
		// The sequence number and the time of the row are neither: they are printed below.
		value, _ := row.Get(name)
		switch value := value.(type) {
		case string:
			entry[name] = j.jsonValue(name, value)
		case []string:
			values := make([]any, len(value))
			for i, one := range value {
				values[i] = j.jsonValue(name, one)
			}
			entry[name] = values
		}
	}

	seq, at := seqnum(row), realtime(row).UnixMicro()
	entry["__CURSOR"] = fmt.Sprintf("s=%s;i=%x;t=%x", file.seqnumID, seq, at)
	entry["__REALTIME_TIMESTAMP"] = strconv.FormatInt(at, 10)
	entry["__SEQNUM"] = strconv.FormatUint(seq, 10)
	entry["__SEQNUM_ID"] = file.seqnumID

	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	_, err = j.out.Write(append(line, '\n'))
	return err
}

// jsonValue gives a value the JSON type that journalctl gives it: text is a string, anything
// else is an array of its bytes.
func (j *journal) jsonValue(name, value string) any {
	switch {
	case !j.opts.all && len(name)+len("=")+len(value) >= longField:
		return nil
	case printable(value):
		return value
	}

	numbers := make([]int, len(value))
	for i := range len(value) {
		numbers[i] = int(value[i])
	}
	return numbers
}

// printable is the rule of journalctl for text: UTF-8 with no control character but tab and newline.
func printable(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, c := range text {
		if c < ' ' && c != '\t' && c != '\n' || c >= 0x7f && c <= 0x9f {
			return false
		}
	}
	return true
}
