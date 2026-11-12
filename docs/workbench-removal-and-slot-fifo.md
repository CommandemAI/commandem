# Workbench removal and build-slot arrival order

Mission: m-d5a7034b. Private development evidence, 2026-11-12.

## Trigger and convicted mechanisms

The owner reported six workbench removals leaving folders and dangling `.git`
files after deregistration. Removal trusted Git's exit status, then deleted the
branch and registry entry without checking whether the path was gone. A real
Git removal followed by an injected late filesystem write reproduced false
success and registry loss. A separate read-only ignored-directory experiment
returned Git exit 255, which the existing code already propagates. These
controls do not establish Finder or Spotlight as the source of the real writes.

`slot run` used independent jittered lock polling with no arrival record. A
real-process control stopped the oldest live waiter, freed the slot and started
a later process. The later process acquired immediately: a deterministically
reproduced ordering violation. A separate legacy-path control exercises three
such bypass opportunities; it is a bounded starvation demonstration, not a
claim that an observed waiter would literally wait forever.

## Changes and safety boundaries

Removal checks absence with `Lstat` after Git returns success, before deleting
the branch, and again before deregistration. A remaining path, replacement
symlink or inspection error refuses success and preserves the registry entry.
Unknown leftover content is never recursively deleted. A retry explains that
Git no longer recognizes the surviving folder and keeps its registry entry.
Existing dirty/unmerged checks and explicit force semantics remain in place.
An unrelated writer can still create a new path after a completed operation;
this is not a transaction with arbitrary external filesystem writers.

Build admission registers `wait-<sequence>` under a short queue mutex. The
oldest live ticket alone probes the slot locks. Each waiter owns an advisory
lock on its ticket; after cancellation or death, the next admission removes the
unlocked ticket. Sequence order is registration order under the mutex, not wall
clock time or process creation time. A descheduled live oldest waiter retains
its place. The wait line reports position and updates when it changes.

The queue mutex and ticket do not last for the build. The existing slot lock
still passes to the child through an inherited descriptor. Killing a wrapper
cannot release capacity while its child retains that descriptor. Nested runs
still execute directly and child exit codes still pass through. Mixed old/new
CLI versions retain the shared capacity bound, but old binaries bypass the
queue: fleet-wide arrival fairness requires upgrading the callers.

## Verification

The folder-leftover and arrival-order controls were run red before treatment.
Focused matching checks, package regressions, real subprocess lifecycle tests
and normal commit hooks are recorded in the private handoff. The CLI controls
cover nested execution, exit-code propagation, visible queue position and a
killed wrapper whose child is still running. No owner App action, installation,
landing or push is part of this unit.
