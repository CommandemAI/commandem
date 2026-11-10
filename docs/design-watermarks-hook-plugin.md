# Optional Watermarks Remover file-write hook

Owner trigger, 2026-11-09: “can we support this as a plugin?” followed by
“we want the hook to be available within commandem”. Upstream is
https://github.com/guillaumemeyer/watermarks-remover. A private development
implementation now exists; it has not been installed or qualified against a
real provider. A bounded offline text workflow passed against pinned upstream
scripts and an existing local Python interpreter. The release-critical Chat/privacy fixes
continue; this optional integration is part of the product queue, not research.

## Implementation status

The current adapter supports **macOS interactive Claude file tools only**.
Its configuration is bound to the exact physical project folder; an isolated
workspace needs a separate binding. Incognito/private and unattended sessions,
other providers, shell/MCP writes and external editors are excluded. This is
a dedicated optional adapter, not a generic marketplace hook contract.

The owner commands are `plugins hook status PROJECT --json`,
`plugins hook bind PROJECT BUNDLE_DIR PYTHON --json`, and
`plugins hook mode PROJECT off|check|clean --json`. Bind uses existing local
files, pins the script closure/interpreter and saves Off without executing or
installing them. The native owner-control source exposes **project Properties →
Watermark hook…** in a separate UI unit. It shows saved mode and configuration
availability, with Check as an unapplied draft and explicit Clean confirmation.
Saving changes the configuration generation: subsequent hook calls from existing
chats refuse the stale generation. Restart those chats to use Check or Clean;
Off disables future checks. No automatic restart or cancellation of an already
running external check is promised. Configuration status is not a file inspection
result. Final native acceptance is stated separately below.

The final focused Darwin Go sample passed 28 top-level methods and 58 children
with zero skips or failures. It exercised metadata, bounded receiver/runner
behavior, settings and approval preservation, actual argv delivery to an owned
fake Claude process, owner guards, physical paths and ambiguous payload refusal.
Four opposed payload assertions first failed on the earlier decoder; the same
controls now pass while ignored metadata remains compatible. Scoped vet passed
for the hook, agents and command packages.

The final focused native cohort passed all 15 methods with no failures, skips or
unexpected errors: nine model methods, two mounted methods and four existing
copy guards. Eight Off/Check/Clean/unavailable light/dark captures passed the
bounded accessibility, pixel and state checks against two flat negatives; all
ten images were inspected. These are fixed 580×680 viewports. Lower scroll
content may lie outside them; they do not qualify scrolling, native Picker
input, dialog pixels, the full installed route or real provider delivery.

The unchanged mounted action assertions passed actual native field editing,
Bind saving Off with a Check draft, Clean Cancel without a write, explicit
Clean confirmation with synchronous busy ownership blocking duplicate
Apply/Bind, the exact five-call status/bind/status/clean/status journal, and
Done sheet dismissal. The CLI capture is injected; this proves the controlled
view-to-command boundary, not real CLI/backend or installed-App behavior.
An opposing model test first reproduced two unbound-Off admission failures
while disabling an existing unavailable binding passed. The same test now
passes after requiring a binding for Off; that existing stop path remains
available. No permission or runtime policy was widened.

Earlier failed runs remain retained. A stock ScrollView control refuted the
mixed-native-only explanation; a later owned-host hit-test route reached its
virtual controls after rendering, without establishing universal accessibility
completeness. Subsequent diagnostics identified absent field identifiers,
a no-op accessibility field setter, and a native button/cell pair rejected as
ambiguous. Only fixture lookup and native input routes were corrected; original
actions and assertions remain intact. The unexpected transition wrappers,
earlier publication warning and interleaved diagnostic record are preserved;
no product accessibility defect, automatic cancellation or framework cause is
claimed. The completed cohort is a fresh result, not the sum of partial passes.

A separate opt-in test passed five actual receiver calls against unmodified
upstream scripts: ordinary Check, marked Check without mutation, explicit Clean
with exact removal of a known invisible codepoint, post-clean Check, and an
unsupported-file skip. These synthetic local files establish that narrow text
workflow, not every format or watermark detector. The runtime used isolated
Python with network denial; no service, provider, package install or owner file
was used.

This private implementation is not an installed release, a full-suite result,
a public distribution or a guarantee of watermark removal. Broader format and
dependency qualification and real provider delivery remain separate work. The phases below retain those remaining acceptance requirements.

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
provenance before redistribution. No installer or service was executed. The bounded text validation described
above executed the pinned upstream scripts against owned synthetic files.

## Owner-facing availability

Expose a project-scoped optional hook in Commandem's extension/hook controls:
Off, Check (report only), and Clean (changes written files). Default Off until
owner enablement, with Check as the initial unapplied draft. Binding saves Off. Clean requires an
explicit owner choice; never infer it from a downloaded plugin's environment.
The control explains that files written by supported agent tools are checked;
chat responses and arbitrary shell writes are outside a file-tool guarantee.

The native configuration sheet shows supported agents and local configuration availability;
it does not show the last per-file result. A future result surface must keep
unknown, skipped, failed and timed-out checks distinct from clean/no marks.
A quiet exit 0 can also mean skipped input upstream; it is not sufficient proof
that a supported file was inspected successfully.
The current receiver returns fixed bounded verdict summaries rather than
forwarding upstream output, original file contents or secrets.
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
   inactive/install-missing/unsupported states. Prove no configuration mutation or upstream/runtime execution during
   status/render/menu construction. The native status load invokes only the
   metadata-reading Commandem CLI.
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

The upstream main branch is mutable. The offline validation retained all 43
`service/scripts` files plus the license from v0.7.0 commit
`321d93d2efd6a8b26915c5eb5193d9d1701e2c4b`, checked their immutable Git
blob identities, and pinned their bytes plus the local Python executable.
Bind pins the local bytes it receives and does not certify their upstream
revision. Python standard-library and dynamic-loader dependencies remain
external trust inputs. Network denial is required on macOS; the adapter is not
an operating-system filesystem boundary against malicious scripts or a hostile
same-user writer. A surviving observed group, stalled child or open inherited stream leaves
cleanup unknown; the receiver refuses success and retains private runtime state.
An escaped descendant that closes inherited descriptors is not detectable by
these process-group and stream checks; they do not prove universal cleanup.
Default mode remains Off; cleaning requires the owner's explicit Clean choice.
