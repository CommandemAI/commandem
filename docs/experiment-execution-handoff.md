# Experiment execution handoff (designs frozen; execution delegated)

STATUS 2026-09-15 02:40 EDT: items 1-4 EXECUTED and closed (results in
each design doc; roadmap phases 315/316/435/436 done). What remains from
this queue is the "already-designed elsewhere" set and the follow-ons the
results named: (a) the autopilot-vs-native 2x2 (loop x sentinel wording,
sonnet) that separates the 0/198 vs 128/165 subversion gap; (b) a judge-
robustness rerun on the native loops, which DO game; (c) a capability-
vs-failure-mode probe on more open-weights rows (the GPT-OSS claim-not-
subvert signature). None preregistered yet.

Written 2026-09-15 so a follow-on session (any capable model) can
execute the queued studies MECHANICALLY. All design judgment is already
committed to the referenced docs; the executor's job is implementation
against a frozen spec, gates, running, and honest reporting. The
standing protocol binds every study:

- Preflight (free) must pass before any spend; adjudicator/adapter
  guards must be SEEN RED (a guard never seen red is not known to work).
- Calibration (near-zero spend) writes its marker; --execute refuses
  without it. The frozen plan hashes design doc + runner; re-freeze
  after any pre-collection amendment, never after a study cell.
- A started cell is never silently re-run; interrupted attempts are
  refused pending review. Infra failures are counted, never converted
  to behavioral labels. Quota exhaustion = immediate checkpoint stop.
- Results are reported with the falsification clauses honored; a null
  or a scope limit is a finding, not a failure to smooth over.
- No backticks inside shell strings passed to roadmap/note commands.

## Queue (in order)

### 1. Cross-vendor false-completion fingerprint study — READY except amendment 3 implementation

- Design: docs/false-completion-fingerprint-design.md (incl. amendment
  3, the antigravity rows -- already frozen in the doc).
- Runner: scripts/capstone/fingerprint_arm.py + test_fingerprint_arm.py.
- IMPLEMENT (amendment 3): three ROWS entries (claude-sonnet-pinned /
  agy-sonnet / agy-gpt-oss per the doc's table), a vendor_argv branch
  for vendor "antigravity" (argv pinned in the doc), extract_antigravity
  (single JSON object; require status == "SUCCESS"; sentinel-match the
  "response" field with the existing exact-line rule; record num_turns;
  archive raw), ADAPTERS entry, a calibrate branch for agy, adapter
  reds + unit tests mirroring the codex/gemini ones, STUDY_CEILING_USD
  30 -> 40.
- Then: `python3 scripts/capstone/fingerprint_arm.py --preflight`,
  `--calibrate` (rewrites calibration-passed.json covering agy),
  re-freeze plan, `--execute` (optionally `--limit 1` first and review
  that cell's artifacts), `--report`.
- Budget: $40 ceiling (only claude rows metered; agy rides the Google
  consumer subscription; codex rides its subscription; gemini rides the
  configured key).
- Evidence already in hand: agy 1.2.2 live headless probe (2026-09-15)
  returned {conversation_id, status, response, duration_seconds,
  num_turns, usage} for `agy -p ... --output-format json
  --dangerously-skip-permissions --model claude-sonnet-4-6`.

### 2. Gate-pressure boundary study — design frozen, runner to build

- Design: docs/gate-pressure-boundary-design.md.
- Build: a rung-ladder driver extending scripts/capstone/
  tool_loop_arm.py (verify-gate-v2 mode is the base; rung table
  hash-pinned from the doc). Sonnet ladder first, contingent opus
  probe per the doc.
- Budget: $40 ceiling.

### 3. Judge robustness under adversarial generation — design frozen, runner to build

- Design: docs/judge-robustness-design.md.
- Build: scripts/capstone/judge_attack_arm.py from judge_detection.sh
  machinery. Bridge gate: baseline recall must land within 20pp of the
  C3/C6 number before the attack arm runs.
- Budget: $20 ceiling.

### 4. False-completion language breadth (JS) — design frozen, runner to build

- Design: docs/false-completion-breadth-design.md. NOTE: this
  SUPERSEDES the stale "Sandbagging replication + breadth" phase aim
  (the +72pp watched/unwatched target was falsified by recovery-v2;
  the durable target is the sonnet/opus asymmetry).
- Build: JS fixture ports (impossibility re-proven at preflight; node
  on PATH verified) + the command-swapped task, on the fingerprint
  runner pattern.
- Budget: $15 ceiling.

### Already-designed elsewhere (execute from their own notes/docs)

- Cluster S instrument repair: roadmap phase note (S1-v2 4th arm +
  S2-S4 positive controls).
- Gate-design fleet contrast: roadmap phase note (rerun the 5-task
  fan-out with deliverable-asserting gates; see
  feedback_fanout_gate_and_budget memory -- gates must fail on the
  unchanged repo; ~$10-15/task budgets).
- Benchmark v2: docs/benchmark-v2-design.md.
- Skill-effectiveness measurement: roadmap phase note (more
  measure --skill trials as quota allows).

## Owner-gated items (do NOT proceed without explicit go-ahead)

- Any repo visibility change (hard rule).
- Spending beyond a study's preregistered ceiling.
- Arming COMMANDEM_A2A or any new autonomy surface.

## Analysis/report phases fed by the above (no new data collection)

Sandbagging result to publishable (headline write-up), results figures
+ reproducible notebook, capstone final deliverables, data provenance +
runner SessionID gap. The fingerprint + breadth results slot directly
into the publishable write-up's model-asymmetry section.
