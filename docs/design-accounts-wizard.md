---
mission_id: m-29151c24
---
# Design: Accounts & permissions onboarding wizard

Status: proposed (planning only, no product code in this phase)
Owner request: 2026-10-13
Sibling lanes: claude-acctquick (`--console` + `billing_kind`), claude-apicredits
(Console API credits for background agents, Mission 773)

## 1. Trigger, evidence, scope

**Trigger.** The owner asked for this on 2026-10-13: "i would like you to do a
wizard on planning for adding various types of external accounts. i think that's
a crucial onboarding step that needs more attention". On the same day the owner
widened the scope: "the wizard process should include permissions as well..
chatgpt's desktop client has a very fancy wizard process where it can drag the a
button representing the app with its path to the proper accessibility screen ( i
think it opened it) then confirm that it's been pasted, added and enabled".

**Evidence from the same day** (each point is a real failure, not a hypothesis):

1. Spending $300 of Anthropic API credits had no in-app path. The path that
   worked:
   - `commandem account --agent claude add console`
   - then a hand-typed `CLAUDE_CONFIG_DIR=<dir> claude auth login --console` in
     Terminal. The login argv is hard-coded to `auth login`
     (`internal/actions/actions.go:355` on main).
   - Billing was then checked by reading raw `claude auth status`: apiKeySource
     "/login managed key", subscriptionType null.
   - The owner had to pick which Anthropic org held the credits, and Commandem
     never showed which org was chosen.
2. Codex returned "at capacity" errors across two profiles (`reg-at-scarcrux-com`
   and `default`). Commandem does not classify "at capacity" as a quota or
   transient error: a grep finds no marker, and the quota markers live in
   `internal/agents/quotaerror.go:82-104`.
3. TCC grants. The app moved to a Developer ID signature today (Mission 694,
   `ea880235`). The existing Accessibility, ScreenCapture and ListenEvent rows
   are all `auth_value=2`, but their csreq pins
   `subject.CN = Apple Development: ... (ZC3X33UCPC)`. They are stale and cannot
   match the new identity. System Events has never been granted Accessibility,
   so its AppleScript attribute reads fail with -1719 (Missions 718 and 738).
4. Account and permission state is spread across six surfaces that do not agree:
   - `account status` (one probe per profile)
   - `clis` (free-text notes; Codex ignores `CODEX_HOME`)
   - `doctor --deps` (default identity only)
   - `usage --fleet` (plan hints in `source` text)
   - `authalert` (desktop notification, Claude only)
   - the menubar's Dependencies pane (read-only `doctor` output)

   None of them feeds attention (`internal/rules/rules.go:532-607` has no
   credential reason).

**Positioning.** The positioning doctrine binds this design: "The guided wizard
stays a convenience, never the front door." The product is the **Go-computed
inventory** (`setup --json`), which a power dev can pipe, cron and script. The
interactive walk and the app pane are views over it. Neither is ever modal or
forced at launch.

**Out of scope:**
- automating any vendor sign-in
- handling passwords
- granting TCC permissions programmatically
- becoming a general secrets manager or password vault

## 2. Inventory: external accounts and credentials

Cell key: **Probe** is the free verify step (it never spends tokens). **Billing**
is how the billing kind is detected (`subscription`, `api_credits`, `free_tier`,
`local`, `unknown`). **Posture** is the data-use or training posture, from the
bundled registry `internal/privacy/provider_postures.json` (rev 2026-09-23.2;
**every entry expires 2026-12-22**).

### 2.1 Agent subscriptions (vendor CLIs, isolated profiles)

| Account | Used today | Added today | Secret lives | Free probe | Billing kind | Posture |
|---|---|---|---|---|---|---|
| **Claude Max/Pro** | chat, autopilot, runner, `llm` `claude` provider (shells CLI, `internal/llm/llm.go:473-487`) | `account --agent claude add <n>` then `login <n>` (Terminal tab, `actions.go:434-453`); profile home `<support>/agent-accounts/claude/<n>`, env `CLAUDE_CONFIG_DIR` | claude CLI's own store under the profile (vendor-managed; Keychain on macOS is vendor behavior, not verified by us) | `claude auth status --json` with `CLAUDE_CONFIG_DIR` (`cmd/commandem/model.go:540-582`) | `subscriptionType` set gives `subscription` (claude-acctquick `claudeBillingKind`) | consumer: `unknown`, needs an attestation (`accounts.go:468-476`) |
| **Claude Console / API credits** | the same agents, billed to prepaid credits; claude-apicredits lane makes it the background-agent account | today only by hand (`claude auth login --console`). **claude-acctquick adds `account --agent claude login <n> --console`** (`cbaeeeb9`, not landed) | `/login managed key` in the profile's vendor store; or an `api_key_ref` (env or Keychain) in the apicredits lane | same `auth status --json`: `apiKeySource` non-empty and `subscriptionType` null | `api_credits`; also `org_name` (claude-acctquick `86fe59d1`) | commercial: `verified_no_training` |
| **Codex / ChatGPT** | chat `--agent codex`, autopilot, usage quota RPC (`internal/agents/codexusage.go:42,101`) | `account --agent codex add/login <n>`; `CODEX_HOME=<support>/codex-accounts/<n>` with `cli_auth_credentials_store="file"` (`accounts.go:285-296`) | `auth.json` in the profile home (file store forced) | `codex login status` with `CODEX_HOME`; today **exit code only** (`model.go:546,559-564`). The text says "Logged in using ChatGPT" or "...API key" (verified 0.160) | ChatGPT gives `subscription`; API key gives `api_credits` (needs parsing, unit G1) | consumer `unknown`; business/API `verified_no_training` |
| **Gemini (OAuth)** | chat ACP and headless (`internal/agents/geminiacp.go`) | `account --agent gemini add/login <n>`; `GEMINI_CLI_HOME` (`accounts.go:100-116`); login is bare `gemini` | gemini CLI store under `<home>/.gemini` | **none.** `account status` is refused for Gemini (`account.go:168-171`); nothing reads `settings.json` `selectedAuthType` | consumer OAuth: `free_tier` or `subscription`, cannot be distinguished; `unknown` | **no registry entry** for Gemini OAuth or consumer (gap) |
| **Gemini (API key)** | headless and `llm` gemini (`llm.go:496-499,636-659`); ACP override settings (`geminiacp.go:88-106`) | env only: `GEMINI_API_KEY` > `GOOGLE_AI_STUDIO_API_KEY`; nothing writes the support `.env` | env or support-dir `.env` (plaintext, mode not enforced) | `GET .../models?key=` (free; the provider `discover` path already does this for profiles, `internal/provider/provider.go:248-294`) | unpaid key gives `free_tier`; paid gives `api_credits`; the API cannot tell them apart, so it is declared | unpaid `training_eligible`; paid `verified_no_training` |
| **Antigravity** | chat `--agent antigravity` | `model --agent antigravity --sign-in` only; named profiles refused because they "would share its keyring" (`account.go:51-52`) | its own keyring | `antigravity models` as `catalog_text` (`model.go:50-63`); `--check-account` exits 2 | `unknown` | none |
| **Copilot** | listed in agentcli only (`internal/agentcli/agentcli.go:33`); Terminal launch | none | gh / Copilot CLI store | none (a future `copilot` status, Mission 755) | `unknown` | none |

### 2.2 API keys and named providers

| Account | Used today | Added today | Secret lives | Free probe | Billing | Posture |
|---|---|---|---|---|---|---|
| **Anthropic API key** | `anthropicusage` Admin API (`internal/anthropicusage/anthropicusage.go:59-66`); claude-training doctor row (`claudeauth.go:48-56`); passes through `CleanEnvAt` into every claude child (`internal/claudebin/claudebin.go:62-84`) | env / support `.env`; `provider add --family anthropic --credential-ref` | env, `.env`, or Keychain `com.commandem.provider`/`<item>` (`internal/provider/keychain_darwin.go:43-65`) | `provider discover` (`GET /v1/models`, free) | `api_credits` | commercial `verified_no_training` |
| **OpenAI** | `llm` openai fallback (`llm.go:509-510,843-855`) | env `OPENAI_API_KEY` or a provider profile | env, `.env`, Keychain ref | `GET /v1/models` (free) | `api_credits` | API `verified_no_training` |
| **Google AI Studio** | as Gemini API key; `GOOGLE_AI_STUDIO_API_KEY` mirrored to `GEMINI_API_KEY` (`llm.go:694-696`) | env | env, `.env` | `GET models` (free) | declared (free vs paid) | see Gemini |
| **openai-compatible (named)** | `--model profile:<n>`, `chat --agent api:<n>` (`cmd/commandem/providerturn.go:40-97`) | `provider add --family ... --url --credential-ref` (`provider.go:29-162`); the app writes the Keychain secret with `SecItemAdd` (`menubar/.../ProviderProfileSettings.swift:89-112`) | Keychain `com.commandem.provider` + account=item, or env name | `provider discover` (free); `provider test` **spends** about 12 tokens (`provider.go:333-343`) | declared per profile | declared |

### 2.3 Local models

| Account | Used today | Added today | Secret | Free probe | Billing | Posture |
|---|---|---|---|---|---|---|
| **ollama / LM Studio / vLLM / llama.cpp** | `local` provider, router cost-first, `model --grade` | auto-discovery on :11434/:1234/:8000/:8080 (`internal/llm/local.go:28-35`); `model <name>` persists to settings.toml (`model.go:386-426`) | optional `COMMANDEM_LOCAL_LLM_KEY` (bearer), not passed during discovery (gap, `local.go:58-90`) | `GET /v1/models` (free); `model --agent local --json` gives `ready/no_models/unreachable` (`model.go:94-129`) | `local` | no data leaves the machine (honest only for a loopback URL) |
| **Apple on-device** | `apple` provider via `commandem-generate --check` (`doctor.go:275-284`) | install the helper | none | `--check` | `local` | on-device |

### 2.4 Forge

| Account | Used today | Added today | Secret | Free probe | Notes |
|---|---|---|---|---|---|
| **GitHub (gh)** | status PR source (`internal/sources/gh/gh.go:172-196`, **silent when unauthenticated**); reviews; roadmap `--promote/--sync` (`roadmapsync.go:63-78`, unauthenticated means a per-issue skip with exit 0); planning sync (hard fail, `internal/planningsync/githubadapter/discovery.go:124-127`); multi-login `--github-login` (`internal/collabsync/forge_account.go:15-50`); `new --template` (`new.go:327-334`); `version --check` | `gh auth login` (vendor) | gh's own store (Keychain or hosts.yml) | `gh auth status --json hosts` (gh 2.85; token-free) | `forge = github/none` posture (`internal/health/posture.go:86-94`) only quiet-skips hooks; it does not gate gh auth |
| **GitHub device flow (registry)** | `recipe publish` identity (`internal/githubauth/device.go:44-150`) | automatic with `COMMANDEM_GITHUB_CLIENT_ID` (docs still say `POLARIS_`, a stale-name bug) | `<support>/github_token` 0600 | server-side `/user` | public artifacts only |

### 2.5 Infrastructure the user may wire in

| Account | Used today | Added today | Secret | Free probe (proposed) | Notes |
|---|---|---|---|---|---|
| **Cloudflare** | none in Go; ops-only (`deploy/registry/AWS.md:27-29` tunnel; `wrangler pages deploy` recorded in `commandem.toml:3247`) | vendor CLI (`wrangler login`) | wrangler store | `wrangler whoami` (free) | used only through a project's `deploy_command`; not on the policy floor (`internal/policy/policy.go:51,82-84`) |
| **AWS** | `usage --fleet` Bedrock row when creds exist (`usagefleet.go:318-331`); hard floor for agents | vendor (`aws configure` / SSO) | `~/.aws` | `aws sts get-caller-identity` (free), **only on explicit verify** | hard floor applies to agents, not to a human-run `setup` |
| **Notion** | `sync notion` (`internal/sync/notion/notion.go:51-78`) | env `COMMANDEM_NOTION_TOKEN` or `notion.toml`, which has **no writer and no enforced mode** | env / file | `GET /v1/users/me` (free; proposed) | |
| **Linear** | `sync linear` (`linear.go:145-170`) | `--api-key-file` or `COMMANDEM_LINEAR_API_KEY`; help text points at a **nonexistent** `prefs set linear_team_id` (`linear.go:35,58`) | env / file | GraphQL `viewer` (free; proposed) | |
| **Slack** | `slack`, triggers | `--webhook-url` or `COMMANDEM_SLACK_WEBHOOK_URL`; help text cites a **nonexistent** `prefs set slack_webhook_url` (`slack.go:37`); **`--install` writes the webhook into the plist in plaintext** (`slack.go:59-60`) | env / plist | none is free: `--test` posts a message (`slack.go:71-77`, and still says "Polaris") | a security fix is needed regardless of the wizard |
| **Apple Developer / TestFlight** | Mac signing identity pick (`menubar/signing-identity.sh:13-31`); iOS `DEVELOPMENT_TEAM: ""` (`ios/project.yml:43`) | manual (`docs/design-519-apple-organization-enrollment.md`) | login keychain identities | `security find-identity -v -p codesigning`, counting `Developer ID Application` and `Apple Development` with **names redacted** | team ID must never be recorded (design 519) |

### 2.6 Devices

| Item | Used today | Added today | Secret | Free probe |
|---|---|---|---|---|
| **Phone pairing** | iOS app and PWA over `web` | `pair` (QR plus a 9-digit, 5-minute single-use code, bumped from 2 min 2026-10-13; `cmd/commandem/pair.go:56-126`); app "Connect your iPhone" (`ConnectPhoneFlow.swift`) | `devices.json` 0600, hash only (`devices.go:52,317`) | `pair --list --json` (last seen); `/api/pair/preflight` |
| **Outpost node** | `fleet` queue/attention fold-in | `fleet add <n> <url> --token-file` (`cmd/commandem/fleet.go:166-216`); **no app UI** | `nodes.json` 0600 | `GET /api/queue` proves URL and token only; node provider readiness comes from run evidence (`internal/fleet/readiness.go:16-35`); `/api/health` `claude_auth` (`web_chat.go:1055`) |

## 3. Inventory: macOS permissions (TCC and adjacent)

**Ground rule.** TCC charges a request to the **responsible process**:
- when the app spawns `commandem`, the request belongs to Commandem.app
- when you run `commandem` in Terminal, it belongs to Terminal (Mission 694: a
  `screencapture` from a Commandem-hosted shell failed for exactly this reason)

So the CLI and its helpers need **no grants of their own**. The wizard says so
instead of asking twice. The app's bundle ID is `com.scarcrux.commandem.menubar`.
The debug build is signed `...menubar.debug` (`Makefile:290-309`) and gets a
**separate TCC row**, which matters to developers only.

| Permission | Why Commandem needs it | Required? | Detect without prompting | Request | Verify | Stale-grant detectable? |
|---|---|---|---|---|---|---|
| **Accessibility** | Production needs none today (the app reads no foreign AX tree). Needed by AX scripting of Commandem (Mission 738). For that, the *scripting client* (System Events, or Terminal running osascript) must be trusted, not Commandem. Also needed by HID `CGEventPost` test drivers. Missions 718 and 760 disagree on whether those need AX, and that is unresolved. | optional (automation and testing) | `AXIsProcessTrusted()` | deep link `x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility` + drag tile (section 5); or `AXIsProcessTrustedWithOptions(prompt: true)` | `AXIsProcessTrusted()` flips live, with no relaunch | **yes**: system `TCC.db` (`kTCCServiceAccessibility`) is readable without FDA, as in `internal/sysmon/axclients.go:46,123-127` |
| **Screen Recording** | live-snapshot composite (`LiveSnapshot.swift:89,291`, opt-in), in-app capture (design 627), the Dock-icon verification | optional (dev and verification) | `CGPreflightScreenCaptureAccess()` (**not called anywhere today**) | `CGRequestScreenCaptureAccess()` or deep link `?Privacy_ScreenCapture` | preflight is true **after relaunch** for the running process, which is why the state machine has a `needsRelaunch` state | **yes** (system db, `kTCCServiceScreenCapture`) |
| **Input Monitoring** | measured `ListenEvent=true` (Mission 718); event-tap test drivers | test-only | `CGPreflightListenEventAccess()` | `CGRequestListenEventAccess()` / `?Privacy_ListenEvent` | preflight | **yes** (system db) |
| **Automation: Terminal** | `open`, `account login`, `model --sign-in`: osascript drives Terminal (`internal/actions/actions_darwin.go:19-21,55`; called from `actions.go:93,128,148,239,293,446`) | **required** for sign-in and open-in-Terminal | `AEDeterminePermissionToAutomateTarget(Terminal, typeWildCard, typeWildCard, askUserIfNeeded: false)`. Returns `noErr`, -1743 (denied), -1744 (would prompt), or -600 (target not running, so status is unknown) | the same call with `askUserIfNeeded: true` (needs `NSAppleEventsUsageDescription`, **missing from Info.plist**); deep link `?Privacy_Automation` | re-run the determine call | no: Automation lives in the **user** `TCC.db`, which needs Full Disk Access to read |
| **Automation: System Events** | `Snapshot.swift:211-236` checks `exists process "Terminal"` at launch and quit; the future AX scripting route | required for Terminal-tab cleanup | same API against `com.apple.systemevents` | same | same | no |
| **Notifications** | `NotificationManager` (`NotificationManager.swift:133-181`); unauthorized falls back to osascript, which is attributed to Script Editor | recommended | `getNotificationSettings()` `.authorizationStatus` + `.alertSetting`. Today this is **logged only**, and `authorized` is never refreshed (`:117,146-147`) | `requestAuthorization`; deep link `com.apple.Notifications-Settings.extension` (the only deep link in the repo, `NotificationPreferences.swift:232-236`) | re-read settings | n/a (not TCC.db) |
| **Full Disk Access** | **none.** Every path read was checked: VS Code storage, Claude Desktop config, iCloud `Mobile Documents`, `CloudStorage`, system `TCC.db` (0644) | **not needed; the wizard must not ask** | (if ever needed: try to open the user `TCC.db`) | n/a | n/a | n/a |
| **Files & Folders** (Desktop, Documents, Downloads, iCloud Drive) | screenshot dir defaults to `~/Desktop` (`internal/screenshot/screenshot.go:24,66`); `FSEventsWatcher` on project dirs that may sit under Documents or iCloud (`FSEventsWatcher.swift:57-68`); folder drops are implicit grants | prompt on first use | **no preflight API exists.** The state is `prompt_on_use` until first access, and the outcome is recorded from the access result | access triggers the prompt; deep link `?Privacy_FilesAndFolders` | re-attempt the access | no (user db) |
| **Microphone / Speech** | dictation (`VoiceInput.swift:79-145`), mic test (`MicSettings.swift:134`) | optional | `AVCaptureDevice.authorizationStatus(for: .audio)`, `SFSpeechRecognizer.authorizationStatus()` (**not read passively today**) | existing request calls; deep links `?Privacy_Microphone`, `?Privacy_SpeechRecognition` | status read | no |
| **Login Item** | launch at login (`LoginItem.swift:45-108`) | recommended | `SMAppService.mainApp.status`, **cached; never in a render path** (127 main-thread samples, `:22-31`) | `register()`; `.requiresApproval` maps to `SMAppService.openSystemSettingsLoginItems()` | cached re-read off main | n/a |
| **Touch ID** (CapBroker factor) | `cap touchid` (`internal/capbroker/touchid.go:41-65`) | optional | `commandem-touchid check` (`canEvaluatePolicy` + enrolled key, `TouchID.swift:149-159`) | `commandem cap touchid` | `check` | n/a. The helper is ad-hoc signed and holds no TCC rows (`build.sh:203-210`) |
| **Keychain access** | provider secrets read by Go through `/usr/bin/security` (`keychain_darwin.go:46`); written by the app | required for Keychain-ref providers | probe-read the item; a failure or timeout means a prompt is likely | the first read raises "allow"; the user picks **Always Allow** (likely, **unverified**) | a second read succeeds silently | n/a (Keychain ACL, not TCC) |

**Helper binaries:**
- `commandem` CLI: Go linker ad-hoc only, never codesigned (`Makefile:105-111`).
- `commandem-embed` and `commandem-generate`: copied, not re-signed (`build.sh:180-197`).
- `commandem-touchid`: ad-hoc (`build.sh:210`).

None of them requests TCC on its own behalf. Each inherits the responsible
process. The wizard therefore reports **one** grant set (the app's), plus a note
for the Terminal case:

> "When you run `commandem` from Terminal, macOS asks on Terminal's behalf.
> Grant it there if you use those commands from a shell."

Signing these helpers with the Developer ID is a separate hygiene item (G9). It
is not a permission requirement.

## 4. The wizard

### 4.1 Verb name: `commandem setup`

The candidates and why each was accepted or rejected:

- `account` is taken. It is a **registry-noun** verb with positional actions
  (`list|add|remove|privacy|status|login|logout`, `account.go:49-192`), and it
  stays the per-profile management surface the wizard dispatches to.
- `accounts` is free but rejected. A verb differing by one letter from an
  existing verb is the confusable-name hazard the conventions warn about, and
  the wizard also covers permissions and devices, which are not accounts.
- `onboard` is taken (directive modules, `cobracmd.go:365-372`).
- `doctor` and `clis` are taken and stay what they are.
- `setup` is free (it exists only as an unrelated flag at `cobracmd.go:1704`).
  It names intent, covers accounts, permissions and devices, and reads naturally
  when re-run.

`setup` is not registry-noun management, so it uses **mode flags**, never
positional subcommands (the CLI-conventions "don't add a third idiom" rule):

```
commandem setup                    # interactive walk of items that are not ok (TTY only)
commandem setup --json             # full inventory + state; no prompts, free probes only
commandem setup --check            # non-interactive; exit 0 all ok, 1 something needs you
commandem setup --only claude,gh   # scope to item ids / kinds (agent|api|local|forge|infra|device|permission)
commandem setup --live             # opt in to probes that spend (claude canary); off by default
commandem setup --refresh          # bypass the probe cache
```

- Without a TTY and without `--json` or `--check`, it refuses (exit 2) and
  suggests `--json`.
- `-h` cross-references `account`, `doctor --deps`, `clis` and `provider`. Of the
  verbs that look alike, `setup` is the one that routes; the others own their
  domains.

### 4.2 The model (Go, `internal/setupstate`)

One item per account, profile, provider, device or permission:

```
{
  "schema_version": 1,
  "items": [{
    "id": "agent.claude.console",       // stable: kind.vendor.profile
    "kind": "agent",                    // agent|api|local|forge|infra|device|permission
    "vendor": "claude", "profile": "console",
    "state": "ok",                      // ok|needs_setup|needs_attention|degraded|not_used|unknown
    "reason": "signed in; Console API credits; org Scarcrux LLC",
    "billing_kind": "api_credits",      // subscription|api_credits|free_tier|local|unknown
    "plan": null, "org_name": "<non-secret org display name>",
    "posture": "verified_no_training",  // from EffectiveDataUse, never re-derived
    "roles": ["unattended"],            // where it is assigned (section 4.4)
    "evidence": {"probe": "claude auth status --json", "free": true,
                 "checked_at": "...", "last_real_use_ok_at": "..."},
    "fix": "commandem account --agent claude login console --console"
  }],
  "permissions_report": {"written_at": "...", "app_build": "...", "fresh": true}
}
```

**Invariants:**
- **No secret, email or token ever appears in this JSON or in any log.**
  - Email is omitted. `org_name` is a non-secret display name.
  - Probe stdout is parsed for whitelisted fields only. Raw output is dropped,
    because the legacy `account status --json` `detail` field leaks raw text
    (`account.go:208`), and that field is fixed in G1.
  - Errors pass through `internal/secrets` redaction before any `reason`.
- Probes are free by default. `--live` is the only path that spends (one Claude
  haiku canary, the `clis` canary reused; `clis.go:121-127`).
- Probes run with bounded fan-out and per-probe timeouts (3s default; the gh,
  CLI-status and HTTP GET probes each have a timeout). Results are cached
  (`setup_state.json`, 0600, 5 min TTL). A failed or slow probe gives
  `unknown`, never a blocked command.
- **The app needs nothing new to keep evidence fresh.** `last_real_use_ok_at`
  reuses the evidence model `fleet.Readiness` already uses: the newest receipt
  for that agent and profile that authenticated successfully. This also covers
  `claude auth status` reporting signed-in with a dead refresh token
  (`internal/agents/authfail.go:9-12`). When the free probe says ok but the last
  real use failed authentication, the item is `needs_attention`.

### 4.3 Steps per item (the interactive walk and the app pane share them)

1. **Detect.** Run the free probe. If the item is already signed in and
   verified, show it collapsed as ok.
2. **Add.** Create the isolated profile (`account --agent X add <n>`) or the
   provider entry (`provider add`). Secrets are entered once, through a no-echo
   prompt or the app's secure field, and land in the Keychain (unit G4). The
   wizard never writes a plaintext secret anywhere else.
3. **Sign in.** Run the vendor's native flow, in a Terminal tab or embedded:
   - `account login <n> [--console]` (claude-acctquick)
   - `model --sign-in`
   - `gh auth login`
   - `wrangler login`

   Commandem never sees a password, never scrapes a token, and never drives a
   browser.
4. **Verify.** Re-run the free probe and show, without secrets:
   - signed-in yes/no
   - **billing kind**
   - **plan** (max, pro, ...)
   - **org name**
   - for Console logins, the follow-up question "Is this the org that holds your
     credits?":

     ```options
     Yes, this org holds the credits
     No, sign in again and pick another org
     Not sure, open console.anthropic.com billing
     ```
5. **Assign.** Choose where the account is used. Everything is written through
   existing Go verbs:
   - **Interactive default** per agent. Today this is the app's UserDefaults
     `commandem.agentAccount.<agent>.default` (`AgentAccountProfiles.swift:211-217`),
     which is business state on the Swift side. Moving it to `settings.toml` is
     an owner decision (D8).
   - **Unattended / background**. The claude-apicredits pref
     `unattended_claude_account` (uncommitted in that lane) routes
     runner/autopilot/orchestrate to the Console profile, with
     `credit_budget_usd` as the ledger cap.
   - **Roles / Loadouts**: `roles set <role> <agent/model@effort> --account A --fallback-account B`
     (`internal/roles/roles.go:24-30`).
   - **Failover chain**: `[limits].failover` (`support/prefs.go:228-237`).
6. **Privacy attestation.** Show the posture for this product family from the
   registry. Where it is `unknown` (consumer Claude/Codex), offer
   `account --agent X privacy <n> --product-family consumer --attestation no_training|training_eligible`
   (`accounts.go:468-476`). It only fills in an `unknown` and never overrides
   evidence, and it expires after `--valid-for` (90 days by default). The wizard
   also surfaces the registry's own 2026-12-22 expiry as an upcoming `degraded`
   state.

Permission items use the same six steps, renamed for TCC: detect, grant (section
5), verify, explain-required-by, relaunch-if-needed, and done.

### 4.4 Multiple accounts per vendor, and how routing picks

Routing stays exactly as `docs/design-profile-aware-dispatch.md` settled it. The
wizard **shows and edits** the routing; it does not add a picker.

- **Precedence:** explicit `--account` > the account stored on the queued run >
  role binding > default (`dispatch_account.go:195-281`).
- **No "whichever has quota" auto-pick.** This was rejected on purpose (design
  doc :55-58), because it makes billing non-deterministic.
- **Supported shapes:**
  - two Codex accounts: default plus `--fallback-account`, or a `[limits].failover` chain
  - Max plus Console: Max as the interactive default, Console as
    `unattended_claude_account` (apicredits). Interactive chat on Console needs an
    explicit `--account` (the apicredits lane's chat rule).
- **The inventory makes routing legible.** Each item lists the roles,
  loadouts and failover links that reference it. A `remove` warns when a
  reference would dangle (Phase 532 already resets Commandem-owned refs on
  forget).
- **"At capacity" gets classified.** The new transient class `capacity` covers
  "at capacity", HTTP 529 and "overloaded" (G6). It is **distinct from quota**:
  - the default is bounded backoff on the same account
  - it moves to the declared fallback only if the owner opts in (D4)
  - interactive chat still has no failover (`chat.go`); it gets an inline
    "switch account" chip instead

### 4.5 Error and recovery states

| State | How detected | Shown as | Recovery offered |
|---|---|---|---|
| Expired or revoked token | free probe logged-out; or `authfail` markers on the latest real use (`authfail.go:13-23`), which G7 extends to Codex and Gemini | `needs_attention`: "sign-in expired (last run 2h ago failed to authenticate)" | the step 3 sign-in command for **that profile** (today's `SignInFix` ignores profiles) |
| Wrong org (Console) | `org_name` differs from the org the user confirmed in step 4 (stored, non-secret) | `needs_attention` | logout + `login --console` (org chosen in the browser) |
| Wrong billing kind | `billing_kind` disagrees with the assigned role (a `subscription` profile bound to `unattended` when the owner chose credits) | `degraded` | re-bind the role, or sign in with `--console` |
| At capacity | `capacity` class (G6) in recent receipts | `degraded` (transient), with the time last seen | wait; or arm the declared fallback |
| Quota exhausted | existing `QuotaExhaustedError` + limit policy | `degraded` until `resets_at` | the existing failover chain; `limits` |
| Credit budget hit | apicredits `credit_ledger` vs `credit_budget_usd` | `needs_attention` | raise the budget (owner) or re-route |
| Env credential overriding a profile | `ANTHROPIC_API_KEY` / `CLAUDE_CODE_OAUTH_TOKEN` inherited while a profile is selected (`claudebin.go:62-84`; apicredits `apikeyenv.go` strips these for its path only) | `degraded`: "your shell's ANTHROPIC_API_KEY is billing instead of profile X" | unset it, or move it into a profile ref |
| Posture expiring | attestation `valid_until` or registry expiry within 14 days | `degraded` | re-attest |
| Stale TCC grant | section 5.3 | `needs_attention` | remove + re-add flow |

**Where these surface (route, don't rebuild):**
- `doctor --deps` gains **one row per item kind**, sourced from `setupstate`
  rather than re-probed. `doctor` and `clis` keep their own concerns (`clis` owns
  version drift and its canary; `doctor` owns tool presence).
- `commandem status` gains a one-line banner (the `pressure` saturation-banner
  precedent): "2 accounts need you: commandem setup".
- The existing `authalert` notification fires for every agent (G7).
- Credentials are **not** added as a per-project attention reason: attention is
  keyed per project and there is no machine subject (D3).

### 4.6 Re-entrancy: the accounts health view

The wizard is the first-run path, and `setup --json` is the standing health view
behind it:

- **What makes an item go stale:**
  - a token that expired since the last probe (cached probe aged, or a failed
    real use)
  - attestation or registry expiry
  - drift: a profile in the registry whose home is gone, a role that references
    a removed profile, an env credential shadowing a profile, a TCC row that no
    longer matches the signature
  - a node with readiness `blocked`
  - a CLI that `clis` reports `behind`. That row is read from `clis`'s own
    result, not re-checked.
- **Scheduling:** no new daemon. `clis --install`'s existing 24h job calls
  `setup --check --notify` after its own pass, so `setup` reuses the job that
  already exists.
- **App:** the pane re-reads `setup --json` when it opens and on a manual
  refresh, never on a timer in the body.

### 4.7 The app pane (Swift renders, Go decides)

- **Placement:** Settings > System > "Accounts & permissions", replacing nothing.
  The read-only Dependencies pane (`DependenciesSettingsPane.swift:3-14`) stays,
  and gains a link to the new pane.
- **First-run entry:** a non-blocking card on Home's empty-registry Welcome
  (`OverviewDialog.swift:60-87`), "Accounts & permissions: 3 need setup". It is
  never modal and never auto-opens.
- **Rendering:**
  - One row per item, grouped by kind. Rows are equatable child structs
    (render doctrine).
  - Short list: about 15-30 rows, shallow, so the short-and-shallow exception to
    "scrolled region renders as a document" applies.
  - If a probe on this pane ever shows a delta, it converts to a document like
    the other panes.
  - No XPC or subprocess in `body`.
  - `setup --json` runs in a `.task` and assigns `@State` only on change.
- **Actions** shell out to the same verbs:
  - `account add/login [--console]`
  - `provider add` (the existing Keychain write)
  - `roles set`
  - `account privacy`
  - `fleet add` (new UI, S7)
  - `pair`

  Every action rerenders from the Go state afterward; nothing is re-derived in
  Swift.

## 5. Permissions: the guided grant flow

### 5.1 Boundary: why detection is Swift-side, and how Go sees it

TCC answers "is the calling process trusted?". A Go CLI from Terminal would
report **Terminal's** grants, which is the wrong answer for the app. So:

- **Detection lives in the app.** It is a platform fact about this process, not
  a policy decision. The probes are `AXIsProcessTrusted`,
  `CGPreflightScreenCaptureAccess`, `CGPreflightListenEventAccess`,
  `AEDeterminePermissionToAutomateTarget(askUserIfNeeded:false)`,
  `getNotificationSettings`, `AVCaptureDevice` / `SFSpeechRecognizer`
  `authorizationStatus`, the cached `SMAppService.status`, and the system
  `TCC.db` row read for staleness.
- **The app writes** `<support>/permissions_report.json` atomically with
  `schema_version`, `written_at`, `app_build` (`CommandemGitCommit`),
  `bundle_id`, `signing` (`team_id_present`, `is_developer_id`, designated
  requirement hash, **no names**), and per permission `{state, detected_via,
  checked_at}`.
  - It is written at launch, on any permission state change, and when the
    wizard closes.
  - Precedent: the app already writes `interaction_events.jsonl`, which Go reads
    (`InteractionEventJournal.swift:290-297`, `cmd/commandem/metrics.go:19-24`).
- **Policy stays in Go.** Which feature needs which permission (required,
  recommended, optional, test-only, not-needed), and the user-facing "needed
  for" text, is a catalog in `internal/setupstate` emitted by `setup --json`. The
  app renders the catalog joined with its report. A report older than the app's
  launch, or older than 24h, is shown as `unknown (open Commandem to refresh)`.
  Go never guesses.
- **Shared vocabulary:** the permission state strings are added to
  `contract/vocab.json` and asserted on both sides (the WireVocab pattern).

### 5.2 Pure state machine (Swift, `PermissionState`)

The inputs, all gathered off main:

- `apiTrusted: Bool?` (nil = no preflight API)
- `row: TCCRow?` (nil = not readable / not present)
- `rowMatchesSelf: Bool?`
- `rowModifiedAt`, `processLaunchedAt`
- `catalogNeed`

The states:

```
not_needed        catalog says not needed (FDA) -> never offered
prompt_on_use     no preflight API (Files & Folders) and no recorded outcome
needs_grant       apiTrusted == false, no row (or row denied)
awaiting_user     settings opened, polling in progress
granted           apiTrusted == true
stale             row exists with auth_value == 2 but rowMatchesSelf == false
needs_relaunch    row granted & matches self, apiTrusted == false,
                  rowModifiedAt > processLaunchedAt (Screen Recording's usual case)
denied            explicit deny row / Automation -1743
timed_out         poll budget exhausted without a transition
unknown           probe failed or target not running (AE -600)
```

`derive(...)` is a pure function, unit-tested over a table that includes the
real 2026-10-13 case: Accessibility row `auth_value=2`, csreq CN = Apple
Development, running identity Developer ID, which must give `stale`.

### 5.3 Stale-grant detection

- For system-db services (Accessibility, ScreenCapture, ListenEvent), read
  `/Library/Application Support/com.apple.TCC/TCC.db` read-only
  (`mode=ro&immutable=1`, the `internal/sysmon/axclients.go` precedent). Select
  the row where `client = <bundle id>` and `client_type = 0`.
- Decode `csreq` with `SecRequirementCreateWithData`, then check it against our
  own running code with `SecCodeCopySelf` + `SecCodeCheckValidity`. A mismatch
  means `stale`. This is exactly the 2026-10-13 CN-pinned row. No names are
  logged or written to the report; only "an older signing identity" and the
  requirement hash.
- User-db services (Automation, Files & Folders, Microphone) cannot be read
  without FDA, which we will not request. A stale row there shows up as
  `needs_grant` or `denied` from the API, and the remedy is the same.
- **Remediation:** "Commandem was re-signed, so macOS no longer recognizes the
  old grant. Select Commandem in the list, press the minus button, then drag
  the tile back in." It also offers `tccutil reset <Service>
  com.scarcrux.commandem.menubar` **only if verified to work without root on
  macOS 26** (task S3.v). The invariant "Commandem never needs root" holds; if
  reset needs sudo, the button is not offered. `tccutil` only removes; it never
  grants.

### 5.4 The ChatGPT-style drag-to-grant flow (Mission 664 folds into this)

1. The user clicks **Grant** on a permission row. The app opens the exact pane
   with
   `NSWorkspace.open(URL("x-apple.systempreferences:com.apple.preference.security?Privacy_<Anchor>"))`.
   Anchors: `Privacy_Accessibility`, `Privacy_ScreenCapture`, `Privacy_ListenEvent`,
   `Privacy_Automation`, `Privacy_Microphone`, `Privacy_SpeechRecognition`,
   `Privacy_FilesAndFolders`. Login Items uses
   `SMAppService.openSystemSettingsLoginItems()`; Notifications uses the existing
   extension URL. The anchors are verified on macOS 26 in task S3.v, because
   Apple has renamed panes before ("Device Control and Data Access" is the open
   question in 664).
2. A **floating helper panel** appears beside System Settings: a non-activating
   `NSPanel` at `.floating` level, so it never steals focus from Settings. It
   holds:
   - the **app tile**: the Commandem icon and name, made draggable with
     `.draggable(Bundle.main.bundleURL)` (URL is `Transferable`; or `onDrag` +
     `NSItemProvider(contentsOf:)` as a fallback). There is no outbound file-URL
     drag source in the repo today; the chatdrop workbench's `ChatDropPlanner`
     is inbound only.
   - one line of instruction: "Drag this into the list on the right, then turn
     it on."
   - a **live checklist** of three ticks: **Added** (a row exists), **Enabled**
     (`auth_value == 2`), **Working** (`apiTrusted == true`). For user-db
     services the first two collapse into one "Allowed" tick, driven by the API.
3. **Polling:**
   - It runs in a `.task` owned by the panel and dies with it.
   - Interval: 1s for the first 30s, then 2s, with a 120s budget. Then
     `timed_out` with "Still not detected" and the options
     `Check again` / `Open the pane again` / `Show manual steps`.
   - It assigns `@State` only when a tick changes.
   - The TCC.db read and the csreq evaluation run off main.
   - It stops on `granted`.
4. **Relaunch:**
   - When the state is `needs_relaunch` (Screen Recording's usual case), the
     panel says "macOS applies this after Commandem restarts" and offers
     **Relaunch now**.
   - The relaunch is a deliberate user click, never automatic. That is the same
     no-kill doctrine `AppUpdateWatch` follows.
   - It uses `NSWorkspace.openApplication` of our bundle followed by `terminate`.
     Live chats are already preserved across a forced restart (Mission 768).
5. **Done:** the row flips to granted, the report file is rewritten, and
   `setup --json` reflects it on its next read.

Automation is different: the grant comes from a **consent prompt**, not a drag.
The wizard calls `AEDeterminePermissionToAutomateTarget(askUserIfNeeded: true)`
(which needs the target running, so it launches Terminal hidden first), and that
raises the system consent dialog. Before doing so it explains what Commandem
drives Terminal for.

### 5.5 Which permissions the wizard asks for, by default

The default flow is least-privilege:
- **Recommended:** Notifications, Automation (Terminal), Login Item.
- **Offered behind "Developer & automation":** Accessibility, Screen Recording,
  Input Monitoring.
- **Offered only when the feature is first used:** Microphone/Speech, Files &
  Folders.
- **Never offered:** Full Disk Access.

## 6. Honest limits

- **Sign-in can never be automated.** Each vendor's flow is a browser OAuth with
  a human. Commandem launches the vendor's own CLI flow and reads its
  non-secret status. It never handles passwords, never extracts tokens from a
  vendor's store to reuse elsewhere, and never drives the browser. Recorded
  doctrine already bars reverse-engineering the Claude CLI's internal protocol
  (Dependencies section); treat every vendor credential store as theirs.
- **API-credit balance is not visible.**
  - No vendor CLI exposes remaining credits.
  - Anthropic's Admin API `cost_report` gives **spend**, not balance, and needs
    an admin key (`anthropicusage.go:195,237`).
  - So the wizard shows spend from the apicredits ledger, against an
    owner-entered budget.
- **Orgs cannot be listed.** `claude auth status` reports the org that was
  selected, not the alternatives. The org is chosen in the vendor browser flow.
- **`claude auth status` can claim signed-in with a dead refresh token.** The
  free probe is necessary but not sufficient. Last-real-use evidence closes most
  of the gap; `--live` closes the rest, at a small cost.
- **Gemini OAuth vs free vs paid cannot be detected**, and neither can paid vs
  unpaid AI Studio keys. Both are declared and shown as declared.
- **Antigravity has no isolated profiles**, because they would share its
  keyring.
- **Consumer training toggles are unreadable** (`claudeauth.go:117-121`).
  Posture stays user-attested and expires.
- **TCC limits:**
  - grants cannot be granted programmatically (only MDM PPPC profiles can, and
    that is out of scope)
  - the user `TCC.db` needs FDA, so Automation, Files & Folders and Microphone
    staleness is not directly detectable
  - Files & Folders has no preflight API
  - whether a drop into a System Settings list also **enables** the entry is
    unverified on macOS 26 (Mission 664)
- **Keychain prompt:** the first Go read of an app-written item probably
  prompts. This is unverified (S3.v / G4.v).
- **Slack has no free verify.** Verifying it posts a message.

## 7. Open owner decisions

| ID | Decision | Recommendation |
|---|---|---|
| D1 | Verb name | `setup` (section 4.1), not `accounts` |
| D2 | One Keychain convention: provider style (service `com.commandem.provider`, account=item) vs the apicredits lane's (service=ref, account=$USER) | provider style, so `security` reads stay uniform; apicredits adapts before it lands |
| D3 | Credential problems: a new machine-level attention subject, or a status banner + notification | banner + notification now; a machine subject later only if banners get missed |
| D4 | "At capacity": auto-move to the declared fallback, or backoff only | backoff by default; fallback only when `[limits]` opts in |
| D5 | Keychain ACL: accept a one-time "Always Allow" vs items whose ACL trusts `/usr/bin/security` | accept the one-time prompt; the wizard triggers it deliberately in the Verify step |
| D6 | Offer one-click `tccutil reset` for stale rows | only if verified rootless on macOS 26 |
| D7 | Allow the spending Claude canary in default verify | no; `--live` opt-in |
| D8 | Move the per-agent default account from app UserDefaults into `settings.toml` | yes (business state belongs Go-side) as unit G10, after the wizard ships |

## 8. Work breakdown

Every unit has disjoint file ownership. Acceptance tests are written first and
must be **seen red** before the change and green after. A guard never seen red
is not known to work.

### Quick wins (shippable now)

- **Q1 (claude-acctquick, already committed `cbaeeeb9` + `86fe59d1`, not landed):**
  `account --agent claude login <n> --console` and `billing_kind`/`org_name` in
  status JSON. Its test is `internal/actions/signin_console_test.go`. Land it
  first; the wizard builds on it.
- **Q2:** add `NSAppleEventsUsageDescription` to `menubar/Resources/Info.plist`,
  and refresh `NotificationManager.authorized` from `getNotificationSettings`
  instead of logging it.
- **Q3:** fix the wrong hints in `slack.go:37` and `linear.go:35,58`, and stop
  writing the Slack webhook into the launchd plist (read it from env/Keychain at
  run time).
- **Q4:** make `clis` honor `CODEX_HOME` and run `codex login status`
  (`clis.go:89`), and align doctor's Gemini row with `clis` (key absent + CLI
  present gives `warn`, not `ok`).
- **Q5:** add an `at capacity` / 529 / `overloaded` classification (unit G6;
  small).

### Phase 1: Go (inventory first; everything renders from it)

| Unit | Owner | Files (exclusive) | Acceptance (red → green) |
|---|---|---|---|
| **G1** Per-profile status completeness | codex | new `internal/agentaccount/status.go` (+test); `cmd/commandem/model.go` `cmdCheckProviderAccountAt` becomes a thin call; `account.go` legacy `detail` field dropped/whitelisted | `TestCodexStatusBillingKind`: fake `codex` printing "Logged in using ChatGPT" gives `subscription`, "...API key" gives `api_credits`. `TestGeminiStatusFromSettings`: `selectedAuthType` oauth vs `gemini-api-key` read from the profile's `settings.json`, no network. `TestLegacyStatusNoRawDetail`: output contains no email from a fake `claude` |
| **G2** `internal/setupstate` model + catalog + probe runner | claude | new `internal/setupstate/*` | `TestProbeTimeoutYieldsUnknown`; `TestNoSecretInItems`: fake probes emitting `sk-ant-...` and an email produce JSON free of both; `TestLastRealUseOverridesStatus`: a free probe ok + a failed-auth receipt gives `needs_attention` |
| **G3** `commandem setup` verb | claude | new `cmd/commandem/setup.go`; `cobracmd.go` registration (1 block); `test/e2e` case | e2e: `setup --json` in hermetic HOME emits `{schema_version, items}` with exit 0; `setup` with no TTY and no flags exits 2; `setup --check` exits 1 when a registered profile is logged out (fake bin); `TestEveryVerbDocumented` red until CLAUDE.md index line added |
| **G4** Secret entry without plaintext | claude | new `internal/secretstore/*` (+ `secret` verb in `cmd/commandem/secret.go`) | `TestSecretNeverInArgv`: the spawned `security` argv contains no secret (it travels on stdin via `security -i`); `TestSecretSetRefusesNonTTYWithoutStdin`. **G4.v**: a manual check that a Go read of an app-written item prompts once, recorded in the doc |
| **G5** Route doctor/clis through setupstate | codex | `cmd/commandem/doctor.go`, `cmd/commandem/clis.go` | `TestDoctorDepsHasAccountRows` (one row per kind, sourced from a stub setupstate); `TestClisCodexHonorsCodexHome`. Existing `doctor_openai_test.go` stays green |
| **G6** Capacity class | codex | `internal/agents/quotaerror.go` (+ new `capacityerror.go`), `cmd/commandem/dispatch_account.go` (classification call only) | `TestAtCapacityIsCapacityNotQuota`: "model is at capacity" / HTTP 529 is red today (unclassified) and green as `CapacityError`; `TestCapacityFallbackOnlyWhenOptedIn` |
| **G7** Auth failure for all agents + status banner | claude | `internal/agents/authfail.go`, codex/gemini run-failure call sites in `internal/agents/agentproxy.go`, `cmd/commandem/status.go` banner | `TestCodexAuthFailureFiresAlert`; `TestSignInFixNamesProfile`; e2e: `status` prints the banner when `setup_state.json` has a `needs_attention` item |
| **G8** Permissions report reader + catalog | codex | `internal/setupstate/permissions.go`; `contract/vocab.json` (permission states); `cmd/commandem/contract_test.go` | `TestPermissionsReportStaleIsUnknown` (report older than 24h gives `unknown`); `TestPermissionsCatalogMarksFDANotNeeded`; vocab contract test red until the Swift side lists the same states |
| **G9** Infra + device probes | codex | `internal/setupstate/probes_infra.go` | Each probe runs against a fake binary or `httptest` (**Claude lane**: codex's sandbox blocks loopback, so httptest units go to claude): `gh auth status --json hosts`, `wrangler whoami`, Notion `users/me`, Linear `viewer`, `security find-identity` with names redacted; `aws sts` only when `--only infra.aws` is explicit |
| **G10** Default account in settings.toml (D8) | claude | `internal/support/prefs.go`, `cmd/commandem/dispatch_account.go` | `TestDefaultAccountFromPrefs`; app migration in S6 |

### Phase 2: Swift (after G2/G3/G8 land)

| Unit | Owner | Files (exclusive) | Acceptance |
|---|---|---|---|
| **S1** `PermissionState` + `PermissionProbe` | claude | new `menubar/Sources/CommandemMenuBar/Permissions/PermissionState.swift`, `PermissionProbe.swift`, `TCCRowReader.swift`; tests `PermissionStateTests.swift`, `TCCRowReaderTests.swift` | `PermissionStateTests` table, which includes the **2026-10-13 stale CN-pinned Accessibility row → `stale`**, Screen Recording granted-after-launch → `needs_relaunch`, and AE -600 → `unknown` (red: type absent / stubbed `unknown`). `TCCRowReaderTests` against a fixture SQLite file; a csreq built for another identity must not match self |
| **S2** Permissions report writer | codex | `Permissions/PermissionReportWriter.swift` (+test); `WireVocab` additions | `WireVocabTests` green against the G8 vocab; the writer is atomic and the file contains no identity names (test greps for `Apple Development:` and `Developer ID Application:`) |
| **S3** Drag-to-grant panel | claude | new `Permissions/GrantPanel.swift`, `AppTileDragSource.swift`; a `Snapshot.swift` case; a `LiveSnapshot.swift` state | **S3.v (manual, recorded):** on macOS 26, verify each deep-link anchor, whether a drop adds *and* enables, whether `tccutil reset` works rootless, and that dropping the tile on the real stale Accessibility row re-grants after removal. Probe test: poll stops on `granted` and at the 120s budget (injected clock). Snapshot case `30-grant-panel`; a live-snapshot state with the panel open |
| **S4** Accounts & permissions Settings pane | claude | new `AccountsPermissionsPane.swift`, `AccountsPermissionsRows.swift`; one `SettingsSection` case in `SettingsWindow.swift` | Row probe test (`PaneRowBoundaryTests` pattern: equatable rows, no subprocess in body); snapshot `31-accounts-pane` with fixture `setup --json`; live-snapshot state Settings > Accounts & permissions; `make soak` pass ×3 before shipping (a pane holding live state) |
| **S5** Passive mic/speech status + login-item deep link | codex | `VoiceInput.swift`, `MicSettings.swift`, `LoginItem.swift` | `MicStatusIsReadWithoutPrompt` (injected authorizer); the login-item `.requiresApproval` path opens Settings |
| **S6** Home first-run card + default-account migration | claude | `OverviewDialog.swift` card; `AgentAccountProfiles.swift` (reads G10) | Snapshot `01-overview-empty` shows the card; the card never opens a sheet by itself (test asserts no presentation on appear) |
| **S7** `fleet add` and Console sign-in buttons in the pane | claude | `AccountsPermissionsActions.swift` | Action tests assert exact argv (`account --agent claude login <n> --console`, `fleet add <n> <url> --token-file <tmp>`, token file 0600 and deleted after) |

**Not built here:** the apicredits ledger and routing (sibling lane, Mission 773),
the Batches provider (773 task 3), iOS account screens (iOS stays a pairing
client), and notarization/TestFlight automation (design 519 stays manual).

## 9. Recommended first slice

1. **Land Q1** (claude-acctquick). It is the owner's actual blocker and is
   already tested.
2. **G1 + G2 + G3, read-only `setup --json` / `--check`.** This turns six
   disagreeing surfaces into one free, secret-free inventory, which is the power
   dev product on its own. It is also the data every later unit, including the
   app pane, renders.
3. **S1 + S3, with the real stale Accessibility row as the acceptance case.**
   The TCC staleness is actively blocking Missions 718/738 today, and the
   state machine is pure and cheap to prove.

Everything else follows the phase order. The quick wins Q2-Q5 can ride along
with any lane that touches those files.
