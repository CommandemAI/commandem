package main

// web_swarms.go: the read-only web view of swarms (swarms S11,
// the swarms workspace design note (internal) section 8). GET /api/swarms (list) and
// GET /api/swarm?id=<ref> (one report) mirror `swarm ls --json` / `swarm
// report --json` and reuse the exact same bounding + redaction the MCP
// commandem_swarms tool already applies (mcpswarms.go) so a phone/web
// client sees the same secret-safe, capped shape an MCP client does.
// There is no action/mutation parameter on EITHER of these two routes:
// nothing here may launch, steer, add, remove, or merge a swarm -- the same
// read-only/dispatch boundary doctrine as /api/queue and /api/inbox.
//
// The one exception, deliberately NOT on these routes: the swarm-wide
// emergency brake. Per design-swarms-workspace.md section 8 ("Stop rides the
// existing --allow-dispatch gate"), POST /api/dispatch {"action":"kill",
// "flags":{"swarm":"<ref>"}} is the phone/web path to `commandem kill
// --swarm <ref>` -- see webDispatchArgv's killBySwarm carve-out in web.go.
// It rides the SAME generic dispatch action table as a run-targeted or
// fleet-wide kill, gated by --allow-dispatch and per-device dispatch scope,
// never a new route: kill/stop is a brake, and the brake already lives there.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// handleSwarms serves GET /api/swarms: the bounded, newest-first swarm
// list -- same shape, default, and ceiling as the MCP tool's no-`swarm`-arg
// view (mcpSwarmsDefaultLimit/mcpSwarmsMaxLimit), so a web client cannot
// force an unbounded dump over the wire either. ?limit=N overrides.
func (s *webServer) handleSwarms(w http.ResponseWriter, r *http.Request) {
	limit := mcpSwarmsDefaultLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > mcpSwarmsMaxLimit {
		limit = mcpSwarmsMaxLimit
	}
	records, err := swarm.Open().List()
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "load squadrons", err)
		return
	}
	_, runs, receipts, err := swarmReadEvidence()
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "load squadron evidence", err)
		return
	}
	total := len(records)
	if len(records) > limit {
		records = records[:limit]
	}
	rows := make([]swarmListRow, 0, len(records))
	for _, rec := range records {
		row := swarmListRowFor(rec, runs, receipts)
		// row.Goal was cut to swarmGoalMaxRunes before any redaction in
		// swarmListRowFor; redact the FULL goal first, then re-cut, so a
		// token straddling the cut can never leak half-masked (the same
		// fix 4ed85c0ff applied to the MCP list).
		row.Goal = swarmGoalCut(secrets.Apply(rec.Goal))
		rows = append(rows, row)
	}
	webJSON(w, http.StatusOK, map[string]any{
		"swarms": rows, "count": len(rows), "total": total,
	})
}

// handleSwarm serves GET /api/swarm?id=<swarm id or unique name>: one
// swarm's bounded, redacted report -- byte-identical in shape to the MCP
// tool's `swarm` argument (mcpSwarmReport). There is no write path here: a
// missing or unresolvable id/name is a 404, never a silent empty record.
func (s *webServer) handleSwarm(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("id"))
	if ref == "" {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": "id is required"})
		return
	}
	_, report, err := swarmReadReport(ref)
	if err != nil {
		switch {
		case errors.Is(err, swarm.ErrNotFound):
			webJSON(w, http.StatusNotFound, map[string]string{"error": "Squadron not found.", "code": "unknown"})
		case errors.Is(err, swarm.ErrAmbiguous):
			webJSON(w, http.StatusNotFound, map[string]string{"error": "More than one squadron matches. Use the squadron ID.", "code": "unknown"})
		default:
			// Preserve the report route's historical 404 even for a failed
			// local read. The raw error is not a public validation hint.
			webReadFailure(w, http.StatusNotFound, "load squadron report", err)
		}
		return
	}
	webJSON(w, http.StatusOK, map[string]any{"swarm": mcpSwarmReport(report)})
}
