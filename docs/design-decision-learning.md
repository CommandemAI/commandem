# Design: learn the owner's decisions, then predict needs

Status: proposal (2026-12-10). Intended repo path: `docs/design-decision-learning.md`.

## Trigger and evidence

- **Trigger.** Owner, 2026-12-10: "make sure you're remembering my decisions or
  tracking them.. we want to 'learn' our users ... and predict their needs."
- **Evidence.** `owner_step_answers.json` holds 2 answers. Option-chip picks in
  chat are logged nowhere (`interaction_events.jsonl` has 0 option records).
  The day's real decisions (fix both approval-card bugs, fix both Bridge load
  issues, keep Claude Sonnet in the model picker, prune idle workbenches but keep
  useful work) exist only in an agent memory file, written by hand.
- **Mechanism.** No capture point exists, so nothing can be learned. Memory files
  are prose, per agent, unscored, and miss most decisions.
- **Consequence for the design.** Capture comes first and ships alone. No
  prediction ships until a replay shows it beats the baseline.

## 1. Capture

### Record

One file, append-only: `<support>/decisions.jsonl` (0600, `store.AppendLine`,
honors `COMMANDEM_SUPPORT_DIR`). Every row carries `schema_version: 1`. Fields
are additive only; a row stamped newer is kept and skipped by readers; a corrupt
line is skipped and counted, and a corrupt file is quarantined to
`decisions.jsonl.corrupt` per `docs/contract-resilience.md`.

| Field | Meaning |
|---|---|
| `id`, `ts` | `d-xxxxxxxx`, RFC 3339 |
| `source` | `chat_option`, `chat_option_multi`, `owner_step`, `inbox`, `approval_card`, `correction` (enum in `contract/vocab.json`) |
| `shell` | `macos`, `ios`, `android`, `web`, `cli` |
| `project`, `mission_id`, `session_id`, `anchor` | context links (anchor = message uuid) |
| `question` | the question text (redacted, capped 2 KB) |
| `options` | offered options in shown order (each capped 200 chars) |
| `recommended` | index of the recommended option; by convention the first, or explicit when the block marks it; `null` if none |
| `chosen` | indices chosen (multi allowed) |
| `edited_text` | the text sent when the owner edited a chip before sending |
| `overrode_recommendation` | bool, computed at write time |
| `kind` | question kind (see Learn), deterministic classifier output, plus `kind_version` |
| `scope` | approval cards only: `once`, `project`, `all_projects` |
| `prediction` | if a prediction was shown: predicted index, model version; enables online scoring |
| `latency_ms` | time from render to choice |

### Hook points

- **Go core (one writer).** `internal/decisions` exposes `Record(Decision)`; the
  verb `commandem decision record --json -` accepts a row from a shell. Shells
  never write the file directly; they own no logic.
- **macOS.** The options-chip view's tap handler (and the "Use N selected" action
  for `options-multi`) posts the row off the main thread through the existing
  CLI call path. Never on the render path, never per keystroke.
- **iOS, Android, web.** Chip taps go through the existing phone/web HTTPS API
  to a new `POST /decisions` handler that calls the same Go function.
- **Owner steps and inbox.** The existing answer path that writes
  `owner_step_answers.json` also calls `decisions.Record`; the old file stays as is.
- **Approval cards.** The card-resolution path in Go records the choice and the
  remember scope. Recording is after the decision is applied; it never gates it.
- **Corrections.** A deterministic matcher on owner chat turns ("that's wrong",
  "no,", "you are X", "I said", "don't override") writes `source: correction`
  with the preceding assistant claim (redacted, capped) as `question`. A false
  match costs one noisy row; it is labeled `confidence: heuristic`.
- **CLI chats** with typed answers to an `options` block: match the typed reply
  to an option by exact or prefix text; no match records `edited_text` only.

### Privacy and redaction

- Local only. The file never leaves the machine: excluded from Outpost sync,
  telemetry, bug reports and any model call by default. The optional model
  profile (below) reads it only when the owner turns it on, and only locally
  chosen providers.
- Incognito sessions and plugins record nothing (`COMMANDEM_INCOGNITO` or the
  session's incognito flag checked in `Record`).
- Redaction runs before the write with the existing secret redactor (tokens,
  keys, emails, home paths to `~`). That is all it covers: a name or other
  personal text typed into a question or edit is kept as written. Free text is capped.
- `commandem decision forget [--since|--id|--all]` rewrites via
  `store.WriteAtomic` (prompts; destructive). `commandem decision off` stops capture.
- Tests use a private support dir; a test asserts the real dir is untouched.

## 2. Learn

### Deterministic summary first

`commandem decision summary [<pattern>] [--json]` (Go, no model):

- **Question kind.** Rule-based classifier over question and option text:
  `scope` (fix one vs both), `thoroughness` (quick vs root cause), `override`
  (keep explicit choice vs change), `cleanup` (discard vs keep work), `spend`,
  `publish`, `cadence`, `other`. Rules live in one table with a version.
- **Per kind:** count, recommended-taken rate, most-chosen option feature
  (first, most thorough, keeps work), edit rate, with Wilson intervals.
- **Stable preferences.** A preference is stated only when n >= 8 in a kind and
  the lower bound of the rate is >= 0.7, e.g. "picks the thorough option
  (11/12)", "never silently override an explicit agent choice (corrections: 3)".
  Each preference cites its decision ids. Preferences expire if not reconfirmed
  in 60 days.
- Output is a file, `<support>/decision_profile.json` (WriteAtomic, schema 1),
  regenerated, never hand-edited.

### Optional model profile, separated

A later, opt-in `decision_profile_model.md`: a model reads the summary and recent
rows and writes prose. It is labeled "model-written" everywhere it shows, kept in
a separate file, and never merged into the deterministic profile.

### Hard boundary

Attention and safety policy are deterministic Go. No decision data, summary or
model output feeds `internal/rules` or `internal/policy`. A test imports-graph
check fails if either package imports `internal/decisions`. Predictions may only
order or preselect suggestions and draft next steps. They never approve, never
lift a permission, never answer an owner step, never pick a remember scope.
Remember scopes stay the owner's explicit act.

## 3. Predict

All predictions are suggestions the owner sees and can change in one tap.

1. **Usual pick first.** When a kind has a stable preference, the matching
   option is moved first and marked "you usually pick this (11 of 12)". The
   agent's recommendation stays marked as such; both are visible if they differ.
2. **Auto-file the likely next owner step.** After a decision whose kind has a
   reliable follow-up (e.g. "approve rulesets" is followed by "push"), file the
   next step as a draft owner step (`--task-state ask`) with a note saying it
   was predicted and why. Never answered for the owner.
3. **Pre-stage the usual next work.** "Fix both" queues both fixes as drafted
   Missions or tasks in `pending`, not dispatched. Dispatch still needs the
   normal path.
4. **"You decided this before."** A near-duplicate question (same kind, option
   text Jaccard >= 0.6, same project) shows the prior choice, date and link.
5. **Preference digest in briefs.** `commandem brief` adds a short section from
   the deterministic profile (top preferences with counts). Over time this
   replaces hand-written memory files like `project_owner_decisions_*.md`;
   those are retired only after the digest covers their content.

## 4. Measurement

Scored evals, not vibes.

- **Labeled replay.** `commandem decision eval` replays the log in time order:
  for each decision, build the profile from earlier rows only, predict, compare.
  The seed corpus is backfilled from today's memory file and the 2 owner-step
  answers, marked `source_backfill: true`.
- **Baseline.** Always pick the recommended option. A predictor ships only if
  its top-1 hit rate beats the baseline by >= 5 points with a 95% interval
  excluding zero, on n >= 50 decisions.
- **Controls that must fail.** Shuffled labels (choices permuted across rows)
  must score at or below the baseline; a planted-bug run (predictor sees the
  answer) must score near 100% and be flagged as leakage by the time-order check.
  A gate never seen red is not known to work.
- **Online.** Rows with `prediction` give live hit rate; `commandem decision
  summary` shows it. If live hit rate drops below baseline for 2 weeks,
  ordering reverts to recommended-first automatically.
- **Next-step and pre-stage uses** are scored by acceptance rate (accepted,
  edited, discarded) with a floor of 60% accepted before they leave draft-only.

## 5. Build order

Each is a small Mission or task with a check that must be seen red first.

1. **Capture schema and writer.** `internal/decisions`, vocab enum, e2e for
   `decision record`; test that the real support dir is untouched; incognito
   writes nothing.
2. **Capture hooks.** Owner steps and inbox, approval cards with scope, macOS
   chips, then phone/web `POST /decisions`, then correction matcher. Check: a
   scripted chip tap produces exactly one row per shell.
3. **Privacy.** Redaction test with planted secrets; `decision forget` and
   `off`; import-graph test keeping `internal/rules` and `internal/policy` clean.
4. **Deterministic summary.** Kind classifier with a labeled set (accuracy floor),
   `decision summary`, profile file.
5. **Replay eval.** `decision eval` with baseline, shuffled-label control and
   leakage control. No prediction ships before this is green on n >= 50.
6. **Usual pick first** and **you decided this before** (behind a pref, default on
   only after step 5 passes).
7. **Preference digest in briefs**; retire hand-written decision memory files.
8. **Draft next owner step and pre-staged work**, draft-only, acceptance tracked.
9. **Optional model-written profile**, opt-in, separate file.

## Non-goals

No model in the capture path. No cloud sync. No SQLite (architecture order).
No automatic answers, approvals or permission changes, ever.
