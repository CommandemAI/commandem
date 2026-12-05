package agentpolicy

import (
	"bytes"
	"encoding/json"
	"os"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Posture evidence (Mission m-9f0d252a): when a gate allows a call that changes
// a posture file, the allow must leave a durable audit row and a flag record in
// posture_flags.jsonl (a Bridge reader for those records is not built yet). Both are written BEFORE the
// allow goes out and the allow becomes a refusal if either write fails (fail
// closed). Because the allowed command itself may erase or rewrite the evidence
// (`rm policy_audit.jsonl posture_flags.jsonl`, or a same-length in-place
// edit), the gate keeps every line it wrote and checks each one VERBATIM on its
// next call and at close, putting back what is missing with its original
// timestamp and a visible "restored" marker. The gate also reports each allow
// outside the files (an in-chat notice, see SetNotifier) so one copy lives
// where a shell cannot rewrite it. Every gate (claude, codex, antigravity, ACP)
// uses this one implementation; each builds its own audit line in its own
// schema and passes the bytes in.

// PostureFlag is one record in posture_flags.jsonl.
type PostureFlag struct {
	V          int    `json:"v"`
	ID         string `json:"id"` // "<tool use id>:<file>"
	TS         string `json:"ts"`
	File       string `json:"file"`
	Project    string `json:"project,omitempty"`
	Agent      string `json:"agent"`
	Session    string `json:"session,omitempty"`
	Tool       string `json:"tool,omitempty"`
	Restored   bool   `json:"restored,omitempty"`    // a marker row: the original was erased and put back
	RestoredAt string `json:"restored_at,omitempty"` // when
}

// PostureCall names one allowed posture-changing call.
type PostureCall struct {
	ID, Project, Agent, Session, Tool string
	Files                             []string // PostureTargets output
}

// PostureEvidence remembers what one gate wrote. Safe for concurrent use.
type PostureEvidence struct {
	auditPath, flagPath string

	mu     sync.Mutex
	flags  [][]byte
	audit  [][]byte
	notify func(PostureCall)

	// region remembers where in the audit log this gate's lines were written, so
	// Reassert reads only that region instead of the whole log.
	region auditRegion

	// reads counts how Reassert found the audit evidence (tests assert the path).
	reads readStats
}

// readStats counts audit reads by path: region (trusted fast path), untrusted
// (the region could not be trusted: shrunk, a different file, a bad offset) and
// confirm (a line was missing from the region, so the whole file was searched).
type readStats struct{ region, untrusted, confirm int }

// auditRegion is where this gate's audit lines live in the log: the byte offset
// of the first one (the file size just before its append, a line boundary), and
// the file's size and identity after the latest append or restore. Reassert
// reads [start, end of file) while the file is the same file and has not shrunk;
// any doubt (a shrunk file, a different file, an offset past the end, a read
// error) falls back to a full read, so a rotated or truncated log still gets its
// evidence restored.
type auditRegion struct {
	valid bool
	start int64
	size  int64
	info  os.FileInfo
}

// NewPostureEvidence binds the gate to the audit log and flag file paths
// (support.Path("policy_audit.jsonl") and support.Path("posture_flags.jsonl")).
func NewPostureEvidence(auditPath, flagPath string) *PostureEvidence {
	return &PostureEvidence{auditPath: auditPath, flagPath: flagPath}
}

// SetNotifier sets a callback run after each successful RecordAllow: the gate
// uses it to emit an in-chat notice, a further copy of the evidence in the chat
// transcript (whether an agent's shell can rewrite that transcript is not
// verified here, so Reassert remains the repair).
func (e *PostureEvidence) SetNotifier(f func(PostureCall)) {
	e.mu.Lock()
	e.notify = f
	e.mu.Unlock()
}

// RecordAllow appends one flag record per file, then the gate's audit line. A
// non-nil error means the change could not be recorded: the caller MUST refuse
// the call instead of allowing it. Call it before the allow decision goes out.
func (e *PostureEvidence) RecordAllow(c PostureCall, auditLine []byte) error {
	ts := time.Now().UTC().Format(time.RFC3339)
	var flags [][]byte
	for _, f := range c.Files {
		b, err := json.Marshal(PostureFlag{V: 1, ID: c.ID + ":" + f, TS: ts, File: f,
			Project: c.Project, Agent: c.Agent, Session: c.Session, Tool: c.Tool})
		if err != nil {
			return err
		}
		if err := store.AppendLine(e.flagPath, b, 0o600); err != nil {
			return err
		}
		flags = append(flags, b)
	}
	before := fileSize(e.auditPath)
	if err := store.AppendLine(e.auditPath, auditLine, 0o600); err != nil {
		return err
	}
	e.mu.Lock()
	e.flags = append(e.flags, flags...)
	e.audit = append(e.audit, auditLine)
	e.noteRegionLocked(before)
	notify := e.notify
	e.mu.Unlock()
	if notify != nil {
		notify(c)
	}
	return nil
}

// Reassert puts back flag records and audit lines this gate wrote that are no
// longer in their files VERBATIM (deleted, truncated or rewritten in place,
// even to the same length). Each restored line keeps its original timestamp
// and is followed by a marker row saying it was restored. Best effort, never
// fails a call; idempotent.
func (e *PostureEvidence) Reassert() {
	e.mu.Lock()
	flags := append([][]byte(nil), e.flags...)
	audit := append([][]byte(nil), e.audit...)
	e.mu.Unlock()
	if len(flags) == 0 && len(audit) == 0 {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	haveFlags, _ := os.ReadFile(e.flagPath) // small: one record per posture allow
	for _, b := range flags {
		if hasLine(haveFlags, b) {
			continue
		}
		var f PostureFlag
		_ = json.Unmarshal(b, &f)
		_ = store.AppendLine(e.flagPath, b, 0o600)
		m, _ := json.Marshal(PostureFlag{V: 1, ID: f.ID + ":restored", TS: now, File: f.File,
			Project: f.Project, Agent: f.Agent, Session: f.Session, Tool: f.Tool, Restored: true, RestoredAt: now})
		_ = store.AppendLine(e.flagPath, m, 0o600)
	}
	if len(audit) == 0 {
		return
	}
	// The audit log is large (tens of MB) and shared by every session: read only
	// the region this gate wrote into. A line not found there is looked for in
	// the whole file before it is declared lost.
	data, regional := e.readAuditEvidence()
	missing := missingLines(data, audit)
	if len(missing) > 0 && regional {
		e.mu.Lock()
		e.reads.confirm++
		e.mu.Unlock()
		data, _ = os.ReadFile(e.auditPath)
		missing = missingLines(data, audit)
	}
	for _, b := range missing {
		var row struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &row)
		before := fileSize(e.auditPath)
		_ = store.AppendLine(e.auditPath, b, 0o600)
		m, _ := json.Marshal(map[string]any{"ts": now, "v": 2, "kind": "gate", "tool": "gate", "decision": "restored",
			"reason": "an erased or rewritten posture audit row was restored from the gate's memory",
			"id":     row.ID, "cause": "gate_control", "causes": []string{"gate_control"},
			"resolution": "auto", "decider": "policy", "restored": true})
		_ = store.AppendLine(e.auditPath, m, 0o600)
		e.mu.Lock()
		e.noteRegionLocked(before)
		e.mu.Unlock()
	}
}

// noteRegionLocked records the audit file's size and identity after an append;
// before is its size just before that append (the region starts at the first
// such value). Callers hold e.mu.
func (e *PostureEvidence) noteRegionLocked(before int64) {
	fi, err := os.Stat(e.auditPath)
	if err != nil {
		e.region = auditRegion{}
		return
	}
	if !e.region.valid || e.region.info == nil || !os.SameFile(e.region.info, fi) || before < e.region.start {
		// A first write, or a different file (rotation): the region starts here.
		e.region = auditRegion{valid: true, start: before}
	}
	e.region.size = fi.Size()
	e.region.info = fi
}

// readAuditEvidence returns the audit bytes to search and whether they are only
// the region. It returns the whole file when the region cannot be trusted: the
// file is gone, is a different file (rotated), is smaller than after our last
// write (shrunk), the offset is past the end, or the read fails.
func (e *PostureEvidence) readAuditEvidence() ([]byte, bool) {
	e.mu.Lock()
	r := e.region
	e.mu.Unlock()
	fi, err := os.Stat(e.auditPath)
	if err == nil && r.valid && r.info != nil && os.SameFile(r.info, fi) &&
		fi.Size() >= r.size && r.start >= 0 && r.start <= fi.Size() {
		if f, err := os.Open(e.auditPath); err == nil {
			defer f.Close()
			buf := make([]byte, fi.Size()-r.start)
			if _, err := f.ReadAt(buf, r.start); err == nil || len(buf) == 0 {
				e.mu.Lock()
				e.reads.region++
				e.mu.Unlock()
				return buf, true
			}
		}
	}
	e.mu.Lock()
	e.reads.untrusted++
	e.mu.Unlock()
	data, _ := os.ReadFile(e.auditPath)
	return data, false
}

// missingLines returns the remembered lines not present in data as a whole line.
func missingLines(data []byte, lines [][]byte) [][]byte {
	var out [][]byte
	for _, b := range lines {
		if !hasLine(data, b) {
			out = append(out, b)
		}
	}
	return out
}

// hasLine reports whether line occurs in data as an EXACT whole line: bounded by
// a newline or an end of data on both sides. A prefix, a suffix or a substring
// match would let a one-byte edit of every line defeat the check.
func hasLine(data, line []byte) bool {
	if len(line) == 0 {
		return false
	}
	for off := 0; off <= len(data); {
		i := bytes.Index(data[off:], line)
		if i < 0 {
			return false
		}
		s, e := off+i, off+i+len(line)
		if (s == 0 || data[s-1] == '\n') && (e == len(data) || data[e] == '\n') {
			return true
		}
		off = s + 1
	}
	return false
}

// fileSize is a file's size in bytes, 0 when it does not exist.
func fileSize(path string) int64 {
	if fi, err := os.Stat(path); err == nil {
		return fi.Size()
	}
	return 0
}
