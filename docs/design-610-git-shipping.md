---
mission_id: m-2fc6d03d
---

# Reviewed ordinary Git delivery

## Trigger and scope

Mission 610 asks for ordinary repository branch/path selection, provenance and
conflict-safe synchronization. The existing adapter is real but is not exposed
by a product caller. Inspection found three mechanisms needing actual controls:
whole-checkout `clean -fdx`, a sidecar-only pull cursor, and stale reviewed writes
applied after fetching a newer artifact. This slice reuses that adapter and adds
an exact reviewed delivery API. No external provider or private-authentication
certification is claimed.

## Preregistered sample criteria

Before changing the transport, run three real local-bare-remote controls through
its real Push/Pull methods:

1. An ordinary Git edit after a consumed initial pull must produce a new event
   containing the edited body and the commit that changed it. A missing event
   is FAIL and convicts the sidecar-only cursor mechanism.
2. Pull/Push must preserve the ordinary checkout's tracked, untracked and ignored
   file bytes. Removal or alteration is FAIL and convicts whole-checkout cleanup.
3. A reviewed write based on an older artifact must refuse after a second writer
   changes it, retaining the remote winner. Accepting and overwriting is FAIL
   and convicts the missing artifact precondition.

The original adapter is the deliberately broken control: all three must fail
for their named reason before repairs. After repair all three must pass, and an
ordinary current reviewed create/edit must still succeed (the positive control).
Git subprocess commands and independent remote reads establish treatment delivery,
not merely returned status. Focused tests only; no external remote, full-suite
run, installation, research batch or publication is authorized in this lane.

## Intended mechanism

Read the selected ordinary checkout only to resolve its canonical Git metadata
and explicit configured remote. Synchronization owns a private working clone
under that metadata, with an exact selection marker and a cross-process lock.
Never stage, checkout, reset or clean the ordinary user checkout. Persist exact
repository/remote/branch/namespace selection in the opaque capability contract;
the provider factory strictly validates its own extension.

Reviewed delivery binds a current artifact revision. Push checks that revision
after fetch and refuses stale writes; a later remote race is refused by Git's
ordinary non-force push and retains the original precondition on retry. Pull
uses actual Git tree/commit observations and current managed Markdown rather
than trusting that ordinary Git tools update Commandem's sidecar.

## Claim boundaries

Current portable fields, attachment references and explicit tombstones are in
scope. Immutable Note ancestry, transferred attachment bytes, collaborator ACLs,
live providers, private authentication certification and automatic watchers are
not. Auth remains the explicitly disclosed noninteractive Git CLI delegation.
The existing watcher/dependency HOLD is unchanged.

## Review counterexamples and correction record

The initial three preregistered controls all failed against the original
transport: ordinary remote edit returned zero events at cursor 1; checkout
cleanup removed untracked/ignored files; a stale reviewed write was accepted
and the independent bare-remote read contained its stale body (1.778s).
After the repair the same named requirements passed (2.770s). The original
RED receipts are tool output in this session, not preserved raw log files.

Additional review controls were exploratory, added after that initial
preregistration. Their expected outcomes were encoded in test assertions before
running; this document does not retroactively call them preregistered:

- A private network destination must refuse before a real transport-command
  sentinel. The first run reached that sentinel (RED, 0.396s). Private-resource
  capability is now partial, qualified only for explicit filesystem remotes;
  network private previews are denied without observation, and Push also refuses.
- A global Git URL rewrite redirected delivery to another local bare remote.
  A direct independent `show-ref` proved the unreviewed remote received the branch
  (RED, 0.610s). Adding an empty command-line multivalue was not suppression.
  Both the original-checkout reader and owned runner now refuse configured URL
  rewrites before remote access; existing configuration is never modified.
- A remote namespace symlink must preserve the external directory. The first
  fixture falsely passed because its synthetic review digest used rawDigest on
  non-JSON and was empty, causing an earlier identity refusal. Replacing it with
  a real allowed OutboundReview delivered the condition: Push failed at Git add
  but an external directory had already been created (RED, 0.596s). Existing
  managed ancestor directories are now checked after fetch before reads/writes.
- A real `.gitattributes` text rule changed mixed CRLF/LF body bytes to LF
  during staging (RED, 0.803s). Exact raw blob/cache-entry staging now preserves
  the reviewed bytes while retaining normal commits and non-force pushes.

The first product test's final receipt-count assertion incorrectly expected
inbox receipts before inbound application. Its actual create/edit/pull/replay
checks passed; the oracle was corrected to the two acknowledged push receipts.
This was a test-design correction, not a transport fix.

## Exact product contract and compatibility

`PrepareGitDelivery(ctx, request)` returns a private, content-bearing plan whose
digest covers the source, OutboundReview, artifact precondition, and complete
repository/remote endpoint/branch/namespace selection. The explicit configured
remote name is the logical account. Preview uses only temporary clone files;
apply uses a private owned clone and the shared durable reviewed outbox.
`ApplyGitDelivery(ctx, store, plan, plan.Digest)` returns content-free delivery
identity/state. `PullGitDelivery(ctx, store, bindingID, limit)` records typed
inbox observations from the saved strict selection; it does not apply or merge
native Notes. CLI callers must expose only count/identities from its inbox.

The provider-owned opaque binding embeds ordinary Binding fields plus required
`git_selection`; its full digest is retained by the shared runtime. The retained
payload embeds ordinary Preview fields plus the exact expected artifact revision
and selection digest. Shared readers can still project their established fields.
The Git factory strictly checks its extension and direction flags. State/locks
must be outside the ordinary checkout and its actual Git metadata, including a
linked checkout whose metadata is elsewhere. Remote symlink ancestry refusals
are point-in-time checks, not hostile concurrent inode-replacement protection.

Evidence revision is `generic-git/v2`. Pull cursors use actual changing commits
and frozen-page commit snapshots, not the former sidecar-only integer sequence.
Old integer cursors and old bare source-only Git payloads explicitly refuse;
there is no implicit migration. No prior binary had a Git product delivery
caller. The committed sidecar retains acknowledged replay and tombstone data;
its sequence is not authoritative for ordinary Git edits. Outbound replay
retains its original precondition; a same-artifact winner requires a new review.

Original Task 3 remains open for uncertified private-remote authentication and
broader live-provider proof. This bounded source/product delivery slice does not
close the full Mission, Task 7, Note ancestry, daemon watchers or live providers.

## CLI and integration evidence

The product commands are explicit:

```sh
commandem sync collaboration --preview-git-delivery request.json --json
commandem sync collaboration --apply-git-delivery plan.json --approve-digest DIGEST --json
commandem sync collaboration --pull-git-binding BINDING_ID --json
```

Preview JSON contains private review content. Apply emits only delivery
identities/state/provenance; Pull emits only binding identity and event count,
recording pending observations without native import. File and stdin readers
refuse duplicate, escaped duplicate, unknown and case-alias members; conflicting
supplied flags refuse before input/state/Git, including explicit empty/false.

The final core sample passed fourteen top-level tests normally (12.294s) and
under race detection (15.766s). CLI race passed six criteria, 153 test-pass events
and 149 leaves, with no failures/skips. The actual private source binary then
passed preview, wrong-approval refusal, delivery, exact replay and two saved Pulls
(exits 0/1/0/0/0/0; counts 1 then 0), preserving ordinary checkout files and exact
remote mixed-ending Markdown bytes. No external remote or native import ran.

Two CLI test assumptions were corrected: the reported revision names the content
commit before its separate provenance commit, and a pending observation produces
no inbound application receipt. No production repair came from these oracles.
Independent final source and CLI reviews found no remaining concrete blocker.

Root's first full integration run failed 16 test events (8,046 passes, 20 skips):
the new dispatcher took precedence over older standalone conflicting-flag error
causes, including the real-binary e2e boundary. All refusals still preceded
writes. The source correction moves only the new dispatch after established
standalone handlers; every original assertion remains. Combined old/new routing
race checks passed (8.738s). The initial full raw JSON is retained with SHA-256
`ae0f0229e5f34935be13675b32c288bb36f17d212809c5bc6b140e9cc9382ccf`.
Corrected full Go/e2e and normal source gates govern final acceptance.

The corrected uncached full Go/e2e run passed 8,062 test events with twenty
named skips and no failures; vet/build also passed. The actual source binary
smoke sample and the independent routing correction review remain separate
evidence. Corrected full raw JSON SHA-256 is
`cb5deb9303fd3c0c351037cb1114a888394bc176118ac61647c803df4c800017`.
Skipped live/browser/optional-tool checks are not certification. Installation,
restart and source publication remain suppressed.

## Frozen focused verification

On parent `852bce1a`, the final focused command
`go test ./internal/collabsync -run '^TestGitDelivery|^TestGitAdapter' -count=1 -v`
passed all 14 top-level tests in 12.294s. The corresponding `-race` command passed
the same 14 tests in 15.766s. The selected tests exercise real isolated local
bare remotes, reviewed create/edit/pull/replay, stale-write refusal, ordinary
checkout preservation, mixed body endings, namespace symlinks, URL rewrites,
private network refusal, strict direction flags and state containment.
`git diff --check` also passed. No full-suite, vet, build, live-provider or private
authentication certification result is claimed by this lane.

The raw final receipts are local temporary files, not committed artifacts:

- `/private/tmp/commandem-610-git-focused-final-normal.log`, SHA-256
  `e80661a4e067d84390768f2d8e048ef7c2c1e6cba85e1db8c262cdb1044fc8dc`.
- `/private/tmp/commandem-610-git-focused-final-race.log`, SHA-256
  `89c4f9b9ba3b7aa691d3dfb5c5e362728e4a9ce47ef1cc535e89f1cf7efee0f9`.

These receipts verify the bounded Task 13 source/product slice. Integration,
full project gates and roadmap recording belong to the root integration lane.
