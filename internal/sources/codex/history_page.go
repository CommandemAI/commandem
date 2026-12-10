package codex

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	HistoryPageResponseItems = "response_item"
	HistoryPageEvents        = "event_msg"
	pageDefaultRows          = 40
	pageDefaultBytes         = 1024 * 1024
	pageWitnessBytes         = 256
	pageMaxRecords           = 4096
	pageMaxRawRows           = 400
	pageScanDuration         = time.Second
	// A page that spends its default budget before reaching the message
	// target keeps reading, still in this one request, up to these caps. A
	// rollout that is mostly tool output otherwise yields a message or two per
	// page (owner report 2026-11-17: 1 MiB per page over a 1.5 GB rollout). An
	// explicit MaxBytes is never extended.
	pageExtendedBytes        = 32 * 1024 * 1024
	pageExtendedScanDuration = 2 * time.Second
)

// An empty representation discovers a bounded tail once and pins its choice in
// the cursor. Discovery cannot establish unseen older record representations.
// Before is bookkeeping, never authority to select a path, project or Profile.
type HistoryPageRequest struct {
	Before         string `json:"before,omitempty"`
	Representation string `json:"representation"`
	Rows           int    `json:"rows,omitempty"` // target user/assistant message rows; activities do not consume it
	MaxBytes       int    `json:"max_bytes,omitempty"`
}

// HistoryPage is SOURCE-CURRENT, not a content snapshot. Same-size edits outside
// the bounded witness can become visible as changed revisions on later pages.
// HasMore says earlier source bytes remain; it does not promise earlier messages
// or a complete body. Limits must be inspected before treating EOF as complete.
type HistoryPage struct {
	SchemaVersion  int                   `json:"schema_version"`
	Representation string                `json:"representation"`
	SourceCurrent  bool                  `json:"source_current"`
	Rows           []HistoryPageRow      `json:"rows"`
	NextCursor     string                `json:"next_cursor,omitempty"`
	HasMore        bool                  `json:"has_more"`
	Limits         []HistoryPageLimit    `json:"limits,omitempty"`
	Accounting     HistoryPageAccounting `json:"accounting"`
}

// Activity records are independently identified, never attached to the nearest
// assistant message. CorrelationID joins only proven native call identities.
// Partial remains true because this page does not prove an entire tool lifecycle.
type HistoryPageRow struct {
	SourceID       string         `json:"source_id"`
	RecordRevision string         `json:"record_revision"`
	Offset         int64          `json:"offset"`
	Kind           string         `json:"kind"`
	Role           string         `json:"role"`
	Text           string         `json:"text"`
	BodyTruncated  bool           `json:"body_truncated"`
	Detail         *HistoryDetail `json:"detail,omitempty"`
	Partial        bool           `json:"partial,omitempty"`
	// Timestamp is the record's own event time from the rollout file, never the
	// time of loading. Empty when the record carries none.
	Timestamp string `json:"timestamp,omitempty"`
}

type HistoryPageLimit struct {
	Code   string `json:"code"`
	Offset int64  `json:"offset"`
}

type HistoryPageAccounting struct {
	// The inherited exact-session directory lookup is timed separately; its
	// candidate count/aggregate IO are not capped by the selected-file budget.
	LookupUnbounded    bool  `json:"lookup_unbounded"`
	LookupMicroseconds int64 `json:"lookup_microseconds"`
	SourceBytes        int64 `json:"source_bytes"`
	MetadataBytes      int64 `json:"metadata_bytes"`
	WitnessBytes       int64 `json:"witness_bytes"`
	DiscoveryBytes     int64 `json:"discovery_bytes"`
	DecodedRecords     int   `json:"decoded_records"`
}

type HistoryPageError struct{ Code, Reason string }

func (e *HistoryPageError) Error() string { return "Codex history page: " + e.Code + ": " + e.Reason }
func pageError(code, reason string) error { return &HistoryPageError{Code: code, Reason: reason} }

type pageFileIdentity struct {
	Device, Inode            uint64
	BirthSeconds, BirthNanos int64
}
type historyPageCursor struct {
	Version        int              `json:"v"`
	Parser         int              `json:"p"`
	Scope          string           `json:"s"`
	Identity       pageFileIdentity `json:"i"`
	Representation string           `json:"r"`
	Boundary       int64            `json:"b"`
	ObservedSize   int64            `json:"z"`
	Witness        string           `json:"w"`
	Discarding     bool             `json:"d,omitempty"` // explicitly omitted oversized-record prefix
}

func ReadHistoryPage(workingDir, id string, request HistoryPageRequest) (HistoryPage, error) {
	return ReadHistoryPageAt("", workingDir, id, request)
}

// ReadHistoryPageAt re-resolves the exact session on every request. It creates no
// index, transcript copy, cache, provider request or model-context change.
func ReadHistoryPageAt(home, workingDir, id string, request HistoryPageRequest) (HistoryPage, error) {
	return readHistoryPageAt(home, workingDir, id, request, time.Now)
}

// The clock is request-owned for deterministic budget controls, never global.
func readHistoryPageAt(home, workingDir, id string, request HistoryPageRequest, clock func() time.Time) (HistoryPage, error) {
	page := HistoryPage{SchemaVersion: 1, Representation: request.Representation, SourceCurrent: true, Rows: []HistoryPageRow{}, Accounting: HistoryPageAccounting{LookupUnbounded: true}}
	if request.Representation != "" && request.Representation != HistoryPageResponseItems && request.Representation != HistoryPageEvents {
		return page, pageError("unsupported_representation", "choose response_item or event_msg explicitly")
	}
	if request.Rows < 0 || request.MaxBytes < 0 {
		return page, pageError("invalid_request", "negative page budget")
	}
	rows := request.Rows
	if rows == 0 {
		rows = pageDefaultRows
	}
	if rows > historyRows {
		rows = historyRows
	}
	budget := request.MaxBytes
	extendable := budget == 0
	if budget == 0 {
		budget = pageDefaultBytes
	}
	if budget > historyBytes {
		budget = historyBytes
	}
	var cursor historyPageCursor
	if request.Before != "" {
		var err error
		cursor, err = decodeHistoryPageCursor(request.Before)
		if err != nil {
			return page, err
		}
		if request.Representation != "" && cursor.Representation != request.Representation {
			return page, pageError("invalid_cursor", "representation differs")
		}
		request.Representation = cursor.Representation
	}
	started := time.Now()
	path, err := sessionPathAt(home, workingDir, id)
	page.Accounting.LookupMicroseconds = time.Since(started).Microseconds()
	if err != nil {
		return page, err
	}
	f, err := os.Open(path)
	if err != nil {
		return page, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return page, err
	}
	if !info.Mode().IsRegular() {
		return page, pageError("source_unavailable", "source is not a regular file")
	}
	identity, err := historyPageIdentity(info)
	if err != nil {
		return page, err
	}
	// Verify the descriptor actually read, not just the earlier path lookup.
	if err = verifyHistoryPageMeta(f, workingDir, id, &page.Accounting); err != nil {
		return page, err
	}
	if request.Representation == "" {
		request.Representation, err = discoverHistoryPageRepresentation(f, info.Size(), min(budget/4, 64*1024), &page)
		if err != nil {
			return page, err
		}
	}
	page.Representation = request.Representation
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return page, err
	}
	scope := pageDigest([]byte(resolved + "\x00" + filepath.Clean(workingDir) + "\x00" + id))
	boundary := info.Size()
	if request.Before != "" {
		if cursor.Scope != scope {
			return page, pageError("invalid_cursor", "session scope differs")
		}
		if cursor.Identity != identity || info.Size() < cursor.ObservedSize {
			return page, pageError("refresh_required", "source replaced or shrank")
		}
		boundary = cursor.Boundary
		if err = checkPageWitness(f, cursor, &page.Accounting); err != nil {
			return page, err
		}
	}
	initialBoundary := boundary
	initialWitness, err := readPageWitness(f, boundary, &page.Accounting)
	if err != nil {
		return page, err
	}
	// Reverse scanning admits complete LF records only. An unfinished suffix is
	// ignored until a later fresh tail read sees its terminating newline.
	position := boundary
	carry := []byte(nil)
	chunkSize := 8192
	completeEnd := request.Before != ""
	consumedBoundary := boundary
	limited := false
	discarding := request.Before != "" && cursor.Discarding
	if discarding {
		appendPageLimit(&page, "oversized_record", boundary)
	}
	conversationRows := 0
	// Cooperative selected-source scan budget; synchronous ReadAt/JSON cannot
	// be preempted. Exact-session lookup was timed separately above.
	scanStart := clock()
	scanDeadline := scanStart.Add(pageScanDuration)
	timeLimited := false
	for position > 0 && conversationRows < rows && len(page.Rows) < pageMaxRawRows && page.Accounting.DecodedRecords < pageMaxRecords {
		if !clock().Before(scanDeadline) {
			timeLimited = true
			break
		}
		remaining := int64(budget) - page.Accounting.SourceBytes
		if remaining <= 0 && extendable && conversationRows < rows && budget < pageExtendedBytes {
			budget = pageExtendedBytes
			scanDeadline = scanStart.Add(pageExtendedScanDuration)
			remaining = int64(budget) - page.Accounting.SourceBytes
		}
		if remaining <= 0 {
			limited = true
			break
		}
		n := min(int64(chunkSize), position, remaining)
		position -= n
		chunk := make([]byte, int(n))
		if _, err = f.ReadAt(chunk, position); err != nil {
			return page, pageError("refresh_required", "source changed during read")
		}
		page.Accounting.SourceBytes += n
		data := append(chunk, carry...)
		if discarding {
			// A fragment cursor is inside an explicitly omitted record. Never
			// decode its prefix as a new JSON record or retain it across pages.
			last := bytes.LastIndexByte(data, '\n')
			if last < 0 {
				consumedBoundary = position
				if position == 0 {
					discarding = false
				}
				carry = nil
				chunkSize = min(chunkSize*2, 1024*1024)
				continue
			}
			data = data[:last+1]
			consumedBoundary = position + int64(last+1)
			discarding = false
			completeEnd = true
		}
		end := len(data)
		if !completeEnd {
			last := bytes.LastIndexByte(data, '\n')
			if last < 0 {
				carry = data
				chunkSize = min(chunkSize*2, 1024*1024)
				continue
			}
			end = last + 1
			boundary = position + int64(end)
			consumedBoundary = boundary
			completeEnd = true
		}
		for end > 0 && conversationRows < rows && len(page.Rows) < pageMaxRawRows && page.Accounting.DecodedRecords < pageMaxRecords {
			if !clock().Before(scanDeadline) {
				timeLimited = true
				break
			}
			start := bytes.LastIndexByte(data[:end-1], '\n') + 1
			if start == 0 && position > 0 {
				break
			}
			raw := data[start:end]
			offset := position + int64(start)
			page.Accounting.DecodedRecords++
			row, limit, parseErr := decodeHistoryPageRecord(raw, offset, scope, identity, request.Representation)
			if parseErr != nil {
				return page, parseErr
			}
			if limit != "" {
				appendPageLimit(&page, limit, offset)
			}
			if row != nil {
				page.Rows = append(page.Rows, *row)
				if row.Kind == "message" && (row.Role == "user" || row.Role == "assistant") {
					conversationRows++
				}
			}
			consumedBoundary = offset
			end = start
		}
		carry = append([]byte(nil), data[:end]...)
		chunkSize = min(chunkSize*2, 1024*1024)
		if timeLimited {
			break
		}
	}
	page.HasMore = consumedBoundary > 0
	if page.Accounting.DecodedRecords == pageMaxRecords && page.HasMore {
		appendPageLimit(&page, "record_budget_exhausted", consumedBoundary)
	}
	if len(page.Rows) == pageMaxRawRows && conversationRows < rows && page.HasMore {
		appendPageLimit(&page, "row_budget_exhausted", consumedBoundary)
	}
	if timeLimited {
		appendPageLimit(&page, "scan_time_budget_exhausted", consumedBoundary)
		page.HasMore = true
	}
	if limited {
		if consumedBoundary == boundary && position < boundary {
			// No complete record fit. Make bounded omission progress, retaining
			// the exact source witness and a fragment flag until the prior LF.
			consumedBoundary = position
			discarding = true
			appendPageLimit(&page, "oversized_record", consumedBoundary)
		} else {
			appendPageLimit(&page, "scan_budget_exhausted", consumedBoundary)
		}
		page.HasMore = consumedBoundary > 0
	}
	// Replacement via rename must be checked at the path as well as the fd.
	after, statErr := f.Stat()
	current, pathErr := os.Stat(path)
	if statErr != nil || pathErr != nil || !os.SameFile(info, after) || !os.SameFile(info, current) || after.Size() < info.Size() || current.Size() < info.Size() {
		return HistoryPage{}, pageError("refresh_required", "source replaced or shrank during read")
	}
	check := historyPageCursor{Boundary: initialBoundary, Witness: initialWitness}
	witnessAfter, witnessErr := readPageWitness(f, check.Boundary, &page.Accounting)
	if witnessErr != nil || witnessAfter != check.Witness {
		return HistoryPage{}, pageError("refresh_required", "witnessed source bytes changed during read")
	}
	if page.HasMore && consumedBoundary < boundary {
		witness, e := readPageWitness(f, consumedBoundary, &page.Accounting)
		if e != nil {
			return HistoryPage{}, e
		}
		next := historyPageCursor{Version: 1, Parser: 1, Scope: scope, Identity: identity, Representation: request.Representation, Boundary: consumedBoundary, ObservedSize: info.Size(), Witness: witness, Discarding: discarding}
		encoded, _ := json.Marshal(next)
		page.NextCursor = base64.RawURLEncoding.EncodeToString(encoded)
	}
	slices.Reverse(page.Rows)
	return page, nil
}

func pageDigest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func discoverHistoryPageRepresentation(f *os.File, size int64, budget int, page *HistoryPage) (string, error) {
	n := min(size, int64(budget))
	b := make([]byte, int(n))
	if _, err := f.ReadAt(b, size-n); err != nil {
		return "", err
	}
	page.Accounting.DiscoveryBytes += n
	page.Accounting.SourceBytes += n
	if size > n {
		if at := bytes.IndexByte(b, '\n'); at >= 0 {
			b = b[at+1:]
		} else {
			b = nil
		}
	}
	if at := bytes.LastIndexByte(b, '\n'); at >= 0 {
		b = b[:at+1]
	} else {
		b = nil
	}
	events := false
	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		var record struct {
			Type    string
			Payload struct{ Type, Role string }
		}
		if json.Unmarshal(line, &record) != nil {
			continue
		}
		if record.Type == HistoryPageResponseItems && record.Payload.Type == "message" && (record.Payload.Role == "user" || record.Payload.Role == "assistant") {
			return HistoryPageResponseItems, nil
		}
		if record.Type == HistoryPageEvents && (record.Payload.Type == "user_message" || record.Payload.Type == "agent_message") {
			events = true
		}
	}
	if events {
		appendPageLimit(page, "bounded_legacy_representation", size)
		return HistoryPageEvents, nil
	}
	appendPageLimit(page, "representation_default_unverified", size)
	return HistoryPageResponseItems, nil
}

func decodeHistoryPageCursor(encoded string) (historyPageCursor, error) {
	var c historyPageCursor
	if len(encoded) > 4096 {
		return c, pageError("invalid_cursor", "cursor too long")
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return c, pageError("invalid_cursor", "invalid encoding")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err = d.Decode(&c); err != nil {
		return c, pageError("invalid_cursor", "invalid fields")
	}
	if err = d.Decode(new(any)); err != io.EOF || c.Version != 1 || c.Parser != 1 || c.Boundary <= 0 || c.ObservedSize < c.Boundary || len(c.Scope) != 64 || len(c.Witness) != 64 || c.Identity.Inode == 0 || (c.Representation != HistoryPageResponseItems && c.Representation != HistoryPageEvents) {
		return c, pageError("invalid_cursor", "invalid version or range")
	}
	if _, err = hex.DecodeString(c.Scope); err != nil {
		return c, pageError("invalid_cursor", "invalid scope digest")
	}
	if _, err = hex.DecodeString(c.Witness); err != nil {
		return c, pageError("invalid_cursor", "invalid witness digest")
	}
	return c, nil
}

func readPageWitness(f *os.File, boundary int64, a *HistoryPageAccounting) (string, error) {
	if boundary < 0 {
		return "", pageError("invalid_cursor", "negative boundary")
	}
	n := min(boundary, int64(pageWitnessBytes))
	b := make([]byte, int(n))
	if _, err := f.ReadAt(b, boundary-n); err != nil {
		return "", pageError("refresh_required", "boundary no longer readable")
	}
	a.WitnessBytes += n
	return pageDigest(b), nil
}

func checkPageWitness(f *os.File, c historyPageCursor, a *HistoryPageAccounting) error {
	w, err := readPageWitness(f, c.Boundary, a)
	if err != nil {
		return err
	}
	if w != c.Witness {
		return pageError("refresh_required", "witnessed boundary bytes changed")
	}
	if c.Boundary > 0 {
		var b [1]byte
		if _, err = f.ReadAt(b[:], c.Boundary-1); err != nil || (!c.Discarding && b[0] != '\n') {
			return pageError("invalid_cursor", "boundary is not a complete record")
		}
		a.WitnessBytes++
	}
	return nil
}

func verifyHistoryPageMeta(f *os.File, cwd, id string, a *HistoryPageAccounting) error {
	b := make([]byte, 4096)
	var record []byte
	for len(record) < 1024*1024 {
		n, err := f.ReadAt(b, int64(len(record)))
		a.MetadataBytes += int64(n)
		if at := bytes.IndexByte(b[:n], '\n'); at >= 0 {
			record = append(record, b[:at]...)
			var meta struct {
				Type    string
				Payload struct{ ID, Cwd string }
			}
			if json.Unmarshal(record, &meta) != nil || meta.Type != "session_meta" || meta.Payload.ID != id || !sameWorkingDir(meta.Payload.Cwd, cwd) {
				return pageError("refresh_required", "opened source metadata differs")
			}
			return nil
		}
		record = append(record, b[:n]...)
		if err != nil {
			break
		}
	}
	return pageError("source_unavailable", "bounded complete session metadata missing")
}

func appendPageLimit(page *HistoryPage, code string, offset int64) {
	for _, limit := range page.Limits {
		if limit.Code == code {
			return
		}
	}
	if len(page.Limits) < 16 {
		page.Limits = append(page.Limits, HistoryPageLimit{Code: code, Offset: offset})
	}
}

func previewHistoryPage(text string) (string, bool) {
	count := 0
	for offset := range text {
		if count == historyTextRunes {
			return text[:offset], true
		}
		count++
	}
	return text, false
}

func decodeHistoryPageRecord(raw []byte, offset int64, scope string, identity pageFileIdentity, mode string) (*HistoryPageRow, string, error) {
	var record struct {
		Type      string
		Timestamp string
		Payload   struct {
			Type, Role, Message, ID, Name, Input, Arguments string
			CallID                                          string `json:"call_id"`
			Content                                         []struct{ Type, Text string }
			Summary                                         []struct{ Type, Text string }
			Output                                          json.RawMessage
		}
	}
	if !utf8.Valid(raw) || json.Unmarshal(raw, &record) != nil {
		return nil, "malformed_record", nil
	}
	p := record.Payload
	if mode == HistoryPageEvents && record.Type == HistoryPageResponseItems && p.Type == "message" && (p.Role == "user" || p.Role == "assistant") {
		return nil, "", pageError("unsupported_representation", "response messages encountered in legacy event mode")
	}
	row := HistoryPageRow{Offset: offset, Kind: "message", Role: p.Role, Timestamp: record.Timestamp}
	if record.Type == HistoryPageResponseItems && mode == HistoryPageResponseItems {
		switch p.Type {
		case "message":
			if p.Role != "user" && p.Role != "assistant" {
				return nil, "", nil
			}
			var parts []string
			for _, part := range p.Content {
				if part.Type == "input_text" || part.Type == "output_text" {
					parts = append(parts, part.Text)
				}
			}
			row.Text = strings.Join(parts, "\n")
		case "reasoning":
			var parts []string
			for _, part := range p.Summary {
				// Native records can repeat the same summary part. Deduplicate
				// within this record only; distinct source rows keep their identity.
				if !slices.Contains(parts, part.Text) {
					parts = append(parts, part.Text)
				}
			}
			row.Kind = "thinking"
			row.Role = "assistant"
			row.Partial = true
			row.Detail = &HistoryDetail{Kind: "thinking", Title: "Thinking", Text: strings.Join(parts, "\n")}
		case "custom_tool_call", "function_call":
			row.Kind = "tool_call"
			row.Role = "assistant"
			row.Partial = true
			correlation := p.CallID
			if correlation == "" {
				correlation = p.ID
			}
			input := p.Input
			if p.Type == "function_call" {
				input = p.Arguments
			}
			row.Detail = &HistoryDetail{Kind: "tool", CorrelationID: correlation, Title: p.Name, Text: input}
		case "custom_tool_call_output", "function_call_output":
			row.Kind = "tool_output"
			row.Role = "assistant"
			row.Partial = true
			row.Detail = &HistoryDetail{Kind: "tool", CorrelationID: p.CallID, Output: codexOutputText(p.Output)}
		default:
			return nil, "", nil
		}
	} else if record.Type == HistoryPageEvents {
		if p.Type != "user_message" && p.Type != "agent_message" {
			return nil, "", nil
		}
		if mode == HistoryPageResponseItems {
			return nil, "event_representation_excluded", nil
		}
		row.Role = "user"
		if p.Type == "agent_message" {
			row.Role = "assistant"
		}
		row.Text = p.Message
	} else {
		return nil, "", nil
	}
	if row.Kind == "message" && row.Role == "user" && IsInjectedContext(row.Text) {
		return nil, "", nil
	}
	row.Text, row.BodyTruncated = previewHistoryPage(row.Text)
	if row.Detail != nil {
		var clipped bool
		row.Detail.Text, clipped = previewHistoryPage(row.Detail.Text)
		row.BodyTruncated = row.BodyTruncated || clipped
		row.Detail.Output, clipped = previewHistoryPage(row.Detail.Output)
		row.BodyTruncated = row.BodyTruncated || clipped
		// Names and correlations are provider text too. Bound their retained
		// display size and disclose lost correlation rather than silently join.
		row.Detail.Title, clipped = previewPageRunes(row.Detail.Title, 256)
		row.BodyTruncated = row.BodyTruncated || clipped
		row.Detail.CorrelationID, clipped = previewPageRunes(row.Detail.CorrelationID, 1024)
		if clipped {
			row.Detail.CorrelationID = ""
			row.BodyTruncated = true
			row.Partial = true
		}
	}
	row.SourceID = pageDigest([]byte(fmt.Sprintf("%s:%d:%d:%d:%d:%d:0", scope, identity.Device, identity.Inode, identity.BirthSeconds, identity.BirthNanos, offset)))
	row.RecordRevision = pageDigest(raw)
	return &row, "", nil
}

func previewPageRunes(text string, limit int) (string, bool) {
	count := 0
	for offset := range text {
		if count == limit {
			return text[:offset], true
		}
		count++
	}
	return text, false
}
