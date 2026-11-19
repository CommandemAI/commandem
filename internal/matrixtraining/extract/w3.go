package extract

import (
	"math"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/handoff"
	core "github.com/CommandemAI/commandem/internal/matrixtraining"
)

func extractW3(result *Result, evidence HandoffEvidence, inventory []core.Session, rule JoinRule) {
	drop := func(reason string) { result.drop(evidence.ID, "W3", reason) }
	b := evidence.Briefing
	if evidence.ID == "" {
		drop("missing_evidence_id")
		return
	}
	broadcast := func(name string) bool {
		name = strings.ToLower(strings.TrimSpace(name))
		return name == "all" || name == "*"
	}
	if evidence.Broadcast || broadcast(b.Origin) || broadcast(b.Target) {
		drop("broadcast_is_not_targeted_judgment")
		return
	}
	if b.SchemaVersion != handoff.SchemaVersion || b.Origin == "" || b.Target == "" || b.Origin == b.Target {
		drop("unknown_targeted_project_pair")
		return
	}
	if rule.Name != JoinLastOriginFirstTarget || rule.WindowSeconds <= 0 || rule.WindowSeconds > math.MaxInt64/int64(time.Second) {
		drop("unknown_or_unbounded_time_join_rule")
		return
	}
	at, err := time.Parse(time.RFC3339Nano, b.GeneratedAt)
	if err != nil || at.IsZero() {
		drop("unknown_handoff_judgment_time")
		return
	}
	window := time.Duration(rule.WindowSeconds) * time.Second
	var origin, target core.Session
	originCount, targetCount := 0, 0
	for _, session := range inventory {
		if session.Project != b.Origin && session.Project != b.Target {
			continue
		}
		if session.StartedAt.IsZero() {
			drop("unknown_project_session_time")
			return
		}
		if session.Project == b.Origin && session.StartedAt.Before(at) && !session.StartedAt.Before(at.Add(-window)) {
			if originCount == 0 || session.StartedAt.After(origin.StartedAt) {
				origin, originCount = session, 1
			} else if session.StartedAt.Equal(origin.StartedAt) {
				originCount++
			}
		}
		if session.Project == b.Target && session.StartedAt.After(at) && !session.StartedAt.After(at.Add(window)) {
			if targetCount == 0 || session.StartedAt.Before(target.StartedAt) {
				target, targetCount = session, 1
			} else if session.StartedAt.Equal(target.StartedAt) {
				targetCount++
			}
		}
	}
	if originCount != 1 || targetCount != 1 {
		drop("unknown_or_ambiguous_session_time_join")
		return
	}
	// Bind only explicit event metadata, never briefing text or attached
	// feature values. Normalize the instant so equivalent RFC3339 offsets do
	// not split one handoff into separate judgments.
	eventDigest, err := core.Digest(struct {
		Kind       string `json:"kind"`
		EvidenceID string `json:"evidence_id"`
		Origin     string `json:"origin"`
		Target     string `json:"target"`
		At         string `json:"judgment_at"`
	}{"handoff-judgment-v1", evidence.ID, b.Origin, b.Target, at.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		drop("invalid_handoff_event_identity")
		return
	}
	reads := fields("handoff.Briefing", "schema_version", "origin", "target", "generated_at")
	reads = append(reads, fields("extract.HandoffEvidence", "broadcast")...)
	reads = append(reads, fields("inventory", "started_at")...)
	reads = append(reads, fields("joinrule", "name", "window_seconds")...)
	row := core.WeakRow{ID: evidence.ID, JudgmentEventID: "handoff:" + eventDigest, Signal: "W3", Left: sessionRef(origin), Right: sessionRef(target), Related: true, Confidence: 0.35, JudgmentAt: at, Reads: reads}
	row, reason := attachSnapshot(row, evidence.Snapshot, inventory)
	if reason != "" {
		drop(reason)
		return
	}
	result.Weak = append(result.Weak, row)
}
