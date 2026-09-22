# Mission 531 design: Commandem product language and identity system

Status: roadmap vocabulary shipped; comprehension and broader rollout pending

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

## Product vocabulary

| Concept | Product term | Plain-language support |
| --- | --- | --- |
| Daily landing workspace | **Command Center** | Home and Needs You |
| Agents, models, accounts, and nodes | **Fleet** | Available execution resources |
| Roadmap milestone or goal | **Campaign** | The outcome a sequence of work supports |
| Roadmap phase | **Mission** | A bounded phase of work toward a Campaign |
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
