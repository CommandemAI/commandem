---
mission_id: m-2fc6d03d
---

# Mission 609 — Local Markdown watcher lifecycle

## Trigger and evidence

The Local Markdown adapter had a tested `StartLocalMarkdownWatcher` seam, but
no production call site. Direct edits reconciled in package tests and nowhere
else. Starting the watcher from `sync collaboration` or the desktop catalog
would make each read/refresh own another background watcher, while starting it
from a chat or window lifecycle would stop reconciliation when that surface
closed.

The existing `commandem daemon` already provides the required lifetime and a
single-instance process lock. It is therefore the smallest durable owner.

## Mechanism

The missing layer was a supervisor between durable collaboration bindings and
the filesystem watcher:

- enumerate only `collaboration` + `local_markdown` bindings with pull enabled;
- retain one watcher for an exact binding fingerprint;
- close and re-arm when the path, account, Profile, contract, credential
  reference, or capability revision changes;
- close when the binding stops pulling or disappears, and on daemon shutdown;
- keep watcher evidence separate from content-bearing operations state so a
  heartbeat cannot contend with or rewrite Notes or Comments.

Without a durable heartbeat, a killed daemon could leave a stale `running`
label. The supervisor therefore refreshes a content-free heartbeat and the read
surface degrades it after a bounded age.

## Change

`LocalMarkdownWatchManager` is now an always-on daemon subsystem. With no
configured Local Markdown pull binding it installs no filesystem watch. For
each configured binding it starts the existing watcher exactly once and routes
the watcher's initial, filesystem, re-arm, failure, and shutdown evidence into
`collaboration-watch-health.json`.

The health file is atomic and mode 0600. It contains only the durable binding
ID, `running` / `degraded` / `stopped`, fixed failure codes, and timestamps. It
never stores paths, account/Profile names, filenames, content, raw filesystem
errors, artifact counts, or credentials. A failed reconciliation retains the
last successful reconciliation time.

`commandem sync collaboration --json` merges that evidence into the existing
binding health record. Missing, stale, stopped, or unreadable watcher health is
explicitly degraded with a fixed code rather than presented as healthy. The
desktop collaboration catalog decodes the same contract and shows a read-only
folder-watcher card; catalog refresh remains a read and never starts another
watcher.

The adapter capability catalog now reports filesystem watchers as supported
and keeps webhooks unsupported for their actual reason: local filesystem
changes do not expose a webhook contract. This removes the prior contradiction
where the UI claimed event-driven reconciliation while the machine contract
still claimed polling-only behavior.

## Verification and confidence

Red-first manager tests initially failed to compile because the manager, health
store, and merged surface did not exist. Focused Go tests now prove configured
pull-only selection, no duplicate start on unchanged reconciliation, exact
re-arm on path/account identity change, shutdown close, fixed-code failure and
recovery, retained last-success time, mode 0600 persistence, and no path/account
leak in health JSON. Focused race tests pass.

Five focused Swift tests pass for fail-closed contract decoding, semantic
presentation, and the new content-free health card. The first Swift invocation
failed before compiling repository code because an inherited Swift 6.1
toolchain is incompatible with the Xcode 27 SDK; the project-standard
`env -u TOOLCHAINS xcrun swift test` invocation passed.

Confidence is high for the bounded lifecycle and health projection. Full
repository verification passed: full Go tests, the full race suite, vet,
native and Linux builds, uncached end-to-end tests, and 1,871 Swift tests (32
intentional skips) with the complete snapshot/probe tail all passed. The first
full Go run caught this document's missing Mission YAML header; after adding
it, the design-doc guard and the repeated full gate passed. The same first run
also saw `TestSocketDecisionTrustModel` finish its assertions but receive a
late temporary-directory write during cleanup; it passed 5/5 in isolation and
again in both the repeated ordinary and race suites, so that transient is not
attributed to this collaboration slice.

Confidence is high for the bounded lifecycle, privacy boundary, capability
contract, and health projection. The exact `3f2b1292` snapshot is installed as
build 2886: main, origin, build-tree, Go-install, and Swift-install identities
match; the packaged and installed app executables are byte-identical; deep
strict signing and universal architecture checks pass; and the repository
remains private. An installed daemon field run with a real configured folder
remains pending. This slice does not claim migration/conflict UI, mobile
parity, or a live network provider.
