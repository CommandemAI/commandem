package tokens

// Per-transcript parsers behind the all-agents archive analysis (see
// archive.go). Each parser turns ONE provider transcript into an archFile: a
// compact, window-independent list of usage events. The window, the project
// attribution and the cross-file de-duplication are all applied LATER, at
// aggregation time, so the parsed form is cacheable by file identity alone.
//
// The three on-disk formats are EXTERNAL contracts (re-verify on a provider
// CLI upgrade, like every other transcript reader here):
//
//   - Claude: one JSON line per content block. An assistant message is streamed
//     as several lines that share message.id + requestId and carry a growing
//     usage object, so the lines of one message are MERGED (field-wise max).
//   - Codex: `event_msg/token_count` lines carry a CUMULATIVE
//     info.total_token_usage plus the last request's info.last_token_usage.
//     Verified on the real archive (927 rollouts, 280,878 events): totals never
//     decrease, each delta equals last_token_usage, total_tokens ==
//     input+output (cached is a subset of input, reasoning a subset of output).
//   - Gemini: messages carry a `tokens` object; the file is event-sourced, so
//     the same message id repeats in every `$set` snapshot and is merged.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// archParserVersion invalidates every cached sidecar when a parser changes
// what it extracts. Bump it with any change to archFile/archEvent semantics.
const archParserVersion = 2

// maxArchiveLine bounds one JSONL line. A longer line is skipped and counted
// (the file is then reported partial), never silently treated as empty.
const maxArchiveLine = 128 << 20

// archEvent is one usage event. Usage is already normalised to the shared
// four-bucket shape: Input = fresh input, CacheCreate, CacheRead, Output.
type archEvent struct {
	TS       int64 // unix milliseconds; 0 = the line carried no usable timestamp
	Cwd      uint16
	Model    uint16
	Key      uint64 // cross-file identity (Claude message+request hash); 0 = none
	Usage    Usage
	Lines    int32 // lines merged into this event (Claude streaming)
	RawTotal int64 // what naive per-line / per-event summing would have added
}

// archFile is the parsed, window-independent form of one transcript.
type archFile struct {
	Parser  int
	Path    string
	Size    int64
	ModNS   int64
	Ino     uint64
	Cwds    []string
	Models  []string
	Events  []archEvent
	Session string
	Origin  string // gemini: the <tmp>/<name> directory the chat lives in

	// Provider-specific effect counters (window-independent file facts).
	OversizeLines   int
	Skipped         int // usage-looking lines that failed to parse (format drift)
	CodexForked     bool
	CodexBaseline   int64 // inherited cumulative tokens at the first event
	CodexInherited  int   // fork-replayed events skipped
	CodexResets     int   // cumulative counter went backwards
	CodexInfoNull   int   // token_count events with no info object
	GeminiTotalMiss int   // messages whose total != sum of its parts
}

type internTable struct {
	vals []string
	idx  map[string]uint16
}

func (t *internTable) id(s string) uint16 {
	if i, ok := t.idx[s]; ok {
		return i
	}
	if t.idx == nil {
		t.idx = map[string]uint16{}
	}
	if len(t.vals) >= 0xFFFF {
		return 0xFFFF // table full: collapse into the last slot rather than wrap
	}
	i := uint16(len(t.vals))
	t.vals = append(t.vals, s)
	t.idx[s] = i
	return i
}

// forEachLine calls fn for every newline-delimited line without a per-line
// allocation. The slice passed to fn is only valid during the call. A line
// longer than max is dropped and counted.
func forEachLine(r io.Reader, max int, fn func(line []byte)) (oversize int, err error) {
	br := bufio.NewReaderSize(r, 1<<20)
	var scratch []byte
	over := false
	for {
		frag, rerr := br.ReadSlice('\n')
		switch {
		case rerr == nil && scratch == nil && !over:
			fn(bytes.TrimRight(frag, "\r\n"))
			continue
		case rerr == bufio.ErrBufferFull:
			if !over {
				if len(scratch)+len(frag) > max {
					over = true
					scratch = scratch[:0]
				} else {
					scratch = append(scratch, frag...)
				}
			}
			continue
		}
		// Final fragment of a line that spanned buffers, or the last line.
		if over {
			oversize++
		} else if len(scratch) > 0 || len(frag) > 0 {
			if len(scratch)+len(frag) <= max {
				scratch = append(scratch, frag...)
				fn(bytes.TrimRight(scratch, "\r\n"))
			} else {
				oversize++
			}
		}
		scratch = scratch[:0]
		over = false
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return oversize, nil
			}
			return oversize, rerr
		}
	}
}

func parseTSms(s string) int64 {
	if s == "" {
		return 0
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

func maxUsage(a, b Usage) Usage {
	if b.Input > a.Input {
		a.Input = b.Input
	}
	if b.Output > a.Output {
		a.Output = b.Output
	}
	if b.CacheCreate > a.CacheCreate {
		a.CacheCreate = b.CacheCreate
	}
	if b.CacheRead > a.CacheRead {
		a.CacheRead = b.CacheRead
	}
	return a
}

func hashKey(parts ...string) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	v := h.Sum64()
	if v == 0 {
		v = 1
	}
	return v
}

// ---------------------------------------------------------------- Claude ---

var claudeAssistantMarker = []byte(`"type":"assistant"`)
var claudeUsageMarker = []byte(`"usage"`)

type claudeArchLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Cwd       string `json:"cwd"`
	RequestID string `json:"requestId"`
	SessionID string `json:"sessionId"`
	Message   struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			Input       int64 `json:"input_tokens"`
			Output      int64 `json:"output_tokens"`
			CacheCreate int64 `json:"cache_creation_input_tokens"`
			CacheRead   int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

func parseClaudeArchive(path string) (archFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return archFile{}, err
	}
	defer f.Close()
	out := archFile{Parser: archParserVersion, Path: path}
	// <home>/projects/<encoded launch dir>/...: the directory is Claude's own
	// record of which project launched the session.
	if i := strings.Index(filepath.ToSlash(path), "/projects/"); i >= 0 {
		out.Origin = strings.SplitN(filepath.ToSlash(path)[i+len("/projects/"):], "/", 2)[0]
	}
	var cwds, models internTable
	byKey := map[uint64]int{}
	oversize, err := forEachLine(f, maxArchiveLine, func(line []byte) {
		if !bytes.Contains(line, claudeAssistantMarker) || !bytes.Contains(line, claudeUsageMarker) {
			return
		}
		var ln claudeArchLine
		if json.Unmarshal(line, &ln) != nil {
			out.Skipped++
			return
		}
		if ln.Type != "assistant" || ln.Message.Usage == nil {
			return
		}
		u := Usage{
			Input: ln.Message.Usage.Input, Output: ln.Message.Usage.Output,
			CacheCreate: ln.Message.Usage.CacheCreate, CacheRead: ln.Message.Usage.CacheRead,
		}
		if u.Total() == 0 {
			return
		}
		if out.Session == "" {
			out.Session = ln.SessionID
		}
		var key uint64
		if ln.Message.ID != "" {
			key = hashKey(ln.Message.ID, ln.RequestID)
			if i, ok := byKey[key]; ok {
				ev := &out.Events[i]
				ev.Usage = maxUsage(ev.Usage, u)
				ev.Lines++
				ev.RawTotal += u.Total()
				return
			}
		}
		ev := archEvent{
			TS: parseTSms(ln.Timestamp), Cwd: cwds.id(ln.Cwd), Model: models.id(ln.Message.Model),
			Key: key, Usage: u, Lines: 1, RawTotal: u.Total(),
		}
		if key != 0 {
			byKey[key] = len(out.Events)
		}
		out.Events = append(out.Events, ev)
	})
	out.OversizeLines = oversize
	out.Cwds, out.Models = cwds.vals, models.vals
	return out, err
}

// ----------------------------------------------------------------- Codex ---

type codexArchUsage struct {
	Input       int64 `json:"input_tokens"`
	Cached      int64 `json:"cached_input_tokens"`
	CacheWrite  int64 `json:"cache_write_input_tokens"`
	Output      int64 `json:"output_tokens"`
	Reasoning   int64 `json:"reasoning_output_tokens"`
	TotalTokens int64 `json:"total_tokens"`
}

func (u codexArchUsage) sub(o codexArchUsage) (codexArchUsage, bool) {
	d := codexArchUsage{
		Input: u.Input - o.Input, Cached: u.Cached - o.Cached, CacheWrite: u.CacheWrite - o.CacheWrite,
		Output: u.Output - o.Output, Reasoning: u.Reasoning - o.Reasoning, TotalTokens: u.TotalTokens - o.TotalTokens,
	}
	return d, d.Input >= 0 && d.Cached >= 0 && d.CacheWrite >= 0 && d.Output >= 0
}

// normalized maps codex's shape onto the shared buckets. Cached input and cache
// writes are subsets of input_tokens (verified), so fresh input is what is left.
func (u codexArchUsage) normalized() Usage {
	fresh := u.Input - u.Cached - u.CacheWrite
	if fresh < 0 {
		fresh = 0
	}
	return Usage{Input: fresh, Output: u.Output, CacheCreate: u.CacheWrite, CacheRead: u.Cached}
}

func (u codexArchUsage) total() int64 { return u.Input + u.Output }

type codexArchLine struct {
	Timestamp string `json:"timestamp"`
	Ordinal   *int64 `json:"ordinal"`
	Payload   struct {
		Type string `json:"type"`
		Info *struct {
			Total codexArchUsage `json:"total_token_usage"`
			Last  codexArchUsage `json:"last_token_usage"`
		} `json:"info"`
	} `json:"payload"`
}

type codexMetaLine struct {
	Payload struct {
		ID                         string `json:"id"`
		Cwd                        string `json:"cwd"`
		ForkedFromID               string `json:"forked_from_id"`
		SubagentHistoryStartOrdnal *int64 `json:"subagent_history_start_ordinal"`
	} `json:"payload"`
}

type codexContextLine struct {
	Payload struct {
		Cwd   string `json:"cwd"`
		Model string `json:"model"`
	} `json:"payload"`
}

var (
	codexTokenCountMarker = []byte(`"token_count"`)
	codexSessionMeta      = []byte(`"type":"session_meta"`)
	codexTurnContext      = []byte(`"type":"turn_context"`)
	codexEventMsg         = []byte(`"type":"event_msg"`)
)

func lineHead(line []byte, n int) []byte {
	if len(line) < n {
		return line
	}
	return line[:n]
}

func parseCodexArchive(path string) (archFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return archFile{}, err
	}
	defer f.Close()
	out := archFile{Parser: archParserVersion, Path: path}
	var cwds, models internTable
	curCwd, curModel := uint16(0xFFFF), uint16(0xFFFF)
	var startOrdinal int64 = -1
	var prev codexArchUsage
	first := true
	oversize, err := forEachLine(f, maxArchiveLine, func(line []byte) {
		head := lineHead(line, 200)
		switch {
		case bytes.Contains(head, codexSessionMeta):
			var m codexMetaLine
			if json.Unmarshal(line, &m) != nil {
				out.Skipped++
				return
			}
			out.Session = m.Payload.ID
			if m.Payload.Cwd != "" {
				curCwd = cwds.id(m.Payload.Cwd)
			}
			if m.Payload.ForkedFromID != "" {
				out.CodexForked = true
				if m.Payload.SubagentHistoryStartOrdnal != nil {
					startOrdinal = *m.Payload.SubagentHistoryStartOrdnal
				}
			}
		case bytes.Contains(head, codexTurnContext):
			var c codexContextLine
			if json.Unmarshal(line, &c) != nil {
				out.Skipped++
				return
			}
			if c.Payload.Cwd != "" {
				curCwd = cwds.id(c.Payload.Cwd)
			}
			if c.Payload.Model != "" {
				curModel = models.id(c.Payload.Model)
			}
		case bytes.Contains(head, codexEventMsg) && bytes.Contains(line, codexTokenCountMarker):
			var ln codexArchLine
			if json.Unmarshal(line, &ln) != nil {
				out.Skipped++
				return
			}
			if ln.Payload.Type != "token_count" {
				return
			}
			if ln.Payload.Info == nil {
				out.CodexInfoNull++
				return
			}
			cur, last := ln.Payload.Info.Total, ln.Payload.Info.Last
			if first {
				first = false
				// An inherited cumulative total (a fork/resume that carries its
				// parent's counter) would show as total > last on the very first
				// event. Real archives have none, but the baseline is subtracted
				// rather than assumed zero so a future format cannot double count.
				if base, ok := cur.sub(last); ok {
					prev = base
					out.CodexBaseline = base.total()
				}
			}
			if out.CodexForked && startOrdinal > 0 && ln.Ordinal != nil && *ln.Ordinal < startOrdinal {
				out.CodexInherited++
				prev = cur
				return
			}
			delta, ok := cur.sub(prev)
			if !ok {
				// The counter went backwards: a restart. The new value is the usage
				// since the restart, so it is the delta.
				out.CodexResets++
				delta = cur
			}
			prev = cur
			if delta.total() == 0 && last.total() == 0 {
				return
			}
			out.Events = append(out.Events, archEvent{
				TS: parseTSms(ln.Timestamp), Cwd: curCwd, Model: curModel,
				Usage: delta.normalized(), Lines: 1, RawTotal: last.total(),
			})
		}
	})
	out.OversizeLines = oversize
	out.Cwds, out.Models = cwds.vals, models.vals
	// A file whose cwd/model never appeared keeps the 0xFFFF sentinel; map it
	// onto an explicit empty entry so index lookups stay in range.
	fixSentinel(&out)
	return out, err
}

// fixSentinel replaces the "unset" index with a real empty-string entry.
func fixSentinel(f *archFile) {
	needCwd, needModel := false, false
	for _, e := range f.Events {
		if e.Cwd == 0xFFFF {
			needCwd = true
		}
		if e.Model == 0xFFFF {
			needModel = true
		}
	}
	cwdIdx, modelIdx := uint16(0), uint16(0)
	if needCwd {
		cwdIdx = uint16(len(f.Cwds))
		f.Cwds = append(f.Cwds, "")
	}
	if needModel {
		modelIdx = uint16(len(f.Models))
		f.Models = append(f.Models, "")
	}
	for i := range f.Events {
		if f.Events[i].Cwd == 0xFFFF {
			f.Events[i].Cwd = cwdIdx
		}
		if f.Events[i].Model == 0xFFFF {
			f.Events[i].Model = modelIdx
		}
	}
}

// ---------------------------------------------------------------- Gemini ---

type geminiArchTokens struct {
	Input   int64 `json:"input"`
	Output  int64 `json:"output"`
	Cached  int64 `json:"cached"`
	Thought int64 `json:"thoughts"`
	Tool    int64 `json:"tool"`
	Total   int64 `json:"total"`
}

type geminiArchMsg struct {
	ID        string            `json:"id"`
	Timestamp string            `json:"timestamp"`
	Model     string            `json:"model"`
	Tokens    *geminiArchTokens `json:"tokens"`
}

type geminiArchLine struct {
	geminiArchMsg
	Set *struct {
		Messages []geminiArchMsg `json:"messages"`
	} `json:"$set"`
	Messages []geminiArchMsg `json:"messages"`
}

var geminiTokensMarker = []byte(`"tokens"`)

func parseGeminiArchive(path string) (archFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return archFile{}, err
	}
	defer f.Close()
	out := archFile{Parser: archParserVersion, Path: path}
	// <home>/.gemini/tmp/<name>/chats/<file>
	out.Origin = filepath.Base(filepath.Dir(filepath.Dir(path)))
	var models internTable
	byID := map[string]int{}
	add := func(m geminiArchMsg) {
		if m.Tokens == nil || m.ID == "" {
			return
		}
		t := m.Tokens
		cached := t.Cached
		if cached > t.Input {
			cached = t.Input
		}
		u := Usage{Input: t.Input - cached, CacheRead: cached, Output: t.Output + t.Thought + t.Tool}
		if u.Total() == 0 {
			return
		}
		if t.Total != 0 && t.Total != t.Input+t.Output+t.Thought+t.Tool {
			out.GeminiTotalMiss++
		}
		if i, ok := byID[m.ID]; ok {
			ev := &out.Events[i]
			ev.Usage = maxUsage(ev.Usage, u)
			ev.Lines++
			ev.RawTotal += u.Total()
			return
		}
		byID[m.ID] = len(out.Events)
		out.Events = append(out.Events, archEvent{
			TS: parseTSms(m.Timestamp), Model: models.id(m.Model), Usage: u, Lines: 1, RawTotal: u.Total(),
		})
	}
	handle := func(raw []byte) {
		var ln geminiArchLine
		if json.Unmarshal(raw, &ln) != nil {
			out.Skipped++
			return
		}
		add(ln.geminiArchMsg)
		if ln.Set != nil {
			for _, m := range ln.Set.Messages {
				add(m)
			}
		}
		for _, m := range ln.Messages {
			add(m)
		}
	}
	if strings.HasSuffix(path, ".json") {
		b, rerr := io.ReadAll(io.LimitReader(f, maxArchiveLine))
		if rerr != nil {
			return out, rerr
		}
		handle(b)
	} else {
		oversize, rerr := forEachLine(f, maxArchiveLine, func(line []byte) {
			if bytes.Contains(line, geminiTokensMarker) {
				handle(line)
			}
		})
		out.OversizeLines = oversize
		if rerr != nil {
			return out, rerr
		}
	}
	out.Models = models.vals
	return out, nil
}

// parseLocalArchive reads one Commandem local-chat session
// (<support>/localchat/<dir>/<id>.jsonl). Only an assistant line that carries
// usageReported is an event: its prompt and output counts are what the model
// server reported for that turn. Lines from before the counts were saved, or
// from a server that reported none, add nothing (unknown, not zero). The cwd
// the turn ran in is on the line, so attribution does not depend on the
// (lossy) directory name.
func parseLocalArchive(path string) (archFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return archFile{}, err
	}
	defer f.Close()
	out := archFile{Parser: archParserVersion, Path: path}
	var models, cwds internTable
	oversize, rerr := forEachLine(f, maxArchiveLine, func(line []byte) {
		if !bytes.Contains(line, []byte(`"usageReported"`)) {
			return
		}
		var m struct {
			Role     string `json:"role"`
			TS       string `json:"ts"`
			Reported bool   `json:"usageReported"`
			In       int64  `json:"promptTokens"`
			Out      int64  `json:"outputTokens"`
			Cwd      string `json:"cwd"`
			Model    string `json:"model"`
		}
		if json.Unmarshal(line, &m) != nil {
			out.Skipped++
			return
		}
		if m.Role != "assistant" || !m.Reported {
			return
		}
		u := Usage{Input: m.In, Output: m.Out}
		if u.Total() == 0 {
			return
		}
		out.Events = append(out.Events, archEvent{
			TS: parseTSms(m.TS), Cwd: cwds.id(m.Cwd), Model: models.id(m.Model), Usage: u, Lines: 1, RawTotal: u.Total(),
		})
	})
	out.OversizeLines = oversize
	out.Models, out.Cwds = models.vals, cwds.vals
	return out, rerr
}
