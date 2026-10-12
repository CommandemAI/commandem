# Release proposal -- 2026-10-12

Roadmap Mission 66 ("v1.0 public release"), task 66.9: decide and tag the
next public release. This document is the evidence packet backing that
decision. **The version choice and the tag itself are the owner's** -- this
file and the draft CHANGELOG section are inputs to a one-tap pick, not a
finalized release.

## 1. Where [Unreleased] stands vs. actual history

- Last tag: `v1.1.0`, 2026-05-31 ("multi-model AI, attention decay, focus
  timer, plugins").
- Commits since: **3,688** (`git log v1.1.0..HEAD --oneline | wc -l`), spanning
  2026-05-31 through today, 2026-10-12 (~4.5 months).
- Conventional-commit type breakdown over that range:

  | type | count |
  |---|---|
  | feat | 1,241 |
  | docs | 1,180 |
  | fix | 810 |
  | test | 170 |
  | perf | 118 |
  | refactor | 54 |
  | chore | 39 |
  | research | 23 |
  | merge | 13 |
  | ui / style / ci / build / data | 11 combined |

- CHANGELOG.md's `[Unreleased]` section is 72 lines and reads like it was
  last curated shortly after v1.1.0 -- it documents a handful of
  June-era items (Power mode, floor postures, smart groups, skills, Mission
  Control, the iOS app's first cut) and stops there. Everything from roughly
  July onward (the bulk of the 3,688 commits -- agent-runtime hardening,
  the document-transcript chat rewrite, the native iOS gesture/comments
  work, Matrix, planning/GitHub sync, collaboration sync adapters, the
  website rebuild) is **undocumented** in the changelog.
- Separately noted, not this task's job to backfill: **there is no `##
  [v1.1.0]` heading in CHANGELOG.md at all** -- the tag exists
  (`git tag -n20 v1.1.0`) but the changelog jumps straight from
  `[Unreleased]` to `[v1.0.0]`. The v1.1.0 release shipped
  (`git log v1.0.0..v1.1.0` shows 11 real commits: the multi-model LLM
  layer, attention decay, focus timer, plugins, Gemini/OpenAI CLI
  preference) but its changelog section was apparently never written.
  Flagging this as a pre-existing gap, not something this proposal fixes.

## 2. Breaking-change audit

Semver target depends on whether anything in this window broke a frozen
contract (a `--json` shape, `internal/stream`'s `SchemaVersion`, a
state-file schema, or a documented CLI verb/flag). Checked each:

### a. CLI verb removal -- the strongest signal

`31b4ddcde` (2026-07-24), `refactor(cli): prune 4 commodity verbs (sharpen
the surface)`, removed four public verbs outright:

- `commandem testgap`
- `commandem changelog`
- `commandem eval`
- `commandem verify-visual`

Commit message, verbatim reasoning: *"the surface had grown to ~130 verbs
... ~40 passing the 'can plain claude do this?' test -- conveniences that
dilute the 'layer above the agents' identity."* This is a deliberate,
disclosed prune, not an accident -- but it **is** a backward-incompatible
change to the documented command surface: any script or alias invoking one
of those four verbs now gets `commandem: unknown command` (exit 2) instead
of running. By strict SemVer, removing a public command is a breaking
change. Notably the commit itself used `refactor(cli):`, not
`refactor(cli)!:` -- it was not flagged as breaking at commit time, which
is itself part of why this needs a human decision now rather than an
automatic bump.

Confirmed mechanically: `scripts/gen-changelog.sh` (the repo's own
history-to-changelog generator, built as the disclosed replacement for the
removed `changelog` verb) derives its `### Breaking` section purely from
the `!` marker. Running it over `v1.1.0..HEAD` surfaces exactly the three
`!`-marked UI commits in &sect;2d below and **nothing** about the verb
prune -- the automated heuristic structurally cannot see this class of
break, which is why it needed a manual audit rather than a `grep -c '!:'`.

### b. Stream wire contract -- weak signal, already self-diagnosed as a miscall

`fdcf7478a` (2026-06-04, *after* v1.1.0), `feat(cli): cross-project approval
inbox (Go core)`, bumped `internal/stream.SchemaVersion` from 1 to 2 (the
new `approvals` event). CLAUDE.md's own doctrine note on this: the bump rule
is "ONLY on a breaking change (renamed/removed event, or a changed payload
shape an existing consumer parses)," and the `approvals` bump happened
"under an earlier 'bump on any new event' reading" that the project no
longer endorses -- a later additive field (`bucket`) correctly did *not*
bump it. So this is a version-counter increment on an already-tagged
contract, but by the project's own current standard it wasn't a genuine
break (old consumers ignore unknown event types by contract). Weak
evidence for a major bump; worth a line in the changelog regardless since
it did happen inside this window.

### c. State-file schemas -- no bump found

Searched every `CurrentSchemaVersion` declaration added since v1.1.0
(state.json / agents.json / health.json / monitor.json): all four are
`= 1`, i.e. schemas introduced fresh at version 1, not existing schemas
bumped from 1 to 2. No state-file breaking change in this window.

### d. Menubar `!` commits -- internal, not a wire/API break

Three Swift commits used the `!` breaking marker:

- `42b0a9437` `perf(ui)!: @Observable migration...` -- its own footer says
  *"BREAKING (internal): CommandemChat is no longer ObservableObject...
  No external contract changes."*
- `356c325d3` `feat(ui)!: the document transcript is the DEFAULT chat
  renderer` -- footer: *"BREAKING CHANGE: chat renders as a TextKit
  document by default; bubble colours and chat backgrounds do not apply
  unless the SwiftUI renderer is re-enabled in Settings."* User-visible,
  but reversible via one Settings toggle -- not a removed capability or a
  broken contract.
- `002359d29` `feat(ui)!: remove Regenerate from the chat surface` -- a UI
  affordance removal (and the project's own power-user-test rationale for
  cutting it), not a CLI/API/wire break.

None of these touch a frozen `--json` shape, a CLI verb, or a state-file
schema -- they're internal-architecture or UI-behavior changes, already
self-disclosed in their own commit bodies.

## 3. Candidate versions

| Candidate | Rationale | Trade-off |
|---|---|---|
| **v1.2.0** (recommended) | Matches the project's own precedent: v1.0.0 -> v1.1.0 shipped a comparably large feature dump (multi-model LLM layer, attention decay, plugins, focus timer) as a MINOR bump, not a major one. The verb prune was disclosed, narrow (4 already-flagged "commodity" verbs, not core dispatch/status/attention surface), and 3 months stale by now -- anyone depending on `eval`/`changelog`/`testgap`/`verify-visual` has already hit the removal in the wild. Treat the removal as a documented "Removed" entry rather than a version-major trigger. | Understates a real CLI-surface break for a semver purist; a strict reading of "removing public commands is breaking" argues against this being "just a minor." |
| **v2.0.0** (defensible alternative) | Strict SemVer: §2a is an unambiguous backward-incompatible change to the public command surface (a consumer's script literally stops working). If the owner wants the tag history to mean something to an external consumer of the CLI (the OSS-release goal Mission 66 itself is about), marking the verb removal with a major bump is the textbook-correct move, and it's a clean place to draw the v1.x/v2.x line before a public launch. | Signals a bigger rewrite than actually happened (no architecture break, no mass API change) -- 4 pruned convenience verbs out of ~80 remaining is a thin reason to jump a major version, and resets the "how far is v1" framing devs read into major version numbers. |
| v1.1.1 (rejected, included for completeness) | None -- a patch bump cannot honestly represent 3,688 commits, ~1,241 features, and a public-surface removal. | Not viable; listed only to rule it out explicitly. |

**Recommendation: v1.2.0.** The verb removal is real but narrow, disclosed,
and already-shipped-for-months; it reads as "pruned 4 commodity verbs" in
a Removed section, consistent with how v1.0.0 -> v1.1.0 handled an
equally large scope change. Revisit the v2.0.0 threshold the next time a
removal touches core dispatch/status/attention/JSON-contract surface
rather than already-flagged commodity verbs -- or if the owner specifically
wants the OSS launch tag to carry extra semver weight.

## 4. What's in the draft CHANGELOG section

See `CHANGELOG.md`'s `[Unreleased]` block -- a curated, highlights-only
summary (not an enumeration of 3,688 commits) grouped by user-facing area:
agents & runtime, chat, import & migration, notes & comments / collaboration
sync, planning sync, Matrix, gestures & Input, privacy & security, and
docs/website. Every bullet traces to real commits found via `git log
v1.1.0..HEAD` scoped greps (by conventional-commit scope: `agents`,
`autopilot`, `runner`, `a2a`, `capbroker`, `chat`, `import`, `comments`,
`collabsync`, `collaboration`, `board`, `planning`, `matrix`, `gestures`,
`ux`, `privacy`, `site`, `website`, `gallery`, plus the verb-prune commit
above). Internal research/experiment work (the `capstone`, `research`
scopes -- MIDS coursework instrumentation over Commandem's own
measurements) is deliberately excluded as not user-facing.

The existing per-bullet `### Added` / `### Fixed` content already in
`[Unreleased]` (written shortly after v1.1.0) is left in place below the
new curated summary -- it documents real shipped work and nothing here
supersedes it outright, it's just no longer a complete picture of the
window. The owner may fold, trim, or drop it when finalizing the release.

## 5. Next step

Owner picks v1.2.0 or v2.0.0 (or another value), the DRAFT marker and
proposal-doc reference are removed from CHANGELOG.md, the `[Unreleased]`
heading becomes `## [vX.Y.0] - <date>`, a fresh empty `## [Unreleased]`
goes above it, and `git tag -a vX.Y.0 -m "..."` ships it per CLAUDE.md's
Releases section. Mission 66 task 9 stays open until that tag lands.
