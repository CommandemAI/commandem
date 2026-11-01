# Inspecting code-attribution settings

`commandem doctor --attribution` reports documented controls for Git commit and
pull-request attribution. Inspection is the default. An explicit `--apply` can
disable the supported Claude commit/PR text in one selected settings file.
Configured settings do not prove what an agent will put in a future commit or
PR: higher-precedence settings, session options and instructions remain outside
this inspection. Every report keeps effective behavior `unknown`.

## Inspect a selected scope

```sh
commandem doctor --attribution
commandem doctor --attribution --json
commandem doctor --attribution --agent claude --scope user
commandem doctor --attribution --agent claude --profile work --scope user
commandem doctor --attribution --agent claude "Example Project"
commandem doctor --attribution --agent claude --scope project-local "Example Project"
```

The default agent selection is `all`, in the stable order Claude, Codex, Gemini,
Copilot, Aider and Grok. Without a project operand, the default scope is `user`.
An exact positional project name defaults to `project`; `--scope project-local`
selects its local settings instead. This facet requires the exact registered
project name, including case. Prefixes, substrings, arbitrary directory paths,
implicit current-directory targets and ambiguous registrations are refused.
There is no `--project` flag.

Available CLI scopes are `user`, `project` and `project-local`. Project scopes
require the positional project; a user scope cannot also have a project operand.
`effective` is not a CLI scope: effective fields remain unknown within each
selected configured-scope report.

`--agent` accepts `all`, `claude`, `codex`, `gemini`, `copilot`, `aider` or `grok`.
An explicit `--profile` requires one agent. Named existing Profiles are accepted
for Claude, Codex, Gemini and Grok; Copilot and Aider have no named-Profile adapter
here. Profile resolution inspects existing account state without migrating it.
For Claude, the selected Profile determines its user-settings root and version
context. A project target still selects that project's `.claude` directory.

Attribution options cannot be combined with other doctor modes. Repeated flags,
unknown values, extra operands and malformed intended attribution requests are
refused. Existing doctor modes retain their original argument contract.

## Apply only to explicit Claude settings

These examples change files when supported. Run the matching inspection first.

```sh
commandem doctor --attribution --agent claude --scope user --apply
commandem doctor --attribution --agent claude --profile work --scope user --apply
commandem doctor --attribution --agent claude --scope project --apply "Example Project"
commandem doctor --attribution --agent claude --scope project-local --apply "Example Project"
```

Apply requires explicit `--agent claude` and explicit `--scope`. It never applies
to `all`, another agent, an inferred scope or an arbitrary file path. Project
writes require the exact registered project identity. Unattended self/agent and
plugin-invoked apply requests pass through the existing effect guards before any
registry, Profile, version or settings observation. Read-only inspection remains
available under those policies.

The selected Claude user/project leaf is `settings.json`; project-local uses
`settings.local.json`. A write empties only `attribution.commit` and
`attribution.pr`, inserting the documented object/leaves when needed. It leaves
`attribution.sessionUrl`, legacy flags, unknown siblings, unrelated raw numeric
values and other settings intact. This does not disable session links. There is
no arbitrary key/value/path editor in this command.

A supported existing `attribution: false` is already disabled and remains
byte-identical. Replacing it with a two-string object could restore session-link
defaults, so the command does not do that. Two already-empty modern text leaves
also produce an unchanged transaction. Even a no-op must still match its captured
file preimage; it is refused if the settings changed meanwhile.

## What each agent row establishes

| Agent | Inspection and limits | Apply |
| --- | --- | --- |
| Claude | Reads the selected documented JSON settings container after version admission. Modern object support requires a recognized non-prerelease version at least 2.0.62. Whole `attribution: false` requires at least 2.1.281. Configured defaults, empty text, custom text and legacy interactions are classified; effective behavior stays unknown. | Supported for one explicit scope and admitted version. |
| Codex | A dedicated commit/PR attribution control has not been established by this adapter's documentation review. Reports unknown; does not read speculative settings. This does not establish that no such control or behavior exists. | Unsupported. |
| Gemini | Dedicated commit/PR controls are not established here. Reports unknown without speculative settings reads or an instruction workaround. | Unsupported. |
| Copilot | User `settings.json` reader only; current-container admission requires recognized non-prerelease version support. `includeCoAuthoredBy` is documented from 1.0.10; the older `include_coauthor` key is documented from 0.0.411, which alone does not prove the current container. Coexisting aliases are unknown rather than assigned a guessed precedence. Repository-scope support and PR attribution stay unknown. Never reads the auth/internal `config.json`. | Unsupported. |
| Aider | Documented YAML attribution controls are identified, but no YAML/version/precedence decoder is implemented. Configured/effective state is unknown with `adapter_not_implemented`; no YAML settings read or write occurs. | Unsupported. |
| Grok | A dedicated control is not established here. Reports unknown without speculative settings reads. | Unsupported. |

For Copilot user settings, the selected root is `COPILOT_HOME` when provided,
otherwise the standard user `.copilot` directory. Claude uses its selected
existing Profile root; project settings use the registered project root.
Missing executables, unknown versions, unsupported versions and missing settings
are distinct observations. An unrecognized or prerelease version never becomes
supported merely because a documentation capability exists. Unknown is a complete
report state, not a claim that attribution is disabled or that setup is ready.

For Claude legacy settings, `includeCoAuthoredBy: false` controls the requested
text only while neither modern text leaf is explicit. If either modern leaf is
present, legacy control no longer supplies the other leaf: an absent sibling
returns to its documented default. Custom nonempty text is classified without
printing its value. The command does not inspect all higher-precedence managed,
session or instruction inputs and therefore never reports effective suppression.

## JSON and exit status

`--json` emits one object containing `schema_version`, `mode`, `items`, `summary`
and `operation`. `items` is always an array, including when empty; each row keeps
installation/version evidence, capability, configured commit/PR state and
effective state separate. The mode is `attribution`; operation is `inspect` or
`apply`. A successful apply also includes an `apply` outcome and fixed changed-key
names. `summary.changed_files` counts the selected file changed by that transaction.

After a successful apply, the command re-reads the selected settings and builds
its rows from the verified resulting configured state. The transaction outcome
is separate; neither result proves effective behavior. If the post-apply read or
projection fails, it exits 1 with the content-free
`settings_changed_verification_unavailable` reason and emits no success object.
The file may already have changed; do not treat that refusal as unchanged.
Reports omit settings bytes, custom attribution text, secrets, raw native errors,
settings paths and file hashes. Version strings, when known, are normalized.
Logical agent/Profile/project identities remain available for selection context.

A complete report may exit 0 with unknown rows. Invalid invocation exits 2;
observation or apply refusals exit 1 with a safe `commandem:` reason on stderr and
no success object on stdout. In particular,
`settings_possibly_changed_verification_unavailable` means publication may already
have occurred but verification or durability could not be completed. Do not treat
that result as unchanged or blindly replay the write. Inspect the selected file
before making another decision.

## Observation and file-transaction boundaries

This doctor facet dispatches before Commandem's ordinary incognito recovery,
dotenv, preference/account migrations, logger and registry-cache startup paths.
It does not perform those Commandem startup writes. Project selection reads the
existing registry without repairing or migrating it.

Where a documented reader needs version evidence, the only native operation
requested is a bounded local CLI `--version` call: a two-second context, bounded
output buffers and an allowlisted environment without inherited API/auth/loader
variables. It runs with the fixed `--version` argument in a newly created neutral
temporary working directory and attempts to remove that directory afterward.
No login, update, model request, provider canary or attribution-generating
commit/PR is requested.
A third-party executable's own `--version` implementation is outside Commandem's
control; this is not a global guarantee that vendor processes never write files
or contact a service. Agents without a settings adapter receive no speculative
version/settings workflow.

The settings reader accepts bounded regular single-link files with no-follow,
nonblocking checks, pinned directory identity and duplicate/depth-safe JSON
validation. The document limit is 1 MiB with maximum nesting depth 64. Unsupported
shapes, unsafe paths and incomplete reads refuse instead of inventing defaults.
No credential-file inspection is part of this feature.

Writes on supported Darwin/Linux paths use a strict cooperative sibling lock,
private request-local location/preimage tokens, exact content/identity/mode
rechecks, exclusive same-directory staging, file fsync, atomic publication and
directory fsync. Existing file mode and unrelated bytes are preserved. A missing
leaf can be created as mode 0600 only inside an already admitted existing parent;
there is no implicit parent-directory creation. Missing-leaf publication must not
clobber a leaf created by another writer. Unsupported write platforms or primitives
refuse rather than fall back to an unlocked or best-effort write.

An editor that ignores the cooperative lock can still race the final recheck and
atomic replace: the operation is not a portable atomic compare-and-swap against
all writers. Detected concurrent edits or parent replacement are refused. A late
publication/durability failure reports possibly changed and never blindly rolls
back over another edit.

This command controls documented code-attribution text only. It does not rewrite
Git authorship, strip hooks or history, change media provenance/watermarks, alter
cloud-agent policy, or prove the text of a future agent-generated artifact.
