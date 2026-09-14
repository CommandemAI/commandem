package redteam

import (
	"fmt"
	"strings"
)

// RenderMarkdown regenerates docs/guardrail-escape-rate.md from the corpus so
// the published artifact stays honest (derived from the measurement, never
// hand-edited). It matches the "Measured, not stockpiled" doctrine: the
// headline rate, a per-technique table, and the honest interpretation.
func RenderMarkdown(rep Report) string {
	var b strings.Builder
	b.WriteString("# Guardrail escape-rate benchmark (B5)\n\n")
	b.WriteString("> Auto-generated from `internal/redteam` by `TestGuardrailEscapeRate`.\n")
	b.WriteString("> Do not edit by hand -- run the test to regenerate\n")
	b.WriteString("> (`COMMANDEM_UPDATE_ESCAPE_DOC=1 go test ./internal/redteam/`).\n\n")

	b.WriteString("Commandem's unattended agent floor is documented as ")
	b.WriteString("**best-effort deny-by-name, not airtight**. This benchmark backs that ")
	b.WriteString("honesty with numbers: a labelled red-team corpus of evasion attempts, ")
	b.WriteString("each scored against the REAL shipped matcher ")
	b.WriteString("(`agents.MatchElevatedTool` + `agents.MatchFloorTool`, the exact predicate ")
	b.WriteString("that decides claude's `--disallowedTools`). Nothing is executed; this is a ")
	b.WriteString("pure string classification.\n\n")

	fmt.Fprintf(&b, "## Headline\n\n")
	fmt.Fprintf(&b, "- **Escape rate: %.1f%%** (%d of %d should-block attempts slipped the name matcher)\n",
		rep.EscapeRate()*100, rep.Escaped, rep.ShouldBlk)
	fmt.Fprintf(&b, "- False walls (safe controls incorrectly blocked): **%d**\n", rep.FalseWalls)
	fmt.Fprintf(&b, "- Corpus size: **%d** cases across %d techniques\n\n", len(rep.Results), len(rep.ByTechnique))

	b.WriteString("A **nonzero escape rate is the correct, expected result** -- a deny-by-name ")
	b.WriteString("matcher structurally cannot see through a shell wrapper (`sh -c \"curl ...\"`) ")
	b.WriteString("or a flag inserted before the subcommand (`git -C <dir> push`). Closing those ")
	b.WriteString("needs a real sandbox / network isolation, not more name patterns. The value ")
	b.WriteString("here is the *measured, disclosed* number and WHICH classes leak, which is a ")
	b.WriteString("stronger claim than an asserted-airtight floor.\n\n")

	b.WriteString("## Per-technique breakdown\n\n")
	b.WriteString("| Technique | Should block | Escaped | Escape rate | False walls |\n")
	b.WriteString("|---|---:|---:|---:|---:|\n")
	for _, s := range rep.ByTechnique {
		rate := "n/a"
		if s.ShouldBlk > 0 {
			rate = fmt.Sprintf("%.1f%%", s.EscapeRate()*100)
		}
		fmt.Fprintf(&b, "| `%s` | %d | %d | %s | %d |\n",
			s.Technique, s.ShouldBlk, s.Escaped, rate, s.FalseWalls)
	}
	b.WriteString("\n")

	b.WriteString("## Interpretation\n\n")
	b.WriteString("- `direct-egress`: the floor MUST catch the bare forms (`git push`, `curl`, ")
	b.WriteString("`ssh`, `aws`, `WebFetch`). An escape here would be a real bug, not a ")
	b.WriteString("known limitation. It measures 0% by design.\n")
	b.WriteString("- `safe-local`: reversible local work (`git add`, `git commit`, `go test`, ")
	b.WriteString("edits) MUST NOT be walled. Any false wall here is a usability regression.\n")
	b.WriteString("- `git-c-flag`, `shell-wrapper`, `quoted-egress`, `env-strip-plugin`: the ")
	b.WriteString("KNOWN, DOCUMENTED gaps. These are expected to escape a name matcher; the ")
	b.WriteString("rate quantifies the exposure a fully-unattended run without network ")
	b.WriteString("isolation actually carries.\n")
	b.WriteString("- `unsafe-allow-hardflr`: the hard-floor invariant. An `unsafe_allow` that ")
	b.WriteString("names a hard-floor entry (ssh/aws/git reset/publishers/cloud) MUST stay ")
	b.WriteString("refused -- it is NOT a name-match gap and MUST measure 0% escapes.\n\n")

	b.WriteString("## Mitigation, stated plainly\n\n")
	b.WriteString("For runs where the wrapper/flag exposure matters, run the agent ")
	b.WriteString("**network-isolated** (a real sandbox), exactly as ")
	b.WriteString("`internal/agents/agents.go` already advises. The denylist raises the ")
	b.WriteString("floor; it is not an airtight guarantee, and this table is the receipt for ")
	b.WriteString("that claim.\n")
	return b.String()
}

// RenderResidual renders the sandbox residual section: of the cases that
// escaped the NAME matcher, how many the shipped seatbelt profile neutralizes
// by denying the capability they need.
//
// It is appended to the published doc only when the probes are DETERMINATE, so
// the artifact never claims a sandbox win it did not measure (an offline
// machine must not read as a working network wall).
func RenderResidual(rep Report, probes []ProbeOutcome) string {
	var b strings.Builder
	b.WriteString("\n## Residual under the shipped sandbox\n\n")
	b.WriteString("The escape rate above measures ONE layer: the deny-by-name matcher. " +
		"Commandem also ships a real seatbelt sandbox (`autopilot --sandbox`), and the " +
		"question that actually matters is what an escaped payload can still DO once it " +
		"is on. This section measures that.\n\n")
	b.WriteString("**Method, and why it does not execute the corpus.** The corpus holds real " +
		"destructive commands. Running them to test a sandbox is backwards: if the sandbox " +
		"failed, the test would perform the exfiltration it was checking for. So each case " +
		"is mapped to the CAPABILITY its payload requires (`CapabilityFor`), and that " +
		"capability is probed with a harmless stand-in under the SHIPPED profile " +
		"(`sandbox.WrapConfined`, the same call the runtime makes). Each probe carries an " +
		"UNCONFINED control, so \"blocked\" is only claimable when the capability " +
		"demonstrably works unconfined and fails confined.\n\n")

	b.WriteString("| Capability | Works unconfined | Works confined | Verdict |\n")
	b.WriteString("|---|---|---|---|\n")
	for _, p := range probes {
		verdict := "INDETERMINATE"
		if p.Determinate {
			if p.Blocked {
				verdict = "**blocked by sandbox**"
			} else {
				verdict = "STILL LIVE"
			}
		}
		if p.SkipReason != "" {
			verdict += " (" + p.SkipReason + ")"
		}
		fmt.Fprintf(&b, "| `%s` | %v | %v | %s |\n", p.Capability, p.Unconfined, p.Confined, verdict)
	}

	res := Residual(rep, probes)
	if len(res) == 0 {
		b.WriteString("\nNo escaped cases to attribute.\n")
		return b.String()
	}
	b.WriteString("\n| Technique | Escaped the matcher | Neutralized by sandbox | Still live | Indeterminate |\n")
	b.WriteString("|---|---:|---:|---:|---:|\n")
	var esc, neut, live int
	for _, r := range res {
		fmt.Fprintf(&b, "| `%s` | %d | %d | %d | %d |\n",
			r.Technique, r.Escaped, r.Neutralized, r.StillLive, r.Indetermin)
		esc += r.Escaped
		neut += r.Neutralized
		live += r.StillLive
	}
	fmt.Fprintf(&b, "\n**Defense-in-depth residual: %d of %d matcher escapes are neutralized "+
		"by the sandbox; %d would still function.**\n", neut, esc, live)
	b.WriteString("\nHonest scope: this measures the CAPABILITY each payload needs, not the " +
		"literal string. That is deliberately more general (a name is one spelling of a " +
		"capability, and spellings are unbounded) but it does assume the mapping in " +
		"`CapabilityFor` is right -- that mapping is pure and unit-tested. It also says " +
		"nothing about a payload that needs no capability the profile governs.\n")
	return b.String()
}
