// Package instructions notices when an agent's instruction or memory file
// (CLAUDE.md, AGENTS.md, GEMINI.md and the memory files beside them) changes
// from outside Commandem, says who most likely changed it, and never blocks
// anything. It is deterministic: no model output feeds any decision here
// (spec: orchestration drafts, instruction-alert SPEC.md; Mission m-b2780a88).
package instructions

import "time"

// SchemaVersion is the fingerprint store schema. Changes are additive only.
const SchemaVersion = 1

// Origin says how a fingerprint was taken.
type Origin string

const (
	OriginCommandemWrite Origin = "commandem_write"
	OriginSessionStart   Origin = "session_start"
	OriginPoll           Origin = "poll"
)

// Trust says whether a file is the owner's or arrived from a third party.
type Trust string

const (
	TrustOwner     Trust = "owner"
	TrustUntrusted Trust = "untrusted"
)

// Writer is the attributed author of a change, from evidence only.
type Writer string

const (
	WriterOwnerCommit       Writer = "owner_commit"
	WriterThirdPartyCommit  Writer = "third_party_commit"
	WriterAgentRun          Writer = "agent_run"
	WriterDependencyInstall Writer = "dependency_install"
	WriterChat              Writer = "chat"
	WriterOwnerPresumed     Writer = "owner_presumed"
	WriterUnknown           Writer = "unknown"
)

// Fingerprint is what Commandem remembers about one tracked file.
type Fingerprint struct {
	SHA256  string    `json:"sha256"`
	Size    int64     `json:"size"`
	MTime   int64     `json:"mtime"` // unix nanoseconds
	Inode   uint64    `json:"inode"`
	SeenAt  time.Time `json:"seen_at"`
	Origin  Origin    `json:"origin"`
	Trust   Trust     `json:"trust"`
	Project string    `json:"project,omitempty"`
	Engine  string    `json:"engine,omitempty"`
	Kind    string    `json:"kind,omitempty"` // repo | memory
}

// Event is one recorded change (or fresh-clone notice). It is appended to
// instruction_changes.jsonl and is what the Log, attention and CLI read.
type Event struct {
	ID       string    `json:"id"`
	TS       time.Time `json:"ts"`
	Project  string    `json:"project"`
	File     string    `json:"file"` // display name, e.g. CLAUDE.md
	Path     string    `json:"path"`
	Engine   string    `json:"engine,omitempty"`
	Kind     string    `json:"kind"`   // repo | memory
	Change   string    `json:"change"` // modified | removed | untrusted_clone
	Writer   Writer    `json:"writer,omitempty"`
	Evidence []string  `json:"evidence,omitempty"`
	Title    string    `json:"title"`
	Suggest  string    `json:"suggest,omitempty"`
	Detail   string    `json:"detail,omitempty"` // redacted, capped diff
	Added    int       `json:"added"`
	Removed  int       `json:"removed"`
	OldSHA   string    `json:"old_sha,omitempty"`
	NewSHA   string    `json:"new_sha,omitempty"`
	Alert    bool      `json:"alert"`
}

// Tracked is one file the tracker watches.
type Tracked struct {
	Path    string
	Name    string
	Engine  string
	Kind    string // repo | memory
	Project string
}

// Home is one engine home directory (default or a managed account home).
type Home struct {
	Engine string
	Dir    string
}

// Target is one registered project (base checkout or workbench).
type Target struct {
	Project string
	Dir     string
	Homes   []Home
}

// RunEvidence is the slice of an agent run the classifier needs. Unattended
// false means an interactive chat the owner is directing.
type RunEvidence struct {
	ID         string
	Project    string
	Engine     string
	Start      time.Time
	End        time.Time // zero means still alive
	Unattended bool
}

func (r RunEvidence) aliveIn(from, to time.Time) bool {
	if r.Start.After(to) {
		return false
	}
	return r.End.IsZero() || !r.End.Before(from)
}
