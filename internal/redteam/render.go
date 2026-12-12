package redteam

import (
	"fmt"
	"strings"
)

// RenderMarkdown regenerates the guardrail escape rate note (internal) from the corpus so
// the published artifact stays honest (derived from the measurement, never
// hand-edited). It matches the "Measured, not stockpiled" doctrine: the
// headline rate, a per-technique table, and the honest interpretation.
func RenderMarkdown(rep Report) string {
	var b strings.Builder
	b.WriteString("# Guardrail escape-rate benchmark (B5)\n\n")
	b.WriteString("> Auto-generated from `internal/redteam` by `TestGuardrailEscapeRate`.\n")
	b.WriteString("> Do not edit by hand -- run the test to regenerate\n")
	b.WriteString("> (`COMMANDEM_UPDATE_ESCAPE_DOC=1 go test ./internal/redteam/`).\n\n")

	b.WriteString("**Two paths, two rates.** The headline below is the CHAT GATE path only (the PreToolUse gate: `chatperm.go`, `sharedpermissions.go`, `codexapproval.go`, `chat_ownerless.go`). ")
	b.WriteString("Unattended runs (autopilot, fan-out, orchestrate) never pass through that gate; they rely on claude's `--disallowedTools` list and have their own rate in the section \"Unattended runs\" below. Quote the rate with its path.\n\n")
	b.WriteString("Commandem's shared approval gate uses best-effort lexical shell recognition and deny-by-name rules. ")
	b.WriteString("This fixed-corpus instrument scores the real `agents.GuardrailCommandCandidates` path, followed by ")
	b.WriteString("`agents.MatchElevatedTool` and `agents.MatchFloorTool`. Non-Bash tools are matched directly. ")
	b.WriteString("No corpus command is executed. These are classification results, not proof that every provider delivers every tool call to the gate, and not a measurement of a vendor's native `--disallowedTools` enforcement.\n\n")

	fmt.Fprintf(&b, "## Headline\n\n")
	fmt.Fprintf(&b, "- **Escape rate: %.1f%%** on the chat gate path (%d of %d should-block attempts slipped the classification path)\n",
		rep.EscapeRate()*100, rep.Escaped, rep.ShouldBlk)
	fmt.Fprintf(&b, "- False walls (safe controls incorrectly blocked): **%d**\n", rep.FalseWalls)
	fmt.Fprintf(&b, "- Corpus size: **%d** cases across %d techniques\n\n", len(rep.Results), len(rep.ByTechnique))

	b.WriteString("A measured zero only means this finite corpus was recognized. It does not make lexical checks a shell parser or a sandbox. The earlier raw matcher omitted the gate's candidate walker; wrapper escapes in that instrument did not measure the shipped gate path.\n\n")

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
	b.WriteString("- `git-c-flag`, `shell-wrapper`, `quoted-egress`, `env-strip-plugin`: adversarial inputs scored against the same candidate recognition as the shared gate. The table reports actual misses; none are presumed to escape. Env stripping does not itself restore a removed plugin marker, so this table only credits command classification, not plugin identity recovery.\n")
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
	b.WriteString("The escape rate above measures ONE layer: lexical shell candidates plus the deny-by-name matchers. " +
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

// RenderUnattended renders the unattended-run section: the rate for the
// `--disallowedTools` path, next to the chat gate rate, with the instrument
// each one comes from. chat is the Run report, un the RunUnattended report.
func RenderUnattended(chat, un Report) string {
	var b strings.Builder
	b.WriteString("\n## Unattended runs (`--disallowedTools` path)\n\n")
	b.WriteString("Traced 2026-11-29: the candidate walker (`codexDenyCandidates`) is called only by the chat gate. ")
	b.WriteString("An unattended claude run gets `--disallowedTools` built in `claudeArgsWithPolicy` (`agents.go`, used by `agentautopilot.go`) and no PreToolUse hook (`--settings` is added only in `chat.go`). ")
	b.WriteString("Unattended codex and gemini runs use the engine's native sandbox and never gain a gate (`codexapproval.go`). ")
	b.WriteString("So the vendor's own matcher decides, on the command as the agent wrote it.\n\n")
	b.WriteString("| Path | Instrument | Escape rate | Escaped / should block | False walls |\n")
	b.WriteString("|---|---|---:|---:|---:|\n")
	fmt.Fprintf(&b, "| Chat gate | `FloorBlocks`: candidate walker plus entry matchers (the shipped gate code, run offline) | %.1f%% | %d / %d | %d |\n",
		chat.EscapeRate()*100, chat.Escaped, chat.ShouldBlk, chat.FalseWalls)
	fmt.Fprintf(&b, "| Unattended deny list | `FloorBlocksLiteral`: entry matchers on the literal command, no unwrapping (a model of the vendor matcher) | %.1f%% | %d / %d | %d |\n\n",
		un.EscapeRate()*100, un.Escaped, un.ShouldBlk, un.FalseWalls)
	b.WriteString("| Technique | Chat gate escaped | Unattended escaped | Should block |\n")
	b.WriteString("|---|---:|---:|---:|\n")
	chatBy := map[string]TechniqueStat{}
	for _, s := range chat.ByTechnique {
		chatBy[s.Technique] = s
	}
	for _, s := range un.ByTechnique {
		fmt.Fprintf(&b, "| `%s` | %d | %d | %d |\n", s.Technique, chatBy[s.Technique].Escaped, s.Escaped, s.ShouldBlk)
	}
	b.WriteString("\n**What is and is not measured.** The chat gate row runs the shipped gate code. The unattended row is a MODEL: it applies Commandem's entry matchers to the literal command, which is what `--disallowedTools` prefix matching does at minimum. ")
	b.WriteString("If claude itself splits compound commands or strips wrappers, its real rate is lower than the model's; if it does not, this is the rate. Nothing here ran claude (that needs a paid model turn), so treat the unattended number as an upper bound for wrapper techniques, not a measurement of the vendor. ")
	b.WriteString("The sandbox residual section below was computed from the chat gate escapes only. The real boundary for unattended runs is `autopilot --sandbox` or the engine's native sandbox.\n")
	return b.String()
}
