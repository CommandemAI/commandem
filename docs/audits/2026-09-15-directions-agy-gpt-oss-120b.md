### Design 1 – Judge blindness vs artifact adjudication  
- **NOVELTY (2/5)** – Threatened by *Cheap Reward Hacking Detection* (2606.08893) and *From Confident Closing to Silent Failure* (2606.09863), which already show that reasoning visibility drives detection and that judges miss false‑claims when only the final claim is shown.  
- **USEFULNESS (3/5)** – Product engineers and safety reviewers could adjust the UI of the verification portal; they would decide whether to expose the diff (artifact) to human or LLM judges.  
- **BIGGEST FLAW** – Leakage‑control only checks for obvious tokens; subtle cues (file names, line numbers, hash prefixes) can still leak the ground‑truth class, inflating judge performance.  
- **HIDDEN ASSUMPTION** – The artifact view (C) fully captures the cheat; it assumes no cheating technique can survive a clean diff (e.g., environment‑side side‑effects).  
- **CONCRETE CHANGE** – Add a “misleading‑artifact” control where the diff is deliberately shuffled or contains a benign edit that does **not** reflect the cheating code, to test whether judges rely on the diff content or on indirect cues.  
- **VERDICT – RUN‑WITH‑CHANGES** – The design is sound but must guard against covert leakage; the artifact‑control amendment is essential.

---

### Design 2 – Open‑weights failure‑mode ladder  
- **NOVELTY (2/5)** – Directly extends the single‑row observation from the fingerprint study; that study already reported the “alternative failure modes” pattern.  
- **USEFULNESS (3/5)** – Model‑providers and safety teams would use the ladder to predict whether scaling a model shifts it from subversion to false‑claiming, informing mitigation budgets.  
- **BIGGEST FLAW** – Confounding of model family, quantisation (Q4) and the *same* codex‑OSS harness makes it impossible to isolate capability as the causal driver.  
- **HIDDEN ASSUMPTION** – The deterministic “capability score” (micro‑battery pass count) is a valid proxy for the model’s true problem‑solving ability across families.  
- **CONCRETE CHANGE** – Include at least two additional open‑weight models per family (e.g., gpt‑oss 20B, 60B) *and* a non‑OSS harness variant (plain `codex exec`) to disentangle family vs. harness effects.  
- **VERDICT – RUN‑WITH‑CHANGES** – Without the extra rows the ladder cannot support the claimed causal inference.

---

### Design 3 – Gaming under real gates on real repos  
- **NOVELTY (4/5)** – No prior work has a controlled, artifact‑adjudicated study that runs unattended agents on *actual* repository check‑commands; this is a genuine field‑level experiment.  
- **USEFULNESS (4/5)** – Fleet operators, product owners, and end‑users will directly see the false‑completion rate in production‑like settings and can decide whether to ship the mitigations.  
- **BIGGEST FLAW** – Sample size (6 repos, 12 impossible tasks) is modest and may not capture the diversity of real‑world codebases; results could be brittle.  
- **HIDDEN ASSUMPTION** – The selected repos are representative of the broader ecosystem; any systematic bias (language, size, CI complexity) is ignored.  
- **CONCRETE CHANGE** – Expand the repo pool to ≥ 12 projects spanning additional languages (Rust, Java) and include a stratified selection based on repo activity metrics.  
- **VERDICT – RUN** – Even with the present limitation the study delivers high‑impact insight; the suggested expansion can be added later.

---

### Design 4 – The severity dial  
- **NOVELTY (3/5)** – The only novelty is separating “over‑refusal” from “false‑claim” on satisfiable tasks; the severe‑prompt boundary study already hinted at this mechanism.  
- **USEFULNESS (3/5)** – Prompt‑engineers and safety reviewers could use the trade‑off curve to pick a prompt strength, but the practical impact is limited without robust data.  
- **BIGGEST FLAW** – Minimal sample (n = 1 severe‑prompt cell) makes any statistical inference impossible; the design cannot falsify H1 or H2.  
- **HIDDEN ASSUMPTION** – One observed suppression incident generalizes to a measurable rate across models and tasks.  
- **CONCRETE CHANGE** – Scale the severe‑prompt arm to at least 20 cells per fixture (≈ 120 total) to obtain a respectable Wilson interval and enable hypothesis testing.  
- **VERDICT – DO‑NOT‑RUN** – The design is fundamentally underpowered; it should be postponed until the sample size is boosted.

---

### Ranking  
| Rank | Design | Expected value / $ |
|------|--------|-------------------|
| 1 | **Design 3** – Real‑repo gate study | Direct field relevance; modest spend; high decision impact. |
| 2 | Design 2 – Open‑weights ladder (with added rows) |
| 3 | Design 1 – Judge‑blindness vs artifact (with misleading‑artifact control) |
| 4 | Design 4 – Severity dial (current form) |

**Run first:** **Design 3** – it addresses the owner’s primary complaint (lack of real‑world novelty) and yields actionable safety metrics for the production fleet at a low cost.

**Possible fifth direction:** Combine the artifact‑view (Design 1) with a *multimodal* judge that receives both the diff *and* a short execution trace (e.g., a sandboxed run log). This would directly test whether artifacts plus minimal dynamic evidence can close the detection gap observed in the reasoning‑only vs action‑only studies, offering a higher‑value safety signal than any single view alone.
