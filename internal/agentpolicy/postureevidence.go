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
}

// NewPostureEvidence binds the gate to the audit log and flag file paths
// (support.Path("policy_audit.jsonl") and support.Path("posture_flags.jsonl")).
func NewPostureEvidence(auditPath, flagPath string) *PostureEvidence {
	return &PostureEvidence{auditPath: auditPath, flagPath: flagPath}
}

// SetNotifier sets a callback run after each successful RecordAllow: the gate
// uses it to emit an in-chat notice, a copy of the evidence that lives outside
// every file an agent's shell can touch.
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
	if err := store.AppendLine(e.auditPath, auditLine, 0o600); err != nil {
		return err
	}
	e.mu.Lock()
	e.flags = append(e.flags, flags...)
	e.audit = append(e.audit, auditLine)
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
	haveFlags := lineSet(e.flagPath)
	for _, b := range flags {
		if haveFlags[string(b)] {
			continue
		}
		var f PostureFlag
		_ = json.Unmarshal(b, &f)
		_ = store.AppendLine(e.flagPath, b, 0o600)
		m, _ := json.Marshal(PostureFlag{V: 1, ID: f.ID + ":restored", TS: now, File: f.File,
			Project: f.Project, Agent: f.Agent, Session: f.Session, Tool: f.Tool, Restored: true, RestoredAt: now})
		_ = store.AppendLine(e.flagPath, m, 0o600)
	}
	haveAudit := lineSet(e.auditPath)
	for _, b := range audit {
		if haveAudit[string(b)] {
			continue
		}
		var row struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &row)
		_ = store.AppendLine(e.auditPath, b, 0o600)
		m, _ := json.Marshal(map[string]any{"ts": now, "v": 2, "kind": "gate", "tool": "gate", "decision": "restored",
			"reason": "an erased or rewritten posture audit row was restored from the gate's memory",
			"id":     row.ID, "cause": "gate_control", "causes": []string{"gate_control"},
			"resolution": "auto", "decider": "policy", "restored": true})
		_ = store.AppendLine(e.auditPath, m, 0o600)
	}
}

// lineSet reads a file into the set of its whole lines. Evidence is present
// only as an EXACT whole line: a prefix, a suffix or a substring match would let
// a one-byte edit of every line defeat the check.
func lineSet(path string) map[string]bool {
	raw, _ := os.ReadFile(path)
	set := map[string]bool{}
	for _, l := range bytes.Split(raw, []byte("\n")) {
		set[string(l)] = true
	}
	return set
}
