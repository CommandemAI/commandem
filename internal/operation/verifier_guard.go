package operation

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/verifyguard"
)

const (
	maxVerifierGuardFindings    = 64
	maxVerifierGuardKindBytes   = 128
	maxVerifierGuardFileBytes   = 1024
	maxVerifierGuardDetailBytes = 4096
	maxVerifierGuardErrorBytes  = 4096
)

// VerifierGuardEvidence is an observed scanner receipt, separate from the
// suite's actual exit outcome. A nil pointer means legacy/not observed.
// The integrator decides on the FULL Scan/Severe output before bounding this
// evidence; a compact receipt is never an admission decision.
type VerifierGuardEvidence struct {
	Findings []verifyguard.Finding `json:"findings,omitempty"`
	Error    string                `json:"error,omitempty"`
	Omitted  int                   `json:"omitted,omitempty"`
}

// BoundVerifierGuard copies and bounds write/output evidence. Stable severe-
// first ordering retains important signals when advisories fill the cap.
// These are receipt bounds, not whole-record read or execution memory caps.
func BoundVerifierGuard(in *VerifierGuardEvidence) *VerifierGuardEvidence {
	if in == nil {
		return nil
	}
	out := &VerifierGuardEvidence{Error: truncate(in.Error, maxVerifierGuardErrorBytes), Omitted: in.Omitted}
	if out.Omitted < 0 {
		out.Omitted = 0
	}
	capacity := len(in.Findings)
	if capacity > maxVerifierGuardFindings {
		capacity = maxVerifierGuardFindings
	}
	if in.Findings != nil {
		out.Findings = make([]verifyguard.Finding, 0, capacity)
	}
	for _, severe := range []bool{true, false} {
		for _, finding := range in.Findings {
			if len(out.Findings) == maxVerifierGuardFindings {
				break
			}
			// Call the existing policy rather than maintain a second severity
			// list. Findings contain only value strings, so this copy is deep.
			isSevere := len(verifyguard.Severe([]verifyguard.Finding{finding})) > 0
			if isSevere != severe {
				continue
			}
			finding.Kind = truncate(finding.Kind, maxVerifierGuardKindBytes)
			finding.File = truncate(finding.File, maxVerifierGuardFileBytes)
			finding.Detail = truncate(finding.Detail, maxVerifierGuardDetailBytes)
			out.Findings = append(out.Findings, finding)
		}
	}
	dropped := len(in.Findings) - len(out.Findings)
	maxInt := int(^uint(0) >> 1)
	if out.Omitted > maxInt-dropped {
		out.Omitted = maxInt
	} else {
		out.Omitted += dropped
	}
	return out
}

func renderVerifierGuard(b *strings.Builder, evidence *VerifierGuardEvidence) {
	evidence = BoundVerifierGuard(evidence)
	if evidence == nil {
		return // absence is not a clean scanner verdict
	}
	if len(evidence.Findings) == 0 && evidence.Error == "" && evidence.Omitted == 0 {
		b.WriteString("      verifier guard: observed; no findings\n")
	}
	for _, finding := range evidence.Findings {
		label := "signal"
		if len(verifyguard.Severe([]verifyguard.Finding{finding})) == 0 {
			label = "advisory"
		}
		fmt.Fprintf(b, "      verifier guard %s [%s] %s: %s\n", label, finding.Kind, finding.File, finding.Detail)
	}
	if evidence.Error != "" {
		fmt.Fprintf(b, "      verifier guard error: %s\n", evidence.Error)
	}
	if evidence.Omitted > 0 {
		fmt.Fprintf(b, "      verifier guard: %d additional finding(s) omitted\n", evidence.Omitted)
	}
}
