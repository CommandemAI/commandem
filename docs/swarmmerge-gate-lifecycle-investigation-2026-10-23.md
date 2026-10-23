---
mission_id: m-7aaf3a41
---

# Transient unknown process-group observations after Wait

## Trigger and evidence

The 2026-10-23 pre-push suite failed once in
`TestExecuteGuardBaseDiscriminator/weaken_true`. The first gate started, was
waited, and had a known zero exit, but was classified invalid. It never merged;
the second candidate was unattempted. The assertion's generic “modified old
verifier was admitted” message does not establish that admission occurred. The
failure was before that discriminator could be reached.

The retained package took 170.667 seconds and this subtest took 4.45 seconds.
The coordinator reported three isolated passes. Our unchanged-source sample
passed six true/false pairs under two finite nice-15 CPU workers, each capped at
15 seconds; a recording runner then passed three more pairs. These healthy
samples neither refute the flake nor explain it.

A focused race run subsequently failed the unchanged original test after a
passing gate: a later metadata observation returned `owned_group_not_absent`.
It again stopped before merge. A recorder delegating to the unchanged real
runner next captured that private refusal from the configuration-name query;
after the runner's cleanup, the group was absent and a later member sample was
empty. This named the refusal class but did not observe its initial cause.

The coordinator approved a first-probe instrument, wholly in private test files.
Its runner body was byte-exact to the real runner after normalizing its receiver
and the one replaced probe expression. It retained the initial classification
and original cleanup/verdict logic. A kernel snapshot selected only the exact
owned PGID. Controls proved the exact admitted child PID was observable before
cleanup; the healthy foreground and joined-child opposites reported ESRCH.
The instrument adds observation time, so its results are source-bound samples,
not retroactive reconstruction of the historical process state.

The first instrumented race attempt stopped on this source-role `git rev-parse`
observation in preflight (sequence 11; call order identifies
`--path-format=absolute --git-common-dir`):

| Observation | Actual elapsed | Result |
| --- | ---: | --- |
| First `kill(-pgid, 0)` | 0.208 ms | EPERM, classified unknown |
| Immediate kernel member snapshot | 0.386 ms | Empty |
| Nominal +1 ms probe | 1.087 ms | EPERM, unknown |
| Nominal +5 ms probe | 6.133 ms | ESRCH, absent |
| Nominal +20 ms probe | 22.474 ms | ESRCH, absent |
| Nominal +100 ms probe | 101.958 ms | ESRCH, absent |

This observes hypothesis A: a transient non-ESRCH error, not positive evidence
that a process remained alive. It did not observe a zombie or live Git/helper
member. The kernel's reason for EPERM, the exact historical gate's process state,
and hypotheses B/C remain unproven. The initial probe and its return category
must not be conflated with later cleanup or membership observations.

## Mechanism and approved change

The old real execution runner cached the first post-Wait process-group
classification. A single unknown result therefore stayed invalid even if an
explicit absence observation became available milliseconds later. The product
correctly refused uncertainty; the reproducible weakness was its inability to
resolve this transient uncertainty before refusing.

Only `realExecuteRunner.run` now invokes `guardGroupAfterWait` when its first
classification is unknown. The helper makes bounded re-probes under the existing
command context, with a maximum additional observation budget of 100 ms. It
admits only a fresh explicit absent classification. A present result immediately
returns to the existing cleanup/refusal path. Persistent uncertainty,
cancellation, expiry, invalid inputs and noncanonical results remain refused.
An initial present or absent result takes the unchanged runner path: no added
probe, timer, signal or retry.

The helper checks both cancellation delivery (`Err`) and the explicit deadline
before and after a probe. Independent review identified why these are separate:
the Go context implementation publishes a deadline while its timer delivers
cancellation asynchronously. A synthetic context with a past deadline and nil
Err failed the old Err-only predicate and passes the deadline-aware predicate.
No actual late admission was observed; this control qualifies the budget rule.

The shared `guardGroupState`, existing kill/await cleanup, verdict precedence,
gate/command deadlines and public output schema are unchanged. This is neither
an EPERM bypass nor permission to accept an unobserved group. Checkpoints do not
promise hard wall-clock scheduling or a bound on a syscall's duration.

## Qualification

The existing runtime negatives and all raw rows are retained in private
`codex-swarmmerge-flake-20261023` evidence. Fake-probe tests were written before
treatment. Because the helper API is new, their first baseline used an explicitly
labeled source-derived adapter of the old cached-initial policy, not a nonexistent
old production helper. Its main failure was transient unknown failing to reach
explicit absence; two additional failures showed missing callback delivery.
Immediate present/absent and persistent-unknown refusal controls remained healthy.
The adapter was removed; the same test bytes then linked the production helper.
The separate deadline-predicate baseline is likewise labeled as an adapter.

Matching deterministic tests pass. The real foreground, joined-child and
retained-child lifecycle controls pass with the production runner. Present-member
refusal remains required, even with a known zero parent exit. Full package
normal and race qualification each completed all 401 exact test identities with
401 passes, zero failures and zero skips. All six opt-in original-fixture
children completed in each run, as did the unchanged original guard test.
Normal took 155.136 seconds, race 183.216 seconds, and vet passed in 3.131
seconds. These are observed run times, not latency guarantees; earlier failed
and inconclusive runs remain explicit in the private evidence packet.

The repeated original fixture diagnostic is opt-in with
`COMMANDEM_SWARMMERGE_DIAGNOSTIC=1` to avoid adding six duplicate real-engine
fixtures to every suite. The original guard-base test remains unconditional and
byte-identical. The recorder preserves source snapshots and all original guard,
trunk and no-second-gate assertions, records private refusal reasons without
arguments/environment/raw paths, and stops after the first affected fixture.
The private cloned runner, first-probe instrumentation and kernel sampler remain
in evidence only; they are not compiled into the final candidate.

## Scope and remaining work

Two other production runner bodies share the same strict absence classification:
`guardGit.run` (`guard_git.go`, committed verifier inspection) and `branchGit.run`
(`branches_git.go`, branch observation). They are inventoried, not changed or
claimed repaired. Shared `awaitGuardGroupAbsent` cleanup polling is unchanged.
The complete other-caller inventory is in the source-ready evidence packet.

No provider, owner repository, native application, installed binary, main branch,
serving decision or training process was changed by this investigation. Signals
in lifecycle controls apply only to their established synthetic process groups.
Green repetitions do not prove that a new real EPERM occurred or that every
process-lifecycle failure is repaired. The captured transient-EPERM mechanism and
the helper's discriminating controls justify this bounded source change; host
integration and distribution are separate steps.

## Later sibling follow-through, 2026-10-23

The original unit above deliberately left guardGit and branchGit unchanged.
[Sibling runner qualification](swarmmerge-sibling-postwait.md) separately tests
and applies the same unknown-only bounded observation to those two matching
post-Wait paths, preserving their different nonzero-exit interpretation. The
original source-bound EPERM evidence and its limits remain unchanged; synthetic
sibling probes are not new kernel-cause observations.
