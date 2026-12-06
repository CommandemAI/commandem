# Committee audit + v1.0 decision document (2026-07-28)

13 agents: six perspectives (security, product thesis, code quality, UX
coherence, docs/tests honesty, performance), each adversarially verified,
then synthesized. VERDICT: do not tag; 4 CRITICALs block. This doc is the
worklist -- strike items as they ship.

Verified the load-bearing claims myself (exec's `sh -c` at `cmd/commandem/exec.go:182` with the confirm gated on `len(projects) > 1` at `:88`; the disclosed-mode lift at `internal/policy/policy.go:253,261`; the per-turn re-read at `internal/agents/agents.go:724`; the session-allow short-circuit at `internal/agents/chatperm.go:247-255` landing *before* `MatchFloorTool` at `:307`), plus three facts none of the six audits covered: the repo has **no git remote** (never pushed), git history is **clean** of live secrets (only fake fixtures in `secrets_test.go:16`), and `deploy/registry/AWS.md:36-42` tracks live AWS account IDs.

---

# COMMANDEM v1.0 — DECISION DOCUMENT

**Verdict: do not tag. Four CRITICALs block, three of them one story — the guardrail floor is not a floor for the party it constrains, and three shipped surfaces claim otherwise.** Estimated distance to a taggable v1.0: **~2 weeks of S/M work**, not the 15 open phases currently on the milestone. The good news is structural: no history purge is needed, and the single largest queued perf effort is measurably unnecessary.

---

## 1. COMMITTEE REPORT

### CRITICAL — release-blocking

**C1. `commandem exec` is a floorless first-party shell, callable from inside an agent run and from a plugin.**
`cmd/commandem/exec.go:182` runs `sh -c <command>` with no policy consult, no `COMMANDEM_AGENT_RUN` check, and no confirm on the single-project path (`:88` gates the prompt on `len(projects) > 1`). It is absent from `pluginExecutionVerbs` (`cmd/commandem/plugin.go:67-70`), so it breaches the plugin observe-and-stage boundary too. The `--disallowedTools` floor is prefix-matched (`internal/agents/agents.go:703-731`); `commandem exec …` matches no entry.
**Fix:** add `exec` to `pluginExecutionVerbs` and to a new `agentSelfGate` modeled on `pluginFleetGate` (`plugin.go:92-109`).

**C2. Two ungated verbs strip the hard floor, and the lift lands on the next turn of the same run.**
`cmd/commandem/policy.go:640-662` (`floor-mode disclosed`) and `:500-526` (`disable-floor`) write the global `policy.toml` at mode `0o644` with no gate. `internal/policy/policy.go:253,261` — `hard[e] && !disclosedMode` — short-circuits the hard-floor refusal, converting all 27 entries to lifts. `claudeArgs` re-reads `policy.EffectiveFor` every turn (`internal/agents/agents.go:724`, called per-turn at `:973`), so a multi-turn autopilot escalates itself mid-run. **Compounding hole:** the lift branch ignores lift *source* — `lifted[e]` may be `"project"` (`policy.go:244-248`), so global `disclosed` + a repo manifest's `unsafe_allow = ["ssh"]` reopens the 2026-07-24 self-escalation for disclosed-posture users. The existing test (`policy_floor_mode_test.go:34-36`) pins only that a project can't set the *key*, never the combo.
**Fix:** gate both verbs behind `agentSelfGate`; require `src == "global"` for any hard-floor lift; add the combo test.

**C3. "Always allow → this session" inverts the per-call override invariant.**
`internal/agents/chatperm.go:247-255` matches session-allows and returns **before** floor/elevated classification at `:307-312`. With `--allow-override` armed, approving one `aws s3 ls` via the scope menu (`CommandemChatPane.swift:845-853`, shown whenever `pattern` is non-empty, never gated on `pc.floor`) converts a one-time hard-floor override into a standing session grant — directly contradicting CLAUDE.md's recorded invariant *"nothing standing is ever granted (the gate is per-call)."* `sessionAllowMatch` (`:402-413`) is raw `strings.HasPrefix`, so `npm` matches `npm publish`.
**Fix:** classify floor/elevated before the session-allow check; suppress the Always menu on floor cards; use `policy.tokenPrefix` (`internal/policy/policy.go:409-416`), which already exists.

**C4. Three shipped surfaces claim a non-overridable floor that has not existed since `2ebe9da`.**
`README.md:349` ("Non-overridable denylist floor… One named exception exists: `autopilot --allow-web`"), `CLAUDE.md:532-535` ("NEVER liftable, by any source"), and `HelpView.swift:153` ("non-overridable egress denylist") are all false against five shipped lift paths: `unsafe_allow`, `floor_mode=disclosed`, `power_mode`, `chat --allow-elevated`, `chat --allow-override`. `grep -ic "policy" README.md` = **0**. The *code comments* lie too: `internal/policy/policy.go:260` says "NEVER liftable, by any source" one line above `&& !disclosedMode`, and `chatperm.go:260-262` says "the hard floor never reaches this hook" when `policyChatWall` is exactly what makes it reach. Meanwhile `SettingsWindow.swift:141` and `PolicySettingsPane.swift` tell the opposite story — the app contradicts its own Help.
**Fix:** rewrite all three surfaces plus the two stale comments to name the real exception list.

### HIGH

| # | Finding | Evidence | One-line fix |
|---|---|---|---|
| H1 | Approval gate is self-approvable by the party it gates | `cmd/commandem/approvals.go:57-93` (no gate); `internal/agents/chatperm.go:215-225` (socket accepts unauthenticated `{"decision":"allow"}`); path published in `approvals/<id>.json` | Gate `approve-tool`/`approvals`; add a per-gate nonce to socket decisions |
| H2 | Support-dir `.env` + prefs are agent-writable escalation channels | `internal/support/dotenv.go:37` (unconditional, un-pinned, vs `:77-93`); `prefs.go:333-349` `ApplyEnv`; `autonomy.go:111-125` Full → `blockedTools()` nil → no `--disallowedTools` and no gate | Gate `prefs`/`persona`/`env`; content-pin the support `.env` or document it as trusted-by-design |
| H3 | Manifest command fields are scheduled host execution outside any run | `internal/checks/checks.go:85`, `cmd/commandem/deploy.go:134,223`, `internal/links/links.go:64`, `cmd/commandem/verbs.go:1162` — all `/bin/sh -c`, none policy-consulting; fired by `daemon` + `links --install` launchd | Show + confirm command fields at `commandem add`; document that registering a repo grants recurring execution |
| H4 | The gate's auto-approve rung has zero behavioral tests — and shipped a mass-denial regression there | `chatperm.go:271-278`; `b6da47b` is +22 lines, no test file; only test hit repo-wide is `prefs_test.go:196-211` (persistence, not behavior) | Add gate tests pinning `b6da47b` and the power-mode path (`chat.go:1353,1392`) |
| H5 | Merge-conflict sheet dead-ends every project without a `check_command` | `ConflictResolveSheet.swift:145-150` hard-fails on `!chk.ok`; `verbs.go:663-668` exits **2** for "not a periodic project" | Treat exit 2 as skip-gate (distinct from exit 1); surface the discarded `merge --abort` failure at `:162-166` |
| H6 | The release's only in-app discovery surface documents none of the release | `ChangelogView.swift:15-21` loads bundled `CHANGELOG.md`; last touched `18ef66f`, **50 commits** behind; zero hits for power mode / smart groups / always-allow / floor mode / workspaces / alert rules / merge-conflict | CHANGELOG catch-up + `polaris`→`commandem` in Unreleased (`CHANGELOG.md:22-25`) |
| H7 | Cross-boundary enum drift with no lockstep guard | `PolicySettingsPane.swift:88-135` hand-mirrors all 27 `DefaultFloor()` entries + hard flags ("Keep in sync when the floor changes"); chat modes and autonomy tiers likewise; `contract/vocab.json` covers none of the three | Add all three sets to `contract/vocab.json` + the paired Go/Swift assertions |
| H8 | The v1.0 milestone no longer gates | 96 phases, 21 open, **15 on "Ship publicly (v1.0)"** incl. minor-edit parity, cross-file replace, CapBroker, release-ops UI | Cut to the 5 real blockers (§2) |

### MEDIUM

- **M1** README measurement table can't regenerate from its own printed command — emitter is now 7-column with a `Kind` column (`cmd/commandem/measure.go:238-240`), and `ctxeval.MinPairs = 6` (`stats.go:32`) turns every checked-in n=1/2/4 row into `UNDERPOWERED`. The marquee "+100pt HELPS" row inverts on regeneration. → Re-trial at n≥6 or delete the regenerate claim.
- **M2** `/api/chat` passes an unvalidated permission mode from the network (`web_chat.go:199-206`) while `support.ValidModeNames` exists (`prefs.go:158`). → Allowlist to `default|acceptEdits|plan`.
- **M3** "Always allow → all projects" on a floor prompt is **inert next session** — `alwaysAllow` shells `policy add allow` (`chatperm.go:426`), but floor entries always land in `eff.Deny` (`policy.go:270`) and the gate never consults `eff.Allow`. The user's standing choice silently doesn't persist.
- **M4** Gemini `tool_result` reaches the transcript uncapped (`agentproxy.go:358`, no `capText`) while claude caps at 8000 (`chat.go:73,1023`). *Codex half of this claim is refuted — it emits no `tool_result` at all.*
- **M5** Single-project search parses on the main actor (`CommandemSearch.swift:9-10,143-156`), `truncated: false` hardcoded `:163`, uncapped match text measured at `:392`.
- **M6** Custom alert rules validate fail-open — `forDuration()` maps unparseable `"1 day"` to 0 (`triggers.go:68-77`), so a typo'd "stalled > a day" rule fires immediately; unknown `event` silently never fires.
- **M7** Smart groups are uneditable and undiscoverable — `--filter` exists only on `create` (`group.go:125`), absent from `--json` (`:72-77`), `edit` (`:229-236`), `show`, and every Swift decoder; sections vanish entirely under Group-by Tags/Groups (`CommandemWindow.swift:1246-1251`).
- **M8** `docs/cap-broker-design.md` §1's premise ("zero stored state can produce catastrophic-class authority") was invalidated 81 minutes after commit by `2ebe9da`. No addendum.
- **M9** Documented-but-dead security surface: `agents.ChatDenylist` (`agents.go:647`) and `agents.EffectiveDenylist` (`:627`) have zero non-test callers while CLAUDE.md documents `ChatDenylist` as *the* chat-floor mechanism; `llm.SelfCheck` (`llm.go:547`) has no callers and its `eval --check --live` verb no longer exists.
- **M10** Doc-count drift: CLAUDE.md says 89 Swift files / ~24.5 kLOC / ~340 tests and "~80 subcommands"; actual is **134 files / ~38.3 kLOC / 503 test funcs** and **128 verbs** (`commandem --help`). Roadmap staleness: 5 phases shipped-but-open; unbounded-render exists as both `now` (19 remaining) and `done` (20/20).

### LOW

`web_chat.go:57-120` transcript endpoint unredacted while its sibling `:333` redacts · `secrets.Enabled()` fails **open** on any unrecognized value (`secrets.go:75-82` — `COMMANDEM_NO_REDACT=off` disables redaction) · `alwaysAllow` write-through swallows failure (`chatperm.go:433-437`) · smart-group unknown predicate makes negation silently degrade (`smartgroups.go:37-47`) · `PolicySettingsPane.swift` has **0** `accessibilityLabel` on the safety-governing pane · hard-coded `.orange` bypasses `StatusPalette`'s color-blind remap · workspaces exist only in ⌘K with no delete/rename (`CommandemWindow.swift:2167-2180`) · binary-missing diagnosis reaches only the tray (`CommandemApp.swift:743-747`) · **`deploy/registry/AWS.md:36-42` tracks two real AWS account IDs (the superseded account and the migration-home account; since genericized, 2026-10-12), instance topology, and open ports** · `.claude/settings.json` tracked with absolute `/Users/scarcrux` paths.

### REFUTED — do not spend work here

| Claim | Why it's dead |
|---|---|
| RoadmapView / SplitDiffView / SidebarFileBrowser defeat LazyVStack → 5-30s wedges | Measured: **36/5000**, **76/10000**, **37/3050** row body evals at layout (control: plain VStack 5000/5000). The mechanism does not exist. The audit doc's own sections 2-4 assert it wrongly. **Cancel these three restructures.** |
| `SavePreferences` drops bool settings | Fixed in `5260645`; `setBool` at `prefs.go:272-283`. |
| CapBroker is design-only | The approval-console first slice shipped; only the broker *mechanism* is unbuilt. |
| Discover's empty "set a registry" screen | Already closed by the registry-free Library segment. |
| Broadcast surfaces don't name their semantics | Both do (`HomeCommandCenter.swift:163`, `CommandCenterDialog.swift:206`). Survives only as a LOW naming collision. |
| Git history needs a purge before going public | **Verified clean.** No remote exists (never pushed), `.env` never committed, the only key-shaped strings in 1215 commits are fake fixtures at `secrets_test.go:16`. |

---

## 2. THE DEVELOPED ROADMAP

**Sequencing principle: you cannot ship a security product whose central safety claim is false, and you cannot fix the claim by editing prose while the hole stays open.** Code first (R1), then the claims that describe it (R2), then scope truth (R3), then the release.

### R1 — Close the floor · **M** · *blocks everything*
One `agentSelfGate` in `cobracmd.go` mirroring `pluginFleetGate` (`plugin.go:92-109`) over `exec, policy, prefs, persona, approve-tool, approvals, env, add, check, run, deploy`. Plus: `exec` → `pluginExecutionVerbs`; hard lifts require `src == "global"` (`policy.go:266`); classify floor/elevated before the session-allow check (`chatperm.go:247`); suppress the Always menu on floor cards; token-boundary `sessionAllowMatch`.
**Why now:** C1+C2+C3 are one defect — the floor doesn't constrain the party it names. Honest by the same best-effort standard already documented for plugins.
**Unblocks:** every claim in R2; CapBroker's premise (and makes deferring it safe).

### R2 — Honest claims · **S** · *blocks the tag*
`README.md:349`, `CLAUDE.md:532-535`, `HelpView.swift:153` rewritten to name all five lift paths. Stale comments at `policy.go:260` and `chatperm.go:260-262`. `docs/cap-broker-design.md` addendum. README measurement table re-trialed at n≥6 or the regenerate claim deleted (M1). CLAUDE.md counts corrected to 134/38.3k/128.
**Why now:** this is the exact honest-claims violation the committee process exists to catch, on the eve of a public release. **Unblocks:** tagging at all.

### R3 — Roadmap truth + v1.0 scope cut · **S**
Mark done: merge-conflict UI (`cbbc9fc`), custom alert rules (`2415f12`), customizable surfaces + custom commands (superseded), unbounded-render (dedupe the `now`/`done` pair). Move 10 of 15 v1.0-milestone phases to a new "v1.1" milestone. v1.0 milestone = R1–R8 only.
**Why now:** the project's own `roadmap current` health check flags this class elsewhere; a milestone with 15 open phases cannot gate a release. **Unblocks:** a v1.0 that can be declared finished.

### R4 — Gate + test the safety rungs · **M**
Socket decisions get a per-gate nonce (H1). Support-dir `.env` content-pinned or explicitly documented as trusted-by-design (H2). Behavioral tests for `autoApproveDefault` + power mode pinning the `b6da47b` regression (H4). The disclosed-mode + project-`unsafe_allow` combo test (C2). `secrets.Enabled()` defaults enabled on unparseable values.
**Why now:** R1 closes the CLI doors; these are the remaining same-UID channels. **Unblocks:** the "no dead ends" positioning being *true* before it's marketed.

### R5 — Persistent-execution disclosure · **S**
`commandem add` prints the manifest's `check/run/deploy/links` command fields and confirms; README states plainly that registering a repo grants recurring scheduled execution (H3).
**Why now:** disclosure is the recorded invariant that replaced immutability; this seam has none.

### R6 — Release-surface honesty · **M**
CHANGELOG catch-up across 50 commits + `polaris`→`commandem` rename in Unreleased (H6). `ConflictResolveSheet`: exit 2 = skip-gate, surface the abort failure, add the snapshot case (H5). Gemini `capText` one-liner (M4). `/api/chat` mode allowlist (M2). Transcript endpoint redaction (LOW).
**Why now:** "What's new" is the release's only in-app discovery surface and currently describes none of the release.

### R7 — Cross-boundary lockstep · **S**
Floor entries, chat modes, and autonomy tiers into `contract/vocab.json` with Go + Swift assertions (H7).
**Why now:** cheap, and the 27-entry hand-mirror is one floor edit from a silently wrong safety UI.

### R8 — Release keystrokes · **S**
Rotate `GOOGLE_AI_STUDIO_API_KEY`. Scrub or untrack `deploy/registry/AWS.md`; untrack `.claude/settings.json`. README screenshot accuracy pass + resolve the `docs/demo.gif` TODO at `README.md:13`. Create the remote, push, tag `v1.0.0`.
**Note:** no history rewrite — history is verified clean, so this is a plain first push of 1215 commits.

**Total: 3 S-blockers, 3 M, 2 S-followers. Nothing L on the critical path.**

### CUT or DEFER PAST v1.0 — with reasons

| Item | Size | Decision | Why |
|---|---|---|---|
| RoadmapView / SplitDiffView / SidebarFileBrowser restructures | L | **CUT** | Mechanism measurably refuted. Churns working code chasing a hang that doesn't reproduce. |
| Minor-edit parity (#88) | L | **DEFER v1.1** | Fails the power-user test outright — quick-open, buffer tabs, and find/replace are what VS Code is for. This is the IDE-trajectory drift the thesis audit names, and each phase's non-goals become the next phase's scope. |
| Cross-file replace + full keyboard rebind (#89) | L | **DEFER v1.1** | Same trajectory. Keyboard rebind is real customization value, but not a launch gate. |
| Release-ops UI (#90) | M | **DEFER v1.1** | Push and tag work today via CLI; this is a UI affordance for something already possible. |
| Unified notification center (#84) | L | **DEFER v1.1** | Genuine value, but it touches every attention surface — the wrong refactor to land in the two weeks before a tag. |
| No-dead-ends denial rows (#85) | M | **SPLIT** | Keep the *positioning* (true once R1+R4 land — put it in the README). Defer the *rows*, which depend on #84. |
| CapBroker (#82) | L | **DEFER v1.1 — headline** | R1 buys ~90% of its protection for ~10% of its cost. Its design doc's premise is currently invalid (M8); rebuilding the exec path on a stale premise right before a tag is the wrong order. Fix the premise in R2, then build it properly. |
| Skills registry + measure (#80/#51 remainder) | M | **FREEZE** | Zero community to distribute to. Same reasoning as the recipe/plugin marketplace. |
| Recipe/plugin marketplace hosting | M | **FREEZE** | 2,716 LOC of OAuth/moderation/deploy against zero submissions; canonical hosting is still an unresolved ops decision. Revisit at first external contributor. |
| ExecutionSurface (#47) | L | **DEFER v1.1 — headline** | It *is* the centerpiece moat and it *is* still zero code (only a prose comment at `internal/fleet/fleet.go:5`). But shipping a false safety claim in order to build a moat feature is exactly backwards. Make it the v1.1 story. |
| Theme engine VS Code import (#54), activity bar (#55) | M | **DEFER** | Polish. |
| Gemini live turn (#34) | S | **DECIDE NOW** | Either spend the billing top-up and confirm the mapping in ten minutes, or footnote `README.md:9` that gemini's result mapping is unverified. Do not ship the implied parity silently. |

**The one uncomfortable call, stated plainly:** the thesis audit is right that the two doctrine-named moat builds are the two not built, and that chat-adjacent Swift outweighs `internal/memory` ~6.8×. That imbalance is real and should drive v1.1. It should **not** drive v1.0 — the correct response to "we built the wrong things" is not to build the right things *now*, on top of a floor that doesn't hold and docs that misdescribe it.

---

## 3. RELEASE GATES

Objective, checkable. **All must pass before `git tag v1.0.0`.**

### Security
- [ ] `COMMANDEM_AGENT_RUN=1 commandem exec <p> "echo X"` → refused, non-zero exit
- [ ] Same for `policy floor-mode`, `policy disable-floor`, `prefs autonomy full`, `prefs power_mode true`, `persona apply`, `approve-tool`, `env --allow`, `add`
- [ ] `COMMANDEM_PLUGIN=1 commandem exec …` → refused
- [ ] Global `floor_mode = "disclosed"` + project `unsafe_allow = ["ssh"]` → `policy test "ssh …"` still **DENY** (test-pinned)
- [ ] The "Always allow" menu is absent on any card where `pc.floor || pc.elevated` (test-pinned)
- [ ] `sessionAllowMatch` rejects `npm` matching `npm publish` (test-pinned)
- [ ] Socket decisions require a per-gate nonce
- [ ] `secrets.Enabled()` returns true for `off`/`no`/garbage
- [ ] `/api/chat` rejects a mode outside `default|acceptEdits|plan`
- [ ] Fresh secret scan of tree **and** all 1215 commits — clean (re-run after key rotation)

### Docs
- [ ] `grep -ri "non-overridable" README.md CLAUDE.md menubar/` returns nothing describing the floor
- [ ] README's safety section names all five lift paths; `grep -ic policy README.md` > 0
- [ ] `policy.go:260` and `chatperm.go:260-262` comments match behavior
- [ ] CHANGELOG covers HEAD; zero `polaris <verb>` strings
- [ ] CLAUDE.md file/LOC/test/verb counts match `find | wc` and `commandem --help | wc -l`
- [ ] README measurement table regenerates byte-identical from `commandem measure --history --md`, **or** the regenerate comment and the table are removed
- [ ] `docs/cap-broker-design.md` carries the `floor_mode` addendum
- [ ] `docs/unbounded-render-audit.md` and `docs/customizability-audit.md` marked closed or corrected
- [ ] Every README screenshot matches the shipped app; `README.md:13` demo TODO resolved

### Tests
- [ ] `go test ./...` green, including `test/e2e`
- [ ] `swift test` green
- [ ] New e2e cases: agent-gate refusals, `policy floor-mode`, `group create --filter`
- [ ] Behavioral tests exist for `autoApproveDefault` and power mode, pinning the `b6da47b` mass-denial regression
- [ ] `ConflictResolveSheet` has a `Snapshot.renderAll` case (project doctrine: a new view gets one)
- [ ] `contract/vocab.json` asserts floor entries, chat modes, autonomy tiers from both sides

### Perf
- [ ] `make snapshots` and `make live-snapshots` run clean and are eyeballed
- [ ] No `RenderWatch` STORM or HANG in a 10-minute live session; `render_storms.log` empty
- [ ] Gemini `tool_result` capped via `capText`
- [ ] `CommandemSearch` parse loop off the main actor, with a match cap
- [ ] **Explicitly not a gate:** RoadmapView / SplitDiffView / SidebarFileBrowser restructures (refuted by measurement)

### Release ops
- [ ] `LICENSE` present, matches the README's license claim *(already done)*
- [ ] `GOOGLE_AI_STUDIO_API_KEY` rotated
- [ ] `deploy/registry/AWS.md` scrubbed of account IDs and topology, or untracked
- [ ] `.claude/settings.json` untracked
- [ ] Gemini parity either verified live or footnoted
- [ ] Remote created, 1215 commits pushed, `v1.0.0` tagged, `commandem version` reports it on a clean checkout

---

**Bottom line:** the last committee audit found one self-escalation. This one found three, plus the three surfaces that promise none exist. That is not a reason to delay indefinitely — R1 through R3 are S/M and close the story. The genuinely encouraging results are that the repo's history is clean (no purge, no filter-branch), the largest queued perf effort is provably unnecessary, and the moat work you're deferring is deferred to a v1.1 that will then be able to make its claims honestly.