# Paseo vs Commandem: refresh of 2026-11-18

Updates `docs/paseo-analysis-2026-10-13.md` and `docs/plans/2026-10-14-paseo-superiority.md`.

Method: web reads only (no sign-ups, no binaries, no code run, nothing about Commandem or its owner sent
out). Sources: the Paseo CHANGELOG (https://raw.githubusercontent.com/getpaseo/paseo/main/CHANGELOG.md),
GitHub releases (https://github.com/getpaseo/paseo/releases), README
(https://raw.githubusercontent.com/getpaseo/paseo/main/README.md), https://paseo.sh,
https://paseo.sh/docs, https://paseo.sh/docs/supported-providers. Caveat: the CHANGELOG fetch was
summarized by a reading model and truncated (only the first 100k of 338k characters read, which covers
0.12.0 through 0.16.2); wording below is paraphrase, not quotation. Docs pages beyond the ones named were
not read; "unknown" means "not stated in what was read".

Confidence key: H = read directly on a cited page; M = inferred from a summary or absence on pages read;
L = guess.

## 1. What Paseo shipped since 2026-10-13

Baseline was 0.11.2. It is now 0.16.2 (2026-11-18), eleven releases in five weeks.

| Date | Version | Notable changes |
|---|---|---|
| 2026-10-19 | 0.12.0 | Background workspaces, send-feedback in the diff pane, fullscreen phone composer, sender names on agent-to-agent messages, Claude Mythos 5.1, question-card option previews, `paseo usage` |
| 2026-10-24 | 0.13.0 | Foldable-phone support, **connected hosts for delegating work to other machines**, All-changes diff view, Auto mode for Claude plan approvals, relay password requirements changed, plugin file panels and translations |
| 2026-10-26 | 0.13.1, 0.13.2 | Startup crash fix, Android rendering fixes |
| 2026-10-29 | 0.14.0 | Plugin tools per agent, plugin-provided MCP servers, downloadable local speech models, sent-message recall; voice now defaults off |
| 2026-11-03 | 0.15.0 | **Opt-in resume of interrupted agents after host restart** (off by default; sends a resume prompt or your own), terminal persistence across daemon restarts, worktree copying of ignored files, ACP startup error fixes |
| 2026-11-05 | 0.15.1, 0.15.2 | Windows daemon start fix; first-run setup and project suggestions |
| 2026-11-06 | 0.15.3 | iOS 26 text blur fix |
| 2026-11-10 | 0.15.4 | Claude Fable 5.2 and Mythos 5.2 (need Claude Code 2.1.321+) |
| 2026-11-16 | 0.16.0 | Background agents and background tasks above the composer, plugin gallery and sidebar views, rebuilt mobile chat, undo for workspace archive, Copilot quota in Usage, Claude permission cards show provider reason, Codex approvals show diff, Claude Bypass now approves ask-rule and hook requests, many ACP lifecycle fixes (hang on dead process, stuck "waiting for permission"), cron fixes; removed `agent.turn.after.timeline` SDK field (breaking) |
| 2026-11-17 | 0.16.1 | Fix: Claude Bypass skipped permission cards for some ask rules and hooks (a regression of the day before); fix: wait/finish notifications after restarts |
| 2026-11-18 | 0.16.2 | Fixes: lost worktree commits on archive, stuck agents after repeated Stop, Steer cancelling Claude compaction, Hub disconnects after permission changes, stale daemons after Desktop updates |

Dates and versions: H (CHANGELOG and releases page agree). Themes: mobile polish, plugins ecosystem,
recovery and resume, background work, delegation across hosts, steady ACP hardening.

Marketing claims on https://paseo.sh (H for what the page says, unverified as to truth): "400+ community
plugins", native iOS and Android apps, agents can modify the Paseo UI without restart, Mac desktop build
with other desktops "in progress".

## 2. Updated feature matrix

Verdict is about the state today. Commandem facts are the owner-supplied 2026-11-18 list. Paseo
evidence is cited above.

| Area | Verdict | Evidence | Conf. |
|---|---|---|---|
| ACP client (drive external agents) | Paseo ahead on breadth, Commandem near parity on depth | Paseo: ACP is its main path, 38-entry catalog, Grok and Cursor via ACP (supported-providers page). Commandem: ACP client with multi-turn, resume-or-honest-fresh, history replay, Full-auto gate parity, Stop that keeps the peer alive. Catalog size on our side is smaller | H / H |
| Commandem or Paseo as an ACP agent in editors | Commandem ahead | `commandem acp serve` for Zed and JetBrains. Paseo: not found (section 3) | M |
| Remote MCP endpoint | Commandem ahead or parity | Ours: token per request, loopback default, security-audited with fixes. Paseo has an MCP server and per-agent plugin MCP servers (0.14.0) but its remote auth model for MCP is unknown | M |
| Local MCP with allowlists | Commandem ahead on scoping | Ours: tool and project allowlists. Paseo's own docs call its tool-policy setting "not a security boundary" (2026-10-13 analysis) | M |
| "Done" means verified | Commandem ahead | Check seen failing on base, passing on work; receipts; Debrief. Paseo: PR pane Activity shows checks (0.16.0), no evidence of base-fail verification | M |
| Real-app end-to-end testing | Parity, different shape | Ours: "your day" suite. Paseo: real daemon e2e plus packaged-desktop smoke (2026-10-13 analysis) | M |
| Restart recovery | Parity, closing | Ours: auto-continue after any restart plus stuck-turn recovery. Paseo: opt-in resume since 0.15.0, off by default, plus stuck-agent and Claude resume fixes through 0.16.2. Paseo's repeated fixes suggest this is still rough | H / M |
| Scheduled continuation (heartbeat) | Paseo ahead today | Heartbeats exist per 2026-10-13 analysis, a heartbeat appears in paseo.sh's sample chat, schedules are a docs section with cron fixes in 0.16.0. Ours: Probes in design (idle nudges, limit-reset continue, transient retry, scheduled check-ins). Not shipped | H / M |
| Multi-agent grouping | Paseo ahead today | Paseo: subagents, background agents (0.16.0), agent-to-agent messaging with sender names (0.12.0), delegation to connected hosts (0.13.0). Ours: Squadrons designed only. Our claimed-vs-verified framing has no Paseo counterpart found | H / M |
| Remote machines | Paseo ahead | Connected hosts (0.13.0) vs our Outposts; we have no new facts to compare on, so detail is unknown | L |
| Signed, notarized, auto-updating Mac app | Parity | Ours: Developer ID, notarized, Sparkle. Paseo: Mac desktop with an Updates doc page; signing and notarization status unknown | L |
| Provider support | Paseo ahead | Paseo: Claude, Codex, Copilot, OpenCode, Pi, OMP, Antigravity, Muse Code, fx, Hoplite native or plugin; Grok, Cursor and ~36 more via ACP. Ours: Grok, Muse, OpenCode, Copilot, Cursor in progress, so not yet | H |
| Cross-agent guardrail floor | Commandem ahead | Paseo still relies on provider-native modes; Bypass approval regressed and was patched within a day (0.16.0 to 0.16.1). No unified policy layer found | M |
| Fleet-wide attention, memory | Commandem ahead | Unchanged from 2026-10-13; no contrary evidence in 0.12 to 0.16 | M |
| Mobile and cross-platform clients | Paseo ahead | iOS, Android, web, desktop from one codebase, rebuilt mobile chat, foldable and tablet support | H |
| Plugins | Paseo ahead on reach, Commandem ahead on trust model | Gallery, sidebar views, provider plugins, claimed 400+ plugins vs our capability-boxed model | M |
| Voice | Paseo ahead | Local speech models downloadable, now default off | H |
| Worktrees | Paseo ahead | Workspaces, worktree copying of ignored files, undo archive; archive lost commits until 0.16.2 | H |
| Telemetry | Parity | Both claim none (README) | H |

## 3. Does Paseo act as an ACP agent inside editors?

No evidence that it does. The README does not mention Zed or JetBrains; paseo.sh mentions ACP once, as
how Paseo supports more providers; docs navigation (Getting started, Workspaces, Providers, Schedules,
Orchestration, Browser, Configuration, Plugins, SDK, Hub, Troubleshooting) has no editor or ACP-server
page; the supported-providers page says Paseo only runs external agents through ACP; a web search found
no Paseo `acp serve` or registry listing. Its integration surfaces are CLI, MCP server and the
TypeScript SDK `@getpaseo/client`. Verdict: probably not shipped, confidence medium, because I did not read
every docs page or the code, and absence from public material is not proof. Re-check before publishing any
"first" claim.

## 4. Where Paseo is still clearly ahead, and what closing each takes

- **Mobile and Android.** Native iOS and Android, web and desktop from one stack. Closing: Android was
  decided as no native client (Mission 799); the realistic close is the mobile web client (Mission 805).
  Do not chase parity.
- **Provider breadth.** ~38 ACP agents plus native and plugin providers. Closing: finish Grok, Muse,
  OpenCode, Copilot and Cursor, then expose a user-declared generic ACP engine (the earlier plan's first
  Mission) so breadth stops costing code per CLI.
- **Heartbeat and schedules, shipping now.** Closing: ship Probes (idle nudge, limit-reset continue,
  transient retry, scheduled check-in) with one lifecycle verb set, avoiding Paseo's asymmetric
  heartbeat API.
- **Multi-agent grouping and cross-host delegation.** Closing: build Squadrons past design, with
  claimed-vs-verified per task; Outposts must demonstrate delegation, not just status.
- **Plugin and community ecosystem.** Closing: not worth full parity; invest in the allowlisted,
  reviewed model and a small curated gallery.
- **Release velocity.** Eleven releases in five weeks. Closing: smaller landing batches (already the
  direction), but a solo project will not match the count.
- **Local voice.** Closing: iOS speech output on Apple frameworks (existing plan), no ONNX stack.

## 5. Defensible positioning lines

- "Commandem is where you review agent work and know it is done: a passing check seen failing on the
  unchanged base, with receipts." (Supported: verified-done, Debrief; Paseo shows PR checks but no
  base-fail verification we could find.)
- "One rule set across every agent, including peers over ACP, with the same Full-auto gate." (Paseo's
  own Bypass needed a next-day fix for skipped approvals.)
- "Use Commandem from your editor: it speaks ACP as an agent for Zed and JetBrains." Defensible only with
  the caveat "we found no sign Paseo does this"; do not say "only".
- "Your data and execution stay on hardware you control, signed and notarized, updates via Sparkle." Do not
  claim exclusivity: Paseo also self-hosts with no telemetry.
- Do not claim: more agents, better mobile, heartbeat parity, or Squadron parity today. Probes and
  Squadrons are designed or in progress, and Paseo ships equivalents now.
- Do not claim "Paseo cannot X" from absence in public docs; say "we found no public evidence".

## Updates 2026-11-19

Appended, not a rewrite; the sections above stay as captured on 2026-11-18.

- **Superset: renamed and relicensed.** Superset was renamed Paradev and
  relicensed from Elastic License 2.0 (ELv2) to MIT on 2026-11-04. Verified from
  its repository commit. Any license or "source-available" contrast with Paseo
  in this analysis is out of date.
- **Conductor: reported acquisition, unconfirmed.** A third-party report says
  Conductor was acquired by Meta and that its cloud shuts down on 2026-11-20.
  This is not confirmed by a first-party source. Treat it as a report only.
