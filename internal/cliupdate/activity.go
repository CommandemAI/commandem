// Package cliupdate contains fail-closed building blocks for opt-in CLI updates.
package cliupdate

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

// Activity describes only the supplied observation, never global quiescence.
type Activity uint8

const (
	Unknown Activity = iota
	Busy
	ObservedIdle
)

// ActivityCoverage identifies which source was actually observed. An empty or
// missing agents store cannot stand in for process/session census coverage.
type ActivityCoverage struct {
	AgentsStore bool `json:"agents_store"`
	Processes   bool `json:"processes"`
	NoRecord    bool `json:"no_record"`
}

// ActivityEvidence never includes task content, paths, PIDs or process arguments.
type ActivityEvidence struct {
	State    Activity         `json:"state"`
	Reason   string           `json:"reason"`
	Coverage ActivityCoverage `json:"coverage"`
}

const (
	MaxAgentsActivityBytes = 4 << 20
	maxActivityRecords     = 16384
	maxProcessArgs         = 256
	maxProcessArgBytes     = 4096
)

func knownAgent(agent string) bool {
	t, ok := clitracking.Lookup(agent)
	return ok && t.ID == agent && t.Binary != ""
}

// activityObject rejects duplicate policy-bearing fields instead of silently
// applying encoding/json's last-key-wins rule. Unknown additive fields remain
// opaque, so the projection need not copy prompts or the whole agents schema.
func activityObject(raw []byte) (map[string]json.RawMessage, bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}
	out := map[string]json.RawMessage{}
	for d.More() {
		token, err = d.Token()
		key, ok := token.(string)
		if err != nil || !ok || len(out) >= maxActivityRecords {
			return nil, false
		}
		if _, exists := out[key]; exists {
			return nil, false
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil, false
		}
		out[key] = value
	}
	if token, err = d.Token(); err != nil || token != json.Delim('}') {
		return nil, false
	}
	if d.Decode(new(json.RawMessage)) != io.EOF {
		return nil, false
	}
	return out, true
}

func projectedAgent(agent string) string {
	if agent == "" {
		return "claude" // Legacy State/AgentRun omitted the default provider.
	}
	return agent
}

func phaseActivity(phase string) Activity {
	switch phase {
	case "done", "failed", "killed":
		return ObservedIdle
	case "running", "planned", "executed", "queued", "planning", "awaiting-approval", "awaiting_context_review", "executing", "waiting_quota":
		return Busy
	default:
		return Unknown
	}
}

// ReadAgentsActivity never calls LoadStoreAt: that availability-oriented loader
// quarantines malformed input and returns an empty Store. Here malformed state
// must remain untouched and cannot become updater admission. Platform opening
// rejects links/nonregular input without blocking on a FIFO; unsupported
// platforms report Unknown. This is an observed snapshot, not a launch lock.
func ReadAgentsActivity(path, selectedAgent string) ActivityEvidence {
	unknown := ActivityEvidence{Reason: "agents_store_read_failed"}
	if !knownAgent(selectedAgent) || path == "" {
		unknown.Reason = "activity_target_invalid"
		return unknown
	}
	f, err := openActivityFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			unknown.Reason = "agents_store_no_record"
			unknown.Coverage.NoRecord = true
		}
		return unknown
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || before.Size() > MaxAgentsActivityBytes {
		return unknown
	}
	result := DecodeAgentsActivity(f, selectedAgent)
	after, err := f.Stat()
	current, currentErr := os.Lstat(path)
	if err != nil || currentErr != nil || !activityReadStable(before, after, current) {
		unknown.Reason = "agents_store_changed_during_read"
		return unknown
	}
	return result
}

func activityReadStable(before, after, current os.FileInfo) bool {
	return before != nil && after != nil && current != nil &&
		activityFileInfoSafe(before) && activityFileInfoSafe(after) && activityFileInfoSafe(current) &&
		os.SameFile(before, after) && os.SameFile(after, current) &&
		current.Mode().IsRegular() && before.Size() == after.Size() && after.Size() == current.Size() &&
		before.Mode() == after.Mode() && after.Mode() == current.Mode() &&
		before.ModTime().Equal(after.ModTime()) && after.ModTime().Equal(current.ModTime())
}

// DecodeAgentsActivity consumes bounded JSON without invoking the mutable agent
// Store loader. Only done/failed/killed are terminal: queued, parked, planned and
// legacy executed records conservatively reserve the selected provider.
func DecodeAgentsActivity(r io.Reader, selectedAgent string) ActivityEvidence {
	unknown := ActivityEvidence{Reason: "agents_store_invalid"}
	if !knownAgent(selectedAgent) || r == nil {
		unknown.Reason = "activity_target_invalid"
		return unknown
	}
	raw, err := io.ReadAll(io.LimitReader(r, MaxAgentsActivityBytes+1))
	if err != nil {
		unknown.Reason = "agents_store_read_failed"
		return unknown
	}
	if len(raw) > MaxAgentsActivityBytes {
		unknown.Reason = "agents_store_oversize"
		return unknown
	}
	if !utf8.Valid(raw) {
		return unknown
	}
	doc, ok := activityObject(raw)
	if !ok {
		return unknown
	}
	if value, exists := doc["schema_version"]; exists {
		var version int
		if json.Unmarshal(value, &version) != nil || bytes.Equal(value, []byte("null")) || version < 0 || version > 2 {
			unknown.Reason = "agents_store_schema_unknown"
			return unknown
		}
	}
	states, hasStates := doc["agents"]
	runs, hasRuns := doc["runs"]
	if !hasStates && !hasRuns {
		return unknown
	}
	var records []json.RawMessage
	if hasStates {
		entries, valid := activityObject(states)
		if !valid {
			return unknown
		}
		for _, value := range entries {
			records = append(records, value)
		}
	}
	if hasRuns {
		var entries []json.RawMessage
		if bytes.Equal(runs, []byte("null")) || json.Unmarshal(runs, &entries) != nil {
			return unknown
		}
		records = append(records, entries...)
	}
	if len(records) > maxActivityRecords {
		unknown.Reason = "agents_store_record_limit"
		return unknown
	}
	busy := false
	for _, value := range records {
		fields, valid := activityObject(value)
		if !valid {
			return unknown
		}
		var record struct {
			Agent             string            `json:"agent"`
			Phase             string            `json:"phase"`
			WaitingInput      bool              `json:"waiting_input"`
			ChatWaitingInput  bool              `json:"chat_waiting_input"`
			ChatWaitingAgent  string            `json:"chat_waiting_agent"`
			ChatWaitingOwners map[string]string `json:"chat_waiting_owners"`
		}
		if json.Unmarshal(value, &record) != nil {
			return unknown
		}
		// JSON null is not a trustworthy zero value for policy-bearing scalars.
		for _, key := range []string{"agent", "phase", "waiting_input", "chat_waiting_input", "chat_waiting_agent"} {
			if bytes.Equal(fields[key], []byte("null")) {
				return unknown
			}
		}
		waiting := record.WaitingInput && selectedAgent == "claude"
		if record.ChatWaitingInput {
			if record.ChatWaitingAgent == "" && len(record.ChatWaitingOwners) == 0 {
				return unknown
			}
			waiting = waiting || record.ChatWaitingAgent == selectedAgent
		}
		for owner, agent := range record.ChatWaitingOwners {
			if owner == "" || agent == "" {
				return unknown
			}
			waiting = waiting || agent == selectedAgent
		}
		if owners, exists := fields["chat_waiting_owners"]; exists && !bytes.Equal(owners, []byte("null")) {
			if _, valid := activityObject(owners); !valid {
				return unknown
			}
		}
		if waiting {
			busy = true
		}
		if record.Phase == "" {
			// Waiting-only States are legitimately upserted without a task phase.
			if !record.WaitingInput && !record.ChatWaitingInput && len(record.ChatWaitingOwners) == 0 {
				return unknown
			}
			continue
		}
		phase := phaseActivity(record.Phase)
		if phase == Unknown {
			unknown.Reason = "agents_store_phase_unknown"
			return unknown
		}
		if projectedAgent(record.Agent) == selectedAgent && phase == Busy {
			busy = true
		}
	}
	result := ActivityEvidence{State: ObservedIdle, Reason: "agents_store_no_selected_pending_records", Coverage: ActivityCoverage{AgentsStore: true}}
	if busy {
		result.State, result.Reason = Busy, "agents_store_selected_activity"
	}
	return result
}

// ProcessRow is input-only. Arguments are needed to attribute script processes
// and must never be included in a persisted diagnostic or update receipt.
type ProcessRow struct {
	PID        int      `json:"-"`
	Executable string   `json:"-"`
	Args       []string `json:"-"`
}

// AssessProcessRows does not enumerate processes or establish their liveness.
// The adapter must supply a complete observed census and the selected physical
// executable. A generic interpreter whose provider cannot be attributed is
// Unknown, even if this means declining an otherwise idle update.
func AssessProcessRows(selectedAgent, ownedBinary string, rows []ProcessRow, complete bool) ActivityEvidence {
	unknown := ActivityEvidence{Reason: "process_census_incomplete"}
	if !knownAgent(selectedAgent) || !filepath.IsAbs(ownedBinary) || ownedBinary == string(filepath.Separator) || filepath.Clean(ownedBinary) != ownedBinary || strings.ContainsRune(ownedBinary, '\x00') {
		unknown.Reason = "activity_target_invalid"
		return unknown
	}
	if !complete || len(rows) > maxActivityRecords {
		return unknown
	}
	target, _ := clitracking.Lookup(selectedAgent)
	ambiguous, busy := false, false
	for _, row := range rows {
		if row.PID <= 0 || !filepath.IsAbs(row.Executable) || strings.ContainsRune(row.Executable, '\x00') || len(row.Args) > maxProcessArgs {
			ambiguous = true
			continue
		}
		base := filepath.Base(row.Executable)
		if row.Executable == ownedBinary || base == target.Binary {
			busy = true
		}
		for _, arg := range row.Args {
			if len(arg) > maxProcessArgBytes || strings.ContainsRune(arg, '\x00') {
				ambiguous = true
				continue
			}
			if arg == ownedBinary || filepath.Base(arg) == target.Binary {
				busy = true
			}
		}
		if interpreterBasename(base) && !busy {
			ambiguous = true
		}
	}
	if busy {
		return ActivityEvidence{State: Busy, Reason: "selected_agent_process_observed", Coverage: ActivityCoverage{Processes: true}}
	}
	if ambiguous {
		unknown.Reason = "process_identity_unresolved"
		return unknown
	}
	return ActivityEvidence{State: ObservedIdle, Reason: "process_census_no_selected_agent_observed", Coverage: ActivityCoverage{Processes: true}}
}

func interpreterBasename(base string) bool {
	switch base {
	case "node", "nodejs", "python", "python3", "ruby", "java", "sh", "bash", "zsh", "fish", "env", "bun", "deno", "npm", "npx":
		return true
	}
	return strings.HasPrefix(base, "python3.")
}
