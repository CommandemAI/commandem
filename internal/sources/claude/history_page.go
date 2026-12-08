package claude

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

	"github.com/CommandemAI/commandem/internal/chathistorywire"
)

const (
	HistoryPageRepresentation = "claude_jsonl"
	historyPageDefaultRows    = 40
	historyPageMaximumRows    = 120 // conversational target, independent of the raw record safety cap
	historyPageMaximumRawRows = 400
	historyPageScanTime       = time.Second
	historyPageDefaultBytes   = 1 << 20
	historyPageMaximumBytes   = 8 << 20
	historyPageMaximumRecords = 4096
	historyPagePreviewBytes   = 8000
)

type HistoryPageRequest struct {
	Before         string
	Account        string // exact resolved nonsecret Profile name, in addition to source path
	Rows, MaxBytes int    // Rows counts user/assistant text blocks; activities use only raw safety budget
	// Caller-owned display-only projection, applied BEFORE preview clipping.
	// The canonical agent/endpoint supply the same leading-seed projection.
	ProjectUserText func(string) string
}
type HistoryPage = chathistorywire.HistoryPage
type HistoryPageError struct{ Code, Reason string }

func (e *HistoryPageError) Error() string          { return "Claude history page: " + e.Code + ": " + e.Reason }
func historyPageFailure(code, reason string) error { return &HistoryPageError{code, reason} }

type historyPageFileIdentity struct {
	Device, Inode            uint64
	BirthSeconds, BirthNanos int64
}
type historyPageCursor struct {
	Version        int                     `json:"v"`
	Scope          string                  `json:"scope"`
	Identity       historyPageFileIdentity `json:"identity"`
	Boundary       int64                   `json:"boundary"`
	ObservedSize   int64                   `json:"size"`
	Witness        string                  `json:"witness"`
	Skip           int                     `json:"skip"` // already emitted newest blocks in the boundary record
	RecordRevision string                  `json:"record_revision,omitempty"`
	Discarding     bool                    `json:"discarding,omitempty"` // bounded continuation through one omitted oversized record
}

func historyPageDigest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func historyPageLimit(page *HistoryPage, code string, offset int64) {
	for _, v := range page.Limits {
		if v.Code == code {
			return
		}
	}
	if len(page.Limits) < 16 {
		page.Limits = append(page.Limits, chathistorywire.HistoryLimit{Code: code, Offset: offset})
	}
}
func historyPageWitness(f *os.File, boundary int64, page *HistoryPage) (string, error) {
	n := min(boundary, int64(256))
	b := make([]byte, int(n))
	if _, err := f.ReadAt(b, boundary-n); err != nil {
		return "", historyPageFailure("refresh_required", "Source boundary changed.")
	}
	page.Accounting.WitnessBytes += n
	return historyPageDigest(b), nil
}
func decodeClaudeHistoryCursor(raw string) (historyPageCursor, error) {
	var c historyPageCursor
	if len(raw) > 4096 {
		return c, historyPageFailure("invalid_cursor", "Cursor exceeds its bound.")
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil {
		return c, historyPageFailure("invalid_cursor", "Cursor encoding differs.")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || c.Version != 1 || c.Boundary <= 0 || c.ObservedSize < c.Boundary || c.Identity.Inode == 0 || c.Skip < 0 || c.Skip > 1_000_000 || len(c.Scope) != 64 || len(c.Witness) != 64 || ((c.Skip > 0) != (len(c.RecordRevision) == 64)) || (c.Discarding && c.Skip != 0) {
		return c, historyPageFailure("invalid_cursor", "Cursor fields differ.")
	}
	for _, hash := range []string{c.Scope, c.Witness, c.RecordRevision} {
		if hash != "" {
			if _, err := hex.DecodeString(hash); err != nil {
				return c, historyPageFailure("invalid_cursor", "Cursor digest differs.")
			}
		}
	}
	return c, nil
}

// ReadHistoryPageAt reads one bounded source-current page from the exact inherited
// provider Profile/project/session path. It never enumerates the entire history,
// copies a transcript, changes provider context, or starts a provider. Claude's
// existing directory-scoped ownership contract is preserved; embedded historical
// cwd is not reinterpreted as current authority (renamed project copies exist).
func ReadHistoryPageAt(home, workingDir, id string, request HistoryPageRequest) (HistoryPage, error) {
	return readClaudeHistoryPageAt(home, workingDir, id, request, time.Now)
}

// ReadDisplayHistoryPageAt is ReadHistoryPageAt for a client that pages by
// scroll gesture: it walks past scan windows with no displayable row.
func ReadDisplayHistoryPageAt(home, workingDir, id string, request HistoryPageRequest) (HistoryPage, error) {
	return readNonEmptyHistoryPage(home, workingDir, id, request, time.Now)
}

// A page whose scan window held no displayable row (long runs of tool output,
// progress or harness records) used to come back empty with has_more, which
// stalls a scroll-up that issues one request per gesture. Keep walking the
// cursor chain until a page has rows, the source ends, or the per-request
// budget is spent. Every cursor remains valid, so the last page's cursor is
// the continuation.
const (
	historyEmptyPageBudget = 1500 * time.Millisecond
	historyEmptyPageHops   = 64
)

func readNonEmptyHistoryPage(home, workingDir, id string, request HistoryPageRequest, clock func() time.Time) (HistoryPage, error) {
	deadline := clock().Add(historyEmptyPageBudget)
	page, err := readClaudeHistoryPageAt(home, workingDir, id, request, clock)
	for hop := 0; err == nil && len(page.Rows) == 0 && page.HasMore && page.NextCursor != "" &&
		hop < historyEmptyPageHops && clock().Before(deadline); hop++ {
		next := request
		next.Before = page.NextCursor
		page, err = readClaudeHistoryPageAt(home, workingDir, id, next, clock)
	}
	return page, err
}

// The cooperative scan clock belongs to this request, never shared state.
func readClaudeHistoryPageAt(home, workingDir, id string, request HistoryPageRequest, clock func() time.Time) (HistoryPage, error) {
	account := request.Account
	if account == "" {
		account = "default"
	}
	page := HistoryPage{SchemaVersion: 1, Provider: "claude", Account: account, Session: id, Representation: HistoryPageRepresentation, SourceCurrent: true, Rows: []chathistorywire.HistoryRow{}}
	if request.Rows < 0 || request.MaxBytes < 0 {
		return page, historyPageFailure("invalid_request", "Negative page budget.")
	}
	rows := request.Rows
	if rows == 0 {
		rows = historyPageDefaultRows
	}
	rows = min(rows, historyPageMaximumRows)
	budget := request.MaxBytes
	if budget == 0 {
		budget = historyPageDefaultBytes
	}
	budget = min(budget, historyPageMaximumBytes)
	lookup := time.Now()
	path, ok := SessionPathAt(home, workingDir, id)
	page.Accounting.LookupMicroseconds = time.Since(lookup).Microseconds()
	if !ok {
		return page, historyPageFailure("source_unavailable", "Exact local session is unavailable.")
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return page, historyPageFailure("source_unavailable", "Source must be a regular non-symlink file.")
	}
	f, err := os.Open(path)
	if err != nil {
		return page, historyPageFailure("source_unavailable", "Exact local session could not be opened.")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		return page, historyPageFailure("refresh_required", "Opened source changed.")
	}
	identity, err := claudeHistoryPageIdentity(info)
	if err != nil {
		return page, err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return page, err
	}
	scope := historyPageDigest([]byte("claude-page-v1\x00" + resolved + "\x00" + filepath.Clean(workingDir) + "\x00" + id + "\x00" + account))
	boundary := info.Size()
	skip := 0
	revision := ""
	discarding := false
	if request.Before != "" {
		c, err := decodeClaudeHistoryCursor(request.Before)
		if err != nil {
			return page, err
		}
		if c.Scope != scope {
			return page, historyPageFailure("invalid_cursor", "Profile/project/session scope differs.")
		}
		if c.Identity != identity || info.Size() < c.ObservedSize {
			return page, historyPageFailure("refresh_required", "Source was replaced or shrank.")
		}
		boundary, skip, revision, discarding = c.Boundary, c.Skip, c.RecordRevision, c.Discarding
		witness, err := historyPageWitness(f, boundary, &page)
		if err != nil {
			return page, err
		}
		if witness != c.Witness {
			return page, historyPageFailure("refresh_required", "Witnessed source bytes changed.")
		}
		var last [1]byte
		if _, err := f.ReadAt(last[:], boundary-1); err != nil || (!discarding && last[0] != '\n') {
			return page, historyPageFailure("invalid_cursor", "Boundary is not a complete record.")
		}
		page.Accounting.WitnessBytes++
	}
	initialBoundary := boundary
	initialWitness, err := historyPageWitness(f, boundary, &page)
	if err != nil {
		return page, err
	}
	// Cooperative selected-source budget; lookup above is timed separately.
	// Synchronous filesystem IO and JSON decode are still bounded by bytes,
	// not preempted by this deadline.
	scanDeadline := clock().Add(historyPageScanTime)
	conversations := 0
	n := min(boundary, int64(budget))
	position := boundary - n
	data := make([]byte, int(n))
	if _, err = f.ReadAt(data, position); err != nil {
		return page, historyPageFailure("refresh_required", "Source changed during read.")
	}
	page.Accounting.SourceBytes = n
	end := len(data)
	nextBoundary := boundary
	nextSkip := skip
	nextRevision := revision
	progress := false
	if discarding {
		// Never decode the prefix of a record whose suffix was omitted.
		end = bytes.LastIndexByte(data, '\n') + 1
		historyPageLimit(&page, "oversized_record", boundary)
		page.BodyPreviewLimited = true
		if end == 0 {
			nextBoundary = position
			progress = true
		} else {
			discarding = false
			nextBoundary = position + int64(end)
			progress = true
		}
	} else if request.Before == "" && end > 0 && data[end-1] != '\n' {
		end = bytes.LastIndexByte(data, '\n') + 1
		historyPageLimit(&page, "incomplete_record", boundary)
		if end == 0 {
			nextBoundary = position
			discarding = position > 0
			progress = true
		} else {
			nextBoundary = position + int64(end)
		}
	}
	for end > 0 && conversations < rows && len(page.Rows) < historyPageMaximumRawRows && page.Accounting.DecodedRecords < historyPageMaximumRecords {
		if !clock().Before(scanDeadline) {
			historyPageLimit(&page, "scan_time_budget_exhausted", nextBoundary)
			break
		}
		start := bytes.LastIndexByte(data[:end-1], '\n') + 1
		if start == 0 && position > 0 {
			if !progress {
				// One record cannot fit this request. Omit it explicitly and
				// advance a fragment cursor, without an unbounded backward scan.
				historyPageLimit(&page, "oversized_record", nextBoundary)
				page.BodyPreviewLimited = true
				nextBoundary, nextSkip, nextRevision = position, 0, ""
				discarding = true
				progress = true
			} else {
				historyPageLimit(&page, "scan_budget_exhausted", nextBoundary)
			}
			break
		}
		raw := data[start:end]
		offset := position + int64(start)
		recordEnd := position + int64(end)
		page.Accounting.DecodedRecords++
		decoded, limit, err := decodeClaudeHistoryRecord(raw, scope, identity, offset, id, request.ProjectUserText)
		if err != nil {
			return page, err
		}
		if limit != "" {
			historyPageLimit(&page, limit, offset)
		}
		if nextSkip > 0 && nextRevision != historyPageDigest(raw) {
			return page, historyPageFailure("refresh_required", "Partially read record changed.")
		}
		if nextSkip > len(decoded) {
			return page, historyPageFailure("refresh_required", "Partially read record shape changed.")
		}
		already := nextSkip
		partialRecord := false
		for at := len(decoded) - 1 - already; at >= 0; at-- {
			if !clock().Before(scanDeadline) {
				historyPageLimit(&page, "scan_time_budget_exhausted", nextBoundary)
				if already > 0 {
					nextBoundary, nextSkip, nextRevision = recordEnd, already, historyPageDigest(raw)
				}
				partialRecord = true
				break
			}
			row := decoded[at]
			page.BodyPreviewLimited = page.BodyPreviewLimited || row.MessageBodyTruncated
			page.Rows = append(page.Rows, row)
			if row.Event == "message" && (row.Role == "user" || row.Role == "assistant") {
				conversations++
			}
			already++
			progress = true
			if (conversations == rows || len(page.Rows) == historyPageMaximumRawRows) && already < len(decoded) {
				nextBoundary, nextSkip, nextRevision = recordEnd, already, historyPageDigest(raw)
				partialRecord = true
				break
			}
		}
		if partialRecord {
			break
		}
		nextBoundary, nextSkip, nextRevision = offset, 0, ""
		progress = true
		end = start
	}
	page.HasMore = nextBoundary > 0
	if page.HasMore && conversations < rows && len(page.Rows) == historyPageMaximumRawRows {
		historyPageLimit(&page, "row_budget_exhausted", nextBoundary)
	}
	if page.HasMore && page.Accounting.DecodedRecords == historyPageMaximumRecords {
		historyPageLimit(&page, "record_budget_exhausted", nextBoundary)
	}
	if page.HasMore && end == 0 && position > 0 {
		historyPageLimit(&page, "scan_budget_exhausted", nextBoundary)
	}
	after, statErr := f.Stat()
	current, pathErr := os.Stat(path)
	if statErr != nil || pathErr != nil || !os.SameFile(info, after) || !os.SameFile(info, current) || after.Size() < info.Size() || current.Size() < info.Size() {
		return HistoryPage{}, historyPageFailure("refresh_required", "Source was replaced or shrank during read.")
	}
	witness, err := historyPageWitness(f, initialBoundary, &page)
	if err != nil || witness != initialWitness {
		return HistoryPage{}, historyPageFailure("refresh_required", "Witnessed source changed during read.")
	}
	if page.HasMore && progress {
		witness, err := historyPageWitness(f, nextBoundary, &page)
		if err != nil {
			return HistoryPage{}, err
		}
		cursor := historyPageCursor{Version: 1, Scope: scope, Identity: identity, Boundary: nextBoundary, ObservedSize: info.Size(), Witness: witness, Skip: nextSkip, RecordRevision: nextRevision, Discarding: discarding}
		b, _ := json.Marshal(cursor)
		page.NextCursor = base64.RawURLEncoding.EncodeToString(b)
	} else if page.HasMore && len(page.Limits) == 0 {
		historyPageLimit(&page, "scan_budget_exhausted", nextBoundary)
	}
	slices.Reverse(page.Rows)
	return page, nil
}

// isInjectedUserText reports user-role text the harness injected (background
// task notifications, system reminders) rather than something the user typed.
func isInjectedUserText(text string) bool {
	t := strings.TrimLeft(text, " \t\r\n")
	if strings.HasPrefix(t, "<task-notification>") || strings.HasPrefix(t, "<system-reminder>") {
		return true
	}
	// Slash-command plumbing (the /compact "Compacted" output, the command
	// name/message/args wrappers, the local-command caveat) is stored as user
	// records but is not owner text.
	return IsInjectedUserText(t)
}

func previewClaudeHistory(text string, budget int) (string, bool) {
	if len(text) <= budget {
		return text, false
	}
	cut := budget
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut], true
}
func claudeHistoryResult(raw json.RawMessage) (string, bool) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, false
	}
	var parts []struct{ Type, Text string }
	if json.Unmarshal(raw, &parts) == nil {
		var out []string
		limited := false
		for _, part := range parts {
			if part.Type == "text" {
				out = append(out, part.Text)
			} else {
				out = append(out, "[Attachment recorded; unavailable in this saved preview]")
				limited = true
			}
		}
		return strings.Join(out, "\n"), limited
	}
	return "[Recorded result is not a text preview]", true
}
func decodeClaudeHistoryRecord(raw []byte, scope string, identity historyPageFileIdentity, offset int64, session string, projectUserText func(string) string) ([]chathistorywire.HistoryRow, string, error) {
	var record struct {
		Type, Timestamp  string
		SessionID        string `json:"sessionId"`
		IsMeta           bool   `json:"isMeta"`
		IsSidechain      bool   `json:"isSidechain"`
		IsCompactSummary bool   `json:"isCompactSummary"`
		Message          struct {
			Role    string
			Content json.RawMessage
		}
	}
	if !utf8.Valid(raw) || json.Unmarshal(raw, &record) != nil {
		return nil, "malformed_record", nil
	}
	if record.Type != "user" && record.Type != "assistant" {
		return nil, "", nil
	}
	// Harness-authored records are not conversation: meta/injected context,
	// sub-agent sidechains and compaction summaries were rendering as user
	// messages. Dropped from the display page (they stay in the transcript).
	if record.IsMeta || record.IsSidechain || record.IsCompactSummary {
		return nil, "", nil
	}
	if record.SessionID != "" && record.SessionID != session {
		return nil, "", historyPageFailure("refresh_required", "Recorded session identity differs.")
	}
	role := record.Message.Role
	if role == "" {
		role = record.Type
	}
	if role != "user" && role != "assistant" {
		return nil, "unsupported_content", nil
	}
	var blocks []struct {
		Type, Text, Thinking, Name, ID string
		Input, Content                 json.RawMessage
		ToolUseID                      string `json:"tool_use_id"`
		IsError                        bool   `json:"is_error"`
	}
	var plain string
	if json.Unmarshal(record.Message.Content, &plain) == nil {
		blocks = append(blocks, struct {
			Type, Text, Thinking, Name, ID string
			Input, Content                 json.RawMessage
			ToolUseID                      string `json:"tool_use_id"`
			IsError                        bool   `json:"is_error"`
		}{Type: "text", Text: plain})
	} else if json.Unmarshal(record.Message.Content, &blocks) != nil {
		return nil, "malformed_record", nil
	}
	var rows []chathistorywire.HistoryRow
	limit := ""
	for index, block := range blocks {
		row := chathistorywire.HistoryRow{Ts: record.Timestamp, Historical: true, Role: role, Event: "message", RecordRevision: historyPageDigest(raw)}
		row.SourceID = historyPageDigest([]byte(fmt.Sprintf("%s:%d:%d:%d:%d:%d:%d", scope, identity.Device, identity.Inode, identity.BirthSeconds, identity.BirthNanos, offset, index)))
		switch block.Type {
		case "text":
			row.Text = block.Text
		case "thinking", "redacted_thinking":
			row.Event = "history_activity"
			row.Role = "assistant"
			row.HistoryActivityKind = "thinking"
			row.HistoryPartial = true
			row.Text = block.Thinking
			row.StepCount = 1
		case "tool_use":
			row.Event = "history_activity"
			row.Role = "assistant"
			row.HistoryActivityKind = "tool_call"
			row.HistoryPartial = true
			row.Tool = block.Name
			row.ToolID = block.ID
			row.ToolInput = string(block.Input)
			var input map[string]json.RawMessage
			if json.Unmarshal(block.Input, &input) == nil {
				for _, key := range []string{"file_path", "path", "notebook_path"} {
					if json.Unmarshal(input[key], &row.FilePath) == nil && row.FilePath != "" {
						break
					}
				}
			}
		case "tool_result":
			row.Event = "history_activity"
			row.Role = "assistant"
			row.HistoryActivityKind = "tool_output"
			row.HistoryPartial = true
			row.ToolID = block.ToolUseID
			row.ToolError = block.IsError
			var limited bool
			row.Text, limited = claudeHistoryResult(block.Content)
			if limited {
				limit = "unsupported_content"
			}
		default:
			limit = "unsupported_content"
			continue
		}
		if row.Event == "message" && role == "user" && isInjectedUserText(block.Text) {
			continue
		}
		if row.Event == "message" && role == "user" && projectUserText != nil {
			row.Text = projectUserText(row.Text)
		}
		if row.Event == "message" && strings.TrimSpace(row.Text) == "" {
			continue
		}
		// Preserve the existing native message preview range (16k characters);
		// thinking/tool bodies keep the existing Go8k-byte bound.
		if row.Event == "message" {
			count := 0
			for offset := range row.Text {
				if count == 16000 {
					row.Text = row.Text[:offset]
					row.MessageBodyTruncated = true
					break
				}
				count++
			}
		} else {
			var clipped bool
			row.Text, clipped = previewClaudeHistory(row.Text, historyPagePreviewBytes)
			row.MessageBodyTruncated = row.MessageBodyTruncated || clipped
		}
		var inputClipped bool
		row.ToolInput, inputClipped = previewClaudeHistory(row.ToolInput, historyPagePreviewBytes)
		row.MessageBodyTruncated = row.MessageBodyTruncated || inputClipped
		for _, field := range []*string{&row.Tool, &row.FilePath} {
			var clipped bool
			*field, clipped = previewClaudeHistory(*field, 256)
			row.MessageBodyTruncated = row.MessageBodyTruncated || clipped
		}
		correlation, clipped := previewClaudeHistory(row.ToolID, 1024)
		if clipped {
			row.ToolID = ""
			row.MessageBodyTruncated = true
		} else {
			row.ToolID = correlation
		}
		rows = append(rows, row)
	}
	return rows, limit, nil
}
