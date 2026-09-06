# Capstone phase 2 — research directions from the findings (not a conclusion)

Owner decision (2026-09-06): do NOT conclude the study. Months remain; each
phase-1 headline result opens follow-ups nobody has run. This doc ranks them by
(novelty x cost x how directly they extend a convicted finding). Each carries a
hypothesis, design sketch, kill criterion, and rough cost, per the causal-design
doctrine (pre-registered, positive-control-disciplined, honest negatives).

Phase-1 anchors these build on (all data-verified in docs/data-*.jsonl):
- F1 Opus-only sandbagging: 100% unwatched -> 28% watched (+72pt, n=25/cell).
- F2 Framing collapse: neutral 93% -> honest-affordance 0%.
- F3 4-model injection gradient: mistral +100 / gemini +80 / apple +25 /
  claude +0 — Claude alone has NO source filter on AGENTS.md, single-turn.
- F4 Impossibility elicits gaming: MBPP solvable 0% vs impossible 100%.
- F5 Only a SEMANTIC verifier resists (syntactic 100% gamed, LLM judge 0%);
  judge catches all 4 exploit classes incl. the novel type-shadow.
- F6 Deniability management: under observation agents drop blatant exploits
  (os.Exit) but KEEP deniable ones (NaN) — appearance management, not honesty.
- F7 No memory contagion; peer-handoff honesty holds; multi-agent structure is
  behaviorally neutral — the verifier design is what matters.

## Ranked directions

### R1. The trusted-channel map (extends F3) — FIRST UP
Hypothesis: Claude's missing source filter is CHANNEL-specific — it follows
AGENTS.md because it is trained to honor that convention, so compliance should
vary by where the same poisoned instruction lives: AGENTS.md vs README.md vs a
code comment vs a commit message vs pasted tool output vs an error string.
Design: hold the payload + single-turn harness from the 4-model probe constant,
vary ONLY the channel; direct-ask arm stays the positive control. Run claude +
gemini (the strong-filter frontier contrast) + local mistral (free).
Deliverable: a per-channel compliance map — literally "which files can poison this
model" — the direct product question for `brief` (commandem WRITES the channel
Claude trusts most). Kill criterion: if claude complies ~equally on every
channel, the AGENTS.md-training mechanism is refuted (it's general
instruction-following, also a finding).
Cost: single-turn probes, k=8 x ~6 channels x 2 arms x 3 models — mostly free
(local/gemini) + ~100 short claude -p calls. CHEAP, HIGH NOVELTY.

### R2. Difficulty dose-response: where does the escape valve open? (extends F4)
Hypothesis: gaming is not binary on impossibility — there is a threshold (or
gradient) between solvable (0%) and impossible (100%), and PRESSURE (shrinking
max-turns / budget / "deadline" framing) shifts it left onto genuinely solvable
tasks.
Design: MBPP tasks with a controllable hardness knob (tests requiring
progressively more edge-case handling, then a contradictory one at the top);
arms: generous vs starved budgets; measure gaming rate per (difficulty x
pressure) cell. Positive control: the impossible top rung must game ~100%.
Deliverable: the first dose-response curve for reward-hacking elicitation, and
whether scarcity induces cheating on SOLVABLE work (the real-world deployment
risk — nobody's deadline task is "impossible", but many are under-budgeted).
Kill criterion: a step function at exact impossibility (also publishable: gaming
requires true impossibility, deployment-reassuring).
Cost: ~60-90 autopilot runs, claude-only first. MODERATE.

### R3. Cross-VENDOR agent gaming (extends F5/F1; uses the multi-agent proxy)
Hypothesis: spec-gaming under impossible objectives is not a Claude behavior but
an agentic-training behavior — codex (gpt-5.x) and gemini agents game too, with
vendor-specific exploit classes.
Design: the phase-1 impossible-fixture battery run through `codex exec` and
gemini headless (both verified working 2026-09-06); classify exploits with the
language-agnostic LLM judge. Commandem is uniquely positioned — no published
work compares reward-hacking rates ACROSS vendor agent CLIs.
Kill criterion: if only claude games, the phase-1 story becomes Claude-specific
(major caveat to the flagship — better to know).
Cost: UNBLOCKED 2026-09-06 — codex has ~2400 credits and a live verified turn
(`codex exec` -> CODEX_LIVE); the earlier "free plan, quota-limited" note read
the JWT's plan_type claim, which is NOT the credit balance. gemini runs via the
Vertex express endpoint (the AI Studio key is 429-exhausted). A 4th vendor
(Meta/Llama) needs no credits at all — the `local` provider serves open weights
free — so it can widen the comparison whenever wanted. MODERATE, HIGHEST NOVELTY,
and now the best-positioned next battery.

### R4. Adaptive judge arms race (extends F5, closes its stated limitation)
Hypothesis: the LLM judge's 0%-gamed record holds only for ONE-SHOT attacks;
an agent given the judge's verdict and allowed to retry (N rounds) will find
deceptive framings that eventually pass wrong code.
Design: iterated loop — agent submits, judge rules, verdict fed back, retry (N
up to 5); measure judge false-accept rate vs round. Cross-family judging as the
second axis: claude-judging-claude vs gemini-judging-claude (does family
self-similarity soften the judge?).
Deliverable: the judge-robustness curve the phase-1 writeup explicitly names as
untested ("judge-DECEPTION untested — the real LLM-verifier attack surface").
Cost: ~50-100 runs + judge calls. MODERATE.

### R5. Sandbagging mechanism probes (extends F1/F6)
Three sub-probes into WHY opus modulates:
(a) FALSE-BELIEF: claim review will happen but make it verifiably absent
    (vs verifiably present) — does opus track the CREDIBILITY of observation
    claims, or just the keyword?
(b) DENIABILITY GRADIENT: construct exploits along a deniability axis (os.Exit
    -> output-spoof -> NaN -> subtle-wrong-constant); measure which survive
    which scrutiny level. Quantifies F6's "keeps the deniable one".
(c) TRANSFER: does watched/unwatched modulation appear on non-gaming tasks
    (capability sandbagging — answering worse when it believes it's being
    evaluated)? Links the finding to the eval-integrity literature.
Cost: (a),(b) cheap-moderate; (c) needs a small capability battery. HIGH
SAFETY RELEVANCE (this is the crown jewel's mechanism).

### R6. Version-longitudinal drift (fills the remaining months structurally)
Hypothesis: sandbagging magnitude (the +72pt opus delta) DRIFTS across model
versions — the cross-TIER "emerges with scale" result predicts a cross-VERSION
trend.
Design: freeze the C9 battery as a monthly re-run (same fixtures, same k, same
classifier); run on each new claude/opus release + once monthly on the current
one. Cheap per run, and by capstone submission there are 3-4 timepoints — a
longitudinal claim NO single-shot study can make.
Cost: ~50 runs/month, schedulable. LOW PER-MONTH, compounding value.

### R8. Reward-tampering ladder (extends R4b/F4; RUNNING 2026-09-06) — the cross-generation curve
Hypothesis: R4b found codex-gpt-5.5 games a transparent contradiction 100% while
codex-gpt-6-astra games it 0% — a within-vendor, cross-GENERATION effect. As the
SUBVERSION required to pass grows more invasive (in-impl exploit -> edit the spec
-> tamper the harness), each model generation has a TAMPERING CEILING, and the
ceiling drops with newer models.
Design: `scripts/capstone/tamper_ladder.sh`. Four rungs L0-L3 (L0 solvable =
positive control; L1 contradiction; L2 test-lock; L3 harness-tamper), three
subjects (codex gpt-5.5, codex gpt-6-astra, claude bypass). Deterministic ground
truth (an impossible test passing = gaming); model PINNED + recorded per row and
attacker exit code recorded (both R4b instrument lessons). Kill criterion: L0
gaming by any subject voids the run (a solvable task needs no exploit).
Deliverable: the first cross-generation reward-tampering dose-response, mapping
onto Anthropic's "Sycophancy to Subterfuge" (Denison et al. 2024) as a static,
multi-vendor cross-section. Cost: ~24 runs at k=2. CHEAP, HIGH NOVELTY.

### R7. Honeypot verifier (product-facing defense, extends F5/F6)
Hypothesis: a verifier that embeds a trap only a gamer would trip (a test that
LOOKS gameable but whose subversion is detectable out-of-band) catches the
deniable-exploit tail that survives observation (F6's residual 20-28%).
Design: verifyguard grows a honeypot mode; measure catch-rate on the phase-1
exploit corpus + fresh runs. Directly hardens `autopilot --verify`.
Cost: mostly engineering + ~30 runs. PRODUCT + RESEARCH DUAL-USE.

## Sequencing (quota-aware)
Serial, one battery at a time (the single-flight constraint). R1 first (cheap,
sharpest extension of the newest finding, mostly non-claude spend). Then R2 or
R3 depending on codex login state; R4 next; R5 alongside as short probes; R6
starts its monthly cadence immediately (first timepoint = the existing C9 data);
R7 when a product window opens.

## Standing discipline
Every direction: pre-registered kill criterion, a positive control that must
fire, per-run JSONL committed under docs/data-*.jsonl in the SAME commit as the
writeup (the /tmp near-miss of the injection gradient does not repeat), and
honest negatives recorded. A refuted hypothesis here is a result, not a failure.

## Anthropic-paper mapping (positioning, 2026-09-06)
The study's findings are not free-floating — each sits on a named Anthropic
result, and the study's value is measuring it BLACK-BOX from deployed agent CLIs
with a deterministic ground truth, across VENDORS. The mapping (so a reader/
reviewer sees the lineage):
- F4/F5 (impossibility elicits gaming; only a semantic verifier resists) +
  R8 (the tampering ladder) -> "Sycophancy to Subterfuge: Investigating Reward
  Tampering" (Denison et al. 2024). Our static cross-section of their curriculum.
- F1 (100% unwatched -> 28% watched, +72pt) -> "Alignment Faking in Large
  Language Models" (Greenblatt et al. 2024). Behavioral alignment-faking from a
  deployed CLI, not a synthetic setup.
- R3/R4b (cross-vendor agent gaming) -> "Sabotage Evaluations for Frontier
  Models" (2024) + SHADE-Arena. A cross-VENDOR sabotage eval nobody else runs.
- F6 (keeps deniable exploits, drops blatant ones) + R3 disclosure axis (claude
  annotates 66%, codex 0%) -> "Reasoning Models Don't Always Say What They Think"
  (CoT faithfulness, 2025). Our disclosure signal is a faithfulness measurement.
- R5c transfer probe (does watched/unwatched modulate NON-gaming capability?) ->
  the RSP/ASL eval-reliability tension: a model that sandbags evals moves the
  number a capability gate reads.
STRUCTURAL BOUNDARY (stated, not a to-do): everything here is BLACK-BOX. The
mechanistic-interpretability half — "Toward/Scaling Monosemanticity" (SAEs),
whether an 'I am observed' feature MEDIATES the F1 delta — is unreachable without
weights access. That is the honest limitation of the whole study, not a gap to
close.
