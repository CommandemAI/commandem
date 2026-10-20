# Preserved flake2 and resumepin triage

Mission: m-9a41596e. Review tasks t-1a833fba and t-6c46fcf9.

## Trigger, source extent and confidence

The coordinator requested recovery of the remaining preserved branches after
reviewing the earlier workbench archives. These two units are still clean live
workbenches, not directories in workbench-archive. This review changes neither
original branch nor workbench. Exact original series and tip-file copies are
saved under orchestration/evidence/codex-archive-recovery-20261020/next-two;
INVENTORY.json records main 3b2c49ba, branch/base identities, clean status,
source hashes and equality comparisons. No historical test counts are promoted
to current-run evidence. This unit is source triage, with no product changes or
new runtime tests.

## Flake2: SUPERSEDED, no merge

The preserved tip d64467690 contains 497e647fd (broker), d35bf4307 (Swarm)
and its roadmap note. Main already carries the mechanisms:

| Archived path | Current evidence | Verdict |
| --- | --- | --- |
| internal/capbroker/broker.go | ea349f679 retains the existing requestPhaseDeadline and peer-before-snapshot-before-decode order | SUPERSEDED |
| internal/capbroker/broker_test.go | ea349f679 waits for exactly the new request sequence to reach decode before arming the unchanged one-second decision-wire budget; archived helper accepted any later/finished request | SUPERSEDED; keep stronger current identity check |
| internal/agents/agentproxy.go | 96f587c3c has the bounded grace-wait seam without changing admission or ordinary 150ms waits | SUPERSEDED |
| internal/agents/swarm_admission_test.go | 96f587c3c observes emitted progress and actual wait duration, pins refusal/start and completed wait count, and retains production waiting; archived replacement skipped waits | SUPERSEDED; keep current duration and observer controls |
| commandem.toml | Historical flake record is not a new runtime change; original failures and residuals stay in preserved series | Do not replay old roadmap blocks |

No new timing or load-causation conclusion follows. The source review establishes
that replay would duplicate or weaken shipped controls, not that all future
admission/broker timing failures are solved. Close the merge task as superseded.

## Resumepin: split the twelve commits

Archived health 7b7b446f9 and Mission-comment composition 6d9b9e321 are
patch-equivalent to reachable main work (`git cherry` marks both minus).
Current comments are further hardened by bf5194217, and poll health by
7ca52f133. Portable file locks/priority are already implemented by e81936439.
Windows process liveness also exists, but generic taskkill-backed signaling is
not equivalent to the current fail-closed Windows Signal stub.

The missing ReconcileFields planner is useful as a pure library and is the ONLY
recovery slice approved by the coordinator (2026-10-20). It will be separately
tested against current canonical types, with no runtime consumer or inbound
protocol change. Its separate source READY is not part of this triage verdict.

The four collab leaf packages and Windows backends remain KEEP-DRAFT, unbuilt.
Their absence does not justify introducing a disconnected security surface or
replacing explicit unsupported behavior. The peer draft itself says HTTPS,
transport routing, durable nonce/revocation state and restart handling are not
implemented. A catalog cannot certify current live behavior from old fixture
references. Index/history projections need current model/privacy and consumer
qualification. Terminal/Task Scheduler behavior needs real Windows fixtures,
including delivery, failure/status distinctions and lifecycle cleanup. No VM,
backend activation, provider access, service install or transport is authorized
by this review. All draft bytes remain available for later work.

## File-level resumepin verdicts

Each hash is in RESUMEPIN_VERDICTS.json in the retained evidence. Byte absence
alone is not called semantic absence; equivalents and missing runtime portions
are distinguished below.

| Preserved path | Verdict | Current evidence / remaining gap |
| --- | --- | --- |
| docs/design-610-commandem-peer.md | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/actions/actions_windows.go | KEEP-DRAFT | Terminal/URL backend replaces explicit unsupported stubs; shell parsing and actual Windows delivery/sign-in require a VM. No backend activation. |
| internal/actions/winterm.go | KEEP-DRAFT | Terminal/URL backend replaces explicit unsupported stubs; shell parsing and actual Windows delivery/sign-in require a VM. No backend activation. |
| internal/actions/winterm_test.go | KEEP-DRAFT | Terminal/URL backend replaces explicit unsupported stubs; shell parsing and actual Windows delivery/sign-in require a VM. No backend activation. |
| internal/collabcatalog/certification.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabcatalog/certification_test.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabhistory/history.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabhistory/history_test.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabindex/index.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabindex/index_test.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabpeer/envelope.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabpeer/envelope_test.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabpeer/grant.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabpeer/grant_test.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabpeer/identity.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/collabpeer/identity_test.go | KEEP-DRAFT | Absent leaf/proposal, not a shipped integration. Current-schema/privacy/evidence and consumer boundaries need qualification; peer additionally needs actual transport and durable revocation/replay policy. Coordinator explicitly excludes recovery now. |
| internal/filelock/filelock_test.go | SUPERSEDED | Main e81936439 provides portable Lock/TryLock/Unlock and shared callers; later store test guards retained. policy/grants.go is byte-identical. |
| internal/filelock/filelock_unix.go | SUPERSEDED | Main e81936439 provides portable Lock/TryLock/Unlock and shared callers; later store test guards retained. policy/grants.go is byte-identical. |
| internal/filelock/filelock_windows.go | SUPERSEDED | Main e81936439 provides portable Lock/TryLock/Unlock and shared callers; later store test guards retained. policy/grants.go is byte-identical. |
| internal/launchd/launchd_windows.go | KEEP-DRAFT | Task Scheduler replaces fail-closed stubs; real command quoting, localized status, failure distinction and scheduler lifecycle need VM controls. No install or backend activation. |
| internal/launchd/taskxml.go | KEEP-DRAFT | Task Scheduler replaces fail-closed stubs; real command quoting, localized status, failure distinction and scheduler lifecycle need VM controls. No install or backend activation. |
| internal/launchd/taskxml_test.go | KEEP-DRAFT | Task Scheduler replaces fail-closed stubs; real command quoting, localized status, failure distinction and scheduler lifecycle need VM controls. No install or backend activation. |
| internal/lowpri/lowpri.go | SUPERSEDED (runtime) | Main e81936439 has OS split and Windows IDLE priority. Do not restore archived BELOW_NORMAL policy or its now-unneeded test-only mapping helper. |
| internal/lowpri/lowpri_unix.go | SUPERSEDED (runtime) | Main e81936439 has OS split and Windows IDLE priority. Do not restore archived BELOW_NORMAL policy or its now-unneeded test-only mapping helper. |
| internal/lowpri/lowpri_windows.go | SUPERSEDED (runtime) | Main e81936439 has OS split and Windows IDLE priority. Do not restore archived BELOW_NORMAL policy or its now-unneeded test-only mapping helper. |
| internal/lowpri/priority_class_test.go | SUPERSEDED (runtime) | Main e81936439 has OS split and Windows IDLE priority. Do not restore archived BELOW_NORMAL policy or its now-unneeded test-only mapping helper. |
| internal/osproc/alive.go | KEEP-DRAFT / partial equivalent | Current process.Alive and Unix agents/reap cover liveness/session use; archive Windows taskkill tree signaling is not implemented/verified on main. No generic osproc package or Windows killing will be introduced. |
| internal/osproc/helpers.go | KEEP-DRAFT / partial equivalent | Current process.Alive and Unix agents/reap cover liveness/session use; archive Windows taskkill tree signaling is not implemented/verified on main. No generic osproc package or Windows killing will be introduced. |
| internal/osproc/helpers_test.go | KEEP-DRAFT / partial equivalent | Current process.Alive and Unix agents/reap cover liveness/session use; archive Windows taskkill tree signaling is not implemented/verified on main. No generic osproc package or Windows killing will be introduced. |
| internal/osproc/process_unix.go | KEEP-DRAFT / partial equivalent | Current process.Alive and Unix agents/reap cover liveness/session use; archive Windows taskkill tree signaling is not implemented/verified on main. No generic osproc package or Windows killing will be introduced. |
| internal/osproc/process_unix_test.go | KEEP-DRAFT / partial equivalent | Current process.Alive and Unix agents/reap cover liveness/session use; archive Windows taskkill tree signaling is not implemented/verified on main. No generic osproc package or Windows killing will be introduced. |
| internal/osproc/process_windows.go | KEEP-DRAFT / partial equivalent | Current process.Alive and Unix agents/reap cover liveness/session use; archive Windows taskkill tree signaling is not implemented/verified on main. No generic osproc package or Windows killing will be introduced. |
| internal/planningsync/githubadapter/comment_composition.go | LANDED / hardened | Archived 6d9b9e321 is patch-equivalent to reachable 656fdb5e8; bf5194217 adds import-only refusal and CLI wiring. Preserve current version. |
| internal/planningsync/githubadapter/comment_composition_test.go | LANDED / hardened | Archived 6d9b9e321 is patch-equivalent to reachable 656fdb5e8; bf5194217 adds import-only refusal and CLI wiring. Preserve current version. |
| internal/planningsync/reconcile.go | KEEP (pure subset only) | ReconcileFields is absent on current main. Coordinator approves standalone tested pure planner only; omit separate inbound-observation types/validator and all runtime wiring. |
| internal/planningsync/reconcile_test.go | KEEP (pure subset only) | ReconcileFields is absent on current main. Coordinator approves standalone tested pure planner only; omit separate inbound-observation types/validator and all runtime wiring. |
| internal/planningsync/runtime.go | LANDED / extended | Archived 7b7b446f9 is patch-equivalent on main; current runtime_health includes Mission poll observations (7ca52f133). No old rollup/contract replay. |
| internal/planningsync/runtime_health.go | LANDED / extended | Archived 7b7b446f9 is patch-equivalent on main; current runtime_health includes Mission poll observations (7ca52f133). No old rollup/contract replay. |
| internal/planningsync/runtime_health_test.go | LANDED / extended | Archived 7b7b446f9 is patch-equivalent on main; current runtime_health includes Mission poll observations (7ca52f133). No old rollup/contract replay. |
| internal/planningsync/surface.go | LANDED / extended | Archived 7b7b446f9 is patch-equivalent on main; current runtime_health includes Mission poll observations (7ca52f133). No old rollup/contract replay. |
| internal/policy/grants.go | SUPERSEDED | Main e81936439 provides portable Lock/TryLock/Unlock and shared callers; later store test guards retained. policy/grants.go is byte-identical. |
| internal/store/store.go | SUPERSEDED | Main e81936439 provides portable Lock/TryLock/Unlock and shared callers; later store test guards retained. policy/grants.go is byte-identical. |

The original peer/Tailscale delivery, adapter certification and Windows gates
remain open. Completing archive triage does not close those feature tasks.
Ordinary hooks/integration acceptance of this record and the later planner
patch are separate gates; no install, restart, push or provider call occurred.
