---
mission_id: m-c5179ff7
---
# Mission 531 design: Commandem product language and identity system

Status: roadmap vocabulary shipped; comprehension and broader rollout pending.
Recognition and task-finding checks (rollout step 3) ran as Mission 532 task
3; see `docs/vocabulary-recognition-audit.md` for the findings table and
recommendations, including a real collision this inventory did not catch
(the app's Matrix cross-project view vs. the pre-existing `transition`
"Matrix bridge" concept) and a narrower one on "Gate" (`deploy`'s readiness
gate vs. the `gate` verb's Proof Gate contract). Per the Mission's own
2026-09-25/2026-09-28/2026-10-07 comments, task 3's acceptance bar is a
human study with real participants; this audit and the earlier scripted
`make vocab-recognition` check are both agent-run proxies, so task 3 stays
open (`ask` state) pending an owner decision on whether proxy evidence now
suffices.

## Trigger

Fleet gives Commandem a memorable product concept, while newer
surfaces use generic or inconsistent labels such as history, graph/GNN, agent
runs, monitor, evidence, evaluations, and orchestration. Naming each screen in
isolation would create a themed glossary instead of a coherent product.

The brand system should make the operating model easier to learn and make the
Thursday story repeatable without renaming familiar actions into jargon.

## Brand architecture: Command + Proof

Commandem has two connected promises:

- **Command**: organize agents and direct work across projects, providers,
  accounts, and machines.
- **Proof**: define done, preserve evidence, expose limits, and test whether the
  system actually improves decisions.

The core sentence is:

> Commandem turns your agents into a Fleet. Campaigns organize Missions.
> Loadouts equip the Fleet. Dispatch sends the work. Proof Gates define done.
> Receipts show what happened.

### External positioning contract

The public category and the in-product metaphor have different jobs:

- **Category:** “The local-first orchestration layer for coding agents.” This
  says what Commandem is, identifies the coding-agent scope, and leaves room
  for deterministic gates and human control alongside agentic execution.
- **Differentiators:** local-first, provider-neutral, and evidence-backed.
- **Interface metaphor:** **Command Center**, reserved for the daily landing
  workspace rather than used as the product category.
- **Signature promise:** “Command your agents. Verify their work.”
- **Operating model:** **Command + Proof**.

“Agent orchestration” describes the category. “Agentic” describes work or
behavior when that distinction matters; **agentic orchestrator** is not the
primary product noun because it implies the orchestrator itself is an
autonomous agent and hides Commandem's deterministic policy and evidence
layers. “Sovereign” is also not a primary claim: Commandem state is local, but
configured model providers and integrations still receive selected data.

## Product vocabulary

| Concept | Product term | Plain-language support |
| --- | --- | --- |
| Daily landing workspace | **Command Center** | Home and Needs You |
| Agents, models, accounts, and nodes | **Fleet** | Available execution resources |
| Roadmap goal | **Campaign** | The outcome a sequence of work supports |
| Roadmap work unit | **Mission** | A bounded unit of work toward a Campaign |
| Reusable routing/security/tool configuration | **Loadout** | How a Mission should run |
| Starting or routing work | **Dispatch** | Queue and run work |
| Cross-agent relationship view | **Matrix** | Projects, agents, chats, runs, context, and evidence—connected |
| Completion contract | **Proof Gate** | What counts as done |
| Evidence-backed run result | **Receipt** | What was checked and established |
| Evaluations and controlled experiments | **Experiments** | Test agents, gates, and workflows |
| Fleet-wide operational state | **Monitor** | Health, activity, and recovery |
| One-run causal reconstruction | **Replay** | What happened and why it is known |
| Work requiring human judgment | **Needs You** | Approvals, review, and blockers |

Plan, Chat, Runs, Settings, Stop, Retry, Approve, Open diff, and other familiar
task labels remain plain. Branded nouns appear in page titles, onboarding,
navigation descriptions, empty states, documentation, and presentation copy;
they do not obscure basic controls.

### Roadmap compatibility contract

Mission and Campaign are the canonical terms at every boundary. New manifests
write `[[mission]]`, `[[campaign]]`, and `campaign =`; JSON emits `missions`,
`campaigns`, and `missions_done`; the CLI exposes `--add-campaign`,
`--set-campaign`, and `--rm-campaign`. Existing `[[phase]]`/`[[milestone]]`
manifests and old CLI flags remain read/input aliases and migrate on the next
roadmap write. New chat references use `Mission 4`, `#4`, `Campaign 2`, and
`C2`; legacy `phase 4`, `milestone 2`, and `M2` references continue to resolve.

### Architecture contract

Mission and Campaign are also the internal domain language, not presentation
aliases. Go registry and roadmap models, planning snapshots, session anchors,
Swift desktop models, iOS models, detail sheets, tests, filenames, and new JSON
writes use Mission/Campaign identifiers end to end. Old phase/milestone names
exist only at compatibility adapters: deprecated TOML/JSON keys, CLI aliases,
deep-link hosts, preference keys whose migration would discard user state, and
tests that pin those legacy inputs. Historical roadmap comments may preserve
the language originally recorded; they are evidence, not active contracts.

The word `phase` remains valid for an agent run's execution state
(`queued`, `planning`, `executing`, `done`, and so on). That is a separate state
machine, not roadmap vocabulary, and renaming it to Mission would collapse two
different concepts.

### Roadmap durability contract

A failed read is not an empty roadmap. Desktop surfaces preserve the last
successfully decoded Missions and Campaigns and show the read/decode failure;
only an explicit missing-manifest result may render the new-roadmap state.
Writers validate the existing TOML before replacement and refuse any single
rewrite that removes more than one Mission or Campaign. Normal interactive
deletion remains one item at a time, while legacy duplicate/stray cleanup uses
the authoritative managed block when evaluating the guard. Every refusal is
atomic and says that the original was preserved.

## Navigation treatment

The compact primary navigation remains recognizable:

`Home · Chat · Plan · Runs · Monitor · Experiments`

Only the distinctive concepts take branded titles; clear category names remain
literal:

- Home → **Command Center**
- Monitor → **Monitor**
- Experiments → **Experiments**
- Graph/GNN → **Matrix**
- Run detail → **Replay**

This preserves searchability and first-use comprehension while giving the
product a vocabulary people can remember and repeat.

## Voice and visual behavior

- Lead with the operator's question, not a metaphor.
- Capitalize a product term only when it names the specific Commandem concept.
- Use one icon and one semantic color role per concept across every surface.
- Never use military language for destructive actions, permissions, or people.
- Never let a branded success word conceal unknown, stale, or failed evidence.
- Pair a new term with its plain-language explanation until comprehension is
  measured.

## Thursday narrative

The presentation follows one vocabulary chain:

1. Open the **Command Center** and select work from **Needs You**.
2. Use **Plan** to choose an outcome and compose its **Proof Gate**.
3. Choose a **Loadout**, then **Dispatch** the **Mission** to the **Fleet**.
4. Open **Replay** to inspect the run and its context.
5. Read the **Receipt** and see the signal in **Monitor**.
6. Open **Experiments** to compare whether the changed gate or context improved
   the measured outcome.
7. Use **Matrix** to show how the chat, Mission, run, branch, and receipt
   remain connected.

## Rollout and acceptance

1. Inventory every user-facing occurrence of the old terms and assign an owner,
   canonical replacement, or deliberate exception.
2. Prototype navigation, workspace headers, empty states, and Thursday slides.
3. Run five-second recognition and task-finding checks with the old and new
   labels; do not rely on aesthetic preference alone.
4. Update one shared localization/string contract rather than scattered copy.
5. Preserve deep links, commands, storage keys, and compatibility aliases.

The vocabulary is ready to ship when new users can correctly distinguish a
Profile, Loadout, Mission, and Campaign; explain Fleet, Proof Gate, Receipt,
Replay, and Matrix; and still find Home, Runs, Monitor, and Experiments without
coaching. A term that looks distinct but reduces task-finding accuracy is
revised or removed.
