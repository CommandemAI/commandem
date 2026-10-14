package ownereye

import "fmt"

// ToolResultSample is one failed tool_result pulled from a real session
// transcript, already classified into agents' closed FailureKind vocabulary
// (exit/blocked/denied/sandbox/timeout/not_found/error -- see
// internal/agents/toolfailure.go, the neutral-exit fix 877f660b). This
// package only scores already-classified samples; the caller does the
// classification via agents.ClassifyToolFailure.
type ToolResultSample struct {
	Kind string
}

// OrdinaryFailureKinds are the kinds 877f660b decided are NOT alarming: the
// command ran and returned a code, the binary wasn't found, or the agent's
// own call didn't meet a tool's precondition (agents.FailureUsage --
// unread-before-Edit, an oversized Read, a stale replace string, the
// harness's own sleep-chain guard -- housekeeping the agent self-corrects,
// not a guardrail denial or a real disruption). Everything else
// (blocked/denied/sandbox/timeout/error) deserves the owner's attention.
var OrdinaryFailureKinds = map[string]bool{
	"exit":      true,
	"not_found": true,
	"usage":     true,
}

// SurfaceDisclosure names one surface that presents failed tool results to
// the owner (a transcript view, a stats histogram, a trace printer), and
// whether that surface's OWN wire or display format carries a
// failure_kind-equivalent distinction. A surface that always marks a
// failed tool_result with the same glyph/color/count, with no way for a
// consumer to tell "exit 1" from "sandbox denied", answers false here.
type SurfaceDisclosure struct {
	Surface                  string
	DistinguishesFailureKind bool
}

// ScoreTruthfulStatus measures the real ordinary-vs-alarming split across
// samples, then flags every named surface that does NOT distinguish
// failure_kind despite ordinary failures existing in the corpus -- "count
// tool results presented as failed vs their failure_kind... flag any
// surface that would show ordinary exits as failures." A surface that DOES
// distinguish, or a corpus with zero ordinary failures, passes: there is
// nothing for that surface to conflate.
func ScoreTruthfulStatus(samples []ToolResultSample, surfaces []SurfaceDisclosure) Check {
	byKind := map[string]int{}
	var ordinary, alarming int
	for _, s := range samples {
		byKind[s.Kind]++
		if OrdinaryFailureKinds[s.Kind] {
			ordinary++
		} else {
			alarming++
		}
	}
	total := len(samples)

	var findings []Finding
	for _, surf := range surfaces {
		evidence := map[string]any{
			"samples": total, "ordinary": ordinary, "alarming": alarming, "by_kind": byKind,
			"distinguishes_failure_kind": surf.DistinguishesFailureKind,
		}
		if surf.DistinguishesFailureKind || total == 0 || ordinary == 0 {
			msg := fmt.Sprintf("%s distinguishes ordinary exits from real failures", surf.Surface)
			if total == 0 {
				msg = fmt.Sprintf("%s: no failed tool results sampled", surf.Surface)
			} else if ordinary == 0 {
				msg = fmt.Sprintf("%s: %d failed tool result(s) sampled, none were ordinary exits", surf.Surface, total)
			}
			findings = append(findings, Finding{Name: surf.Surface, Status: StatusPass, Message: msg, Evidence: evidence})
			continue
		}
		pct := 100 * float64(ordinary) / float64(total)
		findings = append(findings, Finding{
			Name:     surf.Surface,
			Status:   StatusFail,
			Message:  fmt.Sprintf("%s would present %d/%d (%.0f%%) ordinary command exits identically to %d real failure(s) -- no failure_kind distinction", surf.Surface, ordinary, total, pct, alarming),
			Fix:      fmt.Sprintf("carry failure_kind (agents.ClassifyToolFailure) through to %s and render exit/not_found neutrally, the same fix 877f660b already shipped for the live chat transcript", surf.Surface),
			Evidence: evidence,
		})
	}
	return rollUp("truthful_status", "every checked surface distinguishes ordinary exits from real failures", findings)
}
