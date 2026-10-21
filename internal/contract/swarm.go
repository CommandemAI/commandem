package contract

import "time"

// This file covers the swarms (S11) web read surface: GET /api/swarms (the
// bounded, newest-first list) and GET /api/swarm?id=<ref> (one bounded,
// redacted report) -- cmd/commandem/web_swarms.go. Both routes are
// read-only; the one mutation (the swarm-wide stop brake) rides the
// existing POST /api/dispatch {"action":"kill","flags":{"swarm":"<ref>"}}
// path (contract.DispatchRequest/DispatchResponse already cover that), so
// nothing new is added here for it.
//
// Every type below MIRRORS a type in internal/swarm rather than importing
// it: internal/swarm pulls in internal/agents (see internal/swarm/
// report.go's import), the same heavier-package hazard already documented
// on Readiness (queue.go) and ChatEvent (chat.go) -- this package imports
// nothing project-specific (types.go's doc comment). cmd/commandem's
// TestSwarmRowMatchesRealWire / TestSwarmDetailResponseMatchesRealWire
// (contract_swarm_test.go) round-trip a REAL swarm.Report's JSON through
// these types byte-for-semantic-equality, so a field rename/retype on the
// internal/swarm side is still caught even though this package can't
// reference it directly.

// SwarmReportTotals mirrors swarm.ReportTotals.
type SwarmReportTotals struct {
	ByState    map[string]int `json:"by_state"`
	ByPhase    map[string]int `json:"by_phase"`
	Passed     int            `json:"passed"`
	Failed     int            `json:"failed"`
	Killed     int            `json:"killed"`
	Pending    int            `json:"pending"`
	Removed    int            `json:"removed"`
	Ungraded   int            `json:"ungraded"`
	Unverified int            `json:"unverified"`
	CostUSD    float64        `json:"cost_usd"`
	CostLabel  string         `json:"cost_label"`
	Turns      int            `json:"turns"`
	InTokens   int64          `json:"in_tokens"`
	OutTokens  int64          `json:"out_tokens"`
	DurationS  int            `json:"duration_s"`
}

// SwarmRow is one GET /api/swarms list row -- mirrors cmd/commandem's
// swarmListRow, the same row shape `swarm ls --json` and the MCP
// commandem_swarms list view already share.
type SwarmRow struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Origin       string            `json:"origin"`
	Status       string            `json:"status"`
	Verdict      string            `json:"verdict"`
	WorkerCounts SwarmReportTotals `json:"worker_counts"`
	CreatedAt    time.Time         `json:"created_at"`
	EndedAt      *time.Time        `json:"ended_at,omitempty"`
	Goal         string            `json:"goal"`
}

// SwarmListResponse is the body of GET /api/swarms.
type SwarmListResponse struct {
	Swarms []SwarmRow `json:"swarms"`
	Count  int        `json:"count"`
	Total  int        `json:"total"`
}

// SwarmTemplateRef mirrors swarm.TemplateRef.
type SwarmTemplateRef struct {
	Name     string `json:"name"`
	Version  int    `json:"version"`
	Revision string `json:"revision"`
}

// SwarmEvent mirrors swarm.Event.
type SwarmEvent struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Worker string    `json:"worker,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Actor  string    `json:"actor"`
}

// SwarmWorkerRow mirrors the FLATTENED wire shape of swarm.ReportWorker:
// the real type anonymously embeds Worker and Outcome, so their fields are
// JSON-PROMOTED to the worker's top level (report.go's own note: a method
// on Outcome would get promoted too, which is exactly why report.go nils
// the nested Worker.Outcome pointer before marshaling -- there is no
// nested "outcome" key to mirror here). Named explicitly rather than
// embedded, matching this package's convention elsewhere (see
// StreamProject's note on addStructFields) of describing the promoted
// shape directly instead of relying on Go's own embedding to reproduce it.
//
// FinishedAt deliberately has NO "omitempty": swarm.Outcome tags it
// omitempty, but a zero time.Time is never actually "empty" to
// encoding/json (no IsZero hook for a bare struct field), so a real
// worker with no recorded outcome still serializes a zero-value
// "0001-01-01T00:00:00Z" rather than omitting the key -- the identical
// finding ReceiptSummary.FinishedAt's doc comment already made, handled
// the same way here (drop omitempty rather than mislabel it optional).
type SwarmWorkerRow struct {
	// Worker fields.
	ID      string    `json:"id"`
	Project string    `json:"project"`
	Surface string    `json:"surface"`
	Role    string    `json:"role,omitempty"`
	Agent   string    `json:"agent,omitempty"`
	Model   string    `json:"model,omitempty"`
	Effort  string    `json:"effort,omitempty"`
	Account string    `json:"account,omitempty"`
	Loadout string    `json:"loadout,omitempty"`
	Task    string    `json:"task"`
	Verify  string    `json:"verify,omitempty"`
	State   string    `json:"state"`
	RunID   string    `json:"run_id,omitempty"`
	Branch  string    `json:"branch,omitempty"`
	AddedAt time.Time `json:"added_at"`
	// Outcome fields, promoted (see doc comment above).
	Phase         string    `json:"phase"`
	Reason        string    `json:"reason,omitempty"`
	Err           string    `json:"err,omitempty"`
	CostUSD       float64   `json:"cost_usd,omitempty"`
	Turns         int       `json:"turns,omitempty"`
	DurationS     int       `json:"duration_s,omitempty"`
	InTokens      int64     `json:"in_tokens,omitempty"`
	OutTokens     int64     `json:"out_tokens,omitempty"`
	Graded        string    `json:"graded,omitempty"`
	GradeDetail   string    `json:"grade_detail,omitempty"`
	DiffStat      string    `json:"diff_stat,omitempty"`
	VerifyFails   int       `json:"verify_fails,omitempty"`
	VacuousVerify bool      `json:"vacuous_verify,omitempty"`
	FinishedAt    time.Time `json:"finished_at"`
	// ReportWorker's own fields.
	Passed     bool `json:"passed"`
	Ungraded   bool `json:"ungraded"`
	Unverified bool `json:"unverified"`
}

// SwarmReport mirrors swarm.Report -- the value under GET /api/swarm's
// "swarm.report" key, and `swarm report --json`'s payload.
type SwarmReport struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Origin        string            `json:"origin"`
	Template      *SwarmTemplateRef `json:"template,omitempty"`
	Goal          string            `json:"goal"`
	Status        string            `json:"status"`
	Verdict       string            `json:"verdict"`
	CreatedAt     time.Time         `json:"created_at"`
	EndedAt       *time.Time        `json:"ended_at,omitempty"`
	WallTimeS     int               `json:"wall_time_s"`
	PlanRevision  string            `json:"plan_revision,omitempty"`
	StopRequested *time.Time        `json:"stop_requested,omitempty"`
	Notes         []string          `json:"notes"`
	Totals        SwarmReportTotals `json:"totals"`
	Workers       []SwarmWorkerRow  `json:"workers"`
	Items         []string          `json:"items"`
	Synthesis     string            `json:"synthesis,omitempty"`
	Events        []SwarmEvent      `json:"events"`
}

// SwarmDetailPayload is the "swarm" key's value in GET /api/swarm's
// response body -- mirrors mcpSwarmReport's bounded/redacted wrapper
// (cmd/commandem/mcpswarms.go): the report plus the PRE-BOUNDING totals,
// so a client can tell a truncated list from the whole thing (matching
// mcpSwarmMaxWorkers/mcpSwarmMaxEvents/mcpSwarmMaxItems).
type SwarmDetailPayload struct {
	Report       SwarmReport `json:"report"`
	WorkersTotal int         `json:"workers_total"`
	EventsTotal  int         `json:"events_total"`
	ItemsTotal   int         `json:"items_total"`
}

// SwarmDetailResponse is the body of GET /api/swarm?id=<ref>.
type SwarmDetailResponse struct {
	Swarm SwarmDetailPayload `json:"swarm"`
}
