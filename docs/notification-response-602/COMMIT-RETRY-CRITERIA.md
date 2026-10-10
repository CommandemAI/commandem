# Unexpected normal commit-gate failure

Before retry: the first normal full Swift hook passed. The mandatory commit hook
then exited 1: 2,725 tests, 32 skipped, one failure at
`TabSwitchAccountPickTests.swift:171`. The returning native transcript was not
visible, while the saved messages and conversation pins passed their assertions.
All seven notification response controls passed inside that same failed suite.
No commit or land occurred.

Foreign full Swift suites overlapped the commit run. The failing test changes a
global renderer preference and uses a fixed settle interval. Either interference
or timing is a hypothesis; the observed overlap does not establish a cause.
The transcript source and test are unchanged in this notification unit.

- Run only `TabSwitchAccountPickTests` once, through the existing fake-transport
  fixture, after metadata shows no other Swift/XCTest/snapshot fixture process.
  No installed CLI, provider call, permission or owner-app action is permitted.
- If either test fails, retain its exact failure and stop the commit retry. Do
  not change chat or renderer code without a convicted mechanism and ownership.
- If both tests pass, classify the prior failure as intermittent with cause
  unknown. Retry the normal commit gate once, retaining the original negative.
  The entire unfiltered gate must pass; no skip flags or hook bypass are allowed.
- If a peer gate begins during verification, record the overlap. A passing
  focused test cannot certify whole-machine quiet or substitute for the full
  commit gate. Installed-app behavior remains outside this unit's claim.

## Integrated-source gate

The unchanged-source isolation and one full normal retry passed. Its commit
`71ac2dbe` could not land because the upstream voice/app lane added a roadmap
task in the same position. Current main also includes that lane's Swift changes
and conversation-find changes. The land command rebases without running a
post-rebase test gate, so the earlier pass cannot qualify this newer tree.

- Preserve both durable roadmap task IDs, every upstream comment, the voice/app
  source and root464's manual-clear callback. Keep the notification item pending.
- Once the active matrix gate releases, require fresh bounded native-process
  metadata before running the normal unfiltered commit gate on this integrated
  tree. Do not repeat the qualified RED or generic controls.
- A failed hook prevents landing and must retain its exact negative. Do not
  bypass a hook, weaken an assertion or change unrelated source to obtain green.
- After a passing normal gate, land immediately without push. Verify the landed
  source and callback, then close only the bounded notification task in a
  documentation/roadmap commit. Record actual owned process closure and limits.

For this ordinary local gate, serialization is checked by the observed peer
Swift/XCTest processes exiting, two empty bounded native-process inventories at
least 45 seconds apart, an immediate launch preflight and a coordinator heads-up.
This does not certify whole-machine quiet, completion of the peer's whole task
or absence of a later peer launch. Record any subsequently observed overlap.
