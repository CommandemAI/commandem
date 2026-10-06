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
| Provider-native subagent settings | A provider's own child agents | Change Commandem's pool or this coding session's collaboration slots |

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

The persisted ceiling is the first part of
[Swarm Loadouts](design-swarm-loadouts.md). Saved worker counts, Home/Runner
launch controls and explicit High Throughput Loadout creation remain separate
delivery tasks. Do not infer those native capabilities from this CLI setting.
