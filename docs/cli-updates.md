# Agent CLI versions and opt-in maintenance

Commandem tracks the external CLIs it uses, their official release channels,
and the package manager that owns each installation. Version discovery, help
compatibility, account evidence and permission to update are separate results.
An unknown result is not an instruction to install, sign in or send a prompt.

## Why this changed

CLI drift previously broke streamed-event decoding and model discovery. The
2026-10-30 read-only sample found six installed versions behind their selected
official channels, one unrecognized Grok version and two targets not found by
the selected resolver. A generic successful help page also passed the old
compatibility check with required agent flags missing. Those observations
justify explicit version channels and a stricter help contract, rather than
paid model canaries or guessing that an unknown executable is healthy.

The update path therefore binds the observed prior version, executable entry,
owning manager and installation prefix to a plan. It checks maintenance history
and observed activity under an exclusive maintenance lease before saving the
prior version and exact rollback command when qualified, then invoking the software writer.
Post-checks require the target version, the same installation route and the
documented free help syntax. Account observations retain their narrower scope.

## Read the version table as dated evidence

The following values were observed on **2026-10-30**, not permanent latest
versions or a certification of the running installation. The private sample
used version commands, Goose help for identity, and bounded public release
metadata. It requested no model turn, account probe, sign-in or update.

| Target | Installed observation | Selected upstream observation | Free account-check limit |
|---|---|---|---|
| Claude Code | 2.1.281 | [npm 2.1.314](https://registry.npmjs.org/@anthropic-ai/claude-code/latest) | Existing profile-aware `auth status --json`; no paid-model entitlement proof. |
| Codex | 0.160.0 | [npm 0.166.0](https://registry.npmjs.org/@openai/codex/latest) | Existing profile-aware `login status`; no model turn. |
| Gemini | 0.59.0 | [npm 0.66.0](https://registry.npmjs.org/@google/gemini-cli/latest) | Local profile configuration and attributed last-use failures; sign-in remains unverified. |
| Grok Build | Unrecognized version output | [npm 1.0.70](https://registry.npmjs.org/@xai-official/grok/latest) | Credential-cache presence/mtime only; a cached token can be expired. |
| Antigravity | 1.4.9 | [darwin_arm64 manifest 1.4.11](https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/darwin_arm64.json) | No dedicated free authenticated-status contract qualified here. |
| Copilot | Not found by this resolver | [npm 1.0.105](https://registry.npmjs.org/@github/copilot/latest) | No Commandem native account check wired; GitHub CLI credentials alone do not prove Copilot access. |
| Aider | Not found by this resolver | [PyPI 0.86.2](https://pypi.org/pypi/aider-chat/json) | Provider-specific credentials; no single vendor account status. |
| Block Goose | 1.51.0 | [release 1.57.0](https://github.com/aaif-goose/goose/releases/tag/v1.57.0) | No free authenticated-provider proof; `info --check` can call a paid provider and is excluded. |
| GitHub CLI | 2.85.0 | [release 2.103.3](https://github.com/cli/cli/releases/tag/v2.103.3) | No account probe is implied by version/help checks. |
| Local | No standalone CLI | No update target | No vendor account exists for the local-server choice. |

Missing means the selected resolver did not find a binary, not machine-wide
absence. The Grok unknown was retained without an alternate probe or retry.
The AGY website changelog and platform manifest disagreed during research;
the table names the actual selected manifest channel. Aider's PyPI version
also differed from GitHub latest, so its channel is explicitly PyPI.

Official command references establish the narrow help grammar:
[Claude](https://code.claude.com/docs/en/cli-reference),
[Codex](https://learn.chatgpt.com/docs/cli/reference),
[Gemini](https://geminicli.com/docs/cli/cli-reference/),
[Grok](https://docs.x.ai/build/cli/headless-scripting),
[Antigravity](https://antigravity.google/docs/cli/reference),
[Copilot](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference),
[Aider](https://aider.chat/docs/config/options),
[Goose](https://goose.vcorp.ai/docs/guides/goose-cli-commands/) and
[GitHub CLI](https://cli.github.com/manual/gh), reviewed 2026-10-30.
Help tokens are syntax evidence, not signed vendor identity, a protocol
handshake or account readiness. Older or unexpected help layouts remain unknown.

## Enable maintenance deliberately

`cli_auto_update` defaults to **false**. `cli_auto_update_agents` is an exact,
comma-separated subset of built-in standalone target IDs:
`claude,codex,gemini,grok,copilot,aider,goose,gh,antigravity`.
Unknown/custom ACP IDs, `local`, duplicate IDs and empty list elements refuse.
An empty selector means all eligible targets **only when** the global switch
is true. Setting a subset alone never enables maintenance.

For example, these commands keep maintenance off while selecting two targets:

```sh
commandem prefs cli_auto_update false
commandem prefs cli_auto_update_agents codex,gemini
commandem clis codex gemini --dry-run --json
```

The first two commands write local preferences. The preview can read public
release metadata and run bounded version/help probes, but invokes no software
writer. Record prior settings before changing them. To enable the selected
eligible targets, explicitly set `cli_auto_update true`. The existing
`commandem clis --install` timer runs the daily `--notify` path; preference edits
alone do not install a timer. With opt-in enabled, that notification path can
attempt eligible updates, so it is not a read-only check. Turning the preference
off prevents later automatic attempts; it does not cancel an already running
package manager. Clearing the preference restores the built-in off default.

## Update and rollback boundaries

Automatic replacement is limited to a verified **same-prefix npm** installation
with explicit target and prior package versions. The recorded rollback command
uses that same manager, package and prefix with the prior version. This is a
pinned reinstall recommendation, not a tested restoration of dependencies,
configuration, authentication or session formats. Rollback is not executed
automatically, and a previously published package may become unavailable.

Homebrew and native self-updaters remain **notify-only for automatic
maintenance** because no general exact rollback contract was qualified. The
owner-confirmed manual route still shows the detected manager's command; it
does not silently switch managers. AGY's installer refuses an existing target,
so rerunning it is not an update strategy. Official manager guidance:
[npm versioned installs](https://docs.npmjs.com/cli/v11/commands/npm-install/),
[Homebrew upgrade/cleanup limits](https://docs.brew.sh/FAQ),
[Grok CLI](https://docs.x.ai/build/cli/reference),
[AGY updater](https://antigravity.google/docs/cli/commands/changelog),
[Copilot installation](https://docs.github.com/en/copilot/how-tos/copilot-cli/set-up-copilot-cli/install-copilot-cli).

Both automatic and confirmed manual attempts require the maintenance lease,
unchanged installation identity/prior version and conservative managed-session
plus process observations. Busy or unknown evidence refuses/defer effects.
The updater serializes cooperating updates globally. Participating managed
agent launches hold shared per-agent leases across their existing process
lifetime. These are advisory fences: external terminal launches, vendor
self-updaters, sign-in Exec paths, custom ACP/API/local transports and escaped
descendants are not certified excluded. A census observes a moment; it does
not make an external launch impossible. Unsupported platforms refuse maintenance updates; existing agent launches retain
their prior behavior.

## Failure history is part of admission

Global update admission checks every agent journal for unfinished or unclosed
writers, so a different agent cannot overlap an unresolved earlier updater.
Only the selected agent's closed terminal failure requires its automatic-retry
review; an unrelated closed failure does not block other agents.

A strict private journal records the prior version and any qualified rollback before
the package manager starts. Failed, post-check-failed or unfinished attempts
block automatic retry and preserve the existing receipt. Invalid/unsafe
history is unknown, not an empty successful record. A later observed absence
of a recorded original process group can reconcile a managed launch; it does
not silently turn the old update into success or authorize automatic retry.

A crash leaving `updating`, or an unresolved receipt without a trustworthy
original process group, stays blocked. Stop for manual support recovery; do
not delete the receipt or permanent lock files to force progress. `--yes`
only supplies manual confirmation and cannot clear history, unknown process
closure, busy activity or identity checks. An eligible terminal failure can
be retried by an explicit owner manual update only after the normal history,
process, version, identity and activity guards admit it.

Post-checks reuse the existing Claude/Codex profile collector. Grok checks only
its documented credential-cache metadata. Other agents retain explicit
unknown/degraded account status. No post-update prompt, login, catalog-refresh
turn, `goose info --check` or other paid-capable canary is substituted for a
free check. Version/help startup side effects and owner-state invariance were
not measured by the dated sample.

## Validation and confidence

Private tests exercise shared/exclusive maintenance leases across actual owned
helper processes, bounded output/cancellation, strict journal replacement and
readback, and history states that must preserve a manual-review hold. Fake
help-writer controls reproduced missing-required-token acceptance before the
grammar change, then the same healthy/negative pairs passed with the stricter
check. The history and help slices have recorded focused normal/race checks
and vet results; those are not final combined-suite or real-update claims.

The dated sample and retained negatives live in the private
`codex-cli-updates-20261030` evidence root. An initial sample source-pin refusal,
the original observer timing measurement failure and the subsequent corrected
controls remain separate evidence. No real package-manager update, installer,
sign-in, model turn or deliberate owner-settings change was performed for this
validation. Final integration and delivery require their own receipts.

## Lookout release lag

The daily `clis --notify` check records installed and latest versions for
Lookout. The `agent_cli_behind` trigger wakes once per CLI while that lag
episode remains open. Each wake includes the installed version, latest
version, and release channel.

By default it takes three distinct newer releases observed on the same channel,
or more than 14 days since the first observation of lag for the installed
version. Daily samples can miss releases between checks, and the first sample
cannot establish how long the CLI was already behind. Unknown versions and
observations older than 48 hours stay quiet.

Set `lookout_cli_release_threshold` in `settings.toml` to change the release
count. Set `lookout_cli_pins = "codex,claude"` to suppress the trigger for CLIs
you intentionally keep pinned.
