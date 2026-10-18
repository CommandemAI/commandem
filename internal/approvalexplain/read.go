// Package approvalexplain projects bounded retained evidence, never authority.
package approvalexplain

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

type Source string

const (
	GoJournal  Source = "go"
	AppJournal Source = "app"
	IOSJournal Source = "ios_import"
)

func (s Source) filename() string {
	switch s {
	case GoJournal:
		return "interaction_go.jsonl"
	case AppJournal:
		return "interaction_events.jsonl"
	case IOSJournal:
		return "interaction_ios_import.jsonl"
	default:
		return ""
	}
}

type Options struct {
	Now      time.Time
	MaxAge   time.Duration
	MaxBytes int64
	MaxRows  int
}

func DefaultOptions(now time.Time) Options {
	return Options{Now: now, MaxAge: interactionevents.DefaultRetention,
		MaxBytes: interactionevents.DefaultMaxReadBytes, MaxRows: interactionevents.DefaultMaxLines}
}

func (o Options) valid() bool {
	return !o.Now.IsZero() && o.MaxAge > 0 && o.MaxAge <= interactionevents.DefaultRetention &&
		o.MaxBytes > 0 && o.MaxBytes <= interactionevents.DefaultMaxReadBytes &&
		o.MaxRows > 0 && o.MaxRows <= interactionevents.DefaultMaxLines
}

// Status/Reason are fixed categories. Neither contains a path, raw error or row.
type Coverage struct {
	Source        Source `json:"source"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
	BytesRead     int64  `json:"bytes_read"`
	OmittedBytes  int64  `json:"omitted_bytes"`
	OmittedRows   int    `json:"omitted_rows"`
	InvalidRows   int    `json:"invalid_rows"`
	ExpiredRows   int    `json:"expired_rows"`
	ExcludedRows  int    `json:"privacy_excluded_rows"`
	Incomplete    bool   `json:"incomplete"`
	ChangedInRead bool   `json:"changed_during_read"`
}

// Candidates stay package-private, so encoding a ReadResult cannot accidentally
// expose exact IDs or contextual metadata. Explanation is the exported output.
type ReadResult struct {
	Coverage Coverage `json:"coverage"`
	events   []interactionevents.Event
}

var errRefused = errors.New("nonregular or symbolic source refused")
var errUnsupported = errors.New("safe descriptor reader unavailable on this platform")

// ReadSource reads one known flat filename relative to an existing trusted root.
// No path resolution, migration, directory creation, lock or journal append is
// performed. The root's ancestors belong to the caller's trust boundary.
func ReadSource(root string, source Source, options Options) ReadResult {
	return readSource(root, source, options, nil)
}

// afterCapture is an unexported deterministic test seam: growth occurs after
// metadata capture and before the bounded read, not after an arbitrary sleep.
func readSource(root string, source Source, options Options, afterCapture func(int64)) (result ReadResult) {
	result.Coverage = Coverage{Source: source, Status: "unavailable", Incomplete: true}
	name := source.filename()
	if name == "" || !options.valid() || !filepath.IsAbs(root) {
		result.Coverage.Source = "unknown"
		result.Coverage.Reason = "invalid_options"
		return result
	}
	f, err := openRegularAt(root, name)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			result.Coverage.Status = "missing"
		case errors.Is(err, errRefused):
			result.Coverage.Status = "refused"
		case errors.Is(err, errUnsupported):
			result.Coverage.Reason = "platform_unavailable"
		}
		return result
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			result.Coverage.Status = "unavailable"
			result.Coverage.Reason = "close_failed"
			result.Coverage.Incomplete = true
		}
	}()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 0 {
		result.Coverage.Status = "refused"
		return result
	}
	extent := info.Size()
	start := int64(0)
	if extent > options.MaxBytes {
		start = extent - options.MaxBytes
	}
	result.Coverage.Status = "readable"
	result.Coverage.Incomplete = start > 0
	result.Coverage.OmittedBytes = start
	if afterCapture != nil {
		afterCapture(extent)
	}
	// ReadAt is limited to this original captured extent. Growing EOF cannot
	// increase the buffer or the number of bytes requested from the descriptor.
	data := make([]byte, int(extent-start))
	n, readErr := f.ReadAt(data, start)
	result.Coverage.BytesRead = int64(n)
	data = data[:n]
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		result.Coverage.Status = "unavailable"
		result.Coverage.Reason = "read_failed"
		result.Coverage.Incomplete = true
		return result
	}
	if int64(n) != extent-start {
		result.Coverage.Incomplete = true
	}
	if after, statErr := f.Stat(); statErr != nil || after.Size() != extent || !after.ModTime().Equal(info.ModTime()) {
		result.Coverage.ChangedInRead = true
		result.Coverage.Incomplete = true
	}
	if start > 0 {
		// Without spending an extra read before the admitted tail, we cannot
		// establish whether the first byte is a row boundary. Drop that row
		// conservatively, even if it could have been complete.
		cut := bytes.IndexByte(data, '\n')
		if cut < 0 {
			result.Coverage.OmittedBytes += int64(len(data))
			return result
		}
		result.Coverage.OmittedBytes += int64(cut + 1)
		data = data[cut+1:]
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		// A writer may not have completed its final JSONL append. Do not call
		// an unfinished candidate a negative ownership or terminal result.
		cut := bytes.LastIndexByte(data, '\n')
		result.Coverage.Incomplete = true
		result.Coverage.OmittedRows++
		data = data[:cut+1]
	}
	lines, dropped := newestRows(data, options.MaxRows)
	result.Coverage.OmittedRows += dropped
	result.Coverage.Incomplete = result.Coverage.Incomplete || dropped > 0
	for _, line := range lines {
		event, ok := decodeEvent(line)
		if !ok {
			result.Coverage.InvalidRows++
			result.Coverage.Incomplete = true
			continue
		}
		if event.ObservedAt.Before(options.Now.Add(-options.MaxAge)) {
			result.Coverage.ExpiredRows++
			result.Coverage.Incomplete = true
			continue
		}
		if privateEvidence(event) {
			result.Coverage.ExcludedRows++
			result.Coverage.Incomplete = true
			continue
		}
		// Deliberately no Event.Key deduplication: contradictions belong to
		// the explanation reducer, not to the metrics reader's projection.
		result.events = append(result.events, event)
	}
	return result
}

func privateEvidence(event interactionevents.Event) bool {
	return event.PrivacyMode == "incognito" || event.PrivacyMode == "strict"
}

// Retain bounded slice headers even for an 8MB file full of one-byte lines.
// Scanning backwards selects the newest row budget before decoding JSON.
func newestRows(data []byte, maximum int) ([][]byte, int) {
	var reverse [][]byte
	end := len(data)
	for end > 0 && len(reverse) < maximum {
		lineEnd := end
		if data[lineEnd-1] == '\n' {
			lineEnd--
		}
		start := bytes.LastIndexByte(data[:lineEnd], '\n') + 1
		reverse = append(reverse, data[start:lineEnd])
		end = start
	}
	dropped := bytes.Count(data[:end], []byte{'\n'})
	for left, right := 0, len(reverse)-1; left < right; left, right = left+1, right-1 {
		reverse[left], reverse[right] = reverse[right], reverse[left]
	}
	return reverse, dropped
}

func decodeEvent(line []byte) (interactionevents.Event, bool) {
	var event interactionevents.Event
	decoder := json.NewDecoder(bytes.NewReader(line))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return event, false
	}
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return event, false
		}
		name = semanticFieldName(name)
		if seen[name] {
			return event, false
		}
		seen[name] = true
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return event, false
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return event, false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return event, false
	}
	if json.Unmarshal(line, &event) != nil || event.Validate() != nil {
		return event, false
	}
	return event, true
}

// encoding/json also matches struct fields through Unicode simple folding.
// Canonicalize each key once rather than comparing every pair of hostile keys.
func semanticFieldName(name string) string {
	var folded strings.Builder
	folded.Grow(len(name))
	for _, first := range name {
		smallest := first
		for next := unicode.SimpleFold(first); next != first; next = unicode.SimpleFold(next) {
			if next < smallest {
				smallest = next
			}
		}
		folded.WriteRune(smallest)
	}
	return folded.String()
}
