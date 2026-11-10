# Optional Watermarks Remover file-write hook

Owner trigger, 2026-11-09: “can we support this as a plugin?” followed by
“we want the hook to be available within commandem”. Upstream is
https://github.com/guillaumemeyer/watermarks-remover. This is a source design,
not an installed or enabled hook. The release-critical Chat/privacy fixes
continue; this optional integration is part of the product queue, not research.

## Observed contract and fit

The inspected upstream manifest advertises MIT licensing and a hook mode
setting defaulting to `check`. Its native hook matches successful agent file
operations through Claude Code `PostToolUse` (`Write`, `Edit`, `MultiEdit`,
`NotebookEdit`) with a 30-second timeout. A Node launcher locates Python 3.10+,
then invokes `service/scripts/hook_written_file.py`. That hook directly uses
local inspection/cleaning scripts; it is distinct from the service-backed skill.
`check` reports findings without changing bytes; `clean` may replace file bytes
and informs the agent to reread. Exit 2 means findings for the model, not a
failed original write. This is after a write, not a permission gate or chat
response filter. These are read-only upstream-source observations, not a
runtime audit or proof that every type of watermark can be removed.

Commandem currently has executable plugins and native token-tiering hooks,
but no generic plugin hook contribution/dispatch contract. Merely installing
the repository would not attach its hook across our agent adapters. Keep this
as an optional pinned external bundle plus a thin Commandem adapter; do not
copy a whole service into the core or launch an HTTP/model service by default.
Retain upstream notices in any eventual installed bundle and review dependency
provenance before redistribution. No installer or upstream code was executed.

## Owner-facing availability

Expose a project-scoped optional hook in Commandem's extension/hook controls:
Off, Check (report only), and Clean (changes written files). Default Off until
owner enablement, with Check as the initial configured mode. Clean requires an
explicit owner choice; never infer it from a downloaded plugin's environment.
The control explains that files written by supported agent tools are checked;
chat responses and arbitrary shell writes are outside a file-tool guarantee.

Show supported agents, local runtime availability, and the last actual result.
Unknown, skipped, failed and timed-out checks stay distinct from clean/no marks.
A quiet exit 0 can also mean skipped input upstream; it is not sufficient proof
that a supported file was inspected successfully.
Reports show bounded file/count/reason details, not file contents or secrets.
No implicit Inbox grant, resend, provider turn or permanent permission change.

## Integration invariants

- Preserve existing plugin capabilities, moderation/version/digest locks and
  unrelated hook settings. Existing schema changes, if needed, are additive and
  require normal generated-client/contract checks. Never enable a downloaded
  hook just because an executable plugin is installed.
- A Commandem-owned receiver validates the exact project/current physical
  workspace and target before either inspecting or cleaning. The upstream raw
  `file_path` payload is not itself an authorization boundary. Preserve plugin
  capabilities; do not register an unscoped script directly.
- Check mode must not mutate the file. Clean runs only after actual successful
  completion for an explicitly supported file-writing tool and within the
  authorized physical workspace; reject escaping symlinks/traversal, missing
  identity or ambiguous outcomes. Bound input/output, execution and teardown.
  Revalidate file identity before mutation and refuse concurrent replacement;
  document the remaining external-script race limits rather than claiming an OS
  boundary. No remote detector/model backend is part of the default hook.
- Feed results through the owning provider's real hook/tool lifecycle, with
  distinct findings, runtime error and successful no-findings outcomes. Do not
  treat nonzero hook findings as a failed original tool operation or fabricate
  model delivery from a UI warning.
- Claude can compose a native PostToolUse addon while retaining existing
  PreToolUse gates. **Do not pass a PostToolUse-only JSON object into the
  existing live-permission settings argument:** chatArgs currently interprets
  any nonempty settings as a live approval gate and changes wall rules. Separate
  addon settings from approval capability, with opposed permission tests.
- Codex/ACP/other agents need authoritative successful file-completion adapters
  and explicit feedback-delivery evidence. Normalized tool previews may be
  truncated and are not authority to choose paths. Do not parse transcript
  prose, title strings or a shell command to claim universal file coverage.
  Until the relevant adapter is proved, report unsupported rather than enabled.
- Scope and source identity survive tabs/Profiles/sessions; private/ephemeral
  activity does not silently persist filenames or reports. Disabling removes
  only this owned contribution and leaves other hooks intact.

## Implementation phases and RED-first acceptance

1. Add a narrow hook contribution/read model and optional owner control, with
   inactive/install-missing/unsupported states. Prove no setting write or process
   execution during status/render/menu construction.
2. Compose Claude's owned post-write addon without weakening live approval,
   token-tier or existing hook preservation. REDs: addon-only must not remove
   ask rules; malformed/duplicate/foreign settings preserved/refused honestly;
   missing runtime must not become an enabled check.
3. Add the external runner adapter with a pinned reviewed bundle. Fake runtime
   controls must distinguish clean input, known marked input, check immutability,
   explicit clean change+reread feedback, unsupported tool, failed write,
   escaping path, oversize output, nonzero runtime failure, findings exit2 and
   timeout/unknown cleanup. No paid/provider turn in development fixtures.
4. Bind each additional provider adapter to actual file identity and completion,
   separately proving model feedback vs owner-only report. Show partial support
   until completed. Then run authorized final qualification; installation into
   the owner's environment remains a separate explicit action.

## Evidence sources

- Upstream manifest: https://github.com/guillaumemeyer/watermarks-remover/blob/main/.claude-plugin/plugin.json
- Hook registration: https://github.com/guillaumemeyer/watermarks-remover/blob/main/hooks/hooks.json
- Hook body: https://github.com/guillaumemeyer/watermarks-remover/blob/main/service/scripts/hook_written_file.py
- Launcher: https://github.com/guillaumemeyer/watermarks-remover/blob/main/hooks/run_hook.js
- Local authority: internal/recipehub/plugin.go, cmd/commandem/pluginmarket.go,
  internal/agents/chat.go and tiergate.go, cmd/commandem/tierhooks.go.

The upstream main branch is mutable. Before any execution/install, select and
review an immutable revision and its dependency closure; the observed 0.7.0
manifest string alone does not pin source bytes. Current design leaves runtime
support unverified and automatic cleaning disabled.
