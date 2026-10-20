---
mission_id: m-9a41596e
---

# Bounded derived workspace-cache reads

## Trigger and observed source

The October 20 continuation audit found that `WorkspaceScan` reads its optional
`privacy_scan_cache.json` through unbounded `os.ReadFile` before running the
bounded authoritative scanner. Unlike the scanner's worktree reads, this
derived-state read checks neither regular-file identity nor byte size. This is
a source observation, not a claim that an owner's cache caused a hang.

The completed M852 task `t-e082d300` changed scanner-version cache identity.
This investigation is a distinct filesystem-input boundary; it does not reopen
that task or change the v2 key, scanner predicates, or deliberately unchanged
HEAD-based dirty-edit behavior. Its new roadmap child is `t-589d18cf`.

## Preregistration, written before execution

Use only newly created private support directories and synthetic cache entries.
No owner cache, account configuration, journal, provider, or native UI is read.
All tests run serially. A child test process receives only explicit private
HOME/support paths and protocol pipes; the parent waits for it and closes its
own FIFO peer. Watchdog termination is an invalid instrument result, never a
successful security assertion.

Hypotheses and frozen criteria:

1. **FIFO availability:** current reader reaches a blocking FIFO open. A helper
   announces readiness and waits for an explicit start token. A successful
   nonblocking writer rendezvous proves a reader opened the FIFO, rather than
   inferring blockage from elapsed time. The parent then writes one synthetic
   valid entry, closes the peer, and joins the child. That observed rendezvous
   plus the delivered valid cache hit is RED; a cache-miss response is GREEN.
   A nonblocking candidate may briefly open the FIFO before rejecting its mode;
   a racing writer rendezvous alone is not a failure if the reader returns miss.
   A missing
   handshake, watchdog, unexpected child exit, or unjoined child is INVALID.
2. **Symlink exclusion:** a static cache symlink to a private valid-entry
   sentinel must miss; the current reader is expected to accept it. Sentinel
   bytes and identity must remain unchanged. This proves static final-leaf
   handling only, not arbitrary filesystem-race resistance.
3. **Byte admission:** a valid entry padded with legal JSON whitespace to
   exactly 16 MiB remains readable; 16 MiB plus one must miss. Both contain the
   identical key and scan. Current unbounded reads are expected to accept both.
4. **Healthy opposites:** ordinary valid entries hit; missing, malformed,
   wrong-key and directory entries miss. Existing current-contract disk hits,
   deliberate same-HEAD dirty edits, and legacy-v1 invalidation stay unchanged.

The reader size proposal is **16 MiB of serialized cache bytes**, not 16 MiB of
workspace content. The authoritative scanner admits at most 2,000 files and
20 MiB input by default, but its finding list has no serialized-output ceiling:
each matching line/pattern may add another finding, and paths are repeated.
Therefore no finite cache budget can honestly fit every existing writer result.
The cache is optional: larger authoritative scans must still be returned and
must not become a truncated or empty privacy decision. Any writer-side
oversize-publication rule is OUT OF SCOPE; this unit preserves the writer
unchanged, so a larger valid writer output may repeatedly miss this optional
cache without changing or skipping the authoritative scan.

## Treatment after observed RED

Reject non-regular static final leaves and open with no-follow/nonblocking flags
on Darwin/Linux, so a FIFO substituted after the first check cannot block the
open before its descriptor type is checked. Inspect the opened descriptor and
capture its regular size, at most 16 MiB, before allocation. Read only that
extent plus one, require the exact captured size and complete JSON/key, and miss
on invalid state. Recheck descriptor and path metadata to reject observed
replacement, truncation or extension. Close every opened descriptor exactly
once; a close error also yields a miss. These metadata checks do not establish
that every concurrent change is detected.
Preserve malformed-cache fallback to the real scan and retain all existing
cache keys and gate/scanner policy. Do not claim authenticity against a user
who can edit their own support state, total allocation bounds, or every racing
filesystem mutation. A static pre-open check alone is not a universal special-
file race guarantee. On other platforms the disk cache deliberately misses
rather than substituting an insecure open. `WorkspaceScan` still calls the
unchanged authoritative scanner and uses its in-process memo. A build-tagged
unsupported-platform test compares that fallback with the actual independent
scanner. The old disk-positive dirty-edit test skips only on these unsupported
platforms; its Darwin/Linux assertions remain unchanged. A cross-compile is
only compilation evidence, not Windows runtime qualification.

## Results and confidence

Baseline `/private/var/tmp/cm-commandem-followups-20261020/b/baseline-r1`
completed naturally with exit 1 in 2.734 seconds on unchanged production:
12 test identities, 8 PASS and 4 FAIL. Passing identities comprise six healthy
leaves, one parent and the explicitly inert helper; failing identities comprise
three mechanism leaves and their byte-boundary parent. The plus-one valid JSON
entry and static symlink were admitted. The FIFO receipt records readiness,
kernel rendezvous, complete peer write and natural child join, followed by a
cache hit with the exact seven-file synthetic result. No watchdog or signal
supplied the verdict; source pins were unchanged and the owned group absent.

The three preregistered mechanisms therefore have actual semantic **RED**
controls; this does not establish an observed owner incident.

Candidate `matching-r1` completed naturally with exit 0 in 1.907 seconds:
the exact same twelve identities all PASS, with no skip. The FIFO helper now
returns miss without a writer rendezvous, and its owned process joins normally.
Static symlink and plus-one serialized-size controls now miss while the exact
size and ordinary valid writer controls retain their hits. Criteria 1–3 PASS.

Affected `cache-normal-r1` and `cache-race-r1` completed naturally with exit 0
in 4.501 and 9.490 seconds. Both have the same twenty identities, all PASS,
zero skips: fifteen substantive leaves, three parent statuses, and two explicitly
inert helper methods. They include actual current-contract disk hits and
same-HEAD dirty-edit behavior, legacy-version invalidation, malformed/wrong-key
fallback with delivered workspace findings, and in-process memoization.
Criterion 4 PASS on Darwin ARM64. Scoped vet and library build exit 0.

Windows ARM64 and Linux ARM64 test binaries compile with `CGO_ENABLED=0`;
neither binary was executed. Windows includes
`TestWorkspaceCacheUnsupportedPlatformMiss` and
`TestWorkspaceCacheUnsupportedPlatformAuthoritativeFallback`, excluding the five
Unix reader fixture methods by build tag. Linux includes those five Unix fixture
methods and excludes the two unsupported-platform methods. These are compilation
and build-selection results only: the unsupported-runtime fallback tests remain
unexecuted, and Windows runtime behavior is not certified.

Every run retained exact owned source pins, waited for its direct child, observed
its process group absent and used no signals. Raw source/command/result/log
receipts are under `/private/var/tmp/cm-commandem-followups-20261020/b/`.
Root accepted the scoped verdicts and authorized the bounded roadmap task
`t-589d18cf` complete, with parent M852 still `now`. Final candidate source review,
normal commit hooks and root integration are separate gates; none is implied by
these focused results. No provider calls, owner-tree scans, commits or integration
have run for this unit.
