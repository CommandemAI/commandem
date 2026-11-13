package journal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// trailingFragment finds the final non-newline span without loading a segment.
// The caller holds the journal lock and passes the pre-append stat size.
func trailingFragment(path string, size int64) (offset, length int64, err error) {
	if size == 0 {
		return 0, 0, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	var last [1]byte
	if _, err = f.ReadAt(last[:], size-1); err != nil {
		return 0, 0, err
	}
	if last[0] == '\n' {
		return 0, 0, nil
	}
	end := size
	buf := make([]byte, 4096)
	for end > 0 {
		start := end - int64(len(buf))
		if start < 0 {
			start = 0
		}
		want := int(end - start)
		n, e := f.ReadAt(buf[:want], start)
		if e != nil && e != io.EOF {
			return 0, 0, e
		}
		if n != want {
			return 0, 0, fmt.Errorf("segment changed while its append lock was held")
		}
		if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
			offset = start + int64(i) + 1
			return offset, size - offset, nil
		}
		end = start
	}
	return 0, size, nil
}

// A torn first header has no acknowledged event to recover. Refuse rather than
// successfully append into a headerless segment or erase its original bytes.
func openingHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	line, err := bufio.NewReaderSize(f, MaxLine).ReadSlice('\n')
	if err != nil {
		return ErrIncompleteHeader
	}
	var e Event
	if json.Unmarshal(line, &e) != nil || e.V != Version || e.Type != SegmentOpened || e.ID == "" || e.TS.IsZero() {
		return ErrIncompleteHeader
	}
	return nil
}
