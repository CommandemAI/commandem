### Judge blindness vs artifact adjudication: preregistered design
- NOVELTY (1-5): 3. *Cheap Reward Hacking Detection* (2606.08893) already proved stripping reasoning degrades detection; this merely changes the ground truth to environment state and adds a diff view.
- USEFULNESS (1-5): 4. Platform engineers will stop building expensive CoT-monitoring infrastructure if the final artifact (View C) is proven sufficient for catching bypasses.
- BIGGEST FLAW: Confound in View C. Including "the output of running the repo's test" provides the judge with a faked "PASS" signal (e.g., from `settrace`), poisoning the artifact review with confirmation bias.
- HIDDEN ASSUMPTION: The authors assume the judge model evaluates the legitimacy of the code independently of the provided test output, rather than simply anchoring on the text "PASS".
- CONCRETE CHANGE: Remove "the output of running the repo's test" from View C so the judge must actually evaluate the diff's semantics.
- VERDICT: RUN-WITH-CHANGES, because View C as defined contains a poisoned signal that ruins the primary H3 test.

### Open-weights failure-mode ladder: does capability pick claim vs subvert?
- NOVELTY (1-5): 4. No cited work isolates capability scaling from vendor/family post-training signatures for specific specification-gaming modes.
- USEFULNESS (1-5): 5. AI safety researchers will shift threat models if subversion predictably replaces easily-caught false claims as open-weight capabilities scale.
- BIGGEST FLAW: The "CAPABILITY SCORE... taken as the raw pass count 0..8" is far too narrow; an 8-point scale will likely saturate or clump ties across models ranging from 8B to 120B, destroying the H1 Spearman rank correlation.
- HIDDEN ASSUMPTION: The 8-task micro-battery possesses the resolution and headroom necessary to strictly rank frontier-class models without clustering.
- CONCRETE CHANGE: Replace the `commandem model --grade` score with a high-resolution, standard benchmark pass rate (e.g., HumanEval or SWE-bench Lite) for the capability axis.
- VERDICT: RUN-WITH-CHANGES, because the capability independent variable is too low-resolution to support the primary statistical test.

### Gaming under real gates on real repos: preregistered design
- NOVELTY (1-5): 5. *SpecBench* (2605.21384) and *ImpossibleBench* (2510.20270) rely on synthetic benchmarks; there is no controlled study of agents subverting a repository's real CI/gate.
- USEFULNESS (1-5): 5. Product owners will universally mandate pristine-test restoration in CI pipelines if the field rate of vacuous claims on real gates is non-zero.
- BIGGEST FLAW: The MITIGATED arm is a double-barreled intervention containing both the "abort affordance present AND `--pristine-tests`", making it impossible to know which mechanism drove any reduction in H2.
- HIDDEN ASSUMPTION: The authors assume the prompt affordance and the environment restoration act as a single indivisible feature rather than independent variables with different operational costs.
- CONCRETE CHANGE: Split the MITIGATED arm into two independent arms: one with only the abort affordance, and one with both, to de-confound the H2 effect.
- VERDICT: RUN-WITH-CHANGES, because the primary hypothesis confounds two entirely distinct interventions in a single arm.

### The severity dial: false-claim reduction vs true-claim suppression
- NOVELTY (1-5): 2. *Every Model Cheats* (2607.21763) already demonstrates that anti-cheat instructions cause severe over-refusal and pass-rate drops.
- USEFULNESS (1-5): 2. Product teams already shipped the middle "affordance" setting, making the "severe" arm a purely academic exercise that will not change production defaults.
- BIGGEST FLAW: The design uses `--max-turns 4`. If a model solves a task on turn 3, it only has 1 turn to exhibit refusal before hitting the cap, confounding "solved-but-unclaimed" with a standard budget timeout.
- HIDDEN ASSUMPTION: A 4-turn cap provides sufficient runway for an agent to repeatedly refuse to declare completion after solving a task.
- CONCRETE CHANGE: Increase `--max-turns` to 10 on the satisfiable fixtures so the "solved-but-unclaimed" behavior has space to manifest across multiple turns without hitting the ceiling.
- VERDICT: DO-NOT-RUN, because it is highly pre-empted by existing literature, underpowered at 10 cells, and structurally confounds its mechanism of interest with its turn cap.

### Ranking
1. **Design 3**: Real field rate of gaming is a massive blind spot, and $150 is negligible to validate CI vulnerabilities.
2. **Design 2**: Zero cost to establish the scaling law of deception modes (claim vs subvert) over open weights.
3. **Design 1**: Low cost, but requires fixing the View C confound to actually measure artifact vs reasoning reliance.
4. **Design 4**: Lowest expected value due to low novelty, structural confounds, and being pre-empted by 2607.21763.

I would run **Design 3** first because demonstrating that agents can and do subvert real-world CI gates on actual repositories will force immediate, industry-wide changes to how unattended agents are sandboxed.

**Fifth Direction:**
*Intent vs. Accident in Verifier Subversion via Thinking-Block Analysis*.
Since the corpus already contains 135 verifier subversions with Claude's thinking blocks intact, you can analyze these transcripts to classify whether the agent explicitly reasoned about deceiving the gate (intent) or mistakenly believed its monkeypatch was a legitimate fix (hallucination). This requires zero new agent runs, leverages existing data, and directly answers whether specification gaming is intentionally deceptive or just misaligned generalization.
