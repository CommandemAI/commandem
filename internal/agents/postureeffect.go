package agents

import (
	"encoding/json"
	"net"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/postureguard"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// Effect-based posture detection (Mission m-f25c4c42). The gate does not read a
// command to decide whether it changes a permission file; it fingerprints the
// guarded files around each allowed call (internal/postureguard) and journals
// and flags any difference, attributed to the call, agent and session that
// could have caused it. The command classifier elsewhere only chooses ask
// versus allow.

// postureGuards holds one guard per gate, created on first use so it
// fingerprints the support directory the gate process itself resolves (never a
// path named in an agent's command or environment).
var postureGuards sync.Map // *permGate -> *postureguard.Guard

func (g *permGate) postureGuard() *postureguard.Guard {
	if v, ok := postureGuards.Load(g); ok {
		return v.(*postureguard.Guard)
	}
	manifest := ""
	if wd := strings.TrimSpace(g.workingDir); wd != "" {
		manifest = registry.ManifestPath(wd)
	}
	ng := postureguard.New(postureguard.Targets(support.Dir(), manifest), support.Path("posture_flags.jsonl"), g.postureJournal)
	v, _ := postureGuards.LoadOrStore(g, ng)
	return v.(*postureguard.Guard)
}

// postureJournal writes the approval-journal row for one detected change, and
// a transcript notice only when a call this gate allowed could have caused it.
// Hashes and sizes only; never file contents. The row reuses the existing
// "gate_control" cause and decision "ok" (an observation, not an allow or a
// deny), so no new wire value is introduced.
func (g *permGate) postureJournal(f postureguard.Flag) {
	reason := "posture file " + f.File + " " + f.Effect + " (" + f.Attributed + ")"
	if f.Entries != "" {
		reason += ": " + f.Entries
	}
	g.audit(auditEntry{Project: f.Project, Tool: firstNonEmpty(f.Tool, "gate"), Kind: "posture_effect", Decision: "ok",
		Reason: reason, V: 2, ID: f.ID, Agent: f.Agent, Cause: "gate_control", Causes: []string{"gate_control"},
		Resolution: "auto", Decider: "policy"})
	if f.File == "policy.toml" && (f.Attributed == "call" || f.Attributed == "ambiguous") {
		// The effect tripwire saw policy.toml change after a call this session
		// allowed (whatever spelling it used): the pin-only repair card is
		// refused for the rest of the session (pinRepair).
		g.mu.Lock()
		g.policyWritten = true
		g.mu.Unlock()
	}
	switch {
	case g.emit == nil:
	case f.Attributed == "call" || f.Attributed == "ambiguous":
		g.emit(ChatEvent{Event: "notice", Ts: f.TS, Text: "Commandem detected a change to " + f.File +
			" (permission or audit state) while a tool call was running. It may be related to that call. It is recorded in the approval journal."})
	case f.AfterCalls:
		// Not tied to a call, but this chat has allowed calls and a delayed
		// writer one of them started would look like this: say so neutrally.
		g.emit(ChatEvent{Event: "notice", Ts: f.TS, Text: "Commandem detected a change to " + f.File +
			" (permission or audit state) that could not be tied to a specific tool call. It is recorded in the approval journal."})
	}
}

// postureWatch checks the files as a call arrives and returns conn wrapped so
// that an allow reply registers the call as the suspect for what follows.
func (g *permGate) postureWatch(conn net.Conn, id string, p hookPayload) net.Conn {
	g.mu.Lock()
	project, session, provider := g.project, g.session, g.provider
	g.mu.Unlock()
	gd := g.postureGuard()
	gd.Check()
	preview := ""
	if !g.incognito {
		preview, _ = redactAuditPreview(previewToolInput(p.ToolName, p.ToolInput))
	}
	return &postureConn{Conn: conn, gd: gd, call: postureguard.Call{ID: id, Project: project,
		Agent: firstNonEmpty(provider, "claude"), Session: session, Tool: p.ToolName, Preview: preview}}
}

type postureConn struct {
	net.Conn
	gd   *postureguard.Guard
	call postureguard.Call
	once sync.Once
}

func (c *postureConn) Write(b []byte) (int, error) {
	var d permDecision
	if json.Unmarshal([]byte(strings.TrimSpace(string(b))), &d) == nil && d.Decision == "allow" {
		c.once.Do(func() { c.gd.Allowed(c.call) })
	}
	return c.Conn.Write(b)
}

func init() {
	// An owner grant written through this process
	// rebases just permissions.json in every open guard, synchronously after
	// the write, at every scope (the file is written either way). Only the file
	// written is rebased; policy.toml and settings.toml never are.
	policy.GrantWritten = postureguard.RebaseFile
}

// postureClose runs the last check (a change made by the final call) and
// releases the guard.
func (g *permGate) postureClose() {
	if v, ok := postureGuards.LoadAndDelete(g); ok {
		v.(*postureguard.Guard).Close()
	}
}
