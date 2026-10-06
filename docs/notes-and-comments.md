# Notes and Comments: save locally, review a destination, then inspect delivery

Notes and Local Comments stay local by default. Configuring a destination,
choosing a comment default and approving a content write are separate actions.
A saved binding is not a delivery receipt or proof that a provider is ready.

This guide covers the repository's accepted CLI source. The standalone
Markdown setup flags landed in `d43539b0`; that source acceptance did not
update the installed CLI or certify desktop Add/Edit, web/mobile setup or a
live provider. Check the binary you intend to use before following the setup
procedure:

```bash
commandem version
commandem sync --help
```

Both `--preview-local-markdown-setup` and `--apply-local-markdown-setup` must
appear in help. If absent, the installed build cannot run this procedure.
Follow the project's normal build/update workflow before using these flags;
an accepted source change does not update a running app.

## Choose the right conversation

The [conversation taxonomy](../internal/collabsync/taxonomy.go) distinguishes
five concepts. These names describe routing and storage, not uniform feature
support across every provider or screen.

| Concept | Storage and audience | Effect |
|---|---|---|
| Private Note | Native note document with immutable revisions; owner-private by default | Preserves knowledge without starting an agent |
| Local Comment | Native Project/Campaign/Mission thread with immutable edit/delete revisions | Attaches discussion to a durable target; replies name a parent comment |
| Board Message | Local `board.jsonl`, addressed to a project or `all` | Records an addressed message with its own unread/history semantics |
| Work in Chat | Chosen provider/account's session and local index | Starts an agent turn and can send context to provider inference |
| External Tracker Comment | Reviewed external thread plus binding and receipt | Deliberately writes to the selected tracker audience |

The current `commandem notes` command and desktop Notes pane use a separate
timestamped Markdown scratchpad under the support directory. They do not
automatically write native Note revisions. An explicit legacy migration can
copy that scratchpad into the native store; later scratchpad edits are not
silently mirrored. See [migration and recovery](#migration-and-recovery).

## Save a local discussion

Replace `PROJECT` with the exact registered project name. Inspect the
effective destination first; the built-in choice is Local-only, but a saved
project or global default can differ:

```bash
commandem comment destination PROJECT --json
commandem comment thread PROJECT --json
```

For a Mission discussion, replace `MISSION_ID` with its durable
`m-xxxxxxxx` ID from the project's roadmap. A positional Mission number or
title is not a thread identity:

```bash
commandem comment thread PROJECT --mission-id MISSION_ID \
  --add "Please review the acceptance criteria." --json
commandem comment thread PROJECT --mission-id MISSION_ID --json
```

The add command writes a native local comment. The second reads that same
thread; neither publishes to a tracker or starts an agent. Ordinary
thread/default reads can quarantine invalid local state and disclose the
preserved original, so inspect recovery information before treating a result
as an empty discussion. In the app, check the target, destination and parent
reply context before saving. Keep a draft when loading fails and use Retry.

A binding, provider sign-in or `forge = "github"` does not itself enable
outbound Note/Comment synchronization. Each outbound write needs explicit
`bound` posture, an exact destination and an approved privacy review.

## What "External Tracker Comment" actually requires

The GitHub forge adapter (`internal/collabsync/forge_comment.go`) only
applies when the project's resolved forge posture is `github` (the manifest
`forge` field, or the settings.toml default; `forge = "none"` or an
unsupported forge discloses cleanly instead of erroring — see
`ForgeUnavailableError`). Even when a binding exists, `ReviewOutbound` refuses
to mirror a comment whose visibility is `private` or `project`: a GitHub
issue comment cannot prove private-resource preservation, so only a comment
explicitly marked `shared` is eligible, and every push is reviewed and
digest-approved before `gh` is ever invoked (`PrepareForgeCommentWrite` /
`ApplyForgeCommentWrite`).

- **CLI**: `commandem sync collaboration --preview-forge-comment FILE` builds
  the reviewed plan and prints its digest and any denials without touching
  `gh` or durable state; `--apply-forge-comment FILE --approve-digest DIGEST`
  applies exactly that reviewed plan. The equivalent pair for the network-free
  Local Markdown reference adapter is `--preview-local-markdown` /
  `--apply-local-markdown`.
- **Offline / `forge=none`**: both are first-class, tested states, not error
  paths. A Local Comment is fully usable — create, edit, delete, read — with
  no network and no forge configured. Only the External Tracker Comment
  destination is unavailable, and it says so.

## Configure a Markdown destination without exporting content

Use standalone setup to record one existing real Markdown directory. It
saves a push-only, local-primary binding and an empty checkpoint. The existing
`--apply-local-markdown` instead exports content and saves a two-way binding;
its request and approval are different. Do not use that content operation as
a substitute for destination setup.

Setup leaves comment defaults unchanged. It does not save a Note or Comment,
enqueue content, create destination files, import, start a watcher or replace
an existing binding. The [setup design and acceptance record](design-collaboration-standalone-markdown-setup.md)
explains the separate configuration boundary.

### 1. Prepare a request

Save a request such as this as `request.json`, replacing the directory with
an existing absolute path and choosing your logical identities:

```json
{
  "schema_version": 1,
  "binding_id": "demo-markdown",
  "account": "local-folder",
  "profile": "work",
  "project_id": "demo",
  "directory": "/absolute/path/to/existing-directory",
  "privacy_mode": "standard",
  "acknowledged": true
}
```

The directory must already exist and must not itself be a symbolic link.
The plan resolves its canonical absolute identity. Keep the Commandem
operations store and its lock outside this directory and its descendants.
Identifiers must be nonempty, valid UTF-8, without surrounding whitespace
or control characters. Account, Profile and project are metadata references;
setup does not authenticate an account or verify project registration.

Save review artifacts in a private working directory outside the destination.
They contain paths and account/Profile metadata and are not a sanitized
sharing format. A private shell file-creation mask keeps new artifacts
owner-only:

```bash
umask 077
```

### 2. Preview and read the exact plan

Preview inspects directory identity and does not write support state or
destination files. The shell redirection below saves the review artifact you
requested locally:

```bash
commandem sync collaboration --preview-local-markdown-setup request.json --json > preview.json
```

Read `local_markdown_setup_plan.allowed`, `denials`, `binding`, `retention`,
`disclosures` and `digest`. A valid blocked preview can exit successfully
while `allowed` is false; success means a review was produced, not that setup
is approved. The reviewed metadata has these meanings:

| Plan value | Meaning and limit |
|---|---|
| `binding.connection.provider = local_markdown` | Local Markdown reference adapter; no provider request during setup |
| `account` and `profile` | Exact logical identities, not credential availability or sign-in evidence |
| `binding.local_project_id` | Exact supplied project identity, not registry lookup proof |
| `binding.remote_container` | Resolved directory; path/type inspection does not prove write permission or audience |
| `binding.direction = push` | Push enabled, pull disabled; setup starts neither |
| `binding.authority = local_primary` | Local content is authoritative; configuration is not a merge or conflict resolution |
| `file_mode = directory` | One real directory; this setup does not persist an Obsidian-vault mode |
| `retention = local_filesystem` | Later exports retain current Markdown and tombstones, not immutable external history; filesystem/cloud replication and ACLs are not verified |

Standard and Strict permit acknowledged configuration. Incognito refuses
persistent setup. The setup digest authorizes only this configuration;
future content needs its own operation and privacy approval.

### 3. Extract the plan, then approve configuration

Apply reads only the `local_markdown_setup_plan` value, not `preview.json`'s
enclosing response. With `jq` installed, extract an allowed plan:

```bash
jq -e '.local_markdown_setup_plan | select(.allowed == true)' preview.json > plan.json
```

If extraction exits nonzero, stop and inspect the preview. After reviewing
the complete plan, run the separate apply command to approve its digest:

```bash
commandem sync collaboration --apply-local-markdown-setup plan.json \
  --approve-digest "$(jq -r '.digest' plan.json)" --json
```

Expected result: `local_markdown_setup.created` is `true` for a new binding.
There is no content-delivery receipt because setup did not deliver content.
Apply may create the ordinary support parent and lock file; a refusal after
locking is not a promise of zero filesystem entries.

### 4. Recognize replay and refusals

Repeating the exact apply command returns
`local_markdown_setup.created: false`. The existing binding/checkpoint,
saved bytes and timestamps remain unchanged. A different binding with that
ID is refused; choose a new deliberate identity for a new destination.
Standalone setup is create-only and supplies no edit/delete operation.

Both input flags accept `-` for stdin. Use one setup operation at a time,
target `collaboration`, and pass no project positional argument. Apply
requires the current digest and does not accept `--dry-run`; use preview
for inspection. Missing/changed approval and modified plan fields refuse.
Correct the request and produce a new preview instead of editing a reviewed
plan. Older, future or corrupt operations state needs its explicit
recovery/upgrade workflow; setup will not replace or quarantine it.
Duplicate JSON keys, invalid UTF-8, malformed Unicode surrogate escapes,
unknown or differently cased struct fields, trailing documents and inputs
over 2 MiB or 64 nested containers are refused with fixed diagnostics.
Case-sensitive mapping keys, valid surrogate pairs and literal replacement
characters retain their normal meaning.
Input/refusal errors return nonzero with a fixed stderr diagnostic and empty
JSON stdout. Do not continue extraction or apply after a failed preview.

## Preview a Comment against an existing saved destination

`--preview-saved-local-markdown-comment` inspects one saved push-only Markdown
binding without recreating it or widening it to two-way sync. Check
`commandem sync --help` first: accepted source is not proof that your installed
binary includes this flag.

Capture the exact saved binding ID and its `contract_digest` from the selected
entry in `collaboration_sync.bindings`, not from a setup approval digest. The
ordinary catalog command is `commandem sync collaboration --json`; unlike this
new strict preview, ordinary catalog and native thread reads can perform their
existing recovery behavior. Preserve any recovery notice before proceeding.

Prepare `saved-comment-request.json` using the current top-level local Comment's
actual ID, revision, target, body, visibility and provenance. This abbreviated
example needs your captured values in place of the uppercase placeholders:

```json
{
  "schema_version": 1,
  "binding_id": "EXACT_SAVED_BINDING_ID",
  "contract_digest": "STORED_CONTRACT_DIGEST",
  "source": {
    "kind": "comment",
    "id": "CURRENT_COMMENT_ID",
    "target": {
      "kind": "project",
      "project_id": "EXACT_SAVED_PROJECT_ID",
      "object_id": "EXACT_SAVED_PROJECT_ID"
    },
    "revision": "CURRENT_COMMENT_REVISION",
    "body": "The captured Comment body.",
    "visibility": "project",
    "provenance": {"origin": "local"}
  },
  "privacy_mode": "standard",
  "acknowledged": true,
  "private_sync_enabled": false
}
```

Copy any mentions, attachments, reactions or resolved state from the captured
source too. Campaign and Mission targets use their actual durable target IDs.
Replies, tombstones and provider-origin Comments are outside this operation.
Set acknowledgement and private-sync permission deliberately, not by copying
an earlier configuration approval. `acknowledged` is your explicit policy
decision; the CLI does not display an interactive consent prompt.

Inspect the content-free summary, or request the content-bearing JSON artifact:

```bash
commandem sync collaboration \
  --preview-saved-local-markdown-comment saved-comment-request.json
commandem sync collaboration \
  --preview-saved-local-markdown-comment - --json < saved-comment-request.json
```

Only this flag, `--json` and `--dry-run` can be combined as registered sync
flags. Explicitly supplied empty or false incompatible flags still refuse.
Flag/target errors exit 2;
input, schema and stored-state failures exit 1 without echoing imported data.
Unchanged CLI-parser errors, such as malformed boolean flag values, are
handled before this operation and retain their existing diagnostics.
A valid privacy-blocked review remains an inspectable preview, not a delivery
success. Incognito refuses this operation before operations state is read.

JSON returns `saved_local_markdown_comment_plan`. Inspect `review.allowed` and
`review.denials`, but do not treat `allowed: true` as permission to send:
`apply_available` is always false. The contract digest, complete semantic binding
snapshot digest and whole-plan digest are different proofs. This command reads
strict local operations state; it does not migrate, quarantine, lock, write,
enqueue, open the destination or contact a provider. It also does not look up
or authenticate the supplied native Comment's existence/current revision.
These guarantees describe the new operation. Unchanged executable startup can
read preferences/dotenv, initialize logging and recover abandoned Incognito
sessions before command dispatch. Global controls handled before flag parsing,
such as `--all-workspaces`, keep their existing startup behavior.

Keep JSON review artifacts private because they contain Comment content.
There is no Apply command for this plan. Do not feed it into
`--apply-local-markdown`, which is a different legacy operation. Use the separate
delivery workflow below to approve a write; native UI integration remains
separate work. See the [saved-destination review contract](design-615-saved-destination-comment-write.md)
for exact acceptance criteria and limits.

## Deliver a reviewed Comment through the saved destination

### Select the stored Comment directly

To avoid copying a Source by hand, use
`--preview-native-local-markdown-comment-delivery FILE|-`. Check
`commandem sync --help` first; source support does not imply the installed
binary has been refreshed. Select an exact stored Comment and saved binding:

```json
{
  "schema_version": 1,
  "binding_id": "saved-markdown-destination",
  "contract_digest": "sha256:<exact stored contract digest>",
  "native_source": {
    "schema_version": 1,
    "artifact_kind": "comment",
    "artifact_id": "<native Comment ID>",
    "target": {
      "kind": "mission",
      "project_id": "<exact project ID>",
      "object_id": "<durable Mission ID>"
    },
    "expected_revision": "<current native Comment revision>",
    "privacy_mode": "standard"
  },
  "acknowledged": true,
  "private_sync_enabled": false
}
```

```bash
umask 077
commandem sync collaboration \
  --preview-native-local-markdown-comment-delivery native-comment-request.json \
  --json > delivery-review.json
jq -ce '.saved_local_markdown_comment_delivery_plan |
  select(.inspection.review.allowed == true)' delivery-review.json > delivery-plan.json
```

Stop on any nonzero exit, then review and approve the extracted plan using the
apply command below. This reads the actual native Comment and rejects a stale
expected revision. Replies, tombstones, Notes and remote-origin Comments are
not eligible. Incognito refuses before persistent reads. Preview does not
write, lock, migrate or recover either state file, open the destination or
contact a provider. Ordinary executable startup and the existing support
locator retain their separate behavior.

The JSON includes `native_source_capture` alongside the existing delivery plan.
Its digests describe one local read, not authentication or an atomic read of
both stores. Apply still delivers the approved snapshot and does not recheck
native currentness. If the Comment is edited afterward, preview again to send
the edited version. The capture proof itself is not part of delivery approval.
See the [native-to-delivery preview design](design-615-native-comment-delivery-preview.md)
for the exact boundaries.

### Review and approve the delivery

Delivery uses a separate plan and approval. Check `commandem sync --help` for
both delivery flags before proceeding; source acceptance does not establish an
installed binary refresh. The older read-only plan above still cannot be applied.

If you used the stored-Comment preview above, keep its extracted
`delivery-plan.json` and skip directly to the shared approval command below.
As a manual supplied-Source alternative, use the captured request, save the
content-bearing review privately, and read the plan, verdict and disclosures:

```bash
umask 077
commandem sync collaboration \
  --preview-saved-local-markdown-comment-delivery saved-comment-request.json \
  --json > delivery-review.json
jq -ce '.saved_local_markdown_comment_delivery_plan |
  select(.inspection.review.allowed == true)' delivery-review.json > delivery-plan.json
```

Stop on either command's nonzero exit. A successful preview only means a review
was produced. `allowed: true` is a privacy verdict, not a delivery receipt.
Compact extraction keeps the plan within the 2 MiB input budget; arbitrary
pretty-printing can exceed it. Do not edit approved content or disclosures.

After reviewing the plan, explicitly approve its delivery digest:

```bash
commandem sync collaboration \
  --apply-saved-local-markdown-comment-delivery delivery-plan.json \
  --approve-digest "$(jq -r '.digest' delivery-plan.json)" --json
```

Expected success is `local_markdown_write.state: "done"`, with an operation ID,
binding ID, review/preview digests and managed remote identity. The delivery
digest is different from the inspection digest and privacy-review digest;
neither of those can authorize this apply. Plain summaries omit Comment body,
while JSON review files contain it and must remain private.

Apply never recreates or widens the saved push-only configuration, creates a
native Comment, or verifies that the supplied source is its current native
revision. It checks the complete saved binding before enqueue and again when
claiming the operation. Changed metadata requires a new review. The worker
uses the binding captured at claim, not a later replacement; this is not
continuous revocation after claim.

Exact completed replay returns the same historical operation with `created:
false` and does not write the destination again, even if configuration has
changed since delivery. A nonzero execution result may leave a queued or retry
operation. Inspect durable state before retrying, and use its reviewed recovery
workflow instead of guessing with a new Comment. Replies, deletes, other
providers and desktop delivery controls remain outside this operation.

Both flags accept `-` for stdin. Preview can use `--dry-run`; apply cannot.
Missing approval, conflicting flags, denied privacy, Incognito, altered plans,
stale bindings and unsafe state refuse with fixed diagnostics. See the
[delivery contract](design-615-saved-comment-delivery.md) and its
[real CLI controls](../test/e2e/collaboration_saved_comment_delivery_test.go).

## Inspect delivery separately

Use the collaboration catalog and Sync Activity to inspect recorded binding,
operation, review and receipt state:

```bash
commandem sync collaboration --json
```

Recorded configuration is distinct from queued, failed or delivered content.
The catalog is not a connection-health check, credential probe or evidence
of collaborator access. For a failed eligible Local Markdown delivery,
reopen its original reviewed retry; do not create a duplicate comment to
guess whether the first write succeeded. See the
[adapter authoring and recovery guide](collaboration-adapter-authoring.md).

Local Markdown is a network-free reference adapter. A chosen folder may be
replicated by unrelated filesystem/cloud software; Commandem does not
inspect or certify that replication. Obsidian inspection/export support is
not Obsidian Sync or an editor certification. Forge fixture/conformance
evidence is not live private-provider acceptance. CLI setup source does not
establish desktop Add/Edit, binding replacement/deletion, defaults, stored
Obsidian mode or web/mobile setup parity.

## Migration and recovery

`commandem comment migrate-legacy` previews copies of scratchpad Notes,
roadmap Campaign/Mission comments and legacy activity-feed comments into the
native store. `--apply` performs the idempotent copy without editing or
deleting source files; a mode-0600 backup precedes the first changing batch.
Migration is explicit and separate from Markdown setup. Preserve source
content and recovery evidence before choosing a later resolution.

Deleting a native comment retains its revision/tombstone history. The
scratchpad's `commandem notes PROJECT --clear` deletes that scratchpad file;
it is not an undo, native revision edit or delivery repair. Inspect Note
conflicts before explicitly choosing a resolution; setup cannot resolve them.

## Verifying this document against the contract

The [CLI setup implementation](../cmd/commandem/collaboration_binding_setup.go)
and [package setup boundary](../internal/collabsync/local_markdown_binding_setup.go)
define the request, exact-plan approval and create-only behavior. Their
[real-binary controls](../test/e2e/collaboration_binding_setup_test.go) cover
file/stdin preview, metadata-only apply, replay, tampering, blocked plans,
occupied identities and strict input. The
[scratchpad command](../cmd/commandem/notes.go) and
[native thread store](../internal/collabsync/thread_store.go) define their
different persistence paths. These are local source controls, not live
provider, device or installed-build certification. If guide and source
disagree, report the guide drift with the exact command and observed result.
