# Notes and Comments: what's local, versioned, addressed, or external

Commandem's Mission 608 conversation model names five distinct concepts. This
page states, per surface, which store backs each one and what that implies
for privacy and durability. It does not replace the frozen wire contract
(`internal/collabsync`'s `ConversationDefinition` taxonomy); it is the
human-readable index into it.

| Concept | Store | Versioned | Addressed | Leaves this machine |
|---|---|---|---|---|
| **Private Note** | project scratchpad (`NativeStore`) | yes (immutable revisions) | no | never |
| **Local Comment** | Project/Campaign/Mission thread (`NativeStore`) | yes (immutable edit/delete revisions) | no (thread-scoped, optional `parent_id` reply) | never, unless explicitly mirrored (below) |
| **Board Message** | `internal/board` (`board.jsonl`) | no | yes (`project`, `all`, or a named recipient) | never |
| **Work in Chat** | the agent's own transcript, not a comment store | n/a | yes (a live turn) | only via the chosen provider's inference call |
| **External Tracker Comment** | the forge (GitHub issue), mirrored from a Local Comment | yes (the source revision that produced it) | no (thread-scoped) | yes, deliberately, when a binding + destination choice authorize it |

## Local is the default and stays local

A Private Note and a Local Comment are both durable, versioned, and local by
default. Nothing about creating a binding, signing in to a provider, or
setting `forge = "github"` opts them into sync by itself — `SyncPosture` must
be explicitly `bound`, and the binding must name the exact destination
(`internal/collabsync/local_markdown_write.go`, `internal/collabsync/forge_comment_write.go`).
CLI, desktop, and mobile all read the same `NativeStore`, so the icon a
Project/Campaign/Mission row shows for "Comment" always opens this thread —
never Agent Chat, never a Board Message.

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
- **Migration**: `commandem comment migrate-legacy [--apply]` copies existing
  project scratchpad Notes and roadmap Campaign/Mission comments (plus legacy
  activity-feed comments) into the native store, idempotently and without
  editing or deleting any source file; a mode-0600 backup is written before
  the first changing batch.
- **Offline / `forge=none`**: both are first-class, tested states, not error
  paths. A Local Comment is fully usable — create, edit, delete, read — with
  no network and no forge configured. Only the External Tracker Comment
  destination is unavailable, and it says so.

## Configure a Markdown destination without exporting a comment

Standalone destination setup is separate from `--apply-local-markdown`,
which is a content-export operation. The setup path reviews an existing real
directory and creates only a push-only, local-primary binding and its empty
checkpoint. It does not create a comment, export a file, replace a binding,
select a default, import content or start a watcher.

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

Preview is write-free. Read `allowed`, `denials`, the exact destination and
all disclosures before approving. The account, Profile and project are
metadata references, not evidence of authentication or project existence.
Directory inspection does not verify filesystem permissions, collaborator
ACLs or external/cloud replication. Incognito refuses persistent setup.

```bash
commandem sync collaboration --preview-local-markdown-setup request.json --json
```

Apply accepts only the `local_markdown_setup_plan` value from that response,
not the enclosing response object. If you use `jq` to extract that value:

```bash
commandem sync collaboration --preview-local-markdown-setup request.json --json > preview.json
jq '.local_markdown_setup_plan' preview.json > plan.json
commandem sync collaboration --apply-local-markdown-setup plan.json \
  --approve-digest "$(jq -r '.digest' plan.json)" --json
```

Both input flags also accept `-` for stdin. Missing or changed approval,
tampered plans and occupied binding IDs refuse rather than overwrite.
An exact replay reports `created: false` and leaves saved bytes and
timestamps unchanged. Older, future or corrupt operations state requires
its own explicit recovery/upgrade workflow; setup will not replace it.
Duplicate JSON keys, invalid UTF-8, malformed Unicode surrogate escapes,
unknown or differently cased struct fields, trailing documents and inputs
over 2 MiB or 64 nested containers are refused with fixed diagnostics.
Case-sensitive mapping keys, valid surrogate pairs and literal replacement
characters retain their normal meaning.
Review artifacts contain destination/account metadata; keep them local and
do not treat exact successful JSON as a sanitized sharing format.

This approval configures a destination only. Future content writes need
their own exact operation and privacy review. Desktop Add/Edit integration,
defaults and replacement/deletion are separate work; CLI source support
does not imply those controls are available in the installed app.

## Verifying this document against the contract

The claims above are properties of `internal/collabsync`'s pure functions
(`ReviewOutbound`, `PrepareForgeCommentWrite`, `ForgeCommentAdapter.Describe`)
and are exercised by `internal/collabsync/forge_comment_test.go` and
`internal/collabsync/forge_comment_write_test.go`. If this page and the code
ever disagree, the code and its tests are authoritative; file the drift as a
bug against this page.
