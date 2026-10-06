# Bounded Swarm workers

Commandem can run independent tasks concurrently in isolated worktrees and
drain queued work through a bounded runner pool. More workers increase
parallel capacity, not a model's reasoning effort.

## Choose a ceiling

The global `max_fanout` preference sets the ceiling for Commandem's worker
pools. It accepts integers from 1 through 16. Unset means the existing ceiling
of 6; the default requested worker count remains 3.

```sh
commandem prefs --set max_fanout 16
commandem prefs max_fanout
commandem prefs --json
```

Setting a ceiling does not start work or change accounts, permissions, model
choices or efforts. It does not itself create or activate a Loadout.

## Request parallel work

Split a goal into independent tasks with explicit scopes and verification
criteria. Preview the plan first:

```sh
commandem orchestrate MyProject \
  --task "Add the parser regression test" \
  --task "Update the parser reference examples" \
  --fanout 16
```

Without `--execute`, this command is a dry run. Execution keeps the existing
approval, worktree and verification contracts. A request for 16 is a capacity
limit, not a promise that 16 tasks or agents will be active. For only two
independent tasks, there can be at most two active task workers.

Runner also accepts an explicit `--workers` request. Keep its plan-only
default unless you deliberately choose auto-execution. A saved ceiling alone
does not change the runner's default request of 3.

## Understand the independent limits

| Control | What it limits | What it does not do |
| --- | --- | --- |
| `max_fanout` / `COMMANDEM_MAX_FANOUT` | Each bounded Commandem worker pool, up to 16 | Select a model, start work or raise effort |
| `--fanout` / `runner --workers` | Requested concurrency for that invocation | Bypass its effective ceiling |
| `COMMANDEM_MAX_AGENTS` | Separate global agent-slot admission | Guarantee slots, quota or machine capacity |
| `COMMANDEM_MAX_AGENTS_PER_PROJECT` | Same-working-directory admission; explicit 0 means unlimited | Raise the worker-pool ceiling or bypass global admission |
| Provider-native subagent settings | A provider's own child agents | Change Commandem's pool or this coding session's collaboration slots |

In the shared resume-per-turn path, headless planning and execution use ordinary
same-working-directory admission, defaulting to one held slot. Watched-only
interactive turns may coexist. Fixture controls with synthetic named accounts
show that changing account names does not waive the headless limit. An explicit
per-project cap applies to watched and headless turns alike; the global cap
remains separate. See [the admission evidence and limits](design-swarm-admission.md)
for the bounded proof and older-holder, separate Claude-path and installation
qualifications; this is not live-provider or mixed-version certification.

An explicit nonblank `COMMANDEM_MAX_FANOUT` environment value takes priority
over the saved preference. Existing environment parsing remains unchanged:
invalid/nonpositive values use the default ceiling, and larger positive values
are capped at 16. Invalid hand-edited saved values do not seed the environment.

Use the bare root key `max_fanout` when editing settings by hand. Alternate
quoted/escaped spellings remain readable, but a write that cannot safely
update or remove the root key is refused before changing the file. Follow its
`prefs --edit` instruction and remove the root assignment before retrying.
Unrelated quoted keys and multiline values are not rewritten.

```sh
# One invocation requests 16, but the explicit ceiling permits only 4.
COMMANDEM_MAX_FANOUT=4 commandem orchestrate MyProject \
  --task "Add one isolated test" \
  --task "Review a separate documentation section" \
  --fanout 16

# Restore the inherited saved ceiling for future invocations.
commandem prefs --clear max_fanout
```

Clearing a saved preference does not erase a shell environment override or
change an already-running process. Account quota, available tasks, admission
limits and machine resources can all reduce useful concurrency.

## Loadout integration

Open **Settings → Loadouts → Manage Loadouts** and select the setup whose
routing you want to retain. Choose **Create High Throughput**. This saves a
new Loadout with 16 requested workers and a routing-only application policy.
It copies the selected agent, model, reasoning effort and account/fallback
references. It does not activate the Loadout, start work, select a different
account or force maximum reasoning effort.

The new creation path retains existing custom records, including unknown JSON
fields. That byte-preservation guarantee does not extend to the older
Save, New or Delete editing paths.

Review the clone before applying it. **Global defaults → Apply High Throughput**
sets its declared routing and saved worker ceiling. Routing-only application
preserves current permissions, guardrails, privacy, behavior, appearance,
audio, shortcuts and integrations. It is deliberately unavailable for project
or pane application; a pane selection explains that Global defaults are
required. **Full setup (legacy)** remains available for Loadouts intended to
apply those broader settings.

Application runs multiple CLI commands, not an atomic transaction. A failed
command prevents the later local preference changes, but earlier successful
CLI routing or capacity commands are not rolled back.

### Home and Runner

Home's Goal mode and Runner show the requested worker count from the exact
active global Loadout. A project or pane selection does not override the
global worker pool. Editing **Workers** establishes an invocation override;
**Use Loadout** restores inheritance. With no saved Loadout count, Runner
requests 3 and Home retains its remembered request (initially 3).

Home preview and dispatch pass `--fanout`. Runner Start and Install pass
`--workers`. Neither saving a Loadout nor changing these controls launches
work. Existing approval, auto-execute and budget controls remain separate.

Worker counts and the saved ceiling are read for a new invocation. They do
not resize a running runner or reload an already-installed launchd service.
Use Runner's explicit Start or Install action when you deliberately want a
new configuration, and review its execution permissions first.

These controls request at most 16 Commandem task workers. They do not increase
this chat's collaboration slots, bypass global admission limits, create
provider-native children or guarantee sixteen simultaneous provider turns.
See [the Swarm design and evidence boundaries](design-swarm-loadouts.md).
