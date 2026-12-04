package agentpolicy

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Posture evidence (Mission m-9f0d252a): when a gate allows a call that changes
// a posture file, the allow must leave a durable audit row and a flag record
// the Bridge shows until the owner dismisses it. Both are written BEFORE the
// allow goes out and the allow becomes a refusal if either write fails (fail
// closed). Because the allowed command itself may erase the evidence (`rm
// policy_audit.jsonl posture_flags.jsonl`), the gate keeps what it wrote and
// puts it back on its next call and at close. Every gate (claude, codex,
// antigravity, ACP) uses this one implementation; each builds its own audit
// line in its own schema and passes the bytes in.

// PostureFlag is one record in posture_flags.jsonl.
type PostureFlag struct {
	V       int    `json:"v"`
	ID      string `json:"id"` // "<tool use id>:<file>"
	TS      string `json:"ts"`
	File    string `json:"file"`
	Project string `json:"project,omitempty"`
	Agent   string `json:"agent"`
	Session string `json:"session,omitempty"`
	Tool    string `json:"tool,omitempty"`
}

// PostureCall names one allowed posture-changing call.
type PostureCall struct {
	ID, Project, Agent, Session, Tool string
	Files                             []string // PostureTargets output
}

// PostureEvidence remembers what one gate wrote. Safe for concurrent use.
type PostureEvidence struct {
	auditPath, flagPath string

	mu        sync.Mutex
	flags     [][]byte
	audit     [][]byte
	auditSize int64
}

// NewPostureEvidence binds the gate to the audit log and flag file paths
// (support.Path("policy_audit.jsonl") and support.Path("posture_flags.jsonl")).
func NewPostureEvidence(auditPath, flagPath string) *PostureEvidence {
	return &PostureEvidence{auditPath: auditPath, flagPath: flagPath}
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
	e.auditSize = fileSize(e.auditPath)
	e.mu.Unlock()
	return nil
}

// Reassert puts back flag records and audit lines this gate wrote that have
// since vanished. The flag file (small) is checked by id; the audit log (large)
// by size: a truncate or delete shrinks it. Best effort, never fails a call.
func (e *PostureEvidence) Reassert() {
	e.mu.Lock()
	flags := append([][]byte(nil), e.flags...)
	audit := append([][]byte(nil), e.audit...)
	size := e.auditSize
	e.mu.Unlock()
	if len(flags) == 0 && len(audit) == 0 {
		return
	}
	have, _ := os.ReadFile(e.flagPath)
	for _, b := range flags {
		var f PostureFlag
		if json.Unmarshal(b, &f) == nil && !strings.Contains(string(have), `"id":"`+f.ID+`"`) {
			_ = store.AppendLine(e.flagPath, b, 0o600)
		}
	}
	if fileSize(e.auditPath) < size {
		for _, b := range audit {
			_ = store.AppendLine(e.auditPath, b, 0o600)
		}
		e.mu.Lock()
		e.auditSize = fileSize(e.auditPath)
		e.mu.Unlock()
	}
}

func fileSize(path string) int64 {
	if fi, err := os.Stat(path); err == nil {
		return fi.Size()
	}
	return 0
}
