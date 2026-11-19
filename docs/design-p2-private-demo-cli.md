# Private task-staging CLI contract

2026-10-11. Criteria written before implementation or qualification.

The main-app demo stopped on an unqualified child. Source review then found
normal startup reads owner VS Code/provider histories, GitHub and AWS state,
and can route background summaries. A private support directory alone does
not exclude these collectors. This change adds a supported, explicit private
CLI dispatch boundary before abandoned-session cleanup, dotenv, preferences
and normal Cobra/plugin dispatch. It is a local task-staging mode, not an
execution mode, a fake snapshot, or a malicious same-user security sandbox.

## Admission and behavior

`COMMANDEM_PRIVATE_DEMO=1` and `COMMANDEM_PRIVATE_DEMO_ROOT` opt in. Either
variable, the CLI path or its SHA256 pin being present requires private admission;
legacy `POLARIS_PRIVATE_DEMO` aliases also trigger admission and are refused.
Malformed values never
fall back to normal mode. The root must be absolute, canonical, owned by the
current UID, mode 0700, with a regular owned mode-0600 marker
`.commandem-private-demo.json`: `{"schema_version":1,"purpose":"p2-private-demo"}`.
Unknown/duplicate marker keys and trailing data are refused. The app separately
requires an owned explicit private CLI with a reviewed source-artifact SHA256;
the CLI does not infer a source binding from a hash of the installed executable.

Required existing direct children: `commandem`, `codex`, `claude`, `workspaces`.
Both `COMMANDEM_HOME` and `COMMANDEM_SUPPORT_DIR` must bind exactly to
`root/commandem`; `CODEX_HOME` and `CLAUDE_CONFIG_DIR` bind to `root/codex`
and `root/claude` respectively. A split support binding is refused; an unused
owned `swift-support` child may remain. `COMMANDEM_NO_DOTENV=1` is required.
Provider directories are empty. Every
entry under the admitted root is owned and nonsymlink; the runner-stop file
`commandem/agents.runner.stop` contains exactly `stop\n`. These are
accidental-isolation guards, not a guarantee against same-UID races.

Contract correction, 2026-11-17: the shared Go resolver now honors the narrow
support override before `COMMANDEM_HOME`. The former split binding admitted a
brake in `commandem` while the actual runner's `support.Path("agents.runner.stop")`
selected `swift-support`, where that brake was absent. Go and Swift RED controls
reproduced the path mismatch, refusal of a unified binding and admission of the
split binding. One state root keeps the checked brake, actual runner path,
private registry and UI state together. The controls require both unified
admission and split-root refusal; the earlier qualification receipts below
describe the previous contract and do not qualify this correction.

Commands admitted: registry-only `status`, `projects`, `stream`; private
`queue`; plan-only `enqueue` for exact project/static group/tag or explicit
`--all`; embedded
workspace `recipe ls`; and genuine create-only `new` for Documents/simple/blank.
Unknown commands, flags, execution/provider/account overrides and networking
fail before normal dispatch. Stream uses the normal encoder and real private
registry/queued-run state, without augmentation, watcher, monitor or fleet
collectors. It states its limited scope. No false spend/history is returned.
Enqueue writes the real agent store with mode plan and phase queued, while the
stop sentinel remains. New reuses local product scaffolds and registers the
actual workspace; Git initialization is scoped to that workspace with no
global/system config or templates. No build, commit, runner or agent starts.

## Pass/fail criteria

| Criterion | Passing evidence | Design broken if |
| --- | --- | --- |
| Admission discriminates | Valid owned fixture admits; malformed mode/root/env/marker, symlink and missing brake refuse | Invalid input falls into ordinary startup or reaches a write |
| Startup exclusion | Differing route control invokes ordinary callback only with mode absent; present malformed/valid mode never does | Ordinary callback/collector is invoked for private request |
| Authentic private lifecycle | Actual CLI creates Documents/simple/blank, loads their real registry, stages exact group tasks and reads the persisted queued runs through queue and stream | Model is injected, queue is fabricated, or task/target/mode differs |
| Refusal discriminates | Wrong group, execution/runner/chat/provider commands, unsafe target and unsafe queue refuse with unchanged fixture/owner sentinels | Red control writes a run, invokes provider sentinel or clears brake |
| Source limits | Private paths never call ordinary snapshot/observe/fleet/role/provider handlers; omitted data carries explicit scope | Hidden normal collector is reachable or output claims full analysis |
| Compatibility | Ordinary mode callback and existing focused command tests retain behavior | Private routing changes absent-mode semantics |
| Local gates | Focused/race controls, CLI blackbox, build/vet/full Go suite and normal hooks pass | Claimed done without actual gate results |

Qualification is hermetic with temporary fictional files and local executable
sentinels only. No provider, model, native app, installed CLI data verb, OS
permission, install/restart, signing or publication action is authorized.
Native source/app binding, private Swift preferences, guided AX input and
whole-window privacy remain separate admission gates.

## From-scratch batch integration criteria

Before changing the batch selector: source review found that actual private
creation registers no group, while the private scene has no group editor.
Requiring a group would make the requested multi-project demonstration depend
on a test-only seeded group. The supported selector `enqueue --all "task"`
instead targets every project in the admitted private registry. It accepts
exactly one task argument; combining `--all` with positional project/task,
`--group` or `--tag` selectors refuses before any write. Explicit `--all=false`
and an empty registry also refuse. The ordinary enqueue handler is unchanged.

Pass: three projects created through the actual private CLI, with no seeded
groups, yield exactly one persisted plan-only queued run for each exact created
project and the supplied task. Queue/status/stream read those real runs; the
runner brake remains `stop\n` and collector sentinels remain absent. Fail: any
missing, duplicate or extra project/run, substituted task, started process, or
manual group fixture required to make the flow work. Empty/conflicting selector
controls must refuse nonzero with unchanged queue bytes and no new queue file.
The affected controls were pending when these criteria were written. Their
actual integrated results appear below; earlier receipts remain historical.

## Historical bounded verdict before the integration corrections

The new pure package gate passed (3 tests, including 17 admission refusal
subcases). The focused command gate passed (6 tests); actual blackbox CLI passed
(3 tests). They exercised real local workspace scaffolds and Git initialization,
real registration, a three-member static group and three persisted plan-only
queued records, queue/status/recipe output, and the normal stream encoder.
One still-running stream changed from empty queue to the actual task written by
a second CLI process. No fixture snapshot was injected. The fake external
collector sentinel first marked its file as a differing control; no sentinel
mark appeared across the real private lifecycle or red commands. Owned stream
children received SIGTERM and were waited; temporary fixtures were removed by
the test harness. No installed app/CLI, live owner store or real provider was used.

| Criterion | Verdict | Actual evidence / limit |
| --- | --- | --- |
| Admission discriminates | PASS | Valid private fixture and 17 wrong-mode/root/env/alias/schema/duplicate/auth/brake/permission/symlink negatives |
| Startup exclusion | PASS, bounded | Actual early `tryPrivateDemo` route distinguishes absent/valid/malformed; source places it first in main and execute. Fake collector executable marks on explicit control, never during private pipeline. This is not a kernel trace of every filesystem read. |
| Authentic private lifecycle | PASS | Three real workspace types created with actual Git HEAD and no commit log; actual private registry and exact three queued tasks read by queue/stream; reactive stream receives a subsequent real enqueue |
| Refusal discriminates | PASS | Execution/provider/runner/Chat/template/foreign/active-registry/wrong-group/unsafe/corrupt queue controls refuse; no queue/new-target or collector mark; brake stays stopped; corrupt bytes retained |
| Source limits | PASS, bounded | Dedicated registry/static-group/queued-only branch imports no augmentation/observe/fleet path; stream identifies scope and disabled collectors. No same-UID race protection, whole-machine guarantee or native qualification follows. |
| Compatibility | PASS, bounded | Actual ordinary `version` succeeds; absent-mode route is unhandled. Existing broader regression tests not yet run. |
| Local gates | PARTIAL | Focused pure/command/blackbox passed; race, full Go, build/vet and normal hooks still pending |

Scheduling deviation: the command and e2e gates were launched based on process
absence before the coordinator's required explicit foreign Swift 745 closure.
That was an error, reported immediately to the coordinator after clarification.
Both owned gates had already exited 0; no owned gate remained and no foreign
process was touched. No foreign gate result, overlap absence or release is
claimed. Further heavy gates/hooks are held until explicit coordinator release.

Subsequent source review removed the one implicit global registry destination:
private creation now encodes the real registry format through `store.WriteAtomic`
at admitted `Config.Home/projects`, instead of normal `registerWorkspace()`'s
global-env resolver. The new differing control sets a foreign global
COMMANDEM_HOME and requires that directory remain empty while the admitted
workspace registers correctly. This source correction and control are **NOT
RUN yet**; the earlier focused/blackbox exit receipts describe the pre-correction
bytes. The coordinator then reported 745 closed and root 600 full Swift started
at 15:59:37; no timing-related failure cause is inferred. Further gates remain
held through 600's actual hook/record/land terminal. The coordinator subsequently
reported 600 closed and gave the next bounded Swift slot to Guided; heavy Go and
hooks remain held through that actual closure. Workbench Mission `m-3a1095a4`
tracks this CLI unit with task `t-7d358afd` still pending. App/native qualification
is the separate root Mission `m-7cc91b54`; display numbers can change on land.

Native remains OFF. This unit establishes a source-supported local CLI mode;
the private Swift scene, source-artifact binding, guided AX behavior, actual
window pixels, cleanup and recording admission remain separate qualifications.

## Integrated acceptance, current bytes

The coordinator released the Go lease after the actual Diff gate/hook/land
terminal. A normal DRYRUN fast-forward adopted main `0a9cbf1e`; source hashes
verified that the private implementation, tests and own roadmap survived the
adoption. The fresh named-process preflight at 16:39:47 UTC found no named
heavy process. This is a scheduled bounded observation, not whole-machine quiet.

The affected creator and all-selector command tests passed (0.263 seconds).
The actual CLI local lifecycle and refusal tests passed (3.592 seconds), using
three genuine local workspace creations, no group seed, exact persisted queued
RunIDs/task/targets and unchanged queue bytes for conflicting selectors. The
focused race gate passed for all three admission tests and seven private
command tests, including the foreign global registry destination control.

Required full Go acceptance then **FAILED**, exit 1 at 16:42:37 UTC. The only
reported failure was `TestNumberedDesignDocsCarryStableMissionID`: inherited
`docs/design-742-diff-find.md` and `docs/design-742-links-find.md` lack YAML
mission-identity headers. Private command/package controls passed. The complete
failed log is retained; it is not substituted with the earlier focused receipts.
The foreign owner repaired only those two mission headers and landed
`d80a8ce1ea5a53ec514b88c4358562a0e97faa06`. Normal DRYRUN fast-forward adoption
preserved the private packet's exact source hashes and own Mission. The fresh
named-process preflight at 16:56:58 UTC found no named heavy process; this is
not a whole-machine quiet claim. The unchanged affected and race controls
were retained rather than replayed.

Full Go replay passed, exit 0 at 16:59:14 UTC, including the authentic document
guard and the e2e package (97.903 seconds). The separately required full e2e
suite passed, exit 0 at 17:08:39 UTC (70.409 seconds). `go vet ./...` and
`go build ./...` both passed, exit 0 at 18:36:32 and 18:36:33 UTC. The complete
failed first full-Go receipt remains alongside these successful receipts.
Normal commit hooks passed: fmt, vet, tidy, secret scan, roadmap guard and
workbench gate. Swift was correctly not selected for this Go-only packet.
Post-commit ran in DRYRUN mode and installed nothing. Source commit
`2c28c9817f7d98cf8af477b466779a1d2776d37c` landed immediately through the normal
workbench path, exit 0 at 18:38:00 UTC. The implementation and local Go gates
are complete; the clean source-bound binary and actual status-wire receipt
are the handoff to the separate app/staging qualification. No required gate
was skipped and native remains OFF.
