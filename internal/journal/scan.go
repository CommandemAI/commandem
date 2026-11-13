package journal

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
	"unicode/utf8"
)

type SourceStatus struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}
type ScanStats struct {
	UnexplainedInvalid int            `json:"invalid_unexplained,omitempty"`
	ScannedEvents      int            `json:"scanned_events"`
	HeaderDecodes      int            `json:"header_decodes,omitempty"`
	PayloadDecodes     int            `json:"payload_decodes,omitempty"`
	CacheHits          int            `json:"cache_hits,omitempty"`
	UnpublishedBytes   int64          `json:"unpublished_bytes,omitempty"`
	Segments           int            `json:"segments"`
	Events             int            `json:"events"`
	Invalid            int            `json:"invalid"`
	TornExplained      int            `json:"torn_explained"`
	UnknownType        int            `json:"unknown_type"`
	Newer              int            `json:"newer"`
	Duplicates         int            `json:"duplicates"`
	Sources            []SourceStatus `json:"sources"`
}
type rawLine struct {
	Offset   int64
	Bytes    []byte
	Size     int64
	Complete bool
	Oversize bool
}

// Reads are bounded per line and per segment. A larger segment is a named
// incomplete source, never an empty/healthy journal. No derived file is written.
const maxSegmentScanBytes = int64(256 << 20)

func walkSegment(s segmentFile, fn func(rawLine) bool) (int64, int, error) {
	fi, err := os.Lstat(s.Path)
	if err != nil {
		return 0, 0, err
	}
	if !fi.Mode().IsRegular() {
		return 0, 0, fmt.Errorf("not a regular segment")
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	limited := &io.LimitedReader{R: f, N: maxSegmentScanBytes + 1}
	r := bufio.NewReaderSize(limited, MaxLine)
	var offset int64
	lines := 0
	for {
		start := offset
		size := int64(0)
		body := make([]byte, 0, 512)
		oversize := false
		complete := false
		for {
			part, readErr := r.ReadSlice('\n')
			size += int64(len(part))
			offset += int64(len(part))
			if size <= MaxLine {
				body = append(body, part...)
			} else {
				oversize = true
			}
			if len(part) > 0 && part[len(part)-1] == '\n' {
				complete = true
			}
			if errors.Is(readErr, bufio.ErrBufferFull) {
				continue
			}
			if size > 0 {
				lines++
				if !fn(rawLine{Offset: start, Bytes: bytes.TrimSuffix(body, []byte{'\n'}), Size: size, Complete: complete, Oversize: oversize}) {
					return offset, lines, nil
				}
			}
			if offset > maxSegmentScanBytes || fi.Size() > maxSegmentScanBytes && limited.N <= 0 {
				return offset, lines, fmt.Errorf("segment exceeds 256 MiB scan bound")
			}
			if readErr == io.EOF {
				return offset, lines, nil
			}
			if readErr != nil {
				return offset, lines, readErr
			}
			break
		}
	}
}
func parseEvent(line rawLine) (Event, bool) {
	if !line.Complete || line.Oversize || !utf8.Valid(line.Bytes) {
		return Event{}, false
	}
	var head struct {
		V int `json:"v"`
	}
	if json.Unmarshal(line.Bytes, &head) != nil || head.V < 1 {
		return Event{}, false
	}
	if head.V > Version {
		var e Event
		_ = json.Unmarshal(line.Bytes, &e)
		e.V = head.V
		e.Raw = append(json.RawMessage(nil), line.Bytes...)
		return e, true
	}
	var e Event
	if json.Unmarshal(line.Bytes, &e) != nil || e.ID == "" || e.Type == "" || e.TS.IsZero() {
		return Event{}, false
	}
	return e, true
}

// tornPair identifies exactly the formerly unterminated physical line. Even
// valid JSON in that fragment is unacknowledged and must not become an event.
func tornPair(prev rawLine, next Event) bool {
	if !prev.Complete || next.V != Version || next.Type != TornTail {
		return false
	}
	var p struct {
		Offset int64 `json:"offset"`
		Bytes  int64 `json:"bytes"`
	}
	return json.Unmarshal(next.Payload, &p) == nil && p.Offset == prev.Offset && p.Bytes > 0 && p.Bytes == prev.Size-1
}

// scanOptions is package-private. Verify calls scanLocked while lockExisting is
// held. Projections request raw eligible candidates, then bind run context BEFORE
// choosing their typed winner. No user-supplied function is called under the lock.
type scanOptions struct {
	Types         map[string]bool
	Run           string
	Mission       string
	RawCandidates bool
}
type scannedEvent struct {
	Ref   Ref
	Next  Ref
	Event Event
}
type scanReadResult struct {
	Rows    []scannedEvent
	Stats   ScanStats
	Birth   BirthStamp
	Enabled bool
	End     Cursor
}

const maxScanCandidates = 200000
const maxScanCandidateBytes = 64 << 20
const maxScanTotalBytes = int64(512 << 20)
const maxScanSegments = 1024

var ErrMalformedCommittedEvent = errors.New("journal has malformed committed records; readable data is partial")

func (j *Journal) Scan(from Cursor, fn func(Ref, Event) bool) (Cursor, ScanStats, error) {
	if err := validateScanInput(from, scanOptions{}); err != nil {
		return from, ScanStats{}, err
	}
	r, err := j.collectReadSnapshot(scanOptions{})
	return deliverSnapshot(from, fn, r, false, err)
}

// scanLocked NEVER takes the journal lock. Caller must hold lockExisting.
// A nil callback is safe for Verify: full stats/corruption guards still run.
func (j *Journal) scanLocked(from Cursor, fn func(Ref, Event) bool, opt scanOptions) (Cursor, ScanStats, error) {
	if err := validateScanInput(from, opt); err != nil {
		return from, ScanStats{}, err
	}
	r, err := j.collectSnapshotLocked(opt)
	return deliverSnapshot(from, fn, r, opt.RawCandidates, err)
}
func (j *Journal) collectReadSnapshot(opt scanOptions) (scanReadResult, error) {
	if err := validateScanInput(Cursor{}, opt); err != nil {
		return scanReadResult{}, err
	}
	b, present, err := j.birthStampOnly()
	if err != nil {
		return scanReadResult{Birth: b, Enabled: present, Stats: ScanStats{Sources: []SourceStatus{{Name: "birth", Error: err.Error()}}}}, err
	}
	if !present {
		return scanReadResult{Stats: ScanStats{Sources: []SourceStatus{}}}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultLockBudget)
	defer cancel()
	unlock, err := j.lockExisting(ctx)
	if err != nil {
		return scanReadResult{Birth: b, Enabled: true, Stats: ScanStats{Sources: []SourceStatus{{Name: "journal.lck", Error: err.Error()}}}}, err
	}
	r, err := j.collectSnapshotLocked(opt)
	unlock()
	return r, err
}
func deliverSnapshot(from Cursor, fn func(Ref, Event) bool, r scanReadResult, raw bool, sourceErr error) (Cursor, ScanStats, error) {
	if from.Offset < 0 || from.Segment != "" && !validSegmentName(from.Segment) {
		return from, r.Stats, fmt.Errorf("invalid journal cursor")
	}
	rows := r.Rows
	if !raw {
		var n int
		rows, n = typedWinners(rows, Confirmed)
		r.Stats.Duplicates = n
	}
	r.Stats.Events = len(rows)
	cursor := from
	for _, row := range rows {
		if row.Ref.Segment < from.Segment || row.Ref.Segment == from.Segment && row.Ref.Offset < from.Offset {
			continue
		}
		cursor = row.Next
		if fn != nil && !fn(row.Ref, cloneScanEvent(row.Event)) {
			return cursor, r.Stats, sourceErr
		}
	}
	if r.End.Segment > cursor.Segment || r.End.Segment == cursor.Segment && r.End.Offset > cursor.Offset {
		cursor = r.End
	}
	return cursor, r.Stats, sourceErr
}
func typedWinners(rows []scannedEvent, confirmed func(Event) bool) ([]scannedEvent, int) {
	type identity struct {
		Type, Key string
		ByID      bool
		At        Ref
	}
	positions := map[identity]int{}
	winners := rows[:0]
	duplicates := 0
	for _, row := range rows {
		e := row.Event
		k := identity{Type: e.Type, Key: e.Idem}
		if e.Idem == "" {
			k.Key = e.ID
			k.ByID = true
			if e.ID == "" {
				k.At = row.Ref
			}
		}
		if pos, found := positions[k]; found {
			duplicates++
			if confirmed(e) && !confirmed(winners[pos].Event) {
				winners[pos] = row
			}
			continue
		}
		positions[k] = len(winners)
		winners = append(winners, row)
	}
	// A later stronger result keeps its actual file position, before callback.
	sort.SliceStable(winners, func(a, b int) bool {
		x, y := winners[a].Ref, winners[b].Ref
		return x.Segment < y.Segment || x.Segment == y.Segment && x.Offset < y.Offset
	})
	return winners, duplicates
}
func cloneScanEvent(e Event) Event {
	e.Payload = append(json.RawMessage(nil), e.Payload...)
	e.Raw = append(json.RawMessage(nil), e.Raw...)
	if e.Actor.Proof != nil {
		p := *e.Actor.Proof
		e.Actor.Proof = &p
	}
	return e
}
func scanScope(opt scanOptions) string {
	keys := make([]string, 0, len(opt.Types))
	for k, want := range opt.Types {
		if want {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	b, _ := json.Marshal(struct {
		Types        []string
		Run, Mission string
	}{keys, opt.Run, opt.Mission})
	return string(b)
}
func wantsEvent(opt scanOptions, e Event) bool {
	return (len(opt.Types) == 0 || opt.Types[e.Type]) && (opt.Run == "" || e.Subject.Run == "" || opt.Run == e.Subject.Run) && (opt.Mission == "" || e.Subject.Mission == "" || opt.Mission == e.Subject.Mission)
}

// decodeHeader validates the envelope without retaining a potentially48KiB
// check payload. json.Unmarshal supplies consistent last-key-wins semantics;
// no unsafe substring/first-token shortcut can lose escaped/reordered owner acts.
func decodeHeader(line rawLine) (Event, bool) {
	if !line.Complete || line.Oversize || !utf8.Valid(line.Bytes) {
		return Event{}, false
	}
	var h struct {
		V       int       `json:"v"`
		ID      string    `json:"id"`
		TS      time.Time `json:"ts"`
		Type    string    `json:"type"`
		Idem    string    `json:"idem"`
		Subject Subject   `json:"subject"`
		Origin  Origin    `json:"origin"`
		Actor   Actor     `json:"actor"`
	}
	decodeErr := json.Unmarshal(line.Bytes, &h)
	if h.V > Version {
		// Future field types may differ. Preserve the whole valid envelope;
		// metadata extraction is best effort and supplies no authority.
		if !json.Valid(line.Bytes) {
			return Event{}, false
		}
		return Event{V: h.V, ID: h.ID, TS: h.TS, Type: h.Type, Idem: h.Idem, Subject: h.Subject, Origin: h.Origin, Actor: h.Actor}, true
	}
	if decodeErr != nil || h.V < 1 {
		return Event{}, false
	}
	if h.V == Version && (h.ID == "" || h.Type == "" || h.TS.IsZero()) {
		return Event{}, false
	}
	return Event{V: h.V, ID: h.ID, TS: h.TS, Type: h.Type, Idem: h.Idem, Subject: h.Subject, Origin: h.Origin, Actor: h.Actor}, true
}

type decodedScanLine struct {
	line            rawLine
	head            Event
	full            Event
	valid, retained bool
}

func decodeScanLine(line rawLine, opt scanOptions, st *ScanStats) decodedScanLine {
	d := decodedScanLine{line: line}
	st.HeaderDecodes++
	d.head, d.valid = decodeHeader(line)
	if !d.valid {
		return d
	}
	need := d.head.Type == TornTail || d.head.Type == SegmentOpened || wantsEvent(opt, d.head)
	if !need {
		return d
	}
	st.PayloadDecodes++
	if d.head.V > Version {
		d.full = d.head
		d.full.Raw = append(json.RawMessage(nil), line.Bytes...)
	} else if json.Unmarshal(line.Bytes, &d.full) != nil {
		d.valid = false
		return d
	}
	d.retained = true
	return d
}

func (j *Journal) collectSnapshotLocked(opt scanOptions) (scanReadResult, error) {
	r := scanReadResult{Stats: ScanStats{Sources: []SourceStatus{}}}
	b, present, err := j.birthStampOnly()
	r.Birth = b
	r.Enabled = present
	if err != nil {
		r.Stats.Sources = append(r.Stats.Sources, SourceStatus{Name: "birth", Error: err.Error()})
		return r, err
	}
	if !present {
		return r, nil
	}
	cp, err := j.readCheckpoint()
	if err != nil {
		r.Stats.Sources = append(r.Stats.Sources, SourceStatus{Name: "journal.commit.json", Error: err.Error()})
		return r, err
	}
	if cp.Phase != phaseActive {
		err := fmt.Errorf("%w: journal initialization is not committed", ErrCheckpointIntegrity)
		r.Stats.Sources = append(r.Stats.Sources, SourceStatus{Name: "journal.commit.json", Error: err.Error()})
		return r, err
	}
	segs, err := j.segments()
	if err != nil {
		r.Stats.Sources = append(r.Stats.Sources, SourceStatus{Name: "journal", Error: err.Error()})
		return r, err
	}
	var errs []error
	fail := func(name string, err error) {
		r.Stats.Sources = append(r.Stats.Sources, SourceStatus{Name: name, Error: err.Error()})
		if len(errs) < 32 {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	if len(segs) > maxScanSegments {
		fail("journal", fmt.Errorf("segment count exceeds%d", maxScanSegments))
		return r, errors.Join(errs...)
	}
	// Birth validation is cached ONLY when immutable stamp and first-segment
	// identity/size/mtime are unchanged. No full segment open on a warm hit.
	firstInfo, firstErr := os.Lstat(filepath.Join(j.Dir, b.FirstSegment))
	if firstErr != nil {
		fail(b.FirstSegment, ErrBirthIntegrity)
	} else if !birthValidationHit(j.Dir, b, cp, firstInfo) {
		_, _, be := j.Birth()
		if be != nil {
			fail("birth", be)
		} else {
			rememberBirthValidation(j.Dir, b, cp, firstInfo)
		}
	}
	foundCurrent := false
	for _, s := range segs {
		if s.Name == cp.Segment {
			foundCurrent = true
			break
		}
	}
	if !foundCurrent {
		fail(cp.Segment, fmt.Errorf("%w: committed current segment is missing", ErrCheckpointIntegrity))
	}
	scope := scanScope(opt)
	var readBytes int64
	candidateBytes := 0
	var prior *previousSeal
	committedIndex := 0
	for _, s := range segs {
		r.Stats.Segments++
		if s.Name < b.FirstSegment {
			fail(s.Name, fmt.Errorf("segment precedes immutable birth"))
			continue
		}
		if s.Name > cp.Segment {
			fail(s.Name, fmt.Errorf("uncommitted successor or orphan segment; not followed"))
			continue
		}
		info, e := os.Lstat(s.Path)
		if e != nil || !info.Mode().IsRegular() {
			fail(s.Name, fmt.Errorf("unsafe or unreadable segment"))
			continue
		}
		var limit int64
		var digest string
		var lines int64
		var actualSeal *previousSeal
		if s.Name == cp.Segment {
			limit, digest, lines = cp.Bytes, cp.SHA256, cp.Lines
			if info.Size() < limit {
				fail(s.Name, ErrCheckpointIntegrity)
				continue
			}
			r.Stats.UnpublishedBytes += info.Size() - limit
		} else {
			seal, exists, se := readSeal(j.Dir, s.Month)
			if se != nil || !exists {
				fail(s.Name, fmt.Errorf("older segment has no readable seal"))
				continue
			}
			limit, digest, lines = seal.Bytes, seal.SHA256, int64(seal.Lines)
			actualSeal = &previousSeal{Segment: seal.Segment, SHA256: seal.SHA256, Bytes: seal.Bytes}
			if info.Size() != limit {
				fail(s.Name, fmt.Errorf("sealed size differs"))
				continue
			}
		}
		if limit <= 0 || limit > maxSegmentScanBytes {
			fail(s.Name, fmt.Errorf("unsafe committed segment length"))
			continue
		}
		entry, hit := lookupScanCache(j.Dir, s.Name, scope, b, info, limit, digest, lines)
		var entryErr error
		if hit {
			r.Stats.CacheHits++
		} else {
			readBytes += limit
			if readBytes > maxScanTotalBytes {
				fail(s.Name, fmt.Errorf("scan exceeds512MiB cold byte bound"))
				break
			}
			entry, entryErr = j.readSegmentSnapshot(s, info, limit, digest, lines, opt)
			if entryErr != nil && !errors.Is(entryErr, ErrMalformedCommittedEvent) {
				fail(s.Name, entryErr)
				continue
			}
			if entryErr == nil {
				rememberScanCache(j.Dir, s.Name, scope, b, entry)
			}
		}
		addScanStats(&r.Stats, entry.Stats, hit)
		if committedIndex == 0 && s.Name != b.FirstSegment {
			entryErr = errors.Join(entryErr, fmt.Errorf("first committed segment is not the immutable birth segment"))
		}
		committedIndex++
		if !entry.HeaderValid || (entry.HeaderPrev == nil) != (prior == nil) || (prior != nil && entry.HeaderPrev != nil && *entry.HeaderPrev != *prior) {
			expected := "none"
			if prior != nil {
				expected = prior.Segment
			}
			declared := "none"
			if entry.HeaderPrev != nil && entry.HeaderValid {
				declared = entry.HeaderPrev.Segment
			} else if !entry.HeaderValid {
				declared = "invalid"
			}
			entryErr = errors.Join(entryErr, fmt.Errorf("header predecessor differs: declared %s, actual previous committed %s", declared, expected))
		}
		prior = actualSeal
		if s.Name == cp.Segment && info.Size() > limit {
			entryErr = errors.Join(entryErr, fmt.Errorf("%w: committed prefix remains readable; suffix excluded", ErrUnpublishedBatch))
		}
		if entryErr != nil {
			fail(s.Name, entryErr)
		} else {
			r.Stats.Sources = append(r.Stats.Sources, SourceStatus{Name: s.Name, OK: true})
		}

		r.End = Ref{Segment: s.Name, Offset: limit}
		for _, row := range entry.Rows {
			cost := scanRowBytes(row)
			if len(r.Rows) >= maxScanCandidates || candidateBytes+cost > maxScanCandidateBytes {
				fail(s.Name, fmt.Errorf("candidate projection exceeds bounded memory; data incomplete"))
				r.Stats.Events = len(r.Rows)
				return r, errors.Join(errs...)
			}
			candidateBytes += cost
			r.Rows = append(r.Rows, row)
		}
	}
	r.Stats.Events = len(r.Rows)
	return r, errors.Join(errs...)
}
func addScanStats(to *ScanStats, from ScanStats, hit bool) {
	to.ScannedEvents += from.ScannedEvents
	to.Events += from.Events
	to.Invalid += from.Invalid
	to.UnexplainedInvalid += from.UnexplainedInvalid
	to.TornExplained += from.TornExplained
	to.UnknownType += from.UnknownType
	to.Newer += from.Newer
	if !hit {
		to.HeaderDecodes += from.HeaderDecodes
		to.PayloadDecodes += from.PayloadDecodes
	}
}
func scanRowBytes(r scannedEvent) int {
	n := 384 + len(r.Event.ID) + len(r.Event.Type) + len(r.Event.Origin.Binary) + len(r.Event.Actor.Kind) + len(r.Event.Actor.Basis) + len(r.Event.Payload) + len(r.Event.Raw) + len(r.Event.Idem) + len(r.Event.Subject.Project) + len(r.Event.Subject.Run) + len(r.Event.Subject.Mission) + len(r.Event.Subject.Check) + len(r.Event.Subject.Verification)
	if p := r.Event.Actor.Proof; p != nil {
		n += 64 + len(p.Method) + len(p.KeyID) + len(p.Sig)
	}
	return n
}

type hashCounter struct {
	hash.Hash
	Lines int64
}

func (h *hashCounter) Write(b []byte) (int, error) {
	h.Lines += int64(bytes.Count(b, []byte{'\n'}))
	return h.Hash.Write(b)
}

func (j *Journal) readSegmentSnapshot(s segmentFile, before os.FileInfo, limit int64, digest string, lines int64, opt scanOptions) (scanCacheEntry, error) {
	result := scanCacheEntry{Info: before, Limit: limit, Digest: digest, Lines: lines}
	f, err := j.fs().openRead(s.Path)
	if err != nil {
		return result, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !sameScanFile(before, opened) {
		return result, fmt.Errorf("segment changed before read")
	}
	h := &hashCounter{Hash: sha256.New()}
	reader := io.TeeReader(io.NewSectionReader(f, 0, limit), h)
	pending := (*decodedScanLine)(nil)
	candidateBytes := 0
	consume := func(d decodedScanLine, explained bool) error {
		// Actual known/newer physical envelopes, even a later-explained fragment.
		if d.valid && (knownType(d.head.Type) || d.head.V > Version) {
			result.Stats.ScannedEvents++
		}
		if !d.line.Complete {
			return fmt.Errorf("committed prefix ends inside a physical line")
		}
		if explained {
			result.Stats.TornExplained++
			if !d.valid {
				result.Stats.Invalid++
			}
			return nil
		}
		if !d.valid {
			result.Stats.Invalid++
			result.Stats.UnexplainedInvalid++
			return nil
		}
		e := d.head
		if e.V > Version {
			result.Stats.Newer++
		}
		if !knownType(e.Type) {
			result.Stats.UnknownType++
			if e.V <= Version {
				return nil
			}
		}
		if !d.retained || !wantsEvent(opt, e) {
			return nil
		}
		row := scannedEvent{Ref: Ref{Segment: s.Name, Offset: d.line.Offset}, Next: Ref{Segment: s.Name, Offset: d.line.Offset + d.line.Size}, Event: d.full}
		cost := scanRowBytes(row)
		if len(result.Rows) >= maxScanCandidates || candidateBytes+cost > maxScanCandidateBytes {
			return fmt.Errorf("segment candidates exceed bounded memory")
		}
		candidateBytes += cost
		result.Stats.Events++
		result.Rows = append(result.Rows, row)
		return nil
	}
	var consumeErr error
	_, _, err = walkReader(reader, func(line rawLine) bool {
		d := decodeScanLine(line, opt, &result.Stats)
		if line.Offset == 0 && d.valid && d.head.V == Version && d.head.Type == SegmentOpened && d.retained {
			var h struct {
				Prev *previousSeal `json:"prev"`
			}
			if json.Unmarshal(d.full.Payload, &h) == nil {
				valid := true
				if h.Prev != nil {
					_, he := hex.DecodeString(h.Prev.SHA256)
					valid = validSegmentName(h.Prev.Segment+".jsonl") && len(h.Prev.SHA256) == 64 && he == nil && h.Prev.Bytes > 0 && h.Prev.Bytes <= maxSegmentScanBytes
				}
				result.HeaderValid = valid
				result.HeaderPrev = h.Prev
			}
		}
		if pending != nil {
			explained := d.valid && d.retained && tornPair(pending.line, d.full)
			if consumeErr = consume(*pending, explained); consumeErr != nil {
				return false
			}
		}
		pending = &d
		return true
	})
	if err == nil && consumeErr == nil && pending != nil {
		consumeErr = consume(*pending, false)
	}
	if err != nil {
		return result, err
	}
	if consumeErr != nil {
		return result, consumeErr
	}
	if h.Lines != lines || hex.EncodeToString(h.Sum(nil)) != digest {
		return result, fmt.Errorf("committed prefix hash or line count differs")
	}
	after, err := f.Stat()
	if err != nil || !sameScanFile(before, after) {
		return result, fmt.Errorf("segment changed while reading")
	}
	pathNow, err := os.Lstat(s.Path)
	if err != nil || !sameScanFile(after, pathNow) {
		return result, fmt.Errorf("segment path changed while reading")
	}
	if result.Stats.UnexplainedInvalid > 0 {
		return result, ErrMalformedCommittedEvent
	}
	return result, nil
}

// One bounded physical-line implementation is shared by the committed reader.
// It never buffers a complete oversized line, and leaves a final fragment marked.
func walkReader(reader io.Reader, fn func(rawLine) bool) (int64, int, error) {
	r := bufio.NewReaderSize(reader, MaxLine)
	var offset int64
	count := 0
	for {
		start := offset
		size := int64(0)
		var body []byte
		oversize := false
		complete := false
		for {
			part, err := r.ReadSlice('\n')
			size += int64(len(part))
			offset += int64(len(part))
			if size <= MaxLine {
				body = append(body, part...)
			} else {
				oversize = true
			}
			complete = len(part) > 0 && part[len(part)-1] == '\n'
			if errors.Is(err, bufio.ErrBufferFull) {
				continue
			}
			if size > 0 {
				count++
				if !fn(rawLine{Offset: start, Bytes: bytes.TrimSuffix(body, []byte{'\n'}), Size: size, Complete: complete, Oversize: oversize}) {
					return offset, count, nil
				}
			}
			if err == io.EOF {
				return offset, count, nil
			}
			if err != nil {
				return offset, count, err
			}
			break
		}
	}
}

func validateScanInput(from Cursor, opt scanOptions) error {
	if from.Offset < 0 || (from.Segment != "" && !validSegmentName(from.Segment)) {
		return fmt.Errorf("invalid journal cursor")
	}
	if len(opt.Run) > 4096 || len(opt.Mission) > 4096 || len(opt.Types) > 32 {
		return fmt.Errorf("journal projection selector exceeds bounds")
	}
	total := 0
	for typ := range opt.Types {
		total += len(typ)
	}
	if total > 1024 {
		return fmt.Errorf("journal type selector exceeds bounds")
	}
	return nil
}
