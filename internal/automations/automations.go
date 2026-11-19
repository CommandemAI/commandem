// Package automations projects Commandem's deliberately narrow trigger engine
// into a versioned, inspectable contract and records exact-revision outcomes.
package automations

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/triggers"
)

const SchemaVersion = 1

type Index struct {
	SchemaVersion int            `json:"schema_version"`
	Revision      string         `json:"revision"`
	ConfigPath    string         `json:"config_path"`
	Arming        string         `json:"arming"`
	Rules         []RuleView     `json:"automations"`
	History       []HistoryEntry `json:"history"`
}

type RuleView struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Revision       string     `json:"revision"`
	Kind           string     `json:"kind"`
	Trigger        string     `json:"trigger"`
	Condition      string     `json:"condition"`
	Scope          string     `json:"scope"`
	Owner          string     `json:"owner"`
	Profile        string     `json:"profile,omitempty"`
	ArmingState    string     `json:"arming_state"`
	NextEvaluation string     `json:"next_evaluation,omitempty"`
	Effect         EffectView `json:"effect"`
	DependsOn      []string   `json:"depends_on"`
	Fallback       string     `json:"fallback,omitempty"`
	RetryPolicy    string     `json:"retry_policy"`
	Warnings       []string   `json:"warnings"`
	Quota          QuotaView  `json:"quota"`
}

type EffectView struct {
	Kind      string `json:"kind"`
	Authority string `json:"authority"`
	Task      string `json:"task,omitempty"`
}

type QuotaView struct {
	Relevant bool   `json:"relevant"`
	Paused   bool   `json:"paused"`
	Until    string `json:"until,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type HistoryEntry struct {
	ID             string `json:"id"`
	AutomationID   string `json:"automation_id"`
	AutomationName string `json:"automation_name"`
	Revision       string `json:"revision"`
	ConfigRevision string `json:"config_revision"`
	EvaluatedAt    string `json:"evaluated_at"`
	Project        string `json:"project,omitempty"`
	Status         string `json:"status"`
	Reason         string `json:"reason"`
	Effect         string `json:"effect"`
	Authority      string `json:"authority"`
	Owner          string `json:"owner"`
	Profile        string `json:"profile,omitempty"`
	Permission     string `json:"permission"`
	DownstreamRun  string `json:"downstream_run,omitempty"`
	Replay         string `json:"open_replay,omitempty"`
	Error          string `json:"error,omitempty"`
}

func Path() string { return support.Path("automation_history.jsonl") }

func RuleID(name string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(name)))
	return "a-" + hex.EncodeToString(sum[:4])
}

func RuleRevision(r triggers.Rule) string {
	b, _ := json.Marshal(r)
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func owner(r triggers.Rule) string {
	if strings.TrimSpace(r.Owner) != "" {
		return strings.TrimSpace(r.Owner)
	}
	return "local-user"
}

func Authority(action string) string {
	switch triggers.Action(action) {
	case triggers.ActionEnqueue:
		return "stage-plan-only"
	case triggers.ActionSlack:
		return "external-message"
	default:
		return "local-notification"
	}
}

func Permission(action string) string {
	switch triggers.Action(action) {
	case triggers.ActionEnqueue:
		return "queue.plan"
	case triggers.ActionSlack:
		return "network.slack"
	default:
		return "notification.local"
	}
}

func BuildIndex(cfg triggers.Config, now time.Time, pause bool, until time.Time, quotaReason string, history []HistoryEntry) Index {
	warnings := cfg.DependencyWarnings()
	rules := make([]RuleView, 0, len(cfg.Rules))
	for _, r := range cfg.Rules {
		kind, trigger, condition := "event", strings.TrimSpace(r.Event), "condition enters matching state"
		if trigger == "" {
			trigger = "attention"
		}
		next := ""
		if strings.TrimSpace(r.Schedule) != "" {
			kind, trigger, condition = "schedule", r.Schedule, "scheduled occurrence becomes due"
			if n, err := triggers.NextScheduled(r.Schedule, now); err == nil {
				next = n.Format(time.RFC3339)
			}
		}
		scope := strings.TrimSpace(r.Project)
		if scope == "" {
			scope = "*"
		}
		state := "manual-arm"
		if r.Disabled {
			state = "paused"
		}
		q := QuotaView{Relevant: triggers.Action(r.Do) == triggers.ActionEnqueue}
		if q.Relevant && pause {
			q.Paused = true
			q.Until = until.Format(time.RFC3339)
			q.Reason = quotaReason
		}
		rules = append(rules, RuleView{
			ID: RuleID(r.Name), Name: r.Name, Revision: RuleRevision(r), Kind: kind,
			Trigger: trigger, Condition: condition, Scope: scope, Owner: owner(r), Profile: r.Profile,
			ArmingState: state, NextEvaluation: next,
			Effect:    EffectView{Kind: r.Do, Authority: Authority(r.Do), Task: r.Task},
			DependsOn: append([]string(nil), r.DependsOn...), Fallback: r.Fallback,
			RetryPolicy: "none (effects are never duplicated implicitly)",
			Warnings:    append([]string(nil), warnings[r.Name]...), Quota: q,
		})
	}
	if history == nil {
		history = []HistoryEntry{}
	}
	return Index{SchemaVersion: SchemaVersion, Revision: cfg.Revision(), ConfigPath: triggers.Path(), Arming: "user-started-watch", Rules: rules, History: history}
}

func NewHistory(r triggers.Rule, cfgRevision, project, status, reason, downstream, errText string, now time.Time) HistoryEntry {
	idSeed := fmt.Sprintf("%s\x00%s\x00%s\x00%d", r.Name, project, status, now.UnixNano())
	sum := sha256.Sum256([]byte(idSeed))
	e := HistoryEntry{
		ID: "ae-" + hex.EncodeToString(sum[:6]), AutomationID: RuleID(r.Name), AutomationName: r.Name,
		Revision: RuleRevision(r), ConfigRevision: cfgRevision, EvaluatedAt: now.UTC().Format(time.RFC3339Nano),
		Project: project, Status: status, Reason: reason, Effect: r.Do, Authority: Authority(r.Do),
		Owner: owner(r), Profile: r.Profile, Permission: Permission(r.Do), DownstreamRun: downstream, Error: errText,
	}
	if downstream != "" {
		e.Replay = "commandem://replay/" + downstream
	}
	return e
}

func AppendHistory(e HistoryEntry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(Path(), b, 0o600, 2000)
}

func LoadHistory(limit int) ([]HistoryEntry, error) {
	data, err := os.ReadFile(Path())
	if os.IsNotExist(err) {
		return []HistoryEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	rows := store.SplitLines(data)
	if limit > 0 && len(rows) > limit {
		rows = rows[len(rows)-limit:]
	}
	out := make([]HistoryEntry, 0, len(rows))
	for _, row := range rows {
		var e HistoryEntry
		if json.Unmarshal(row, &e) == nil && e.ID != "" {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].EvaluatedAt > out[j].EvaluatedAt })
	return out, nil
}
