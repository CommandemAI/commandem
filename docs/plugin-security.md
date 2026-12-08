# Plugin marketplace security model

Plugins are **executables that run with your user account's full permissions**.
The marketplace distributes them, so this document states — in the same honesty
register as the agent `RiskyToolDenylist` ("best-effort floor, not an airtight
guarantee") — exactly what each layer of the model **enforces**, what is
**disclosure only**, and what is **not protected at all**. Overstating a
security claim is treated as a bug.

The model was settled by a three-design adversarial review (2026-07; security /
doctrine-fit / adoption lenses, three judges). Key structural choices: **source-
visible single-file scripts only** (no binaries — a moderator cannot audit bytes
they cannot read), **per-version immutability** (an update pends while the
approved version stays installable — no rug-pull, no resubmit-DoS), and
**publish tokens** (name continuity without key ceremony).

## The honest-claims table

| Layer | Class | What it actually guarantees |
|---|---|---|
| Source-visible artifact (script + TOML **or YAML** manifest in one file, 512 KB cap, interpreter allowlist `sh/bash/zsh/python3`) | **enforced** (format) | What the moderator reviews is byte-identical to what installs and runs. No install-time hooks; install is write-file + chmod. The `--- YAML ---` alternative to `+++ TOML +++` (owner decision D1, 2026-10-13) decodes into the SAME `PluginManifest`, so lint and the capability box render identically regardless of which encoding a submission used (`TestPluginYAMLFrontMatterSameLint`). A manifest decode failure is FATAL in either encoding (unlike a recipe's facets, the manifest is the security surface: capabilities, interpreter, platforms), including an unquoted `yes`/`no`/`on`/`off`/`true`/`false`/`null`/bare-number where the schema expects a string (the Norway problem) -- refused, never silently coerced. |
| Moderation queue (pending → approved; red lint requires `--override-lint`) | **human gate** | A person read the source before anyone can install it. The residual risk is reviewer fatigue — the lint override ratchet makes rubber-stamping a deliberate, greppable act, not a reflex. |
| Publish tokens (minted at first publish, hash-only server-side; `registry rekey` recovery) | **enforced** | Only the name's first publisher (or an admin-rekeyed successor) can submit updates. Kills name takeover and third-party malicious updates. |
| Per-version immutability | **enforced** | An approved version's bytes never change; an update is a NEW pending version and the approved one stays installable while it waits. |
| SHA-256 pinning (frozen server-side at submit; re-verified at install) | **enforced** | Transit corruption and registry/client disagreement are refused. Does **NOT** defend a registry that lies consistently (it can alter bytes and hash together). |
| Per-exec re-verify (dispatcher hashes the on-disk script against the lockfile before every run) | **best-effort tripwire** | A post-install file swap that is already on disk when you run the plugin refuses to run. It is a hash-then-exec check, so it does **not** close a same-user TOCTOU race (a process swapping the file in the microsecond window between hash and exec) — a same-user attacker already has your privileges anyway; this catches the common non-racing tamper, not a determined race. |
| Minimal-env allowlist (`PATH HOME TMPDIR LANG LC_ALL TERM SHELL USER LOGNAME` + the commandem contract vars + manifest-declared `env`) | **enforced** | An undeclared environment variable — including oddly-named credentials a blocklist would miss — never reaches a marketplace plugin. |
| `network = false` → deny-network sandbox (`sandbox-exec`, `(deny network*)`), **fail-closed** | **enforced** | A network=false plugin cannot open sockets. If `sandbox-exec` is unavailable the plugin **refuses to run** rather than silently degrading (`COMMANDEM_NO_SANDBOX=1` is the explicit, warned override). |
| Other capability fields (`read_*`, `write_*`, `exec`) | **disclosure only** | Legibility for the moderator and installer. **Not confined at runtime.** A plugin that lies about `write_home` is caught by moderation reading the source, not by a wall. |
| Agent-runtime gate (`COMMANDEM_AGENT_RUN` marker; marketplace plugins refuse to dispatch inside unattended runs) | **best-effort floor** | Same class as the RiskyToolDenylist: an agent with Bash can strip the env (`env -u COMMANDEM_AGENT_RUN commandem <plugin>`) — and can exec anything on disk anyway, so plugins add no *new* agent authority. Hand-dropped plugins (your own files, not in the lockfile) are deliberately NOT gated: trust the user with escape hatches. |
| Floor lifts (`unsafe_allow`; the old `floor_mode` key is retired and ignored) | **owner posture** | Every floor entry (ssh/scp/rsync/nc, package publishers, cloud CLIs, git history-rewrite, agent CLIs) can be lifted by an `unsafe_allow` in the owner's **global** policy, and **every** lift is named at spawn and shown by `policy ls`. A **project manifest can never lift** (ignored and disclosed; test-pinned), and a plugin cannot write it. |
| Plugin↔fleet contract (`COMMANDEM_PLUGIN` marker; a plugin-spawned `$COMMANDEM_BIN` may observe + stage-dispatch the fleet, but is refused the unattended-execution / outward verbs — `autopilot`, `nudge`, `runner`, `web`, `control`, `node`, `deploy`, and `conduct`/`orchestrate`/`recipe --execute`) | **best-effort floor** | Every plugin gets `COMMANDEM_BIN` **on purpose** — interacting with the fleet is why a plugin earns its place. The gate bounds that interaction to the same boundary the MCP server holds: a plugin can see status/queue, recall memory, search, render recipes, and *stage* work (`enqueue`), but cannot silently trigger an agent to run across your repos. Same honesty class as the agent gate: a plugin could `env -u COMMANDEM_PLUGIN $COMMANDEM_BIN autopilot …` — it raises the floor, it is not an airtight wall. A `network = false` plugin *additionally* cannot reach a remote node (the deny-network sandbox blocks the HTTP POST), so remote-fleet actions require a declared `network = true` reviewed at moderation. |
| First install from a **compromised registry** | **NOT protected** | If the registry itself is malicious at first contact, only the displayed source and moderation protect you — not cryptography. Read what the install screen shows you. Signing + a transparency log are the staged fix for *continuity* (see below). |

## Environment variable names

The names above are the ones the code reads: `COMMANDEM_NO_SANDBOX`,
`COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN`. Legacy `POLARIS_*` names still
work only because startup copies each `POLARIS_X` to `COMMANDEM_X` when the
canonical name is unset (`AliasCommandemEnv` in `internal/support/dotenv.go`;
an explicit `COMMANDEM_*` wins). New scripts should use the canonical names.

## Invocation timeout and recovery

Each plugin invocation has a 10-minute default timeout on both CLI and MCP.
Use `commandem plugins timeout <duration>` to save a different default.
`COMMANDEM_PLUGIN_TIMEOUT` overrides the saved value, and
`commandem plugins run <name> --timeout <duration>` overrides both for one call.
MCP uses the resolved default to bound an in-flight call.

A timeout sends TERM and then KILL to the process group on POSIX. That
reaches descendants that remain in the group. Detached descendants can
outlive the invocation. On Windows, timeout cleanup terminates the plugin
process itself.

Consecutive unsuccessful exits, start failures, and timeouts count toward
the failure limit. A successful invocation resets the streak. After five
consecutive failures, Commandem disables the plugin and displays the reason
in `commandem plugins ls`, including its JSON output.
`COMMANDEM_PLUGIN_MAX_FAILURES` changes the threshold.
Use `commandem plugins enable <name>` after addressing the failure.

The plugin contract includes `COMMANDEM_PLUGIN=1`,
`COMMANDEM_PLUGIN_API=1`, `COMMANDEM_SUPPORT_DIR`,
`COMMANDEM_REGISTRY_DIR`, and `COMMANDEM_BIN`. The API marker is additive
and identifies the current invocation contract.

## Saved SDK settings

Use `commandem prefs recipe_registry <url>` for the plugin and skill
marketplace, `commandem prefs mcp_registry_url <url>` for MCP discovery, and
`commandem prefs github_client_id <id>` for the registry publishing OAuth
client. The client ID is a public identifier. Store credentials through the
existing authentication flow. Explicit environment values still override
saved preferences for the invocation.

Use `commandem prefs plugin_max_failures <count>` to save the disable
threshold. The count must be positive. The per-invocation
`COMMANDEM_PLUGIN_MAX_FAILURES` override still takes precedence. Use
`commandem prefs plugin_max_failures --clear` to return to the default.

### Environment only by design

- `COMMANDEM_NO_SANDBOX` and `COMMANDEM_ALLOW_HOOK_BYPASS` are scoped
  emergency overrides.
- `COMMANDEM_PLUGIN` and `COMMANDEM_AGENT_RUN` are launcher context markers.
- `COMMANDEM_REGISTRY_ADMIN_TOKEN` is a service credential. The registry
  also supports an explicit token file.
- `COMMANDEM_REGISTRY_TRUST_PROXY` is a server launch choice about the
  reverse proxy. Keep it with the service configuration.
- `COMMANDEM_AGENT_INSTALL_REGISTRY_URL` overrides the agent installer feed
  for diagnostics.

## Install-time UX contract

`commandem plugins install <name>` (and the app's review sheet) always shows: the
manifest, the capability box with **per-row enforced-vs-declared labels**, lint
findings, the sha256, and the **full source**. There is no blind one-click.
An **update whose capabilities expand refuses a plain `--yes`** and requires
`--accept-capabilities` — a scripted update habit stops at exactly the
dangerous case, because an unattended `--yes` cannot have seen the expansion.

## Why source-only, no binaries

An approval gate that cannot audit is theater. A moderator can read a 200-line
shell script; nobody can read a compiled binary. Multi-platform binaries would
also triple the artifact surface for zero reviewability. The staged path for
compiled plugins is **local `go build` from a pinned module + go.sum** (build
executes no code, sum.golang.org gives bytes-integrity) — and it ships only
with a moderation story that reviews the actual pinned source tree, never a
homepage link.

## Staged follow-ups (formats pinned now, shipped when triggers fire)

- **Submitter signatures**: SSHSIG (`ssh-keygen -Y sign`), submitter pubkey
  pinned at first publish + first install. No new Go dep; every Mac has the
  tool.
- **Registry transparency log**: append-only hash-chained approval log signed
  by the instance key, so silent history rewrite is detectable by mirrors.
- **Broader seatbelt confinement** (write-scope profiles): only after the
  narrow deny-network profile proves reliable in the field — a flaky broad
  sandbox that trains users into `--no-sandbox` is worse than an honest narrow
  one.
- **Compiled-plugin tier** (local go-build): trigger is a real plugin
  outgrowing scripts.

## Top attack scenarios, honestly scored

1. **Malicious first submission** → moderation reads the source; lint trips the
   obvious patterns (fetch-pipe-exec, base64-decode, credential paths); red
   findings can't be approved silently. Residual: a skilled author can hide
   intent from a tired reviewer — this is the model's weakest link, by design
   acknowledged rather than papered over.
2. **Update rug-pull (benign v1, malicious v2)** → v2 pends (v1 stays served),
   moderation re-reads, capability expansion demands `--accept-capabilities`
   client-side. Residual: a same-capability malicious update that survives
   re-review.
3. **Name takeover / third-party "update"** → publish token required; refused
   without it. Residual: token theft from the publisher's machine (0600 file).
4. **Typosquatting** → slugs are moderated; reviewers see the catalog. No
   automated distance check in v1 (staged candidate).
5. **Compromised registry** → continuity attacks (silent history rewrite) are
   the staged transparency-log target; first-contact compromise is
   **unprotected** and stated as such above.
6. **Post-install tamper on disk** → per-exec sha verify refuses an
   already-swapped file (best-effort tripwire, not race-free — see the table);
   `commandem plugins verify` audits every managed plugin against its lockfile
   hash on demand. A lost/corrupt lockfile does not silently downgrade a
   managed plugin to unhardened: the dispatcher refuses a plugin that has a
   manifest sidecar but no lockfile entry.
7. **Agent-invoked plugin** → gated by the env marker (best-effort, see table);
   the real containment for agent misuse remains the agent runtime's own
   denylist + worktree isolation, not the plugin layer.
