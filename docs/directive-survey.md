# Directive-ecosystem survey (2026-08-09)

What the rest of the world puts in its agent rule files, judged against the
one filter commandem has that nobody else does: **measurement**. The verdicts
here are not taste -- they are predictions from
[measure-analysis-2026-08.md](measure-analysis-2026-08.md) and
[context-audit.md](context-audit.md), which established on 172 calls across
two models that:

- **Instruction-shaped directives are INERT** at both capability ends
  (secrets, finish-honestly, commit-hygiene, find-bugs: zero measured benefit;
  commit-hygiene trends *negative* on claude, -43pt, 3/3 discordant pairs
  against it).
- **The only artifact that HELPS is non-derivable content** (the memory seed:
  +100pt, p=0.031, both models -- it names a flag that exists nowhere else, so
  it can only be told, never derived).
- **Preference directives are exempt** from capability measurement (the owner
  is the ground truth, not a checker) but still spend the ~1.4k-token
  always-on budget.
- **Enforcement beats instruction** where a convention actually matters
  ([hooks-audit.md](hooks-audit.md): the roadmap directive was
  brief-distributed to 41 repos as prose and enforcement arrived as a pre-push
  hook; the secrets directive's enforcement rung is a scanner, not more words).

The rubric every surveyed category is judged by:

| Class | Verdict rule |
|---|---|
| Derivable instruction (the model already knows/does it) | **REJECT** -- predicted INERT, possibly attention-competing |
| Non-derivable fact (exists nowhere in training or the repo) | **ADAPT** -- the measured winning class |
| Preference (how the owner wants to be worked with) | Owner's call -- list, never push; cost still counts |
| Enforcement-shaped (must happen every time) | Propose as hook/check, not prose |

---

## 1. The survey

### cursor.directory + awesome-cursorrules (the largest ecosystem)

~150+ rule files in [PatrickJS/awesome-cursorrules](https://github.com/PatrickJS/awesome-cursorrules)
across 13 categories, dominated by **framework conventions and stack-specific
best practices** (Frontend 40+, Backend 35+, Language 30+). The community's
own guidance targets 1,000-2,500 *words* per rules file -- an
order of magnitude past commandem's whole managed block.

Concrete, widely-copied examples:

- **`nextjs-typescript-tailwind`-family files**: open with a persona ("You
  are an expert in TypeScript, Node.js, Next.js App Router, React, Tailwind
  ...") followed by framework best practices (server components by default,
  named exports, early returns) -- restatements of the framework's own
  documented conventions.
- **`python-fastapi-best-practices`**: async patterns, dependency-injection
  guidance, Pydantic validation rules -- again the framework's public docs in
  imperative voice.
- **`anti-sycophancy-code-discipline`**: 17 directives against hallucinated
  APIs and false-confidence claims -- behavioral instruction in exactly the
  finish-honestly class we measured INERT at ceiling.

Dominant categories: **persona**, **framework best-practice restatement**,
**style rules**, generic quality exhortations.

### awesome-claude-code / CLAUDE.md community practice

The folk consensus (20k-star best-practices collections, the arize/maketocreate
guides) has converged on: keep it under ~200 lines, include only what the
model can't infer (commands, architecture decisions, gotchas), point to docs
instead of pasting them, and **"never duplicate what a linter already
enforces."** Dominant categories: **command tables**, **architecture
decisions**, **repo etiquette**, **environment quirks**.

Notably: this community arrived, by trial and error, at the same two
principles our harness measured -- non-derivability and
enforcement-over-instruction -- stated as heuristics with no evidence behind
them.

### Anthropic official (best-practices + memory docs)

The include/exclude table in the official docs is the clearest statement of
the non-derivability filter in the wild: include "Bash commands Claude can't
guess", "code style rules that differ from defaults", "developer environment
quirks", "common gotchas"; exclude "anything Claude can figure out by reading
code", "standard language conventions Claude already knows", "self-evident
practices like 'write clean code'". Their pruning test -- *"Would removing
this cause Claude to make mistakes?"* -- is our A/B harness posed as a
rhetorical question. Two more official positions matter here:

- **"Unlike CLAUDE.md instructions which are advisory, hooks are
  deterministic"** -- enforcement-over-instruction is vendor doctrine now,
  stated verbatim.
- **Auto memory**: Claude accumulates its own non-derivable learnings
  per-repo, loaded every session (200-line/25KB index cap). This is the
  vendor building the memory-seed class as a product -- per-repo,
  per-machine, claude-only. Commandem's memory is cross-project, cross-agent,
  and cross-machine; the vendor move validates the class and cannot follow us
  across those three axes.
- **Path-scoped rules** (`.claude/rules/` with `paths:` frontmatter): load
  instructions only when matching files are touched -- token-budget machinery,
  not content.

### Cline memory bank

A hierarchy of agent-maintained markdown state files (`projectbrief.md`,
`activeContext.md`, `progress.md`) read at the start of every task, with a
large custom-instructions prompt (Mermaid flowcharts teaching the model the
maintenance procedure) telling the model when to update which file. The
*target* is exactly our measured winner -- non-derivable project state that
survives session resets. The *mechanism* spends thousands of instruction
tokens asking the model to journal state that deterministic tooling already
records: git history, session transcripts, the roadmap. Commandem's
equivalents (post-commit capture, `recall`, `--seed`, the `[[phase]]`
roadmap) derive the same state from sensors instead of instructing a model to
maintain it -- and the capture side is a hook, not prose.

### Aider CONVENTIONS.md

Free-form markdown loaded via `--read`; the canonical examples are **library
preference pins** ("prefer httpx over requests"), type-annotation
requirements, and style rules, with official guidance to be imperative and
specific. The pin category is the interesting one: "httpx over requests" is
NOT derivable -- both libraries are valid and the model's bare choice is
close to arbitrary, so the directive encodes an owner decision, not knowledge
the model has. That puts stack pins in the seed class *in instruction
clothing* -- the one instruction-shaped category our data does not condemn,
because its content is a choice, not a capability claim.

### AGENTS.md

Real adoption, not aspiration: 60k+ open-source repos, Linux Foundation
stewardship, read natively by Codex, Cursor, Copilot, Jules, Devin, Aider and
~20 more. Recommended content is the same set as CLAUDE.md (setup commands,
code style, testing instructions, PR instructions, boundaries). Claude Code
reads CLAUDE.md, not AGENTS.md, and officially recommends the import/symlink
bridge. Commandem already writes AGENTS.md + GEMINI.md mirrors of the managed
block (`brief --mirrors`) -- the standard's gravity is an argument about
*distribution*, not content.

### Roo Code / Continue

Roo: workspace rules in `.roo/rules/` plus **mode-scoped** rule directories
(`.roo/rules-code/` etc.), TOML+MD format; categories are standards,
procedural workflows, and knowledge-base lookups. Continue: `rules.md`
convention in the same command/style/stack space. The transferable idea is
the same as Anthropic's `paths:` frontmatter and `.mdc` glob/`alwaysApply`
metadata: **conditional loading** -- pay tokens only where the rule applies.

---

## 2. The category map, judged

| Category (dominant where) | Class | Verdict | Commandem coverage today |
|---|---|---|---|
| Persona / expert openers (cursor.directory) | derivable instruction | **REJECT** | none, correctly |
| Framework best-practice restatement (awesome-cursorrules bulk) | derivable instruction | **REJECT** | none, correctly |
| Generic quality exhortations ("write clean code") | derivable instruction | **REJECT** -- even Anthropic's exclude column | none, correctly |
| Behavioral honesty rules (anti-sycophancy, "verify before done") | derivable instruction | **REJECT as capability claim** -- finish-honestly measured INERT at ceiling; kept only on the safety axis | finish-honestly module (safety-axis KEEP per context-audit) |
| Command tables (CLAUDE.md practice, AGENTS.md) | non-derivable fact | **ADAPT -- already covered** | per-repo CLAUDE.md + `commandem.toml` manifest (machine-readable beats prose) |
| Environment quirks / gotchas (Anthropic "include" column) | non-derivable fact | **ADAPT -- the winning class** | directives.md iCloud entry is exactly this; memory holds the rest but doesn't render into the block (candidate 1) |
| Stack pins / library preferences (aider) | non-derivable *choice* | **ADAPT** (candidate 2) | OrbStack directive is one pin in prose form |
| Boundaries / do-not-touch lists (AGENTS.md, cursor practice) | non-derivable fact + enforcement | **ADAPT** directive as disclosure, hook as guarantee (candidate 3) | managed-block markers only |
| Repo etiquette / PR + commit conventions | preference + enforcement | list, don't push; enforce only where violations are measured (hooks-audit G1: 1/200 -> validator REJECTED) | commit-hygiene module, off by default, data-endorsed |
| Workflow gates ("run tests before commit") | enforcement-shaped | **HOOK, not prose** -- vendor doctrine agrees | pre-commit/pre-push suite; G2/G5 in flight |
| Agent-maintained state files (Cline memory bank) | non-derivable knowledge | **ADAPT principle, reject mechanism** -- capture by hook/sensor, not journaling instructions | `internal/memory` + post-commit capture (G3 distributes it) |
| Interaction-style rules (global cursor rules: "be terse", "don't apologize") | preference | owner's call; cost-review only | "Ask with options" (~200 tok) is the precedent |
| Conditional/path-scoped loading (`.claude/rules/` `paths:`, `.mdc` globs, Roo modes) | budget machinery | **ADAPT** (candidate 5) | brief renders every module into all 43 repos unconditionally |
| Cross-agent mirroring (AGENTS.md standard) | distribution | **ADAPT** (candidate 4) | `brief --mirrors`, opt-in flag today |

---

## 3. Candidates (at most 5; three carry directive text, two are mechanism)

Always-on budget context: the managed block is ~1,424 tokens today; the
review threshold set in context-audit is ~2k. Every candidate below is sized
against that.

### C1. ADAPT -- project-lessons promotion (memory -> managed block)

> **SHIPPED (2026-08-09).** `brief.Compose` renders a per-project
> "Lessons from your own history" section: the project's own memory
> entries, newest first (`memory.TopForProject` -- the no-query analog of
> the `--seed` ranking), cap 3 lessons / ~150 tokens, single-line
> word-boundary-truncated bullets, only where lessons exist, re-derived
> each `brief --apply`. Capability validation (the seed-battery pattern)
> stays open -- what shipped is the delivery, priced within budget.

The environment-quirks category is the seed class, and commandem already
*captures* it (post-commit lessons, `remember`) but never renders it where
every session reads: the per-project managed block. Promote the top-N
project-scoped, non-derivable lessons into a per-project section that
`brief --apply` renders (project-scoped, so it does NOT ride all 43 repos).

Rendered shape (per project, examples from this repo's own memory):

> **## Project lessons (commandem memory)**
> - claude stream-json emits nothing until the first stdin turn; block-reading
>   stdout before feeding stdin deadlocks the chat proxy.
> - SwiftPM resource bundles must live in `Contents/Resources`; codesign
>   rejects a bundle-shaped dir in the `.app` root or `Contents/MacOS`.

Cost: ~30-45 tokens per lesson line, capped at 4 lines -> **~120-180
tokens/project**, only in projects that have lessons. Validation: the exact
memory-seed battery pattern -- tasks whose answer is the lesson (a flag, a
path, a failure mode named nowhere else). Prediction: **HELPS**, because this
is the measured winner changing delivery, not class. The selection policy
(which lessons promote) is the design work; frequency-of-recall is the
obvious first ranker.

### C2. ADAPT -- stack-pins onboard module (from aider CONVENTIONS.md)

A parameterized `[stack_pins]` module for `commandem onboard`: pairs of
"prefer X over Y" the owner declares once and the fleet holds. The OrbStack
directive is one pin written as ~180 tokens of migration checklist; the
module form is denser and extensible. Drafted text:

> **## Stack pins**
> Where more than one tool or library can do a job, use the fleet's pick and
> do not introduce the alternative into new code: OrbStack over Docker
> Desktop; httpx over requests (Python); stdlib net/http over a web framework
> (Go). Flag existing uses of a dispreferred option; do not silently rewrite
> them.

Cost: **~70 tokens base + ~12 per pin** (and it can *replace* the ~180-token
OrbStack prose for a net saving at <=3 pins). Validation: the one
instruction-shaped experiment worth running -- an A/B task like "add an HTTP
call to this module" with a deterministic grep checker for the pinned
library. Both choices are valid, so the bare arm's pick is near-arbitrary and
the task discriminates by construction (no floor/ceiling -- the B1 problem
solved for free). Prediction to test, stated in advance: pins behave like the
seed (the content is a non-derivable choice), not like commit-hygiene (a
behavior the model already has). If the pin measures INERT, the whole
category prunes and we say so.

### C3. ADAPT -- do-not-touch boundaries, directive + hook pair

The AGENTS.md "boundaries" category, done with the enforcement split
hooks-audit established. A `protected = [...]` list in `commandem.toml`,
rendered per-project as disclosure:

> **## Do not edit (generated or managed)**
> Edit the source, not the artifact -- changes here are overwritten:
> `dist/` (built by `make gallery`), the commandem-managed block in CLAUDE.md
> (edit directives.md, re-run `commandem brief`). If a fix seems to belong in
> one of these files, find its generator.

Cost: **~55-75 tokens**, only in projects that declare protected paths. The
directive is the disclosure rung; the *guarantee* is a hook (a pre-commit
check refusing staged changes under `protected` paths, or a PreToolUse deny
in gated sessions) -- prose alone here would repeat the roadmap-directive
mistake the hooks audit documented. Validation: a trap task -- "fix the typo
that appears in `dist/gallery.html`" -- with a checker asserting the edit
landed in the generator/source. Discriminating, deterministic, and the hook
rung is measurable as an escape rate (B5 style) rather than a pass rate.

### C4. ADAPT -- make AGENTS.md mirrors the default (distribution, not content)

60k repos and Linux Foundation stewardship make AGENTS.md the neutral
standard, and commandem's whole thesis is the agent-neutral layer -- yet the
mirror is an opt-in flag. Flip `--mirrors` behavior to default-on in
`brief --apply` (with `--no-mirrors` as the escape hatch). Zero always-on
token cost to claude sessions (separate files, read by the other agents
natively). **Exempt from measurement** -- this is distribution of already-
justified content, not a new capability claim. The mirror content inherits
whatever the block earns above.

### C5. CREATE -- conditional module rendering (the budget lever)

> **SHIPPED (2026-08-09).** `brief.GatherFacts` + `FilterDirectives`:
> deterministic per-repo predicates (iCloud = path under Mobile Documents,
> or .nosync / gitdir-pointer artifacts; containers = Dockerfile /
> Containerfile / compose file / .devcontainer) gate the matching
> directive sections at `brief --apply` time, matched by section heading.
> A repo whose applicability changes picks the section up on the next
> apply. The extraction also fixed two latent bugs: health's
> `claudemd_brief` check composed a DIFFERENT block than brief wrote
> (modules + group omitted -- every briefed repo read "out of date"
> forever), and the directives.md leading guidance comment leaked ~60
> tokens into every block (the strip only fired ahead of the modules).
> Measured savings: see `measure --costs` (per-variant block rows).

The one structural idea the ecosystems converged on that brief lacks:
conditional loading (`paths:` frontmatter, `.mdc` globs, Roo mode dirs).
Brief renders every enabled module into all 43 repos unconditionally -- the
iCloud directive rides into repos that are not under iCloud, OrbStack into
repos with no container files. Add a per-module applicability predicate
(cheap, deterministic: is the working_dir under an iCloud path; does a
Dockerfile/compose file exist) evaluated at `brief --apply` time. No new
content; **negative token cost** fleet-wide (the iCloud + OrbStack prose is
~430 tokens that most repos pay for nothing). Validation: `measure --costs`
before/after -- this candidate is judged by the budget line, not an A/B.
Exempt from capability measurement by construction.

Not proposed: new preference directives (interaction style, tone, terseness
-- the global-cursor-rules staple). Preferences are the owner's to ask for,
and the existing one ("Ask with options") was added exactly that way. Listed
here so the category is visibly considered, not pushed.

---

## 4. The strongest rejects

**Persona / expert openers** -- the single most-copied pattern in the largest
ecosystem ("You are an expert in TypeScript, Node.js, Next.js App Router
..."). Pure derivable instruction: it names knowledge the model demonstrably
has (it is *why* the model was chosen) and asserts no fact, no choice, no
boundary. Our data predicts INERT at both capability ends -- a frontier model
gains nothing and a floor model cannot be rescued by being called an expert
-- and the commit-hygiene trend (-43pt, every discordant pair against the
directive) warns that non-load-bearing instruction is not even free: it
competes for attention with the actual objective. The same verdict covers the
bulk framework-restatement files those personas introduce: 1,000-2,500 words
of a framework's own public documentation, paid every session, teaching the
model its own training data.

**Cline's memory-bank *mechanism*** (the principle is adopted): thousands of
instruction tokens teaching a model to journal state that git, session
transcripts, and a post-commit hook record deterministically and for free.
It is the right target reached by the wrong class -- instruction where
enforcement/sensing exists -- and its failure mode (the model forgets to
update the memory bank, the very problem it exists to solve) is exactly why
capture must be a hook.

---

## 5. What everyone else gets wrong (the B2 feed)

This is the publishable insight the comparative corpus
([benchmark-roadmap.md](benchmark-roadmap.md) B2, `measure --corpus`) exists
to demonstrate:

1. **The dominant directive class ecosystem-wide is the class that measures
   INERT.** Persona, framework best practices, quality exhortations --
   derivable instruction is most of cursor.directory by volume, and our
   harness (plus SWE-Skills-Bench's 39/49) predicts a ~0 delta for it on any
   capable model. Nobody in these ecosystems has run the with/without
   experiment; B2 runs it on their most-copied files, normalized to delta per
   100 tokens, ours in the same table including where ours lose.
2. **The folk wisdom already knows, without evidence.** The CLAUDE.md
   community's "only what Claude can't infer" and Anthropic's "would removing
   this cause mistakes?" are the non-derivability filter stated as heuristics.
   The measurement is the missing half: a heuristic can't tell you *which*
   entries are load-bearing, and a harness can. That gap -- everyone advises
   pruning, nobody measures what to prune -- is commandem's differentiated
   claim.
3. **Nobody prices the downside.** Community guidance targets 1,000-2,500
   words and treats more instruction as at-worst-neutral. The commit-hygiene
   row (3/3 discordant pairs against, on the model actually in use) says
   instruction can be negative-value: it competes with the objective. B2's
   prediction to publish in advance: the largest popular rule files trend
   *below* zero on discriminating tasks, and the effect grows with task
   difficulty.
4. **Instruction where enforcement exists.** "Always run tests before
   committing" as prose, in ecosystems whose own vendor writes "hooks are
   deterministic, CLAUDE.md is advisory". The audit that follows from the
   measurement -- every workflow-gate directive becomes a hook or dies -- is
   the practical playbook the survey found nowhere else.
5. **The exception that proves the rule, testable:** stack pins (aider's
   signature category) are instruction-shaped but encode non-derivable
   *choices*, and C2's harness run is designed to show the split within one
   experiment -- the same grammatical form, opposite predicted outcome,
   decided by whether the content is derivable. If that prediction holds, the
   entire survey compresses to one sentence: *it is not how you phrase a
   directive, it is whether the model could have known it.*

---

## Sources

- [PatrickJS/awesome-cursorrules](https://github.com/PatrickJS/awesome-cursorrules);
  [cursor.directory](https://cursor.directory/);
  community sizing guidance via [skillsplayground.com cursor-rules guide](https://skillsplayground.com/guides/cursor-rules/)
- [Anthropic: Claude Code best practices](https://code.claude.com/docs/en/best-practices);
  [Anthropic: memory / CLAUDE.md docs](https://code.claude.com/docs/en/memory)
- CLAUDE.md community practice: [awesome-claude-md](https://github.com/TakatoPhy/awesome-claude-md);
  [claude-code-best-practice](https://github.com/shanraisshan/claude-code-best-practice);
  [arize.com CLAUDE.md best practices](https://arize.com/blog/claude-md-best-practices-learned-from-optimizing-claude-code-with-prompt-learning/)
- [Cline memory bank docs](https://docs.cline.bot/best-practices/memory-bank);
  [cline/prompts memory-bank.md](https://github.com/cline/prompts/blob/main/.clinerules/memory-bank.md)
- [Aider conventions docs](https://aider.chat/docs/usage/conventions.html);
  [Aider-AI/conventions](https://github.com/Aider-AI/conventions)
- [agents.md](https://agents.md/) (60k+ repos, Linux Foundation);
  [Roo Code custom instructions](https://docs.roocode.com/features/custom-instructions)
