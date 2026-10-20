---
mission_id: m-59b6972f
---

# Health's owner-eye findings in human output

The coordinator's 2026-10-20 owner's-eye review found a presentation gap:
`health --json` included each notification-budget finding and its repair action,
but human `health` printed only the rolled-up status and a full-audit command.
The existing bounded health signal could therefore name two failures in its
summary without showing either cause or fix.

The mechanism is in the human output branch, after scoring. Its single summary
print discarded `owner_eye.findings`; the JSON encoder retained them. The
treatment projects each existing finding's name, status and message, followed
by `fix:` only when the JSON finding has a nonempty fix. It preserves the
summary, full-audit command, order, JSON contract, scorer, collector and exit
policy. A healthy finding does not gain an invented fix. The owner-eye subset
remains informational for health's exit code.

## Qualification

Criteria were written before the baseline. The fixture exercises real Cobra
dispatch, `cmdHealth`, inbox collection and the existing scorer. All state is
private: a missing registered directory short-circuits project checks; synthetic
approval files use the test process PID without a process-start lookup or socket;
synthetic awaiting-approval runs provide a second independent notification kind.
JSON must first prove the exact kind names, collapsed counts and expected
statuses. Human output must then contain every JSON finding and nonempty fix.

The first attempt was INVALID: the fixture used the wrong return arity for
`registry.Register`, so no test ran. That raw compile failure is retained.
After correcting only that call, unchanged production yielded the expected
five test identities: the empty healthy leaf passed, the three detail-bearing
leaves failed, and their parent failed. The mixed case proved both approval and
plan findings were delivered in JSON but omitted from human output. The source
and test process group closed naturally and unchanged.

The unchanged five-case fixture then passed all five identities on the narrow
printer treatment (80.576 seconds). The affected race selection passed all 68
identities across the 27 planned health-presentation and complete owner-eye
scorer test groups (64.024 seconds), retaining all five matching cases. Scoped
vet passed (11.846 seconds), and a private CLI build passed (22.815 seconds).
Every process was waited naturally, its group was absent afterward, source
pins remained unchanged and no signal, invalid fixture or race warning was
observed. These are focused checks, not a full suite or installed-app claim.
After a normal source commit and safe rebase onto `7c85f300`, the unchanged
five-case fixture and exact numbered-design-ID gate passed together: six
identities, zero failures or skips (113.176 seconds), with unchanged source
pins and natural process-group closure. The baseline compile failure and
semantic RED remain retained. This closes only the new bounded child; the
coordinator still performs integration and full-suite qualification.

## Limits

This is notification-budget presentation, not the full doctor audit or a new
recurrence ledger. It does not certify real notification delivery, GUI rendering,
every consumer, or an assembled-window review. No owner state, provider, socket,
native app or live notification is used by the fixture. `cmdHealth` can record
its normal private `health.json` state even without `--apply`; the test does not
claim the whole command never writes. The missing-directory check preserves
health's existing exit code, independent of the owner-eye status.

Only a new bounded child can close after its matching gates. The original six
Owner's Eye tasks and their parent remain open.
