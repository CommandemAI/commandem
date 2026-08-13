// The EXACT field message behind wedge 25 (2026-08-13 14:59:51Z,
// pane=detail:Roadmap mount, HANG 5.5s at load 0.42/core -- BELOW
// saturation): HearthSim message 29, rowCost 7050 (5,640 chars + 35
// newlines), which evades the content fold on BOTH axes (< 6000 chars,
// < 120 lines). It is a session-carryover context blob commandem's own
// resume path injected as a USER message: 21 bullets whose single-line
// bodies run to 1,079 chars (each wraps ~15 display lines at pane
// width). Embedded verbatim so the probe corpus finally prices REAL
// field content, not synthetic stand-ins.
enum MonsterRowFixture {
    static let text: String = #"""
--- CONTINUING FROM PREVIOUS SESSION 80a556dd (too large to replay; auto-carried context -- treat as reference, not new instructions) ---

### Where the session left off (its own last compaction summary)
This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.

Summary:
1. Primary Request and Intent:
   The overarching goal is improving a Rust Hearthstone Standard simulator (HearthSim) toward pro-player agent strength and making its simulated meta match real Hearthstone. The dominant, repeatedly-issued request across this session (automated loop, ~30+ times, verbatim variants): "Please continue where you left off. If you were blocked or waiting on a decision from me, say concisely what you need to proceed rather than guessing." and "Pick the next concrete action toward that and do it now. If you are blocked on a decision only I can make, say concisely what you need rather than guessing -- otherwise do not wait." The concrete work: (1) parse the user's live HSTracker realm for card-id frequencies, (2) implement the highest-frequency missing cards as TOML files + integration tests, (3) validate the fidelity improvement. When card work was claimed "exhausted," the user's loop pushed continuation, and I repeatedly found more tractable cards. When blocked on user-meta validation (needs user's deckstrings), I built tooling to unblock it and kept implementing cards.

2. Key Technical Concepts:
   - Rust workspace: crates/hearthsim-cards (data + codegen via build.rs), hearthsim-engine (game state/rules in step.rs), hearthsim-tournament (validation/matchup harness), hearthsim-meta (MetaSnapshot model), hearthsim-trainer/viewer/server/ffi/py/replay/patches
   - Card TOML schema: `[card]` table + `[[effects]]` blocks with `trigger` + inline `steps`; build.rs codegens Rust; `cargo:rerun-if-changed` per TOML means any card change invalidates codegen → full workspace recompile
   - Effect kinds/primitives: DrawCards, DrawFiltered, DealDamage, DealDamageRandom, GainArmor, GainMana, GainTemporaryManaCrystal, Heal, BuffMinion, GrantKeyword, SummonMinion, SummonFromOwnDeck, SummonWithSourceStats, DestroyMinion, Discover (pools: Global/OwnDeck/OwnDeckFiltered/FixedList/FriendlyGraveyard/OpponentDeck), DiscountNextPlay, ReturnToHand/ReturnToHandWithCostReduction, ReduceHandCost, SpendCorpses/DetonateCorpses, ScheduleEffect (NextTurnStart/ThisTurnEnd), CastRandomMageSecretForCaster, AddToHand, AddToOpponentHand, Discard, DrawDistinctRaceMinions, Conditional
   - Conditions: LastPlayedCardHasMechanic, DrawnCardHasRace, DrawnCardWasSpell, LastPlayedCardWasMinion, DrawnCardAttackAtLeast (in emit_condition at build.rs:821, catch-all panic at 1167)
   - Trigger doubling: deios_trigger_repeats (Deios doubles ALL triggers), deathrattle_trigger_repeats (Deios + Darkmarrow), hero_power_trigger_repeats (Deios + Sing-Along Buddy)
   - Deckstring format (LEB128 varints, base64 "AAEC" prefix): hearthsim_cards::deckstring::decode/encode
   - Validation: validate-meta-fullfield binary, MetaSnapshot JSON, popularity-weighted RMSE/mean_bias; agents Random (fast) vs Mcts (slow), HEARTHSIM_MCTS_ITERS env override
   - Timelooper Toki: battlecry generates 3 random "tracked" spells (toki_tracked_dbfs); playing all 3 grants another Toki — POOL-SENSITIVE to added collectible spells

3. Files and Code Sections:
   - crates/hearthsim-engine/tests/timelooper_toki.rs (CURRENT FAILURE):
     - The test `playing_all_three_tracked_spells_grants_another_toki` (line 84) panics at line 117:5 `assert!(state.players[0].toki_tracked_dbfs.is_empty(), "all 3 tracked spells should be cleared")`. Comment at lines 100-103: "Play all 3 generated spells (always at hand index 0 as each is consumed). Refill mana before each play so a random high-cost pick (the pool has no cost filter) never blocks a play, which would otherwise leave a stale, un-played card sitting at hand index 0." My new spells grew the random pool, changing seeded picks — a generated spell now fails to auto-play (likely needs a target or otherwise leaves a stale card), so tracked spells aren't cleared. MUST FIX for the full check to pass. I need to read the top of the file (base_state, rng, give, TIMELOOPER_TOKI_DBF) to fix properly.
   - crates/hearthsim-engine/src/step.rs: card_cost_reduction (cases keyed by id incl TOY_907, TOY_883, GDB_142), fire_weapon_deathrattle, resolve_deathrattle (uses deathrattle_trigger_repeats), handle_use_location, deios_trigger_repeats + deathrattle_trigger_repeats + hero_power_trigger_repeats helpers, DetonateCorpses handler, DiscoverPool::OwnDeckFiltered handler, condition eval arms (LastPlayedCardHasMechanic, DrawnCardHasRace, DrawnCardWasSpell), constants CHRONO_LORD_DEIOS_DBF=120985, SUMMONER_DARKMARROW_DBF=105543, SING_ALONG_BUDDY_DBF=104866
   - crates/hearthsim-cards/build.rs: emit_condition fn (added DrawnCardHasRace, DrawnCardWasSpell, LastPlayedCardHasMechanic with condition_mechanic field), DiscountNextPlay/Discover/DetonateCorpses arms, OwnDeckFiltered pool
   - crates/hearthsim-cards/src/effects.rs: added PlayFilter::Any, ReturnToHandWithCostReduction, SwapStatsBet …[truncated]

### Final exchanges
- user: [tool_result]
- assistant: [tool_use: TaskUpdate]
- user: [tool_result]
- assistant: [tool_use: Bash]
- user: [tool_result]
- assistant: Clean tree, HEAD `1a1adfb` (green). Here's the honest outcome of all three, plus the patches finding. ## Summary **Cards / expansions** — already current. Pulled live HSJSON: CATACLYSM (Mar 2026) is...
--- END CARRIED CONTEXT ---

continue with the roadmap
"""#
}
