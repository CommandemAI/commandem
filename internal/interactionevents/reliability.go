package interactionevents

// Reliability projections observe recorded lifecycle endpoints. They do not
// authenticate physical actions or infer success from terminal rows alone.
import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

type ReliabilityLatency struct {
	Samples int    `json:"samples"`
	Unknown int    `json:"unknown"`
	P50     *int64 `json:"p50_ms"`
	P95     *int64 `json:"p95_ms"`
	Basis   string `json:"basis"`
}
type ReliabilityMetric struct {
	Family          string             `json:"family"`
	Name            string             `json:"name"`
	Release         string             `json:"release"`
	Status          string             `json:"status"`
	Starts          int                `json:"starts"`
	Completed       int                `json:"completed"`
	Incomplete      int                `json:"incomplete"`
	OrphanTerminals int                `json:"orphan_terminals"`
	Ambiguous       int                `json:"ambiguous"`
	ClockAnomalies  int                `json:"clock_anomalies"`
	Successes       int                `json:"successes"`
	SuccessRate     *float64           `json:"success_per_observed_start"`
	Outcomes        map[string]int     `json:"outcomes"`
	DecisionSources map[string]int     `json:"decision_sources"`
	Latency         ReliabilityLatency `json:"latency"`
}
type ReliabilityReport struct {
	SchemaVersion   int                  `json:"schema_version"`
	GeneratedAt     time.Time            `json:"generated_at"`
	Status          string               `json:"status"`
	PrivacyMode     privacy.Mode         `json:"privacy_mode"`
	Retention       ReadLimits           `json:"retention"`
	WindowStart     *time.Time           `json:"window_start"`
	WindowEnd       *time.Time           `json:"window_end"`
	SourceStatus    map[string]string    `json:"source_status"`
	Sources         map[string]ReadStats `json:"sources"`
	Invalid         int                  `json:"invalid_rows"`
	Duplicates      int                  `json:"duplicate_rows"`
	Expired         int                  `json:"expired_rows"`
	TruncatedRows   int                  `json:"truncated_rows"`
	TruncatedBytes  int64                `json:"truncated_bytes"`
	PrivacyExcluded int                  `json:"privacy_excluded"`
	Metrics         []ReliabilityMetric  `json:"metrics"`
	Limits          []string             `json:"limits"`
}
type reliabilitySpec struct {
	family, name, start string
	terminal, success   []string
	source              string
}

var reliabilitySpecs = []reliabilitySpec{
	{"approval", "decision", "requested", []string{"resolved", "expired"}, []string{"allow", "deny", "approved", "denied"}, ""},
	{"mobile", "pairing", "pair_requested", []string{"pair_finished"}, []string{"success"}, ""},
	{"mobile", "pair_payload", "pair_payload_received", []string{"pair_payload_rejected"}, nil, ""},
	{"mobile", "reachability", "reachability_probe_started", []string{"reachability_probe_finished"}, []string{"reachable"}, ""},
	{"mobile", "chat_stream", "chat_send_started", []string{"chat_stream_finished"}, []string{"success"}, ""},
	{"voice", "capture", "capture_started", []string{"recognized", "cancelled", "failed"}, []string{"completed"}, ""},
	{"voice", "command", "previewed", []string{"executed"}, []string{"succeeded"}, ""},
	{"voice", "playback", "playback_started", []string{"playback_completed", "playback_cancelled", "failed"}, []string{"completed"}, "playback"},
	{"app", "launch_ready", "launched", []string{"launch_ready"}, []string{"ready"}, ""},
	{"app", "first_usable", "launched", []string{"first_usable"}, []string{"ready"}, ""},
	{"app", "project_switch", "project_switch_started", []string{"pane_ready"}, []string{"ready"}, "project_switch"},
	{"app", "pane_load", "pane_load_started", []string{"pane_ready"}, []string{"ready"}, "pane_load"},
	{"app", "pressure_recovery", "pressure_started", []string{"pressure_recovered"}, []string{"recovered"}, ""},
}

func BuildReliability(paths []string, now time.Time, family string, mode privacy.Mode) (ReliabilityReport, error) {
	if mode != privacy.ModeStandard && mode != privacy.ModeStrict && mode != privacy.ModeIncognito {
		return ReliabilityReport{}, fmt.Errorf("invalid reliability privacy mode")
	}
	if family != "" && family != "approval" && family != "mobile" && family != "voice" && family != "app" {
		return ReliabilityReport{}, fmt.Errorf("reliability supports approval, mobile, voice or app")
	}
	r := ReliabilityReport{SchemaVersion: 1, GeneratedAt: now.UTC(), Status: "observed_window", PrivacyMode: mode, Retention: defaultReadLimits(), SourceStatus: map[string]string{}, Sources: map[string]ReadStats{}, Metrics: []ReliabilityMetric{}, Limits: []string{
		"Counts cover recorded starts in a bounded retained window, not every user interaction.",
		"Success rates include incomplete observed starts; missing producers and excluded data make population rates unknown.",
		"Latency uses the producer's cumulative elapsed clock difference; absent/zero terminal timing is unknown, not measured zero.",
		"Decision sources are recorded labels, not proof of a physical device tap.",
		"Mobile uploads can be missing or delayed, particularly while unreachable; synthetic records do not prove physical reliability.",
		"Pair-payload acceptance has no completion event; unrejected payloads remain incomplete rather than presumed accepted.",
		"Voice outcomes measure lifecycle execution, not acoustic accuracy or user intent.",
		"App responsiveness covers recorded ready/pressure endpoints, not frame stalls or a release certification.",
		"Unknown build attribution and ambiguous/clock-invalid joins are excluded from timing; no identifiers or bodies are emitted.",
	}}
	if mode == privacy.ModeIncognito {
		r.Status = "suppressed_incognito"
		return r, nil
	}
	// Existing loader hides read errors. Inspect each bounded regular source so
	// an unavailable producer cannot silently look like an empty successful run.
	readable := []string{}
	for _, path := range paths {
		name := filepath.Base(path)
		info, err := os.Lstat(path)
		switch {
		case os.IsNotExist(err):
			r.SourceStatus[name] = "missing"
		case err != nil:
			r.SourceStatus[name] = "unavailable"
		case !info.Mode().IsRegular():
			r.SourceStatus[name] = "non_regular_refused"
		default:
			r.SourceStatus[name] = "readable"
			readable = append(readable, path)
		}
	}
	c := Load(readable, DefaultReadOptions(now))
	for name, stats := range c.Sources {
		if stats.Missing {
			r.SourceStatus[name] = "missing"
		}
		if stats.Unavailable {
			r.SourceStatus[name] = "unavailable"
		}
	}
	r.Sources = c.Sources
	r.Invalid = c.Invalid
	r.Duplicates = c.Duplicates
	r.Expired = c.Expired
	r.TruncatedRows = c.TruncatedRows
	r.TruncatedBytes = c.TruncatedBytes
	events := []Event{}
	for _, e := range c.Events {
		if e.PrivacyMode == "incognito" || e.PrivacyMode == "strict" {
			r.PrivacyExcluded++
			continue
		}
		if family != "" && e.Family != family {
			continue
		}
		events = append(events, e)
		t := e.ObservedAt
		if r.WindowStart == nil || t.Before(*r.WindowStart) {
			r.WindowStart = &t
		}
		if r.WindowEnd == nil || t.After(*r.WindowEnd) {
			r.WindowEnd = &t
		}
	}
	for _, s := range reliabilitySpecs {
		if family != "" && s.family != family {
			continue
		}
		byRelease := map[string][]Event{}
		for _, e := range events {
			if e.Family == s.family && (e.Stage == s.start || hasValue(s.terminal, e.Stage)) && (s.source == "" || e.Source == s.source) {
				release := "not_attributed"
				if e.Family == "app" {
					release = releaseLabel(e)
				}
				byRelease[release] = append(byRelease[release], e)
			}
		}
		if len(byRelease) == 0 {
			byRelease["not_attributed"] = nil
		}
		releases := []string{}
		for release := range byRelease {
			releases = append(releases, release)
		}
		sort.Strings(releases)
		for _, release := range releases {
			r.Metrics = append(r.Metrics, projectReliability(s, release, byRelease[release], now))
		}
	}
	return r, nil
}
func releaseLabel(e Event) string {
	for _, s := range []string{e.AppVersion, e.AppBuild, e.AppRevision} {
		if s == "" || s == "unknown" || s == "unavailable" || len(s) > 80 || strings.ContainsAny(s, "/@:\\") {
			return "unknown_build"
		}
	}
	return e.AppVersion + " / " + e.AppBuild + " / " + e.AppRevision
}
func hasValue(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
func projectReliability(s reliabilitySpec, release string, events []Event, now time.Time) ReliabilityMetric {
	m := ReliabilityMetric{Family: s.family, Name: s.name, Release: release, Status: "no_data", Outcomes: map[string]int{}, DecisionSources: map[string]int{}, Latency: ReliabilityLatency{Basis: "producer_elapsed_difference"}}
	groups := map[string][]Event{}
	for _, e := range events {
		id := e.ID
		if s.family == "approval" && e.ApprovalID != "" {
			id = e.ApprovalID
		}
		key := id + fmt.Sprintf("\x00%d", e.Attempt)
		groups[key] = append(groups[key], e)
	}
	values := []int64{}
	for _, rows := range groups {
		var starts, ends []Event
		for _, e := range rows {
			if e.Stage == s.start {
				starts = append(starts, e)
			} else {
				ends = append(ends, e)
			}
		}
		if len(starts) > 0 {
			m.Starts++
		}
		if len(starts) == 0 {
			if len(ends) > 0 {
				m.OrphanTerminals++
			}
			continue
		}
		if len(ends) == 0 {
			continue
		}
		if len(starts) != 1 || len(ends) != 1 || !consistentRoute(rows) {
			m.Ambiguous++
			continue
		}
		start, end := starts[0], ends[0]
		if end.ObservedAt.Before(start.ObservedAt) || end.ObservedAt.After(now) || start.ObservedAt.After(now) ||
			(end.ElapsedMS > 0 && end.ElapsedMS < start.ElapsedMS) {
			m.ClockAnomalies++
			continue
		}
		m.Completed++
		outcome := "unknown"
		for _, v := range []string{"allow", "deny", "approved", "denied", "timeout", "failed", "cancelled", "success", "reachable", "unreachable", "unknown", "completed", "empty", "partial", "succeeded", "ready", "recovered"} {
			if end.Outcome == v {
				outcome = v
				break
			}
		}
		m.Outcomes[outcome]++
		if s.family == "approval" && end.Stage == "expired" {
			m.Outcomes[outcome]--
			if m.Outcomes[outcome] == 0 {
				delete(m.Outcomes, outcome)
			}
			outcome = "timeout"
			m.Outcomes[outcome]++
		}
		if hasValue(s.success, outcome) {
			m.Successes++
		}
		if s.family == "approval" {
			source := "unknown"
			for _, v := range []string{"mobile", "desktop", "phone", "terminal", "user", "timeout", "cli", "policy", "grant", "agent", "session_end", "provider", "shared_grant", "guarded_auto", "operator"} {
				if end.Source == v {
					source = v
					break
				}
			}
			m.DecisionSources[source]++
		}
		if end.ElapsedMS == 0 || release == "unknown_build" {
			m.Latency.Unknown++
		} else {
			values = append(values, end.ElapsedMS-start.ElapsedMS)
		}
	}
	m.Incomplete = m.Starts - m.Completed
	if len(events) > 0 {
		m.Status = "observed"
	}
	if m.Starts > 0 && len(s.success) > 0 {
		rate := float64(m.Successes) / float64(m.Starts)
		m.SuccessRate = &rate
	}
	m.Latency.Samples = len(values)
	if len(values) > 0 {
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		p50, p95 := percentile(values, 50), percentile(values, 95)
		m.Latency.P50 = &p50
		m.Latency.P95 = &p95
	}
	return m
}
func consistentRoute(rows []Event) bool {
	// Missing route fields across producers are compatible; contradictory known
	// namespaces cannot be joined solely because their opaque lifecycle IDs match.
	for _, field := range []func(Event) string{func(e Event) string { return e.Provider }, func(e Event) string { return e.AccountID }, func(e Event) string { return e.SessionID }, func(e Event) string { return e.DeviceID }, func(e Event) string { return e.ProjectID }} {
		known := ""
		for _, e := range rows {
			v := field(e)
			if v == "" {
				continue
			}
			if known != "" && known != v {
				return false
			}
			known = v
		}
	}
	return true
}
