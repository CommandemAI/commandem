# Claude Code marketplace plugins: source deep-dive and mapping to Commandem

Owner request 2026-10-14: "check out those plugins for any implementation or
features that would be useful." This follows on
`docs/plans/2026-10-14-plugin-demand.md` (install-count demand research,
already landed as roadmap Missions 806-838) — that pass never opened a
plugin's actual source. This pass does: 14 repos cloned read-only to
`/tmp/ccplugins/`, every target plugin's files read end to end.

Scope: the 13 plugins the owner named as NOT plain MCP-server wrappers
(`frontend-design`, `superpowers`, `code-review`, `skill-creator`,
`code-simplifier`, `claude-md-management`, `feature-dev`,
`security-guidance`, `ralph-loop`/`ralph-wiggum`, `commit-commands`,
`pr-review-toolkit`, `claude-code-setup`, `typescript-lsp`), plus
`superpowers` (not in the top-20 install list but explicitly named).
Excluded by the owner's own filter (plain MCP wrappers already covered by
existing roadmap Missions 834/835/836 — MCP catalog expansion, `mcp search`,
`mcp add --bundle`): `context7`, `playwright`, `github`, `vercel`, `figma`,
`supabase`, `chrome-devtools-mcp`.

## Where the source actually lives

The install-count table's "Anthropic" plugins are NOT in `anthropics/claude-code`
(that repo's `plugins/` dir is a smaller, duplicate "demo marketplace" subset
under Anthropic's **Commercial Terms of Service, all rights reserved** — do
NOT adapt text from it). The real, versioned, **Apache-2.0** home is
`anthropics/claude-plugins-official` (auto-added to Claude Code on first
interactive run; `/plugin install <name>@claude-plugins-official`). All 13
named plugins live there. `superpowers` is `obra/superpowers` (**MIT**,
Jesse Vincent, 2025) — a separate, much larger (sophisticated), community
project, not Anthropic's.

| Plugin | Repo | License | Author |
|---|---|---|---|
| frontend-design | claude-plugins-official | Apache-2.0 | Anthropic |
| code-review | claude-plugins-official | Apache-2.0 | Anthropic (Boris Cherny) |
| skill-creator | claude-plugins-official | Apache-2.0 | Anthropic |
| code-simplifier | claude-plugins-official | Apache-2.0 | Anthropic |
| claude-md-management | claude-plugins-official | Apache-2.0 | Anthropic |
| feature-dev | claude-plugins-official | Apache-2.0 | Anthropic (Siddharth Bidasaria) |
| security-guidance | claude-plugins-official | Apache-2.0 | David Dworken (Anthropic), v2.0.13 |
| ralph-loop | claude-plugins-official | Apache-2.0 | Anthropic (Daisy Hollman) |
| commit-commands | claude-plugins-official | Apache-2.0 | Anthropic |
| pr-review-toolkit | claude-plugins-official | Apache-2.0 | Anthropic |
| claude-code-setup | claude-plugins-official | Apache-2.0 | Anthropic |
| typescript-lsp | claude-plugins-official | (README+LICENSE only; effectively empty) | Anthropic |
| superpowers | obra/superpowers | MIT | Jesse Vincent |

Apache-2.0 and MIT both permit adapting text/code into Commandem (a
proprietary, currently-private repo) with attribution; neither is viral.
Nothing here needs a license carve-out beyond a credit line in whatever
builtin skill/recipe text is adapted verbatim.

---

## Per-plugin findings

### frontend-design (1.29M installs — #1 in the entire marketplace)
**Contents:** one skill, `skills/frontend-design/SKILL.md` (72 lines). No
scripts, no agents, no hooks — pure prompt engineering.
**Technique:** names the five AI-design "tells" by hex code and pattern
(warm-cream #F4F1EA + terracotta #D97757 — literally Anthropic's own
Claude-orange accent, called out as self-incriminating; the SaaS-card kit;
tracked-out ALL-CAPS eyebrows; the em-dash label pattern) and instructs a
two-pass workflow: brainstorm a compact token system (4-6 named hex colors,
type roles, ASCII-wireframe layout concept), review that plan against the
brief for genericness, THEN write code. Also a content-writing section
(active voice, name things by what users understand, errors in the
interface's own voice).
**Why people install it:** every "build me a landing page" prompt produces
visibly templated AI slop by default; this is the single highest-leverage,
zero-setup fix Anthropic ships, which is exactly why it is the #1 plugin by
a wide margin (1.29M vs #2's 1.15M).
**License:** Apache-2.0.

### superpowers (not in top-20 by install count, but the #2 COMMUNITY plugin
overall at 1.15M — cited by the owner explicitly)
**Contents:** 15 skills (`skills/*/SKILL.md`, 3,828 lines total): a
gatekeeper skill (`using-superpowers`) that force-invokes the right skill
BEFORE any response; process skills (`brainstorming`, `systematic-debugging`
— 283 lines, four-phase "root cause before fix, no exceptions" with a
backward-data-flow-tracing technique; `writing-plans`, `executing-plans`,
`test-driven-development`, `verification-before-completion`); workflow
skills (`using-git-worktrees`, `finishing-a-development-branch`,
`dispatching-parallel-agents`, `subagent-driven-development` — 568 lines,
spawns a fresh implementer subagent per plan task with a two-stage review
gate: spec-compliance first, code-quality second); meta skills
(`writing-skills`, `diagnosing-superpowers`). Also ships parallel plugin
manifests for 9 OTHER agent CLIs (`.codex-plugin/`, `.cursor-plugin/`,
`.antigravity-plugin/`, `.devin-plugin/`, `.hermes-plugin/`, `.kimi-plugin/`,
`.muse-plugin/`, `.opencode/`, `.pi/`), each with a per-CLI "tools reference"
(`references/codex-tools.md`, `references/gemini-tools.md`, ...) that
documents that CLI's specific multi-agent API quirks.
**Technique (the genuinely new thing, not in any Anthropic plugin):**
`using-superpowers/SKILL.md` is a **forcing function**, not a suggestion —
"IF A SKILL APPLIES... YOU DO NOT HAVE A CHOICE" plus a table of exact
rationalization phrases to refuse ("This is just a simple question" → "check
for skills"). And the per-agent tools reference for Codex
(`references/codex-tools.md`) documents real, hard-won operational facts:
Codex's `wait_agent` is an event subscription not a poll (sampled sessions
showed ~2/3 of all waits were useless short polls), model+reasoning_effort
must be set TOGETHER on every spawn (setting model alone silently resets
effort to that model's default), and V2 has no `close_agent` (unclosed
children cost nothing, evicted automatically) — none of which a model would
know without the CLI's own docs.
**Why people install it:** turns "sometimes good, sometimes sloppy" agent
coding into a disciplined, repeatable methodology (TDD, root-cause
debugging, reviewed subagent dispatch) that survives model/CLI swaps because
the skills are agent-agnostic by design.
**License:** MIT.

### code-review (492K installs — #3)
**Contents:** one slash command, `commands/code-review.md` (93 lines). No
agents/hooks dir — the "specialized agents" in its own description are
all dispatched INLINE as `Task` calls from the command prose, not shipped as
separate `.md` agent files.
**Technique:** an 8-step pipeline: (1) a cheap Haiku agent gates eligibility
(closed/draft/trivial/already-reviewed); (2) a Haiku agent locates relevant
CLAUDE.md files (paths only, not contents — keeps the fan-out cheap); (3) a
Haiku agent summarizes the PR; (4) **5 parallel Sonnet agents**, each a
DIFFERENT review lens (CLAUDE.md compliance, shallow bug scan, git-blame
history, prior-PR-comment recall, inline code-comment compliance); (5) for
EVERY issue found, a separate Haiku agent scores 0/25/50/75/100 confidence
against an explicit rubric (with concrete false-positive examples: "a linter
would catch this," "pre-existing issue," "silenced by a lint-ignore
comment"); (6) **filter out anything under 80**; (7) re-check eligibility
(race-safety — a close/merge could have happened during the review); (8)
post via `gh`, in a fixed format with exact permalinks (full 40-char SHA
required, not `$(git rev-parse HEAD)`, because the comment is rendered as
static markdown).
**Why people install it:** cuts AI-review's biggest adoption blocker — noisy
false positives — via a second-pass confidence filter, not better prose.
**License:** Apache-2.0 (Boris Cherny).

### skill-creator (440K installs — #5)
**Contents:** one skill (`skills/skill-creator/SKILL.md`, 486 lines), 3
sub-agent prompts (`agents/analyzer.md`, `comparator.md`, `grader.md`), 7
Python scripts (`scripts/run_loop.py`, `run_eval.py`, `aggregate_benchmark.py`,
`generate_report.py`, `improve_description.py`, `package_skill.py`,
`quick_validate.py`), an HTML eval-viewer (`eval-viewer/generate_review.py`
+ `viewer.html`), and `references/schemas.md`.
**Technique — two genuinely distinct halves:**
1. **Quality-improvement loop** (parallels Commandem's `measure`): for every
   test prompt, spawn a with-skill AND a without-skill (or old-version)
   subagent IN THE SAME TURN, grade each against hand-written assertions via
   a dedicated grader subagent, aggregate into `benchmark.json`
   (pass_rate/time/tokens, mean±stddev + delta), launch a browser-based
   side-by-side viewer for human qualitative feedback, then iterate.
2. **Description trigger-accuracy optimizer** (NOT something Commandem has
   at all): generate 20 adversarial trigger queries (8-10 should-trigger,
   8-10 should-NOT-trigger — explicitly warned against "obviously
   irrelevant" negatives, which test nothing), 60/40 train/test split,
   `scripts/run_loop.py --model <id> --max-iterations 5` runs each
   description variant 3x per query for a reliable trigger rate, proposes a
   revised description from what failed, selects `best_description` by TEST
   score (not train, to avoid overfitting). This optimizes whether Claude's
   OWN routing layer decides to invoke the skill at all — a completely
   different failure mode from "the skill's content is wrong."
**Why people install it:** the #2 problem after "my skill doesn't work" is
"my skill never triggers," and this is the only tool that treats triggering
as an empirically optimizable, measurable thing rather than wordsmithing.
**License:** Apache-2.0.

### code-simplifier (383K installs — #6) / also shipped identically inside
**pr-review-toolkit** (`agents/code-simplifier.md`, byte-for-byte same prompt)
**Contents:** one subagent definition (52 lines), `model: opus`.
**Technique:** a single, tightly-scoped prompt: preserve functionality
exactly, apply CLAUDE.md's project-specific style rules (explicit over
arrow functions, no nested ternaries — switch/if-else instead, explicit
return types), scope to RECENTLY MODIFIED code only unless told otherwise,
and an explicit "avoid over-simplification" counter-list (don't combine too
many concerns, don't prioritize fewer lines over readability). No scripts,
no measurement, no A/B — it's a well-tuned prompt and nothing else.
**Why people install it:** reported 20-30% token-usage reduction and
"dramatically clearer code" from running it automatically after every edit.
**License:** Apache-2.0.

### claude-md-management (322K installs — #9)
**Contents:** one skill (`skills/claude-md-improver/SKILL.md`, 180 lines +
3 reference docs: `quality-criteria.md`, `templates.md`,
`update-guidelines.md`) and one slash command
(`commands/revise-claude-md.md`, 55 lines).
**Technique — two complementary halves:**
1. `claude-md-improver` SKILL: discovers every CLAUDE.md in the repo
   (root, `.claude.local.md`, `~/.claude/CLAUDE.md`, per-package in
   monorepos), scores EACH against a published rubric (commands/workflows,
   architecture clarity, non-obvious patterns, conciseness, currency,
   actionability — weighted, A-F lettered 0-100), prints a full quality
   report with per-file scores and specific issues/recommended-additions
   BEFORE touching anything, then only edits after explicit user approval,
   showing a diff with a one-line "why" per hunk.
2. `/revise-claude-md` COMMAND: a session-end reflection ("what context was
   missing that would have helped?"), proposing terse one-line diffs,
   decides team-shared (`CLAUDE.md`) vs personal (`.claude.local.md`), shown
   as a diff, applied only on approval.
**Why people install it:** CLAUDE.md quality decays silently — nobody
re-reads their own project instructions — and this is the only tool that
actually SCORES it against a rubric instead of eyeballing it.
**License:** Apache-2.0.

### feature-dev (278K installs — #11)
**Contents:** one slash command (`commands/feature-dev.md`, 126 lines), 3
subagents (`agents/code-explorer.md`, `code-architect.md` — 35 lines, read
above in full — `code-reviewer.md`).
**Technique:** a fixed 7-phase pipeline (discovery → 2-3 PARALLEL
code-explorer agents each targeting a different codebase angle → **mandatory
clarifying-questions gate the prose calls out as "DO NOT SKIP"** → 2-3
PARALLEL code-architect agents each with a DIFFERENT bias (minimal-diff /
clean-architecture / pragmatic-balance), the orchestrator picks a
recommendation but the USER confirms → implementation gated on **explicit
user approval, never auto-started** → 3 PARALLEL code-reviewer agents (DRY,
bugs, conventions) → summary). The architecture is "generate N independently
biased options in parallel, let a human pick," applied twice (exploration
and architecture) before a line of code is written.
**Why people install it:** turns "implement feature X" from one undisciplined
agent run into a structured, checkpointed, multi-perspective pipeline with
two mandatory human decision gates.
**License:** Apache-2.0.

### security-guidance (273K installs — #12)
**Contents:** the most complex plugin reviewed — a `hooks/` Python package
(`security_reminder_hook.py` is 2,560 lines alone; `patterns.py`, `llm.py`,
`gitutil.py`, `diffstate.py`, `session_state.py`, `reporesolve.py`,
`review_api.py`, `extensibility.py`), full pytest suite (9 test files), and
`hooks/hooks.json` wiring SessionStart/UserPromptSubmit/PostToolUse/Stop.
**Technique — two layers, cleanly separated:**
1. **Pattern layer** (`patterns.py`, pure data + one pure helper, zero I/O —
   deliberately kept importable/testable in isolation): 25 regex/substring
   rules with a FROZEN `RuleId` IntEnum (append-only, a module-load-time
   `assert` catches a rule added without an ID), each gated by `path_filter`
   so e.g. `eval_injection` never fires on `.md` docs and
   `react_dangerously_set_html` only fires on JS/TS files. Covers GitHub
   Actions script-injection (with the FULL list of untrusted
   `github.event.*` context paths), Node `child_process.exec`, `eval()`,
   `new Function()`, 5 separate XSS sinks (`innerHTML`/`outerHTML`/
   `insertAdjacentHTML`/`dangerouslySetInnerHTML`/`document.write`), Python
   `pickle`/`marshal`/`shelve`/`cPickle`/`dill`/`joblib`/`pandas.read_pickle`/
   `torch.load` unsafe deserialization, `os.system`/`subprocess(shell=True)`,
   Go `exec.Command("sh"/"bash", ...)`, YAML unsafe load, AES-ECB, disabled
   TLS verification, missing Subresource Integrity on remote `<script>` tags.
   Fires inline on every Edit/Write/MultiEdit/NotebookEdit via
   `additionalContext` — no LLM call, near-zero latency.
2. **LLM-review layer** (Stop hook): captures a `git stash create` baseline
   SHA on every UserPromptSubmit, diffs against it at Stop, runs TWO Haiku
   analyzes (concrete vulnerability scan + "areas of concern" category
   scan) on ONLY the session's own changes, exits 2 to force Claude to
   address findings before actually stopping (capped at 3 fires per turn).
   Also hooks `git commit`/`git push`/Graphite's `gt create`/`gt modify`/
   `gt submit` specifically, races an "agentic" (tool-using) reviewer
   against a delayed single-shot fallback, and rate-limits LLM calls per
   rolling hour (not per-session-lifetime — the comment explains WHY: a
   lifetime cap silently starved long-lived sessions of all later coverage).
**Why people install it:** it is the only plugin that treats "the agent
itself might write an injectable/insecure pattern" as a first-class
real-time concern, distinct from dependency CVEs or tool-execution
permissions.
**License:** Apache-2.0.

### ralph-loop / ralph-wiggum (207K installs as "ralph-loop"; shipped under
the name `ralph-wiggum` in the newer `anthropics/claude-code` demo repo —
same plugin, renamed)
**Contents:** `commands/ralph-loop.md` (18 lines), `hooks/stop-hook.sh` (191
lines bash), `scripts/setup-ralph-loop.sh`, `hooks/hooks.json` (just a Stop
hook).
**Technique:** `/ralph-loop "<prompt>" [--max-iterations N]
[--completion-promise TEXT]` writes `.claude/ralph-loop.local.md` (YAML
frontmatter: iteration/max_iterations/completion_promise/session_id, body =
the original prompt verbatim). The Stop hook fires on EVERY session stop,
checks the state file, and if not done, re-reads the SAME prompt and returns
`{"decision":"block","reason":<same prompt>}` — Claude Code feeds that
straight back in as the next turn's message, so the model sees its OWN prior
work (files + git history) and iterates. Completion is ONLY an exact string
match inside a `<promise>...</promise>` tag in the last assistant text block
— the command prose is explicit that the model must NEVER emit the promise
dishonestly to escape. Session isolation (a second concurrent session in the
same repo must not block on another session's loop) is handled by comparing
`session_id` in the state file against the hook's own.
**Why people install it:** the simplest possible "keep working until done"
primitive — one file, one promise string, no other machinery.
**License:** Apache-2.0.

### commit-commands (185K installs — #17)
**Contents:** 3 slash commands: `commit.md` (17 lines — stage+commit in one
message, no other tool calls), `commit-push-pr.md` (20 lines — branch-if-
main, commit, push, `gh pr create`, ALL IN ONE MESSAGE with explicit "do not
send any other text" discipline), `clean_gone.md` (prune branches whose
remote tracking ref is gone).
**Technique:** nothing beyond prompt discipline — each command's frontmatter
`allowed-tools` is scoped to EXACTLY the Bash subcommands it needs (`git
add:*`, `git commit:*`, `git push:*`, `gh pr create:*` — never a bare
`Bash(*)`), and the prose explicitly forbids extra tool calls or chat output,
making the command deterministic and fast.
**Why people install it:** turns a 3-step manual git+gh ritual into one slash
command, with the LEAST possible agent latitude (narrow allowed-tools, no
confirmation, no extra text) — optimized for speed over safety.
**License:** Apache-2.0.

### pr-review-toolkit (126K installs — #19)
**Contents:** `commands/review-pr.md` (190 lines) + 6 subagents
(`code-reviewer.md`, `code-simplifier.md` [identical to the standalone
plugin], `comment-analyzer.md`, `pr-test-analyzer.md`,
`silent-failure-hunter.md` — 131 lines, read above in full —
`type-design-analyzer.md`).
**Technique:** `/review-pr [aspect...]` maps aspect keywords
(comments/tests/errors/types/code/simplify/all) to a SUBSET of the 6 agents,
runs them sequentially (readable, interactive) or in parallel (on request),
then aggregates into Critical/Important/Suggestions/Strengths with an
explicit recommended-action ordering. `silent-failure-hunter` specifically
is a genuinely distinct REVIEW LENS none of Commandem's review surfaces
name explicitly: empty catch blocks (CRITICAL, zero tolerance), overly-broad
exception catching that could mask unrelated errors, fallback-to-mock in
production code, optional-chaining (`?.`) used to silently skip a failable
operation, and a structured per-finding output (location/severity/hidden-
errors-list/user-impact/recommendation/corrected-example).
**Why people install it:** a-la-carte, named review LENSES (not one
monolithic "review this") that a team can target precisely (`tests errors`
before merge, `simplify` after).
**License:** Apache-2.0.

### claude-code-setup (225K installs — #14)
**Contents:** one read-only skill,
`skills/claude-automation-recommender/SKILL.md` (213 lines) + 5 reference
docs (`hooks-patterns.md`, `mcp-servers.md`, `plugins-reference.md`,
`skills-reference.md`, `subagent-templates.md`).
**Technique:** reads `package.json`/`pyproject.toml`/`Cargo.toml`/`go.mod`,
greps for known frameworks/libraries/CI/issue-tracker signals, maps each
signal to a lookup table (e.g. "uses Supabase" → recommend Supabase MCP;
"Prettier configured" → recommend a PostToolUse format hook; "large
codebase >500 files" → recommend a code-reviewer subagent), and EXPLICITLY
caps output at 1-2 recommendations per category unless asked for more (to
avoid overwhelming a new user). Strictly read-only — never writes a file;
the user or a follow-up Claude turn implements what's suggested.
**Why people install it:** answers "how should I set up Claude Code for
THIS repo" without the user having to already know the automation surface
exists.
**License:** Apache-2.0.

### typescript-lsp (233K installs — #13, listed for completeness)
**Contents:** `README.md` + `LICENSE` ONLY. No `plugin.json`, no `.mcp.json`,
no scripts. Confirmed by two live GitHub issues against the real marketplace
(#15235, #15544): the shipped plugin is "incomplete... missing plugin.json,"
installs and shows enabled but "provides zero functionality." It is, at
present, non-functional placeholder content whose high install count almost
certainly reflects users expecting LSP-grade TypeScript tooling and getting
nothing. **Confirms the owner's own exclusion filter was right to treat the
LSP-family plugins as thin/non-functional** — there is no real technique
here to learn from; the only lesson is Anthropic's own incompleteness.
**License:** n/a (no claims to make).

---

## Mapping to Commandem

| Plugin technique | Commandem today | Gap / opportunity | Don't copy because |
|---|---|---|---|
| frontend-design's design-tells prose skill | `analyze --against <design>`, `design` intake (Figma MCP, mockup versioning) — verifies/sources design, doesn't guide greenfield aesthetic choices | Import as a candidate builtin skill, auto-suggested for detected frontend stacks, and **measure** whether it actually helps (own doctrine: directive/recipe prose was found INERT at both frontier and floor ends in Commandem's own corpus) | — |
| code-review's 5-lens + 0-100 confidence filter | `audit --judges` (multi-MODEL committee voting), `review --structured` | No SECOND-PASS confidence score per finding to cut false positives; no fixed orthogonal-lens decomposition | Copying code-review's exact agent-dispatch verbatim duplicates claude itself (power-user test fails) — the reusable idea is the confidence-filter MECHANISM, applied to Commandem's own judges |
| skill-creator's with/without A/B + benchmark.json + viewer | `commandem measure` (with/without A/B, deterministic checkers, `measurements.jsonl`, `--history --md`) — **already structurally ahead** (no LLM-judge-of-LLM-judge) | Skill-creator's SECOND half — description trigger-accuracy optimization (does the skill even get INVOKED) — has no Commandem analog at all | Don't port the HTML eval-viewer or the qualitative human-review loop; Commandem's deterministic-checker doctrine is stricter and should stay |
| code-simplifier's tuned prompt | — (no Commandem equivalent subagent) | Low priority: "can plain claude do this" = yes, trivially, by installing the plugin. Fails the power-user test as a BUILD item | Reimplementing an Anthropic-maintained prompt is pure duplication; route to it, don't rebuild it |
| claude-md-management's A-F quality rubric | `commandem brief` (writes a managed directives block), `health`'s `claudemd_brief` check (verifies the MANAGED block is current) | Nothing grades the REST of a CLAUDE.md (stale commands, outdated architecture) — brief writes, never audits content quality | — |
| feature-dev's parallel-biased-options-then-human-picks pattern | `orchestrate`/`conduct` (parallel fan-out, worktree-isolated), `ask`/`approve` (plan-then-approve) | Pattern already present at the FLEET level (orchestrate); less urgent to re-add inside a single-project command | Reimplementing feature-dev's exact 7-phase command duplicates claude's own `/feature-dev` slash command 1:1 — fails the power-user test |
| security-guidance's content-pattern regex layer + git-diff LLM review | `vulns` (declared DEPENDENCY CVEs via OSV-Scanner), `policy`/denylist floor (TOOL EXECUTION permissions) — neither covers CODE CONTENT being written | No signal at all today for "the agent just wrote `eval()`/`pickle.loads()`/`shell=True`" in real time | Don't port the LLM-review Stop-hook half verbatim (that's claude-specific hook plumbing); the regex PATTERN LIST + rule-ID mask is the portable, measurable part |
| ralph-loop's promise-tag loop | `autopilot` (sentinel, `--verify`, `--worktree`, turn/budget caps, `commandem kill`) — **already strictly safer** (ralph-loop has no budget cap, no worktree isolation by default, exact-string-match-only completion) | None — autopilot supersedes it | Would be a regression: adopting ralph-loop's looser model (no caps) contradicts "guardrails before autonomy" |
| commit-commands' commit→push→PR chain | `commit` (draft+confirm), `pr` (gh dispatch surface) — exist as SEPARATE verbs, no one-shot chain | A `commit --push --pr` convenience composing existing primitives, WITH confirmation (the plugin skips it) | Copying the plugin's "no confirmation, no other tool calls" discipline verbatim would violate Commandem's own confirm-once doctrine for outward-facing git ops |
| pr-review-toolkit's silent-failure-hunter lens | `review`/`audit` findings are general-purpose, no NAMED error-handling lens | A dedicated "silent failures" review aspect (empty catches, broad excepts, mock fallbacks in prod) is new and well-scoped | — |
| claude-automation-recommender's signal→automation lookup | `health` (engineering hygiene, not automation fit), `onboard` (directive MODULES, not MCP/skill/hook fit) | No "what skill/MCP/hook would help THIS repo" recommender at all — and Commandem's fleet memory makes this STRICTLY better than the plugin's static lookup table (recommend what MEASURABLY helped similar repos in the user's own fleet) | Porting the plugin's static lookup table verbatim is the "can plain claude do this" failure case; the fleet-memory-backed version passes |
| superpowers' forcing-function skill-invocation discipline | `skills` (list/observe/distribute), `brief` (standing directives) | A `using-superpowers`-style "you MUST invoke a relevant skill" forcing clause could be folded into the brief-written managed block, fleet-wide | Superpowers itself (skills content: TDD, debugging, worktrees) largely DUPLICATES what Commandem's own `health`/`workbench`/doctrine already enforce structurally (not as prose) — Commandem's workbench's `DecideLand`/`DecideRemove` pure+tested safety already beats superpowers' manual git-worktree-detection prose |
| superpowers' per-agent-CLI tools reference (`codex-tools.md` etc.) | `internal/agentcli`, `internal/agents` adapters already encode CLI-specific behavior in CODE | The CONTENT (Codex's wait_agent-is-a-subscription-not-a-poll fact, model+effort must be set together) is a useful fleet-wide KNOWLEDGE ARTIFACT — candidate for `commandem memory`/a seeded lesson, not new code | Don't port it as a skill; it's operational trivia about OTHER vendors' CLIs, better captured as a memory lesson than a shipped skill |
| skill-creator's description optimizer, cross-agent | — | Generalizing it to test triggering across claude/codex/gemini (not just claude) is novel and fits Commandem's cross-agent thesis | — |
| typescript-lsp | — | Nothing to adopt; confirmed non-functional in the wild | — |

---

## Proposed Missions

### Fleet-wide code-content security pattern scan, measured for precision
- status: next
- estimate: M
- why: `security-guidance` is the #12 marketplace plugin (273K installs,
  `anthropics/claude-plugins-official/plugins/security-guidance/hooks/
  patterns.py`) and its PostToolUse layer is a genuinely distinct signal from
  anything Commandem ships: `vulns` (`cmd/commandem/vulns.go`) scans DECLARED
  DEPENDENCIES for known CVEs via OSV-Scanner; `policy`/the RiskyToolDenylist
  floor govern TOOL EXECUTION (what commands an agent may RUN), never CODE
  CONTENT (what an agent just WROTE into a file — `eval()`, `pickle.loads()`,
  `subprocess(..., shell=True)`, `dangerouslySetInnerHTML`,
  `InsecureSkipVerify: true`). Today nothing in Commandem would notice an
  agent writing any of these across 40+ registered projects and 3 agent
  CLIs. `patterns.py`'s 25-rule, path-filtered, frozen-RuleId-enum design
  (read in full) is small, pure, dependency-free, and directly portable.
- scope: `internal/contentscan` (new, mirrors the pure-data-plus-one-helper
  shape of `patterns.py`, ported/adapted under Apache-2.0 attribution):
  the same rule categories (JS/TS XSS sinks, Python unsafe deserialization,
  Go shell-exec injection, disabled TLS verification, YAML unsafe load,
  AES-ECB, GH Actions script injection) as pure Go regex/path-filter data +
  one `Check(path, content) []Finding` function, unit-tested per rule like
  `_RULE_NAME_TO_ID`'s self-consistency assert. Wire it TWO ways, fleet-wide
  rather than per-repo-opt-in: (1) `commandem hooks --install` (the existing
  token-tiering PreToolUse merge target) gains a PostToolUse entry that
  shells a thin `commandem contentscan <file>` for Edit/Write/MultiEdit, so
  every registered project gets it for free the next time `hooks --install`
  runs; (2) a `commandem health` check (`content_security_patterns`) that
  reports the finding COUNT as a disclosed, never-silent signal (mirroring
  the forge/hook posture pattern — a project can opt out via the existing
  `[hooks]` manifest table, never silently). Cross-agent: since this is a
  Go-side scan of file CONTENT (not a claude-specific hook contract), it
  applies identically whichever agent (claude/codex/gemini) wrote the file —
  unlike the denylist floor, this needs no per-agent adapter.
- acceptance: a labelled corpus test (`internal/contentscan`'s own
  `*_test.go`, mirroring the `waste`/`cachehitrate` detector doctrine's
  "scored evals not vibes" — CLAUDE.md's own standing directive) asserts
  precision/recall per rule against both true positives (each pattern's own
  example) and documented false-positive classes (`.eval()` method calls on
  non-Python objects, a `.md` file mentioning `eval(` in prose); a
  `commandem health <project>` run against a fixture file containing
  `os.system(cmd)` fails today (no such check exists) and passes once
  shipped, naming the exact finding and line.
- depends: none (new internal package; composes with existing `hooks`/
  `health` surfaces, doesn't touch the denylist floor)

### CLAUDE.md content quality audit (A-F rubric), fleet-wide rollup
- status: next
- estimate: S
- why: `claude-md-management` is the #9 marketplace plugin (322K installs,
  `claude-md-improver/SKILL.md`, read in full) and its technique is
  genuinely absent from Commandem: `commandem brief` WRITES a managed
  polaris-awareness block and `health`'s `claudemd_brief` check verifies
  THAT BLOCK is current — neither grades the REST of a project's CLAUDE.md
  (stale build commands, an architecture section describing a directory
  layout that moved, missing gotchas) the way the plugin's six-criterion,
  weighted 0-100 rubric does (commands/workflows, architecture clarity,
  non-obvious patterns, conciseness, currency, actionability). Given
  Commandem already touches EVERY registered project's CLAUDE.md via
  `brief`, this is a natural, low-risk extension, and a FLEET-WIDE score
  rollup (which registered projects have a stale/sparse CLAUDE.md, ranked)
  is something a single-repo plugin structurally cannot offer.
- scope: `internal/health` gains a new check, `claudemd_quality`, that
  reads the NON-managed portion of each project's CLAUDE.md (everything
  outside the `brief`-written delimited block) and scores it with a free/
  local-routed LLM call against the ported rubric (route cost-first per
  `llm.Route`, never cloud by default — mirrors `review --structured`'s
  free-only default), reporting a letter grade + top 2 specific gaps;
  `commandem health --apply` does NOT auto-fix this one (content judgment
  needs a human, like `revise-claude-md`'s approval gate) — it is
  report-only like `roadmap current`. `commandem digest`/`week` folds the
  fleet-wide distribution (how many projects are A/B vs D/F) into the
  existing weekly rollup.
- acceptance: a fixture project with an empty/one-line CLAUDE.md scores F
  and names "missing commands/architecture" as the top gap; a fixture with
  a rich, current CLAUDE.md scores A; `commandem health --json` exposes the
  grade field; the check is `skipped (disabled by pref)` when the hooks
  posture doctrine's disclosed-skip pattern is invoked, never silent.
- depends: none (extends `internal/health`; independent of `brief`'s
  managed-block writer, which stays untouched)

### Confidence-scored finding filter for review/audit
- status: next
- estimate: S
- why: `code-review` is the #3 marketplace plugin (492K installs,
  `commands/code-review.md`, read in full) and its core differentiator from
  Commandem's own `audit`/`review --structured` is a SECOND PASS: every
  finding gets scored 0/25/50/75/100 by a cheap model against an explicit
  false-positive rubric (pre-existing issue, linter-catchable, silenced by
  an inline ignore comment, issue on a line the user didn't touch), and
  anything under 80 is dropped before the human ever sees it. Commandem's
  `audit --judges claude,local` already runs a MULTI-MODEL committee and
  synthesizes consensus/disagreement, but nothing filters a single judge's
  OWN findings by confidence before synthesis — a noisy judge's low-
  confidence guesses currently reach the synthesis step undifferentiated.
- scope: `internal/audit` (or wherever the committee synthesis lives) gains
  a confidence pass: after each judge returns findings, a cheap/free-routed
  model (reusing the existing local/apple-first cost routing) scores each
  0-100 against the SAME false-positive rubric (ported, attributed,
  Apache-2.0), and the synthesis step drops sub-80 findings before
  consensus/disagreement naming, with the raw pre-filter count disclosed
  (never silently fewer findings with no explanation — matches the
  project's "no silent skip" doctrine).
- acceptance: a fixture with one high-confidence real bug and one
  low-confidence stylistic nitpick (e.g. a pre-existing pattern) shows the
  nitpick in the RAW judge output but absent from the final `audit --json`
  findings, with a `filtered_count` field; a regression test pins the
  rubric text so a future prompt change doesn't silently loosen it.
- depends: none (extends the existing committee-audit synthesis step)

### Silent-failure review lens
- status: next
- estimate: S
- why: `pr-review-toolkit`'s `silent-failure-hunter` agent (126K installs at
  the toolkit level; the lens itself, read in full) names a specific,
  well-scoped review angle Commandem's `review`/`audit` findings don't call
  out explicitly: empty catch blocks (zero tolerance), overly-broad
  exception catching that could mask unrelated errors, fallback-to-mock
  behavior surviving into production code, and silent optional-chaining
  (`?.`) around a failable operation. This is a genuinely NEW lens, not a
  duplicate of claude's own default review behavior (the plugin's own pitch
  is that this needs to be invoked DELIBERATELY as its own aspect, which is
  exactly why `/review-pr` treats it as an a-la-carte option rather than
  folding it into the general reviewer).
- scope: `commandem review --aspect silent-failures` (new flag value,
  alongside the existing `--structured` contract) runs a dedicated prompt
  (ported/adapted from the plugin's severity taxonomy: CRITICAL empty
  catch, HIGH unjustified fallback, MEDIUM missing context) against the
  diff, free-routed by default like the rest of `--structured`.
- acceptance: a labelled fixture diff containing one empty catch block and
  one legitimate, logged, narrow catch must be flagged CRITICAL and NOT
  flagged respectively — a precision/recall assertion in the same style as
  the `waste`/`cachehitrate` detector docs, gating the aspect's accuracy
  before it ships (per CLAUDE.md's "scored evals not vibes" doctrine).
- depends: none; composes naturally with the confidence-filter Mission
  above but ships independently

### Measure whether frontend-design's prose skill actually helps
- status: next
- estimate: XS
- why: `frontend-design` is the single most-installed plugin in the ENTIRE
  marketplace (1.29M installs, `skills/frontend-design/SKILL.md`, read in
  full) — pure prose, no scripts, no measurement of its own. Commandem's
  OWN measurement history (`docs/context-audit.md`, the `measure --history`
  doctrine) found that directive/recipe-style prose artifacts were "INERT
  AT BOTH ENDS" (frontier doesn't need them, tiny can't be rescued) in its
  existing corpus — which makes frontend-design a perfect, high-profile test
  case: is Anthropic's own #1 plugin actually doing anything on the models
  Commandem's users run, or is it exactly the inert-prose class the project
  already proved out? This is squarely the "measured, not stockpiled"
  positioning the README already stakes out, applied to the single most
  popular artifact in the whole ecosystem rather than an internal one.
- scope: import `frontend-design`'s SKILL.md content (Apache-2.0, attributed)
  as a candidate skill in `internal/recipe/builtin` or the skills surface,
  run `commandem measure --skill frontend-design` across the models already
  in the corpus (claude + apple/local) with a deterministic frontend-build
  micro-task (e.g. "build a landing hero section," checked for the specific
  generic-tells the skill itself names — eyebrow labels, the terracotta
  hex, SaaS-card shadows — via a cheap static/regex checker, not an LLM
  judge, matching the `model --grade` doctrine), and publish the verdict
  (HELPS/INERT/HURTS) into `measurements.jsonl` + `docs/context-audit.md`'s
  table.
- acceptance: `commandem measure --history --md` includes a `frontend-design`
  row with a real pass-rate delta; the checker fixture must FAIL the
  without-skill arm on at least one of the named generic-tells (e.g. the
  terracotta accent) to prove it can discriminate (per the project's own
  "validate an experiment on a sample before the full run" directive) before
  the full measurement counts as evidence either way.
- depends: none (uses the shipped `measure` harness as-is)

### Cross-agent skill description trigger-accuracy optimizer
- status: later
- estimate: M
- why: `skill-creator` (440K installs, #5) ships a genuinely novel
  capability Commandem has no analog of at all: `scripts/run_loop.py`
  optimizes a skill's frontmatter DESCRIPTION for whether Claude's routing
  layer decides to invoke it, via a 60/40 train/test split over 20
  adversarial (should-trigger / should-NOT-trigger near-miss) queries, each
  run 3x for a reliable rate, selecting the best description by held-out
  test score. Commandem's `measure` already tests whether a skill HELPS
  once invoked, but nothing tests whether it gets invoked AT ALL — a
  distinct failure mode the plugin itself calls "the #2 problem." Given
  Commandem's fleet already dispatches claude/codex/gemini/local, the
  SAME description can trigger differently per agent's own routing
  heuristic — something no single-agent tool (including skill-creator
  itself) can even observe.
- scope: `commandem skills test-trigger <name> [<project>]` (extends the
  skills surface alongside the shipped `skills new` scaffold Mission):
  generates the adversarial query set (seeded via a free/local model, same
  cost posture as `suggest --generate`), runs each query against EVERY
  configured agent adapter that supports a dry-run "would this skill
  trigger" probe (claude via a cheap `-p` call per skill-creator's own
  technique; codex/gemini via their own routing surfaces where available,
  else an honest `skipped (no trigger probe for this agent)` — never a
  silent gap), and reports a per-agent trigger-rate table plus a single
  recommended description if one agent's rate diverges sharply from
  another's.
- acceptance: a fixture skill with a deliberately bad description (e.g.
  missing the word the should-trigger queries use) scores a measurably
  lower trigger rate than the same skill with a good description, on at
  least the claude adapter (seen red before the fix, matching the
  validate-before-scaling directive); the per-agent table is additive in
  `--json` so it degrades cleanly for agents without a probe.
- depends: `commandem skills new <name>` scaffold (planned Mission, not yet built) —
  needs a skill to exist before its trigger accuracy can be tested

### Automation recommender backed by fleet-measured history
- status: later
- estimate: M
- why: `claude-code-setup`'s `claude-automation-recommender` skill (225K
  installs, read in full) reads one repo's codebase signals (deps,
  framework, CI config) against a STATIC lookup table to recommend hooks/
  skills/subagents/MCP servers/plugins. Commandem's `health` audits
  engineering hygiene but doesn't recommend WHICH automations fit a given
  repo, and `roadmap --suggest` is memory-ranked for next STEPS, not
  automation fit. The plugin's static table is a "can plain claude do this"
  case (power-user-test fail) on its own — but Commandem's cross-project
  `measure`/`memory` data makes a STRICTLY BETTER version possible: recommend
  an MCP preset/skill/hook because it was MEASURABLY shown to help a
  SIMILAR registered project in the user's own fleet, not because a static
  table says React implies context7.
  Plan: this depends on the already-approved "Expand the MCP catalog"
  Mission (m-f4579220) and the skills pillar (m-ce42cc6d/m-71421533,
  shipped) for its recommendation TARGETS, and complements rather than
  duplicates the separately-approved "Automations starter pack" Mission
  (m-4d53e26d, which ports CURSOR's specific featured recipes) and
  "mcp add --bundle" (m-967a10fe, one-command preset INSTALL) — this
  Mission is the DECISION layer that says WHICH bundle/skill to suggest
  and WHY, using measured fleet evidence those two don't touch.
- scope: `commandem health --suggest-automations [<project>]` (or a new
  thin verb if `health` is deemed the wrong altitude): detects the
  project's stack the same way `claude-automation-recommender` does
  (`package.json`/`pyproject.toml`/`go.mod`/`Cargo.toml` + dependency
  greps), cross-references `measurements.jsonl` + the memory store for
  OTHER registered projects with a similar detected stack that have a
  positive measured verdict for a specific skill/MCP preset, and surfaces
  "project X shipped +N pass-rate using skill Y — want it here too?" ahead
  of any generic/unmeasured recommendation (which is shown only as a
  fallback, clearly labeled unmeasured).
- acceptance: a two-project fixture (one with a measured HELPS verdict for
  skill Y, one bare project sharing its stack signature) surfaces Y as the
  TOP recommendation for the bare project with its measured evidence cited;
  with no fleet evidence available it falls back to the static table with
  an explicit "unmeasured" label, never presenting the two differently
  without disclosure.
- depends: Expand the MCP catalog (m-f4579220), Skills pillar
  (m-ce42cc6d, m-71421533), `commandem measure`'s existing history (shipped)

### commit --push --pr: a confirmed chain over existing primitives
- status: later
- estimate: XS
- why: `commit-commands`' `/commit-push-pr` (185K installs, read in full)
  chains branch-if-main → commit → push → `gh pr create` in one slash
  command with explicit "no other tool calls, no other text" discipline —
  fast, but with NO confirmation step, which is exactly the opposite of
  Commandem's own doctrine for outward-facing git operations (`deploy`,
  `pr`, `review --post` all confirm once unless `--yes`). Commandem ships
  `commit` (draft+apply, confirmed) and `pr` (gh dispatch, confirmed)
  as SEPARATE verbs today with no one-shot chain between them, which is a
  real, if minor, ergonomics gap the plugin's popularity suggests people
  want.
- scope: `commandem commit --push --pr` composes the three ALREADY-SHIPPED
  primitives (the existing commit-drafting path, a plain `git push`, and
  the existing `pr` verb's `gh pr create` path) behind the SAME confirm-once
  discipline the rest of outward-facing dispatch uses (one combined
  confirmation naming all three steps, not three separate prompts) --
  `--yes` skips it exactly like `deploy --yes` does.
- acceptance: a fixture repo with staged changes, invoked with `--yes`,
  ends with a new PR open against the correct base and a new remote branch;
  without `--yes` it prints the combined confirmation and performs ZERO
  git/gh calls until confirmed (asserted via a fake `git`/`gh` binary that
  records invocation count, matching the `test/e2e` hermetic-binary
  pattern).
- depends: none (composes `commit` and `pr`, both shipped)

---

## Sources

**Cloned read-only to `/tmp/ccplugins/` (2026-10-14):**
- `https://github.com/anthropics/claude-plugins-official` (the real,
  versioned, Apache-2.0 home of all 13 named Anthropic plugins;
  `.claude-plugin/marketplace.json` lists 39 entries total)
- `https://github.com/obra/superpowers` (MIT, Jesse Vincent) — plus its
  per-agent plugin shims (`.codex-plugin/`, `.cursor-plugin/`, etc.)
- `https://github.com/anthropics/claude-code` (consulted only to establish
  that its `plugins/`/`mods/` dirs are a smaller demo-marketplace duplicate
  under Anthropic's Commercial ToS — NOT used as a source for anything
  adapted into the Missions above)
- `https://github.com/anthropics/claude-plugins-community` (consulted,
  confirmed to hold unrelated small community plugins, not the target 13)

**Files read in full or near-full** (all under the cloned repos above):
`plugins/frontend-design/skills/frontend-design/SKILL.md`;
`plugins/code-review/commands/code-review.md`;
`plugins/skill-creator/skills/skill-creator/SKILL.md`;
`plugins/code-simplifier/agents/code-simplifier.md`;
`plugins/claude-md-management/skills/claude-md-improver/SKILL.md` +
`commands/revise-claude-md.md`;
`plugins/feature-dev/commands/feature-dev.md` +
`agents/code-architect.md`;
`plugins/security-guidance/hooks/hooks.json` + `security_reminder_hook.py`
(first ~1,120 of 2,560 lines) + `patterns.py` (full);
`plugins/ralph-loop/commands/ralph-loop.md` + `hooks/hooks.json` +
`hooks/stop-hook.sh`;
`plugins/commit-commands/commands/commit.md` + `commit-push-pr.md`;
`plugins/pr-review-toolkit/commands/review-pr.md` +
`agents/silent-failure-hunter.md`;
`plugins/claude-code-setup/skills/claude-automation-recommender/SKILL.md`;
`plugins/typescript-lsp/README.md`;
`superpowers/skills/using-superpowers/SKILL.md`,
`skills/systematic-debugging/SKILL.md` (first 120 lines),
`skills/using-git-worktrees/SKILL.md` (first 90 lines),
`skills/finishing-a-development-branch/SKILL.md` (first 60 lines),
`skills/using-superpowers/references/codex-tools.md` (full); file trees
of every target plugin directory and `superpowers/skills/*`.

**Commandem source consulted for the mapping** (read via CLAUDE.md's own
documented sections, not re-read file-by-file in this pass): Positioning /
ROUTE-NEVER-REBUILD; `brief`/`internal/brief`; `autopilot`/
`internal/autopilot`; `review`/`audit`/`internal/audit`-adjacent doctrine;
`skills`/`measure`/`internal/recipe`; `policy`/guardrails/RiskyToolDenylist;
`health`/`internal/health`; `commit`; `vulns`/`internal/vulnscan`;
`PATH=$HOME/go/bin:$PATH commandem roadmap Commandem --json` /
`commandem roadmap Commandem` (text, for Missions 1-838, specifically
806-838 and the plugin-demand Missions m-f4579220/m-e942587e/m-967a10fe/
m-d62e9d79/m-4d53e26d already landed from
`docs/plans/2026-10-14-plugin-demand.md`, checked to avoid duplication).
