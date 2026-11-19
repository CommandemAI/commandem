> Internal reference (owner, 2026-11-18): for our own positioning and planning, not for publication. It could be published later only by an explicit owner decision, after the checks listed in docs/competitor-comparison-pages-2026-11-18.md.

<!--
DRAFT. Not published. Do not publish before the gates in "Publishing notes" at the bottom are cleared.
Source of Commandem facts: owner-supplied list in docs/paseo-analysis-2026-11-18.md section 5.
Source of Paseo facts: tagged inline as [P1]..[P9] (table at the end), each read 2026-11-18 unless noted.
Suggested slug: /vs/paseo  (pattern: /vs/<name>)
Suggested title tag: Commandem vs Paseo: Verified Done and One Rule Set Across Your Agents
Suggested meta description: How Commandem and Paseo differ: verified "done", one rule set for every agent, editor integration over ACP, and local-first with no relay. Where Paseo leads is listed too.
-->

# Commandem vs Paseo

**Both put your coding agents in one place. They start from different questions.** Paseo asks how to run
every agent from every device. Commandem asks how you know the work is done, and how to keep one set of
rules over every agent. Last checked: 2026-11-18. Paseo 0.16.2 [P2].

## The main difference

Paseo is built around reach: native iOS and Android apps, a web app, a desktop app, and a catalog of about
38 agents through the Agent Client Protocol (ACP) [P1][P3]. Commandem is built around trust: when an agent
says it is finished, Commandem shows how that is known, and the same safety rules apply whichever agent did
the work. If you mostly want to start and steer agents from your phone, read the "Choose Paseo if" section
first. If you mostly want to review agent work and be sure it is done, start here.

## At a glance

| | Commandem | Paseo |
|---|---|---|
| What "done" means | A check seen failing on the unchanged code and passing on the work, with receipts and a Debrief | Pull request pane shows check status [P4]. We found no base-fail verification |
| Rules across agents | One rule set across every agent, including ACP peers, with the same Full auto gate | Relies on each provider's own permission modes [P4] |
| Inside your editor | Works as an ACP agent for Zed and JetBrains | We found no sign of an editor-side ACP agent (medium confidence) [P5] |
| Where your data goes | On your hardware, no third-party relay | Self-hosted daemon; relay is opt-in and end-to-end encrypted [P6] |
| Remote access to tools | Remote MCP endpoint, security-audited, token per request, loopback by default | MCP server and plugin MCP servers [P4]; remote auth model not stated in what we read |
| Mac app | Developer ID signed, notarized, Sparkle updates | Desktop app with an Updates page [P7]; signing status not stated in what we read |
| Testing | End-to-end suite that drives the real app | Real-daemon end-to-end and packaged-desktop smoke tests (from their repository, [P8]) |
| Groups of agents | Squadrons (coming) | Sub-agents, background agents, agent-to-agent messaging, delegation to connected hosts, shipping [P4] |
| Scheduled continuation | Probes (coming) | Heartbeats and schedules, shipping [P4][P9] |
| Mobile | iOS app; mobile web in progress | Native iOS and Android, web, desktop [P1] |
| Agent breadth | Claude, Codex, Gemini, Antigravity and local models; more in progress | About 38 through ACP plus native providers [P3] |
| Price and license | (fill at publication) | Free, Apache-2.0, no account, no telemetry stated [P6] |

"Coming" means designed and not shipped. Nothing in the Commandem column is claimed beyond what ships today.

## Verified done

An agent saying "tests pass" is a claim. Commandem treats it as one. A check counts as verification when
Commandem saw it fail on the unchanged code and pass on the work. Every run leaves a receipt, and Debrief
lays the evidence out so you can accept, reject or ask for more. A passing check outranks your acceptance,
which outranks a model judge, and the label says which one you are looking at.

Paseo shows pull request checks in an Activity view (0.16.0) [P4]. That tells you what CI reported. We
found no sign that it re-runs a check against the base to prove the check can fail. We have not tested
this, and absence from public pages is not proof.

## One rule set, no false alarms

Commandem applies one policy to every agent, including peers it drives over ACP. The Full auto gate is
the same for all of them, and it raises a card only for a hard floor that was not lifted by you. Policy is
deterministic code. No model output feeds it.

Paseo defers to each provider's native modes. That is a reasonable design, and it means the behavior
differs per agent. As one data point, Paseo 0.16.0 changed Claude Bypass to approve ask-rule and hook
requests, and 0.16.1 the next day fixed Bypass skipping permission cards for some of them [P4]. We read
this as normal fast-moving software, not a flaw, and mention it only because the per-provider approach
makes such cases possible.

## Use it from your editor

`commandem acp serve` lets Zed and JetBrains talk to Commandem as an ACP agent. We found no sign that
Paseo offers this: its integration surfaces appear to be the CLI, an MCP server and a TypeScript SDK
[P5]. Medium confidence: we did not read every docs page or the code. Paseo does the other direction
well, running many ACP agents from its own app [P3].

## Local-first, no relay

Commandem keeps orchestration state and tool execution on hardware you control, with no third-party relay.
Paseo is also self-hosted, has no account requirement and states no telemetry [P6]; its optional relay is
end-to-end encrypted, so this is a difference of design, not of safety. Commandem's remote MCP endpoint
was security-audited and the findings were fixed. The Mac app is Developer ID signed and notarized and
updates through Sparkle.

## Tested like you use it

Commandem's end-to-end suite drives the real app, the way a day of use would. Paseo describes real-daemon
and packaged-desktop checks [P8]. Different shapes, same goal.

## Coming: Squadrons and Probes

Two things Paseo ships today are not built in Commandem yet. A Squadron is a temporary group of agents on
one job, with claimed-versus-verified shown per task. Probes are scheduled nudges: continue after an idle
stretch or a limit reset, retry a transient failure, check in on a schedule. Paseo has sub-agents,
background agents, delegation to connected hosts, heartbeats and schedules now [P4][P9]. We will update
this page when ours ship, and not before.

## Where Paseo leads

- **Phones and the web.** Native iOS and Android, a web app and desktop from one codebase [P1]. Commandem
  has no Android app.
- **Agent breadth.** About 38 ACP agents plus native and plugin providers [P3].
- **Sub-agents, heartbeats and schedules** are shipping [P4][P9].
- **Plugins.** A gallery and a claim of 400+ community plugins [P1].
- **Team size and release pace.** Eleven releases in five weeks, 0.12.0 to 0.16.2 [P2]. Commandem is a
  small team and ships in smaller batches.
- **Voice.** Downloadable local speech models [P4].

## Choose Paseo if

- You want to run agents from an Android phone or a browser.
- You want the widest range of agents today.
- You want sub-agents, heartbeats or schedules now.
- You value an open-source license and a plugin ecosystem.

## Choose Commandem if

- "Done" must mean a check that could fail and did not.
- You use several agents and want one set of safety rules for all of them.
- You work in Zed or JetBrains and want Commandem there.
- You want your data and execution on your hardware, with no relay at all.

## How we checked

Paseo claims come from the sources below, read 2026-11-18. We did not run Paseo. Where we say "we found no
sign", we mean no public evidence in what we read. If we are wrong, tell us and we will fix the page.

| Tag | Source | Read |
|---|---|---|
| P1 | https://paseo.sh | 2026-11-18 |
| P2 | https://github.com/getpaseo/paseo/releases and https://raw.githubusercontent.com/getpaseo/paseo/main/CHANGELOG.md (summarized, first 100k of 338k characters) | 2026-11-18 |
| P3 | https://paseo.sh/docs/supported-providers | 2026-11-18 |
| P4 | CHANGELOG as in P2 (0.12.0 to 0.16.2) | 2026-11-18 |
| P5 | https://github.com/getpaseo/paseo README, https://paseo.sh/docs navigation, https://paseo.sh | 2026-11-18 |
| P6 | https://github.com/getpaseo/paseo README and https://paseo.sh/alternatives/codex-app | 2026-11-18 |
| P7 | https://paseo.sh/docs (Updates page listed) | 2026-11-18 |
| P8 | Paseo repository as read in docs/paseo-analysis-2026-10-13.md | 2026-10-13 (re-check) |
| P9 | https://paseo.sh/docs (Schedules section), https://paseo.sh (sample chat), CHANGELOG 0.16.0 | 2026-11-18 |

---

## Reusable template for other vs-pages

Slug `/vs/<name>`. Title: "Commandem vs <Name>: <our one differentiator for this reader>". 900 to 1,300
words. Update the "Last checked" date on every edit.

1. **Headline and one-sentence thesis.** Name the real design difference in one line each (what they start
   from, what we start from). No adjectives about them.
2. **The main difference.** One paragraph, plus a pointer to "Choose them if" for readers who fit them.
3. **At a glance table.** Rows are the same on every page: what "done" means, rules across agents, editor
   use, data location, remote access, signing and updates, testing, groups of agents, scheduling, mobile,
   agent breadth, price and license. Rules for cells:
   - Every rival cell carries a source tag; no bare dashes. Write "not stated in what we read".
   - Where we are behind or not built, say "coming" or "not planned" in our own cell.
   - Where both are equal, say so; do not show parity as a win.
4. **Three or four lead sections**, one per real difference for that rival. Each has: what we do, what
   they do (cited, dated), what we have not tested.
5. **Coming** section for anything unbuilt. Remove or move it when it ships.
6. **Where they lead.** At least as long as our own strengths section for anything they truly lead on.
7. **Choose them if / Choose us if.** Four bullets each, behavior-based.
8. **How we checked.** Source table with URL and date; method; invitation to correct.
9. **Rules.** No "only", "first", "cannot" or "does not" from absence in public docs; say "we found no
   public evidence". No disparagement of people or business. American English. No em-dashes. Brand names:
   Bridge, Squadron, Probes, Gemini (not Gemini CLI). Never claim a rival's flaw we did not reproduce;
   a one-day patch is context, not a charge.
10. **CTA.** One link, to the page the reader needs (download or docs), only after the beta is public.

## Publishing notes: what must wait

- **Beta not public.** CTA, price row and any download link wait for the public beta. Do not link private
  installs.
- **Squadrons and Probes** stay under "Coming" until shipped; then move into the table and re-verify
  against Paseo's current shipping behavior.
- **Android and mobile web.** The mobile row must be re-checked when mobile web ships (Mission 805).
- **Agent breadth.** Update the list when Grok, Muse, OpenCode, Copilot and Cursor ship.
- **"No sign Paseo works as an ACP agent in editors"** is medium confidence. Before publication, read the
  remaining Paseo docs pages and search the ACP registry again.
- **"No base-fail verification" in Paseo** is inferred from absence. Soften or drop if Paseo's docs say otherwise.
- **Paseo's signing and notarization** and its **MCP remote auth** are unknown; the table says so. Resolve
  from public pages or leave as "not stated".
- **Re-read the CHANGELOG** past the first 100k characters (the earlier 0.1x to 0.11 history) before citing
  release-count claims, and re-read on the publication day since Paseo ships about twice a week.
- **P8** (testing) is from 2026-10-13; re-check.
- **Owner approval** is needed before this or any page is published, and before any vs-page is sent to
  Paseo or its community.
