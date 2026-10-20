---
mission_id: m-77df8e59
---

# Disclose deferred guidance writes during preview

## Trigger, evidence and mechanism

The coordinator's 2026-10-20 follow-up identified a narrower gap after the
[writer fix](design-guidance-writer-fix.md): `PlanGuidance` described pending
writes without checking the tracked guidance state. The mutating `Apply`
boundary refused that same state later. This made a successful-looking preview
different from the eligible action. Health's independent freshness projection
also called a stale dirty target fixable and reported that it would update.

Criteria and new tests preceded treatment on unchanged source `720b3bf0`.
Private real-Git fixtures dirtied each canonical tracked guide in turn and
called the actual planner, Health checker and Cobra brief preview. The natural
baseline returned 1 after 246.823 seconds: exactly 22 test identities, ten PASS
and twelve FAIL. Nine failing leaves showed misleading write/fix offers; three
additional failures are parent statuses. The five planner healthy opposites and
four Health/CLI healthy leaves passed. No compile/setup failure, fixture INVALID,
provider call, guidance mutation or receipt was the discrimination.

The old Apply protection held; this is a preview-truthfulness defect, not a
convicted overwrite or bypass of the mutating guard.

## Bounded change

The planner uses the existing complete tracked-guidance Git check when a
nonblocked projection has pending writes. An error returns the existing fixed,
content-free refusal before callers print a would-write claim. Malformed marker
projections retain their named manual-repair precedence. A genuinely unchanged
plan still succeeds even if user prose outside the managed block is dirty.

Health uses that same planner before offering a stale guidance fix. A blocked
write is a failing, nonfixable check whose human `message` and JSON `message`
say `brief sync deferred` and the safe reason. This changes no health status
vocabulary, JSON schema, CLI flag or scorer. Brief already displays shared
planner errors as deferred, returns 1 and excludes them from would-change
counts. There is no new brief JSON format.

`Apply` still independently checks preimages and Git before mutation. Existing
static dirty/index/filter fixtures retain their exact zero-write and reason
assertions while accepting refusal at the earlier Plan stage. Separate actual
clean-Plan controls then deliver a changed preimage, concealed index flag or
applied filter and require the appropriate refusal from Apply. They never
construct private plan state to bypass the production preview.

## Qualification and confidence

The unchanged original 22 test identities and assertions then all passed in
46.263 seconds. Additional late-conflict controls establish that successful
preview does not authorize later conflicting writes. Complete affected
brief/health packages passed the same 240 identities normally (76.693 seconds)
and under the race detector (153.684 seconds), including all three late-conflict
arms and their parent. The focused real-CLI race selection passed 66 identities
across exactly 17 named top-level tests (241.955 seconds). All original 22
matching identities occur in those broader sets; these are overlapping gates,
not independent experiments. Scoped vet and a private CLI build passed with
empty output. Each recorded child returned naturally, was waited, had its
process group absent and retained exact frozen source, without signals,
fixture INVALID, test skips or race warnings.

The normal source commit passed six applicable hooks; the two native hooks
correctly skipped because no native files changed. Both author and committer
use the project pseudonym and verified GitHub noreply identity. Installation
was explicitly skipped by the existing workbench-branch post-commit policy.

Normal rebase adopted all of main `ccc11240`, yielding source `a695e611`, with
all owned runtime/test/doc bytes preserved and all 881 foreign Missions and
top-level manifest semantics unchanged. The intervening base changes are
documents, roadmap records and unrelated Swarm test-only Python discovery;
there is no production Go, module, shared initialization or overlapping
guidance-source change. The exact focused
`TestNumberedDesignDocsCarryStableMissionID` gate then passed: one actual test
identity, no fail or skip, natural exit 0 in 99.532 seconds. Its 303 numbered
design inputs and manifest match that accepted clean tree. This unit does not
borrow or silently patch the coordinator's inherited frontmatter repairs.

The second commit closes only bounded task `t-0dbd37f9` and records these
results. Its normal metadata hooks are recorded separately in READY. The
parent remains `now`; coordinator full integration remains pending after
source qualification. READY names the source commit and the separate metadata
commit in order, rather than presenting a documentation head as product code.

Health's fixture calls the actual checker and serializes its existing Result;
the human command's existing label formatter includes that same message. This
does not claim a full engineering-health probe or installed-app qualification.
All repositories, registry/state and Git inputs are private synthetic fixtures.
No owner-tree apply, provider, native build, full Go suite, install, restart or
publication is authorized by these tests.

Preview eligibility is point-in-time. It is neither authentication of Git
state nor an atomic filesystem transaction; edits can still race the final
apply check and rename, as the original writer design records. Receipt policy,
the no-dirty-override rule and explicit-only lesson refresh remain intact.
