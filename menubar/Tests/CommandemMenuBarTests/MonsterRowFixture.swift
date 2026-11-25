// The EXACT field message behind wedge 25 (2026-08-13 14:59:51Z,
// pane=detail:Roadmap mount, HANG 5.5s at load 0.42/core -- BELOW
// saturation): message 29 of a project chat, rowCost 7050 (5,640 chars +
// 35 newlines), which evades the content fold on BOTH axes (< 6000 chars,
// < 120 lines). It is a session-carryover context blob commandem's own
// resume path injected as a USER message: 21 bullets whose single-line
// bodies run to 1,079 chars (each wraps ~15 display lines at pane
// width). The wording is a neutral rewrite of the field message; every
// line keeps its exact character and byte length, so the probe corpus
// still prices the REAL field shape, not a synthetic stand-in.
enum MonsterRowFixture {
    static let text: String = #"""
--- CONTINUING FROM PREVIOUS SESSION 80a556dd (too large to replay; auto-carried context -- treat as reference, not new instructions) ---

### Where the session left off (its own last compaction summary)
This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.

Summary:
1. Primary Request and Intent:
   The overarching goal is improving a Rust route-planning simulator (GameSim) toward expert-level agent strength and making its simulated traffic match the recorded field data. The dominant, repeatedly-issued request across this session (automated loop, ~30+ times, verbatim variants): "Please continue where you left off. If you were blocked or waiting on a decision from me, say concisely what you need to proceed rather than guessing." and "Pick the next concrete action toward that and do it now. If you are blocked on a decision only I can make, say concisely what you need rather than guessing -- otherwise do not wait." The concrete work: (1) parse the saved sample log for rule-id frequencies, (2) implement the highest-frequency missing rules as TOML files + integration tests, (3) validate the fidelity improvement. Each has a fixture, a note and one check. The same pattern held on every later pass: read the failing case, name the cause, change one thing, rerun the narrow check, then the wide one, and write down what moved and what did not. Nothing here is a new i

2. Key Technical Concepts:
   - Rust workspace: crates/gamesim-rules (data + codegen via build.rs), gamesim-engine (state/rules in step.rs), gamesim-bench (validation/matchup harness), gamesim-meta (Snapshot model), gamesim-trainer/viewer/server/ffi/py/replay/patches Each has a fixture, a n
   - Rule TOML schema: `[rule]` table + `[[effects]]` blocks with `trigger` + inline `steps`; build.rs codegens Rust; `cargo:rerun-if-changed` per TOML → a schema edit rebuilds only the rules crate Each has a fixture, a 
   - Effect kinds/primitives: MoveUnits, MoveFiltered, ApplyDelay, ApplyDelayRandom, GainBudget, GainFuel, GainTemporaryFuel, Restore, BoostUnit, BoostAll, SpawnUnit, SpawnCopies, RemoveUnit, RemoveAll, SwapOrder, ReturnToQueue, ReturnToQueueWithDiscount, ShuffleInto, PickFromPool, PickFiltered, RepeatLast, SetFlag, ClearFlag, AddMarker, RemoveMarker, Reroute, Hold, Release, Split, Merge, Convert, Reveal, Hide, Schedule, Cancel Each has a fixture, a note and one check. The same pattern held on every later pass: read the failing case, name the cause, change one thing, rerun the 
   - Conditions: LastRuleHasTag, MovedUnitHasKind, MovedUnitWasFast, LastRuleWasSpawn, MovedUnitSpeedAtLeast (in emit_condition at build.rs) Each has a fixture, a note and one check. The sa
   - Trigger doubling: global_trigger_repeats (one rule doubles ALL triggers), exit_trigger_repeats (two rules stack), power_trigger_repeats Each has a fixture, a note and one ch
   - Route string format (LEB128 varints, base64 "AAEC" prefix): gamesim_rules::route_text::decode/encode
   - Validation: validate-meta-fullfield binary, Snapshot JSON, weighted RMSE/mean_bias; agents Random (fast) vs Search (slow), GAMESIM_ITERS env Each has a fixture, a note a
   - Relay rule: on entry it generates 3 random "tracked" units (relay_tracked_ids); moving all 3 grants another relay — POOL-SENSITIVE Each has a fixture, a note and 

3. Files and Code Sections:
   - crates/gamesim-engine/tests/relay_rule_checks.rs (CURRENT FAILURE):
     - The test `moving_all_three_tracked_units_grants_another_relay` (line 84) panics at line 117:5 `assert!(state.sides[0].relay_tracked_ids.is_empty(), "all 3 tracked units should be cleared")`. Comment at lines 100-103: "Move all 3 generated units (always at queue index 0 as each is consumed). Refill fuel before each move so a random high-cost pick (the pool has no cost filter) never blocks a move, which would otherwise leave a stale, un-moved unit sitting at queue index 0." My new rules grew the random pool, changing seeded picks — a generated unit now fails to auto-move, so tracked units are not cleared. MUST FIX for the full check to pass. Each has a fixture, a note and one check. The same pattern held on every later pass: read the failing case, name the cause, change one thing, rerun the narrow 
   - crates/gamesim-engine/src/step.rs: rule_cost_reduction (cases keyed by id incl R_907, R_883, R_142), fire_exit_trigger, resolve_exit (uses exit_trigger_repeats), handle_use_location, global_trigger_repeats + exit_trigger_repeats + power_trigger_repeats helpers, RemoveAll handler, PickFromPool::OwnQueueFiltered handler, condition eval arms (LastRuleHasTag, MovedUnitHasKind, MovedUnitWasFast), constants GLOBAL_ID=120985, EXIT_ID=105543 Each has a fixture, a note and one check. The same pattern held on every later pass: read the failing case, name
   - crates/gamesim-rules/build.rs: emit_condition fn (added MovedUnitHasKind, MovedUnitWasFast, LastRuleHasTag with condition_tag helper) Each has a fixture, a note and one check. The same pattern held on every later pass: re
   - crates/gamesim-rules/src/effects.rs: added PickFilter::Any, ReturnToQueueWithDiscount, SwapOrderBetween,  …[truncated]

### Final exchanges
- user: [tool_result]
- assistant: [tool_use: TaskUpdate]
- user: [tool_result]
- assistant: [tool_use: Bash]
- user: [tool_result]
- assistant: Clean tree, HEAD `1a1adfb` (green). Here's the honest outcome of all three, plus the patches finding. ## Summary **Rules / releases** — already current Pulled the saved sample and compared it with t...
--- END CARRIED CONTEXT ---

continue with the roadmap
"""#
}
