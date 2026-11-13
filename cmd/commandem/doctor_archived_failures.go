package main

import (
	"fmt"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// archivedFailureCoverage is doctor's non-failing view of the maintained
// archived-failure summary. It uses the cheap read path only (one summary read
// plus one stat of the archive), never a scan, and never changes the exit code.
func archivedFailureCoverage() map[string]any {
	rows, cov, err := agents.ArchivedFailureSummary()
	out := map[string]any{"state": string(cov.State), "count": len(rows)}
	if cov.Reason != "" {
		out["reason"] = cov.Reason
	}
	if err != nil {
		out["error"] = err.Error()
	}
	if !cov.Since.IsZero() {
		out["since"] = cov.Since.UTC().Format(time.RFC3339)
	}
	return out
}

func archivedFailureCoverageText(c map[string]any) string {
	switch c["state"] {
	case string(agents.CoverageAvailable):
		return fmt.Sprintf("Archived failures: %v summarized, full coverage.", c["count"])
	case string(agents.CoveragePartial):
		return fmt.Sprintf("Archived failures: %v summarized, partial coverage since %v (older rows dropped by the summary cap).", c["count"], c["since"])
	default:
		return fmt.Sprintf("Archived failures: summary unavailable (%v); the next archive append rebuilds it. Not failing.", c["reason"])
	}
}
