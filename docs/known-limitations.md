# Known limitations

A living, honest catalog of things Commandem cannot do, or does only
best-effort, so a user (or an agent picking up this codebase) doesn't have
to rediscover them the hard way. Entries are dated to the session that
found them and link to the fuller context in CLAUDE.md or a docs/ file
where one exists. This is a companion to CLAUDE.md's scattered "HONEST
SCOPE" / "do not overstate" callouts, not a replacement for them -- pulled
together here because a limitation buried in a 2000-line doc is easy to
miss.

The structured list below the intro (the generated block) is the source of truth for
what ships in a release: `docs/known-issues.json`, rendered here and on the site by
`scripts/known_issues.py`. Edit the JSON, then run `python3 scripts/known_issues.py --write`.
The dated sections after the block are the longer engineering notes behind some entries.

<!-- known-issues:begin (generated from docs/known-issues.json by scripts/known_issues.py; do not edit by hand) -->

## Known issues and limitations (1.0.0-beta.1)

Generated from `docs/known-issues.json` (42 entries, as of 2026-12-10). A **known issue** is a bug with a fix pending. A **limitation** is by design or a platform limit. The same list is published on the site as "Known issues and limitations". Entries marked "reported, not reproduced" have not been reproduced by us.

### Known issues

#### chat

- **KI-001: A chat can stall after many chats are open** (high severity; macOS; status: fix in progress; fix: Dedicated chat pipe readers landed in d63d4e599 and 579898e99. They are proven by tests only; a long-session check on a quiet machine has not been done.; since 2026-11-25)
  - Symptom: Chat output stops arriving in one or more tabs while the rest of the app keeps working. It tends to appear after many chats have run in one session.
  - Workaround: Close chat tabs you no longer use, then relaunch Commandem. Use the Continue chip to resume the interrupted turn. Send diagnostics if it returns.
- **KI-004: Changing agent, Access mode or privacy during a reply can cut it off** (medium severity; macOS; status: fix in progress; fix: Loadouts fixed in e07181dee; the rest in progress; since 2026-11-25)
  - Symptom: If you change the agent, the Access mode or the privacy setting while a reply is running, the reply can be cut after about 30 seconds.
  - Workaround: Wait for the reply to finish, or stop it, before changing those settings. Loadouts are not affected.
  - Mission: m-92ecc379
- **KI-041: Pasted images in the Admiral chat do not reach the composer** (medium severity; macOS; status: fix in progress; fix: Not fixed. Logging to name the cause is landing; no fix commit yet.; since 2026-12-10; reported, not reproduced)
  - Symptom: Pasting an image into the Admiral chat can leave the composer empty: no attachment appears and nothing is sent with the message.
  - Workaround: Save the image to a file and attach it with the attach control, or paste it into another chat tab. Send diagnostics if it returns.
- **KI-005: Some chats stop showing right-click menus in long sessions** (low severity; macOS; status: open; fix: partly fixed; remaining causes not identified; since 2026-11-19; reported, not reproduced)
  - Symptom: In some long sessions the right-click menu stops appearing. One cause is fixed; others may remain.
  - Workaround: Relaunch the app. Send diagnostics if it returns.
- **KI-006: An interrupted turn does not always continue by itself after a relaunch** (low severity; macOS; status: fix in progress; fix: Relaunch continue landed on main in 157c179d3 and 4f777f1f7 (resume on the exact session) and 5cdff294c (each quit continued once, every skip reason named). Proven by tests only; a real relaunch has not confirmed it.; since 2026-11-19; reported, not reproduced)
  - Symptom: After a relaunch, a turn that was running when the app closed may sit unfinished. Restored tabs you have not opened are now started at launch so they get the same Continue decision as open ones, but that was checked with tests, not yet in a real relaunch.
  - Workaround: Use the Continue chip on the tab. If a restored tab you have not opened still sits unfinished, open it.
- **KI-042: The quit inventory can report idle tabs as missing after a relaunch** (low severity; macOS; status: open; fix: planned; the instrument landed in 4d478b5b5 and its false reports are not yet explained; since 2026-12-10; reported, not reproduced)
  - Symptom: After a relaunch, the Admiral's reconnect note or the lane-invariant diagnostic can list a tab that was idle at quit as missing (tab_missing) although it came back. The check can be wrong; the tab itself is not lost.
  - Workaround: Look at the tab bar before acting on the note. The inventory is an instrument only and changes no recovery decision.

#### terminal

- **KI-002: Blank gap above the first prompt in a new terminal tab** (low severity; macOS; status: open; fix: planned (terminal slice A); since 2026-11-25)
  - Symptom: A new terminal tab shows empty rows above the first prompt.
  - Workaround: Cosmetic. No action is needed.
- **KI-003: Terminal text needs a relaunch to pick up the UTF-8 fix** (low severity; macOS; status: fixed in 1.0.0-beta.1; fix: b295d6731; since 2026-11-25)
  - Symptom: Shells started before the UTF-8 fix can still display non-ASCII text (accents, symbols, box drawing) wrongly.
  - Workaround: Relaunch Commandem so new terminal tabs start with UTF-8 shells. Existing tabs keep the old setting until then.

#### agents/gemini

- **KI-007: The Gemini model list can show "unavailable"** (low severity; macOS; status: open; fix: not fixed in this beta; since 2026-11-25; reported, not reproduced)
  - Symptom: The model picker for Gemini can list its models as unavailable even when the account works.
  - Workaround: No known workaround in this beta.

#### agents/grok

- **KI-036: Grok usage-limit and sign-in errors read as generic failures** (medium severity; macOS; status: fix in progress; fix: Landed on main in 0b840f0d74: limit and sign-in errors are classified. The chat shows a generic limit or sign-in line, and the provider's own message is replaced, not kept. Not yet confirmed on a live Grok account; inclusion in the 1.0.0-beta.1 build was not re-checked.; since 2026-12-01; reported, not reproduced)
  - Symptom: When Grok hits a usage limit or needs a new sign-in, Commandem recognizes the shape and shows a generic limit or sign-in line. The provider's own wording is replaced, and a live account has not confirmed that the chat is held or that resume is offered.
  - Workaround: Read the error text in the chat. If it mentions a limit, wait for the reset. If it mentions sign-in, run `grok` in a terminal and sign in again, then resend.

#### agents/local

- **KI-035: Muse can write inside the workspace without an approval card** (high severity; macOS; status: open; fix: Cause confirmed in code: Muse approves calls its own rules match without asking Commandem. Partly addressed in b1992831a: Commandem now shows a notice when a Muse chat starts and reports writes that skipped approval, but it does not prevent them (checked against a test server, not a live Muse account).; since 2026-12-01; reported, not reproduced)
  - Symptom: With the approval mode promptUnmatched, a Meta Muse chat wrote a file inside the workspace and Commandem showed no approval card. The Muse event stream carried no approval request for that write.
  - Workaround: Do not rely on approval cards for Muse. Treat Muse as able to write inside the workspace unprompted, use it only in a workspace you can restore, and review its changes afterward.

#### accounts

- **KI-037: The usage-limit notice could show the 30-minute recheck as a reset time** (medium severity; macOS; status: fixed in 1.0.0-beta.1; fix: 25d0584f6 on main (the notice records where the resume time came from and shows a provider-stated time first; same patch as 8c4a5a1f9).; since 2026-11-30; reported, not reproduced)
  - Symptom: When a limit error carried no reset time that Commandem could read (seen with Codex), the hold fell back to a 30-minute recheck, and the notice, dock and banner presented that recheck time as if it were the provider's reset. A reset time the provider did state was not shown.
  - Workaround: If your build predates the fix, treat the time as a recheck, not the true reset. Check the account's real reset in Usage, and use Resume once the limit has actually cleared.

#### cli

- **KI-039: Linux test suite has drifted: 7 packages fail** (low severity; Linux; status: open; fix: investigating; some failures come from macOS-only capture and native-home code. A split between Mac and Linux tests is designed, not built.; since 2026-12-02)
  - Symptom: On Linux, a clean rerun of the full suite had 14 failing packages; removing a host artifact left 7 (evidence in 7c4481810). Of 324 packages, the earlier pass of 192 no longer holds.
  - Workaround: Run the full test suite on a Mac. Treat a Linux run as a partial check only.

### Limitations

#### terminal

- **KI-032: Terminal safety controls are best effort in several places** (medium severity; macOS; status: open; fix: OSC 52 not addressed; other controls best effort; since 2026-11-25)
  - Symptom: Several terminal protections rely on you reading what is shown: repo saved commands are paste-only with a "From this repo" badge, notification text is redacted best-effort, and the command text written to a Mission is redacted best-effort. A program in a terminal can also write to your clipboard through the terminal's OSC 52 sequence; this is not addressed.
  - Workaround: Read a command before you run it. Do not run untrusted programs in a terminal tab. Turn on Strict Privacy to hide command text in notifications.

#### design

- **KI-033: Design pane close, capture and reopen is not checked in the assembled window** (low severity; macOS; status: open; fix: verification planned; since 2026-11-25; reported, not reproduced)
  - Symptom: The sequence of closing, capturing and reopening the Design pane has not been exercised in the assembled window.
  - Workaround: Report it if the pane does not come back after a capture.

#### agents/acp

- **KI-013: Copilot, OpenCode and Cursor are previews with narrower modes** (medium severity; macOS; status: open; fix: preview; since 2026-11-22)
  - Symptom: Plan is refused because Commandem cannot confirm these agents are read-only. Accept edits behaves like Ask. The agent's own settings decide whether a read or search asks. A tab resumes its session only if the agent supports loading one. OpenCode has no named accounts.
  - Workaround: Plan with Claude, Codex or Antigravity. Approve edits, or use Custom auto in a project you trust. Start a new chat if a session will not resume; saved history still shows.

#### agents/antigravity

- **KI-016: Antigravity named accounts: two real accounts side by side are untested** (low severity; macOS; status: open; fix: unverified; since 2026-11-15; reported, not reproduced)
  - Symptom: Named accounts keep conversations, settings and logs apart. A live check on 2026-11-30 showed a fresh named account signed out while the default stayed signed in, with separate login keychains, but two real accounts signed in side by side have not been tried.
  - Workaround: Check with your own second account before relying on credential separation between Antigravity accounts.

#### agents/codex

- **KI-014: Codex can ask or skip in two modes** (medium severity; macOS; status: open; fix: by design; since 2026-11-22)
  - Symptom: In Accept edits, Codex may still ask before an in-project edit when you have a command rule. In Custom auto, Codex runs another agent's command-line tool, or `ssh`, without asking.
  - Workaround: Approve the edit, or use Custom auto. Add a Deny or Ask rule for those commands; Codex honors your rules in Custom auto.

#### agents/gemini

- **KI-008: Gemini can skip your Ask and Deny rules in Default and Auto Edit** (high severity; macOS; status: open; fix: not possible on Gemini CLI 0.66.0 (the CLI skips the request); since 2026-11-22)
  - Symptom: Commands Gemini considers safe, commands you saved as allowed inside Gemini, and its helper agents can run without sending Commandem a request. Confirmed on Gemini CLI 0.66.0.
  - Workaround: Use Claude, Codex or Antigravity for work that depends on your rules. Remove saved allows inside Gemini that you would not want applied silently.
- **KI-009: In YOLO, Gemini has no Commandem approval card and only shell rules are walled** (high severity; macOS; status: open; fix: not possible on Gemini CLI 0.66.0; since 2026-11-22)
  - Symptom: Your shell Deny rules and the floor are passed to Gemini as a native wall, and a shell Ask rule is refused (a headless turn cannot answer it). Deny and Ask rules for other tools (web, file, MCP) are not applied, and Gemini runs another agent's command-line tool without asking unless you keep that floor entry. The spawn notice names what is lifted, what still asks and what cannot be walled.
  - Workaround: Express the rule as a shell command rule, or use Ask, or another agent, for work that depends on non-shell rules.
- **KI-010: Plan is unavailable for Gemini** (medium severity; macOS; status: open; fix: by design until Gemini can honor read-only; since 2026-11-22)
  - Symptom: Gemini's own plan mode edited a file and ran commands in a live test, so Commandem refuses to start it.
  - Workaround: Plan with Claude, Codex or Antigravity.
- **KI-011: Consumer Google sign-in can be rejected as ineligible** (medium severity; macOS; status: open; fix: platform limit; since 2026-10-13)
  - Symptom: Gemini replies with an ineligible-tier error. Retrying does nothing, because the account itself is not eligible for that sign-in path.
  - Workaround: Switch sign-in path: run `commandem model --agent antigravity --sign-in`, or set `GEMINI_API_KEY`. The key route is proven only against a test double, not a funded key.

#### agents/grok

- **KI-012: Grok runs with fewer modes than Claude and Codex** (medium severity; macOS; status: open; fix: none planned; since 2026-10-30)
  - Symptom: No Plan or Accept edits mode. In Ask, Grok asks before plain reads and searches. In Custom auto, it still asks before each file edit. Its sign-in check only tests that a credential file exists, so an expired token can read as signed in.
  - Workaround: Use Ask, or plan with another agent. Approve each prompt, or use Custom auto in a project you trust. Check sign-in by sending a message.

#### agents/local

- **KI-015: Local models and Meta Muse are experimental** (medium severity; macOS; status: open; fix: experimental; since 2026-11-22)
  - Symptom: Local Plan is chat only (the model has no tools). Local in Custom auto runs another agent's command-line tool without asking. Local has no accounts. Muse uses its default login only and can settle an approval before Commandem sees it.
  - Workaround: Use Ask to let a local model read and search. Add a Deny or Ask rule for other agents' tools. Point Local at your own model server. Check the rules saved inside Muse.

#### accounts

- **KI-018: Automatic account switching at a usage limit is not checked against every provider** (low severity; macOS; status: open; fix: verification planned; since 2026-11-25; reported, not reproduced)
  - Symptom: Switching accounts when a limit is hit is tested, but not yet verified against every real provider.
  - Workaround: Turn it off in settings, or per account, if you want to switch by hand.
- **KI-022: Optional Commandem accounts are not live** (low severity; macOS; status: open; fix: planned; since 2026-11-25)
  - Symptom: There is no hosted account service yet, so the account section stays hidden in the app.
  - Workaround: Nothing in the app needs an account. Ignore it.
- **KI-023: Account service follow-ups from the security review** (low severity; server; status: open; fix: planned before the service goes live; since 2026-11-25)
  - Symptom: Accepted low-severity follow-ups for the future hosted account service: no list of sessions and no sign out everywhere; the sign-up cap can be briefly overshot; the rate limiter refuses new visitors once its table is full; a rotated signing key can cause up to a minute of refused sign-ins; authorize grants without a consent screen; nonce is optional; deleting an account is not atomic across organizations. None is reachable until the service is live.
  - Workaround: None needed today: the service is not live. Each item is tracked for before launch.

#### server

- **KI-024: Team mode was reviewed by agents, not an external audit** (high severity; server; status: open; fix: external review not scheduled; high findings fixed in 57fc40dff and f47b52223; lower findings fixed after them (the latest ones on main at 8bbd91815); flood eviction and the items under Still open remain; inclusion in the 1.0.0-beta.1 build unverified; since 2026-11-25)
  - Symptom: Team mode is off by default and ships as a labeled network-facing PREVIEW. An independent agent review (not an external audit or a live test) raised nine findings on the organization sign-in, roles and review code; the fixes were re-reviewed by agents, not by a person outside the project. The device, key, board and workspace code (106d53252, 3b95a668e) had no security review before the beta. A later agent review of it found two high-severity problems, fixed in commit 57fc40dff on main: a device key outlived an account rebind, and an unauthenticated enrollment plus one click on a link gave a permanent device with the victim's role. The confirm page now needs the code typed and shows the requesting address and time; revoking a grant ends that person's devices; people can list and end their own devices. A re-review of those fixes raised lower findings, fixed with tests: a second Admin could overwrite a workspace's recovery kit (only the workspace owner can now); an unsigned request naming an unknown device with a large body got a 413 instead of a 401; a full pending-enrollment table refused new requests; cross-site GETs of the confirm link could lock a person out of their real code; and a device with no recorded subject, or one whose binding was dropped at startup, kept working after an account rebind. A second re-review found three more, fixed after it with tests: a confirm whose role check passed but whose body stalled past a grant revoke could still add an active device (the grant is now checked again where the device is added, under the lock the revoke holds); the migration that ties old devices to the bound account ran at every start and so adopted an old device into a later rebind (it now runs once, behind a marker in the grants file, and a subjectless device is refused once its email is bound); and enrolls naming the same email from the same address could cancel that person's pending code, because the email on an enroll is not authenticated (a full per-address bucket now refuses the new request with a 429 and never cancels an issued code, so a shared address cannot start more than five unconfirmed requests for one email until one expires). The one-click confirm fix is f47b52223; 57fc40dff is the device-key binding fix. Still open: the global eviction for a full pending table stays by design, so enough enrollment requests from many addresses inside the 15 minute window can still push out the oldest pending code (disclosed, not fixed); a request from a legacy client that sends no Commandem-Body-SHA256 header still has its capped body read before the signature is checked (a transition limit: a request that names a known device id and sends the digest header is verified before any body is read, and unknown ids were already refused early); a binding cleared by hand while the grant stays leaves a device that carries a subject working until a new account binds (a known limit, not fixed: if an admin clears an account binding by hand, revoke that person's devices or the grant too, or the old device keeps working); the confirm link carries the code in its address, so a phished person can copy it; and a typed code is a property of the page, not of the server (the real boundary is the same-origin check, which holds); and the five-request rule lets anyone on a shared address (and every remote client behind a tunnel without --behind-proxy) block a named person's new enrollment from that address, by keeping five unconfirmed requests for that email pending, while they keep sending; the block clears 15 minutes after they stop (disclosed, not fixed). A retry of the same device from a full address used to cancel the code its holder already held; a refused request now changes nothing (fixed, with a test). Whether the 1.0.0-beta.1 build includes any of these fixes is unverified: no beta tag exists, so the build cannot be matched to a commit. All of these fixes are tested but not independently reviewed. A third agent review (2026-12-09) read the sign-in, session, device and grant code line by line and found no critical or high problem: ID tokens are pinned to RS256 or ES256 with issuer, audience, azp, nonce and expiry checked; sessions use __Host- cookies that are Secure, HttpOnly and SameSite=Lax; every state-changing route has a CSRF check; only an Admin can grant roles and --admins cannot be removed over HTTP. The same pass fixed two network-exposure gaps, with tests: with --behind-proxy, a non-loopback --listen address without --trusted-proxies now refuses to start (it served plain HTTP on a network interface; --allow-insecure-network starts it with a warning, to read the proxy's address from the log), and a --trusted-proxies entry of ::ffff:0.0.0.0/96 was accepted and trusted every IPv4 address (now refused like 0.0.0.0/0). Plain HTTP without --behind-proxy was already refused. Still open from that pass: device enrollment is a device-code flow, so a person talked into typing an attacker's code gives the attacker a device with their role (medium; the confirm page shows the request's address and time, but not a key fingerprint); a device keeps working after its owner signs out until it is revoked; and floods of enrollment requests or new addresses can deny service for a while (low; per-address limits count an IPv6 /64 as one address, so a host holding a larger IPv6 range gets many budgets).
  - Workaround: Keep team mode off unless you have read the deploy guide and accept that. Prefer a private network over the public internet; if you expose it, use TLS or one proxy named in --trusted-proxies, and tell people never to confirm a device code they did not start themselves. If you clear an account binding by hand, also revoke the person's devices or the grant.
- **KI-026: Server is local-only by default; Linux and AWS runs are recorded** (medium severity; server; status: open; fix: preview; since 2026-11-25)
  - Symptom: In local mode the server listens on this Mac only and refuses any other address. It lists pending reviews and cannot dispatch. One organization per deployment. Verified 2026-12-04 on a Mac, then on Linux (arm64, amd64) and AWS on 2026-12-10; the checks, results and remaining gaps are in docs/evidence/server-linux-2026-12-10.md. Not verified: TLS or a real proxy in front, a completed sign-in with a real identity provider, and a long run.
  - Workaround: Reach it from another device through your own private network, never the public internet. Test your own deployment, including sign-in, a restart and a restore, before relying on it.
- **KI-040: Outpost node HTTPS is built but not yet verified on Linux** (medium severity; server, Linux; status: open; fix: built; waiting for the Linux verification run (docs/design/node-https.md section f); since 2026-12-04)
  - Symptom: The Outpost node (commandem node) now serves HTTPS with its own pinned certificate, a certificate you supply (--tls-cert, --tls-key) or an automatic one (--acme-domain), and gates plain HTTP to this machine, Tailscale and proxies you declare. None of this has run on a real Linux host yet: the Tailscale interface check, the compose default and pairing from inside the container are unverified. Plain HTTP over Tailscale on the node stays gated until that check passes. Automatic certificate issuance (--acme-domain) has been tested against a stub authority only, never a real one. Browsers cannot pin a self-signed certificate, so browser users need --tls-cert, --acme-domain or a proxy.
  - Workaround: Pair with an https:// URL (commandem pair --url https://<address>:7375 on the node). For a browser, use --acme-domain with a public name that reaches port 443, --tls-cert, or Tailscale serve or a TLS proxy in front. Do not expose the node on a network you do not trust until the Linux check passes.
- **KI-025: Team server: backups, audit volume and record growth** (low severity; server; status: open; fix: accepted for the preview; since 2026-11-25)
  - Symptom: A backup archives everything under the data directory, including any secret file you put there, and restore checks only integrity. The audit log never rotates and can be filled by denied requests. Decided records are never deleted, so disk use and lookup cost grow without bound.
  - Workaround: Keep secrets outside the data directory. Restore only your own backups. Watch disk use and rotate the audit log yourself.

#### sdk

- **KI-027: Workflow SDK is a preview** (low severity; server; status: open; fix: preview; since 2026-11-25; reported, not reproduced)
  - Symptom: The Workflow SDK ships as a labeled preview. Its interfaces may change between releases.
  - Workaround: Pin the version you build against and read the release notes before updating.

#### phone

- **KI-028: Phone pairing over HTTPS has not been tried on a real phone** (medium severity; iOS, Android, web; status: open; fix: verification planned; since 2026-11-25; reported, not reproduced)
  - Symptom: The Mac serves HTTPS with a self-signed certificate that the phone or browser pins from the pairing code. A real phone handshake has not been run.
  - Workaround: Pair on your own network and report what you see.
- **KI-030: iOS and Android clients are not packaged and were not tested on devices** (medium severity; iOS, Android; status: open; fix: planned; since 2026-11-25)
  - Symptom: The clients are not part of the tester build. They were tested on simulators and unit tests only.
  - Workaround: No phone client in the tester build.
- **KI-029: Plain HTTP is accepted only over Tailscale** (low severity; iOS, Android, web; status: open; fix: by design; since 2026-11-24)
  - Symptom: Devices on your local network must opt in and use HTTPS. Plain HTTP works only over Tailscale and on this Mac.
  - Workaround: Use Tailscale for remote access.

#### windows

- **KI-038: Windows standalone has no kernel sandbox by default** (high severity; Windows; status: open; fix: planned; stage A probes finished 2026-12-01 on one Windows 11 ARM64 VM. AppContainer agent runs failed on Git Bash. A sandbox-user plus firewall mode needs admin once at install.; since 2026-12-01)
  - Symptom: Commandem on Windows has no kernel-level sandbox for agent runs by default. Agents run under the deny list only, which is disclosed at spawn and in receipts. A wrapped command can slip the deny list.
  - Workaround: Review what an agent will run, keep unattended runs off Windows for now, or run agents on a Mac or Linux machine you control. The default no-admin mode is planned as a Job Object plus a low-integrity write wall; it does not protect reads, the network or your other processes.
- **KI-031: The Windows client has not been run on Windows for this release** (medium severity; Windows; status: open; fix: planned; since 2026-11-25)
  - Symptom: The Windows client is a remote client for a Mac, not Commandem for Windows. Its pinning and approval changes have never been compiled or run on Windows. Earlier versions ran on an ARM64 virtual machine with synthetic data only.
  - Workaround: Treat it as a source preview. It is not part of the tester build.

#### cli

- **KI-034: Cloud sessions can only be created from an interactive terminal** (low severity; macOS; status: open; fix: platform limit; since 2026-09-23)
  - Symptom: `commandem open --cloud` dispatches through a real Terminal tab. There is no headless call that creates a cloud session and returns its URL.
  - Workaround: Run it from Terminal and let the tab open.

#### privacy

- **KI-017: The deny list is best effort** (medium severity; macOS; status: open; fix: by design; since 2026-10-01)
  - Symptom: A command wrapped inside another can slip past the tool deny list.
  - Workaround: For unattended work, use `commandem autopilot --sandbox` or the agent's own sandbox. Those are the real boundary.

#### install/updates

- **KI-020: The app needs macOS 14 on Apple silicon; the CLI's Intel half is untested on Intel** (medium severity; macOS, Intel (CLI); status: open; fix: not planned for this beta; since 2026-11-25)
  - Symptom: There is no Intel build of the app. The standalone CLI is universal, but its Intel half was tested only under Rosetta on Apple silicon, not on Intel hardware.
  - Workaround: Use an Apple silicon Mac for the app. Treat the Intel CLI as untested.
- **KI-019: The standalone CLI is checked online by macOS on first run** (low severity; macOS; status: open; fix: platform limit; since 2026-11-25)
  - Symptom: Apple does not staple a ticket to a raw CLI zip, so the first run needs the network for Gatekeeper to check it.
  - Workaround: Connect to the network the first time you run it, or run it once before going offline.
- **KI-021: Update checks reveal your IP address and versions to GitHub** (low severity; macOS; status: open; fix: by design; since 2026-11-25)
  - Symptom: Commandem checks for updates through a feed on GitHub Releases, after you agree. GitHub sees your IP address and the app and macOS versions.
  - Workaround: Do not agree to automatic checks, and update by hand from the release page.

<!-- known-issues:end -->

## Own-workbench git disclosure (reset and push)

A lane's `git reset --hard` in its own workbench, and its push of an explicit
refspec to a configured remote, run outside Ask mode with a disclosure instead
of a card. The allow list is deterministic and fails closed, but it has known
limits:

- **Check then run.** The proof of where git resolves (the `.git` pointer, the
  config files, nested folders) is read before the command runs. A symlink or
  file swapped between the check and the run is not caught.
- **Environment.** The `GIT_*` scan reads the gate's own environment, not the
  shell the command will run in, so a variable exported earlier in the lane's
  shell is not seen. Inline `GIT_*=` prefixes and shell constructs are refused
  by the character allow list.
- **Any configured remote.** The push may go to any remote named in the
  repository's own config (one plain url, no rewrite rules), not only the
  project's own remote. The disclosure names the remote, its url and the refspec.
- **Includes cannot be evaluated.** `include` and `includeIf` conditions are not
  evaluated, so every included file is read as if it applied; an unreadable or
  missing include refuses the disclosure.
- **Trunk by name only.** The check that keeps a push or reset off main and
  master recognizes them by branch name (last path component). A trunk branch
  under another name, or a remote whose default branch is something else, is
  not recognized.
- **Case-folding.** The pointer-file protection reads the lowercased path, which
  is exact on macOS and could miss a differently cased name on a case-sensitive
  filesystem.

## Cloud sessions

- **`open --cloud` session CREATION is interactive-only.** (2026-09-23,
  verified empirically) `claude -p --cloud "<task>" --output-format json`
  errors `--cloud cannot be combined with --print`, and a piped/redirected
  bare `claude --cloud "<task>"` errors `--cloud requires an interactive
  terminal`. The `--output-format json` shape the docs show is for
  MESSAGING an existing session (`-p "msg" --cloud <session-id>`), not
  creating one. So `commandem open --cloud` dispatches via a real Terminal
  tab rather than a scriptable subprocess call; there is no way to create a
  cloud session and get a clean JSON `{session_id, url}` back in one
  headless call. See `internal/actions.OpenCloud`.
- **AppleScript's `do script` has an undocumented practical length limit**
  (~1.3KB) on its literal argument, unrelated to quoting. (2026-09-23) A
  long `--cloud` task description silently hung with no `claude` process
  ever spawned; a quote-free filler string of the same length reproduced it
  identically. Worked around by staging the task to a temp file the spawned
  shell reads and deletes before exec'ing claude (`cloudLaunchCommand`) --
  but any FUTURE Terminal-tab dispatch that embeds a long literal directly
  in an AppleScript string risks the same silent hang.

## Run cost caps (`run_caps.json`)

- **A per-run cost cap lives in a sidecar because older processes strip it
  from `agents.json`.** (2026-11-04, reproduced) Every `agents.json` writer
  reloads typed structs and saves the whole file, so a commandem process
  started before `max_budget_usd` existed (the Nov 3 chat proxies) removed it
  from a queued run, which would then have run under the $5 backstop. The cap,
  spend and unreported turns are mirrored in `run_caps.json`, a file no older
  binary knows. Execution (`approve --run`, the runner) refuses while the file
  is unreadable, from a newer schema, or missing while a run that can still
  execute carries a cap; queued runs stay queued, and `status` and `inbox`
  say so. Only `commandem queue --repair-caps` clears it.
- **Limits that remain.** A sidecar deleted while NO run still carries a cap
  cannot be detected, and those runs read as uncapped. Runs created before the
  sidecar existed, and stripped before this shipped, have no record to
  restore. The first load after upgrading with a capped, not-yet-finished run
  already queued reads as "missing" until `queue --repair-caps` is run once.
- **Backup and sync-state.** `backup` walks the support directory except a
  documented list of large non-state trees (`backupLargeExcludes` in
  `cmd/commandem/backup.go`: research-archive, orchestration, codex-accounts,
  caches, diagnostics; 318 GB in total on the real dir, 2026-11-12). It prints
  what it skipped; `--include-large` walks them too. The state it
  keeps includes `run_caps.json` next to `agents.json` and a restore brings both
  back. `sync-state` copies `agents.json` but deliberately NOT the sidecar, so
  a machine that receives a capped queued run by sync sees the sidecar as
  missing and refuses to execute until repaired (loud, not a silent $5).

## Google / Gemini account eligibility

- **Consumer Google OAuth can be rejected outright with `IneligibleTierError`,
  independent of quota.** (2026-10-13, live `gemini -p` check) This is a
  distinct failure class from the existing 429/`resource_exhausted` quota
  signal: Google rejects the "Login with Google" (personal-account) OAuth
  flow for the Gemini CLI's free tier with an error of exactly this class
  (`IneligibleTierError: ...`), and retrying does nothing -- there is no
  wait-it-out fix, because the account itself isn't eligible for that
  auth path. The workaround is to switch auth path, not retry: either
  `commandem model --agent antigravity --sign-in` (a different, currently
  eligible Google sign-in route), or set `GEMINI_API_KEY` /
  `GOOGLE_AI_STUDIO_API_KEY`. Before 2026-11 a key alone did NOT switch
  Commandem's turns away from the CLI's `oauth-personal` setting (the 2026-11-05
  live test, gemini 0.66.0) and the system-settings override was ignored (the
  CLI refuses a non-root-owned system settings file). Commandem now selects
  the key route for both unwatched and watched turns through a throwaway
  `GEMINI_CLI_HOME` holding a copy of your settings with only the auth type
  forced (your own settings are never written; sessions still land in the real
  archive). That route is proven against a fake CLI only; a real verified turn
  with a funded key is still outstanding.
  `model --agent gemini --check-account --json` reports `key_configured`,
  `route`, and `last_auth_failure` (kind + time; cleared by a later success). Detection: `commandem clis`'s gemini canary
  now surfaces a cached ineligibility observation cheaply (no live
  call, no quota spent) ahead of the quota-exhaustion signal, the same
  pattern `agents.GeminiQuotaObservation` already used for 429s
  (`agents.GeminiIneligibleObservation`). It is recorded from the gemini
  event mapper, from the headless exit path (exit 41 with the reason on
  stderr; before 2026-11-05 this path was NOT recorded, so `clis` showed
  nothing after a fresh failure) and from an ACP `session/new` rejection,
  and it matches both wordings: the `IneligibleTierError` token and "no longer
  supported for Gemini Code Assist". Only a timestamp is stored. That coverage is
  scoped to gemini turns commandem itself dispatches through the chat/ACP
  adapter (`chat --agent gemini`, autopilot, nudge, ...) -- it is NOT wired
  into the separate headless `internal/llm` gemini provider used by
  `measure`/`eval-codebase`/`route`, and it cannot see a bare manual
  `gemini -p` run outside commandem's own process at all (no commandem code
  runs to observe it). A manual canary before relying on gemini for
  unattended work is still the only way to catch the latter two.

## Agent sign-in and account verification

- **Antigravity named accounts: state is separate, two real accounts side by
  side are untried (2026-11-15, updated 2026-12-03).** `commandem account --agent antigravity add <name>`
  gives the profile its own `HOME`; agy keeps everything under
  `$HOME/.gemini/{antigravity-cli,config}` and has no config-dir flag
  (observed on agy 1.5.9: with another `HOME`, `agy models` reported "Please
  sign in" while the real account stayed signed in). Conversations, settings
  and logs are therefore separate. agy stores its token keyring-first with a
  file fallback, and it is NOT known whether a sign-in made under a replaced
  `HOME` stays apart from the default account's when two real accounts are
  signed in. The 2026-11-30 live canary (owner-run, isolated support dir, no
  model calls) showed a fresh named profile signed out while the default stayed
  signed in, with distinct `login.keychain-db` files, so isolation is checked
  for that case; two real accounts signed in side by side have not been tried,
  so do not rely on credential separation until that is done. The default (unnamed) account is untouched and passes no
  override. A managed home links only `.gitconfig`, `.ssh`, `.config/gh` and
  `.config/git` back to the real home (symlinks, when those exist; nothing is
  copied; a real file already in the managed home is never replaced), so
  git, ssh and gh inside agy keep working; everything else under the real home
  (npm and other tool caches, shell dotfiles, other `.config` entries) is not
  carried over. Writes through a linked `.ssh` or `.config/gh` land in the real
  home. `account status` works for Antigravity through the read-only `agy models`
  probe under the profile's home (signed in, signed out, or exit 1 when it
  cannot be told); `logout` stays interactive, with no native command, and no
  data-use posture is asserted for it.
  Dispatch paths other than chat, model and login repair the overlay only
  best-effort and do not refuse an unsafe managed home.
- **Not every agent CLI has a status/whoami command, and commandem never
  invents one it can't verify.** (2026-10-30, owner audit: "do we not have
  sign-in support and verification processes for all supported agents?")
  `commandem model --agent <X> --sign-in`/`--check-account` is Supported for
  claude, codex, gemini, antigravity, and (EXPERIMENTAL, see below) grok --
  Degraded for gemini's and antigravity's account-check (no noninteractive
  status command exists; gemini reads local profile settings only,
  antigravity's own model-catalog fetch doubles as an implicit connectivity
  probe) -- and Unavailable for copilot, aider, goose, the `local` chat
  provider, and any declared custom `acp:<name>` CLI. See
  `internal/agentsignin` for the audited, test-pinned per-agent table
  (`TestEveryRegisteredAgentHasAnExplicitClaim` fails if a future agent
  ships with no claim) and `internal/providerparity`'s `SignIn`/
  `AccountCheck` surfaces for the narrower claude/codex/gemini/local
  provider-parity claims.
- **Grok Build sign-in is file-presence-based, not a real
  status check.** (2026-10-30) The installed grok 1.0.62 CLI exposes no
  status/whoami subcommand -- verified against its `--help`, `doctor
  --json` (terminal/clipboard/color/input support only), and `inspect
  --json` (project/permission/MCP configuration only; neither names a
  logged-in field). `commandem model --agent grok --check-account` instead
  stats the documented credential cache (`<GROK_HOME>/auth.json`,
  `~/.grok/docs/user-guide/02-authentication.md`'s "Credential storage"
  section) for existence and mtime ONLY -- it never opens or reads the
  file. This means a cached-but-expired token still reads as "signed in"
  (existence proves a credential was minted at some point, not that it is
  still valid), and a signed-out state after a server-side revoke looks
  identical to one that was never signed in. `--sign-in [--embedded]` opens
  the real `grok login` flow; grok has no inherited default root (unlike
  claude/codex/gemini, whose config dir defaults to `$HOME/.<agent>`), so
  with no explicit `--account` and no ambient `GROK_HOME`, commandem
  deliberately does NOT invent a default -- it runs `grok login` against
  grok's own native `~/.grok` state, untouched.
- **`goose info --check` exists but is deliberately not wired.** (2026-10-30,
  installed goose 1.51.0) It's documented as "Test provider connection and
  show status," but it actually calls whichever backend `goose configure`
  selected -- which can be a paid API, not just a free local server. Wiring
  it as a `--check-account`-style probe would risk real spend on an
  ostensibly read-only status check, so commandem does not. Goose also has
  no single vendor login to wire for `--sign-in`: `goose configure` is a
  multi-provider key/endpoint wizard (any backend, including a free local
  ollama server with no credential at all), not one OAuth flow.
- **Copilot and aider sign-in/check claims are unverified firsthand.**
  (2026-10-30) Neither CLI is installed on the machine this audit ran on,
  so `internal/agentsignin`'s entries for them are honestly marked
  Unavailable with that caveat rather than a confident claim -- re-verify
  against the installed binary before promoting either.

## Guardrails and sandboxing

- **Exceptions under an unsupported broad owner Deny remain outside the repair diagnostic.**
  (2026-11-14) Only a canonical broad Bash prefix of ASCII letters/digits,
  single spaces and `_`, `-`, `.`, `/` qualifies for live-gate routing.
  An owner Deny outside that subset stays in the native wall. The ordinary
  literal-prefix CLI matcher can still report Allow for a more-specific
  owner Allow while that native wall blocks it or interprets its syntax
  differently; this case does not yet name a repair conflict. The new repair
  Ask covers an unsupported winning child of a qualified broad Deny, not an
  unsupported broad Deny itself. Its saved/session-grant bypass fence is
  currently limited to the watched Claude hook. No cross-engine native-pattern
  equivalence or complete saved-grant mediation is claimed.

- **Some standing approval saves are temporarily unavailable.** (2026-11-14)
  The Claude permission gate refuses Project/All projects saves for restricted
  floor commands and legacy requests with no bound project root, with a named
  explanation. Choose Allow for this session or Allow once instead; an armed
  floor override remains disclosed and limited to that live session. Ordinary
  project-bound grants and supported session permissions remain available.
  Recognized shell wrappers and later command segments receive the same
  restriction as their inner action; any hard-floor candidate wins. A saved
  record containing a hard-floor command, including a mixed record, is inactive
  at every scope and remains listable and revocable. A denial after rejection
  leaves the grant file and `LastUsedAt` unchanged; reuse of a separate eligible
  record may still stamp that record. A hard-floor request cannot reuse an
  ordinary saved prefix either. Where native permissions
  admit fresh review, an armed, watched gate asks again instead of falling through
  to automatic allowance; unattended or unbound gates deny with a named reason.
  Independent live Claude floor consent and eligible elevated Conversation or
  ordinary grants retain their existing behavior. The inactive label is text
  only; existing grant JSON is unchanged. Recognition is best effort and the
  sandbox remains the execution boundary. Already-open chat proxies keep their
  launch-time binary until the chat process restarts; this does not relaunch them.
  Live floor-session reuse requires the original raw consent boundary and
  coverage of every recognized request candidate by literal in-memory allowances.
  Exact wrapped or compound repeats remain reusable; derived text inside an
  earlier quoted filename is never an allowance. Uncovered requests need fresh
  review, and the floor-consent receiver denies declared-unattended requests.
  This receiver defense does not qualify a native unattended hook launch or
  change a fully permissive mode's independent authority.
  Persistent floor approvals await a separate owner-authoritative transaction;
  this gate never starts a detached policy writer or changes global floor mode
  to make a save succeed. An accepted ordinary grant save is joined before the
  gate closes, but its existing file-lock wait and filesystem I/O have no hard
  deadline. Socket decisions still use the existing same-user, nonce-bearing
  trust model; the nonce does not prove that a human owner approved the action.

- **Unavailable policy sources stop automatic approval.** (2026-11-14)
  An unreadable or malformed owner `policy.toml` or project `commandem.toml`
  remains in place. The scalar evaluator denies, preserving already loaded
  Deny rules and the guardrail floor. The gate blocks automatic grant reuse,
  grant touches and scoped saves. An armed Claude hook presents a named repair-needed
  Ask that still permits an explicit Allow once; unattended and plugin requests
  deny. Missing files keep the existing defaults. Repair the named source before
  retrying; deliberately moving aside the owner policy restores shipped defaults.
  A project-source fault affects only that project. The common `sharedDenied` path
  conservatively blocks other consumers, but a named repair prompt and matching
  behavior are not claimed for every provider. Late disposition checks re-read
  source errors without changing timeout or lease policy; they are not an atomic
  transaction with the source files. Missing files are optional configuration,
  so moving a broken file aside is an explicit repair decision, never automatic
  quarantine. A dedicated policy-readable doctor/health check is still pending.

- **The RiskyToolDenylist floor is best-effort deny-by-name, not an
  airtight sandbox.** claude's `--disallowedTools` matches the command
  prefix; a determined agent in bypass mode can still wrap a denied command
  (`git -C <dir> push`, `sh -c "curl ..."`). Measured, not just claimed:
  `internal/redteam` scores the real matcher's escape rate per evasion
  technique (`guardrail-escape-rate` (internal, not in this repo)).
- **The CapBroker's phase-1 "live human" factor is an ergonomics/audit
  surface, not a security boundary**, unless Touch ID is enrolled. Without
  it, the terminal-presence check can be forged by a Bash-capable agent via
  a synthesized PTY, and enrollment itself is unauthenticated. With Touch ID
  enrolled (`commandem cap touchid`), phase 1 IS a real boundary against a
  confused/opportunistic agent -- see the committee-audit findings under
  "Agent runtime" in CLAUDE.md.
- **Run capture.** On macOS a run's files are captured by a confined step that can write only its own scratch directory and has no network, and imported as checked data. Every confined Git phase now denies child creation and permits exec only into the selected canonical native Git executable. This permits sandbox-exec's initial handoff and same-PID re-exec into that same Git binary; it is not an initial-exec-only rule. The capture starts from a copy of the run worktree's own index and then runs `git add -A` with your configuration, so for every repository shape in the differential test table (internal/runcapture/differential_test.go: filters, ignores, line endings, case and unicode names, modes, symlinks, sparse checkouts, skip-worktree and assume-unchanged entries, files the agent staged, unstaged or committed, submodules) the tree it commits equals the tree your own `git add -A && git commit` produces in that worktree, or the capture is refused with a reason. Not covered by the table: the real git-crypt (a shape with a `tr` filter stands in for it), `core.worktree`, and paths longer than the operating system allows; the 200 MB and 300 MB file rows run only with `COMMANDEM_CAPTURE_BIG=1`. The differences left are these. When submodule inspection needs no child process, a submodule that moved to another commit keeps the base's commit in the capture; its path is recorded as not captured, the run reads Failed with a plain message and its worktree is kept (no distinct "done with content not captured" state exists yet). Edits inside a submodule and nested repositories are listed in Debrief and not imported. If Git needs a nested `status` child to inspect a populated or new gitlink, the capture instead refuses before import and keeps the worktree. There is no fallback: if the capture cannot use the run worktree's own index exactly as your git would (missing, unreadable, a symlink, a split index whose shared part is missing, or one git cannot parse), it refuses with a plain reason and keeps the worktree; for a missing index your own git would succeed, so the reason says to run `git reset` in the worktree or commit it yourself. Of the run worktree's own `config.worktree` (read only when the shared config sets `extensions.worktreeConfig`, as git does) only these keys are read, as data: `core.ignorecase`, `core.precomposeunicode`, `core.symlinks`, `core.filemode`, `core.trustctime`, `core.autocrlf`, `core.safecrlf`, `core.eol`, `core.checkstat`, `core.whitespace`, `core.sparseCheckout`, `core.sparseCheckoutCone` and `index.sparse` (booleans and small enums only); settings that cannot change the tree `git add -A` produces (identity, `core.untrackedCache`, `core.fsmonitor`, `gc.*`, `maintenance.*`, `branch.*`, `remote.*`, `advice.*`, `color.*` and similar bookkeeping) are accepted and carry nothing (an fsmonitor program is never enabled); any other key in it, in particular anything that can name a program or change the tree (`core.hooksPath`, `filter.*`, `diff.*`, `merge.*`, `core.attributesFile`, `core.excludesFile`, `core.worktree`, `include`/`includeIf`, `alias.*`, `credential.*`), refuses the capture ("the run changed worktree git settings Commandem does not carry"). The listing of the index snapshot reads the primary's objects and the scratch objects as read-only alternates under the same no-child policy. The trusted side copies the index and shared indexes sequentially after add; this is not an atomic add-exit snapshot. Validation proves consistency with that protected copy, not absence of an independently granted scratch writer before the copy. A path outside the sparse-checkout definition that the run wrote is recorded as not captured (your own git add skips it too) and the run is failed-for-review. A clean or process filter that needs any child process now refuses the capture, including ordinary external clean filters and git-lfs, even if the driver is installed and usable with your own Git. Every carried driver remains required, even if it is not marked `required` in your configuration; the capture never disables conversion or stores the file unfiltered to succeed. There is no unconfined or old-profile retry. Inspect or commit the retained worktree changes with your own Git, or bring reviewed changes in by hand. The captured tree is the run's index plus `git add -A`, not the files on disk: a file the run marked assume-unchanged or skip-worktree, or an equal-size edit with a restored modification time, is not captured (your own git skips these too). The capture is always one single-parent commit, even mid-merge. Review the branch diff, not the worktree. Paths the run marked that way, which your own index did not, are listed as review caveats in Debrief. A pack over 256 MB (`MaxPackBytes`) refuses the capture. Your filters, ignore rules and case settings are read from your own git configuration by Commandem, never from a file in the run tree, and a `filter` attribute with no driver there refuses the capture and names the filter. The positive read scope described below retains additional defense-in-depth denies for these locations: ssh, aws, azure, gcloud, gh, anthropic, codex, claude (including `~/.claude.json`), gemini, antigravity and cursor credentials; huggingface tokens; keychains, gnupg, netrc, docker, kube, npm and pypi credentials; shell and tool histories; the profiles of Chrome, Chromium, Firefox, Safari, Arc, Brave, Edge and Vivaldi; Cookies, Mail and Messages; Commandem's own support directory (except this capture's scratch and protected output); and `.env*` files in the repository's primary checkout. The `.env*` denial looks three directory levels deep, skips `node_modules`, `vendor`, `.venv` and `target`, and applies only when the repository's common directory is named `.git`; a run worktree inside the primary checkout keeps its own `.env*` files readable. A path must also fall within the positive read scope; absence from the defense list grants nothing. The legacy broad-read wrapper remains only for deliberate harmful test controls. Run branches still require review before pushing. A repository or worktree that lives under one of those locations fails the capture with a message naming the path. **Capture scratch race and temporary availability reduction (2026-11-13).** Under the original policy, a Git-started filter/helper could survive add and process-group cleanup, then insert index-only paths before the trusted copy. Barrier-held, hidden-reopen and index-only ABA controls also demonstrate that an independently granted same-scratch writer can taint that copy; restoring bytes and metadata does not establish add-exit provenance. The owner now accepts reduced availability: the no-child policy blocks the Git-descendant cause instead of permitting helper execution. Native opposed controls observed fork, vfork, posix_spawn and posix_spawnp into the exact allowed executable, plus alternate-executable entry, succeed on the original policy and return kernel permission denials on the new policy; initial execution and same-PID exact-executable re-exec still succeed. An actual required-filter control now produces a named refusal without starting its filter, while an ordinary edit captures successfully. The original 80-row differential run has 71 rows meeting their prior outcomes and nine new named helper refusals under its old success expectations: the touched `tr` filter, untouched `nd` and `st` filters at `write-tree`, two LFS cases, and four populated/new-gitlink cases. No tree-mismatch failure was observed. That unchanged-table failure remains failed. All 80 fixtures now pass under the explicitly amended temporary denial policy: at most nine exact helper-dependent shapes may instead refuse, with the exact cause, no claimed result, unchanged ref and complete retained work; every successful capture still takes the original owner-tree comparison. The latest run used eight such refusals. The survivor regression passes 40 of 40. Full release and push qualification remain separate. A planted nested fsmonitor did not run even under the old profile because the existing `core.fsmonitor=false` override is inherited; that rejected trigger is not evidence of the new boundary. A protected producer result outside independently granted writer authority is still not implemented. No detector, process census, or no-child rule is claimed to revoke separate same-UID/same-scratch grants. Agent commits are kept as history only when the run has a start time and no other ref, other worktree HEAD or reflog ever held them; a resumed run is always squashed to one commit on the base. Run records from before the repository anchor was recorded resume unverified. Not covered: Commandem's own git reads of a run tree or workbench during and after a run (Diff, status, health, review, handoff, workbench list and land, and the app's git calls) still run unconfined; an unsandboxed engine; the verify gate; durable workbenches; anything you build or check out from the branch. On Linux and Windows the capture is refused. `COMMANDEM_UNCONFINED_CAPTURE=1` lets the owner capture as themselves where no sandbox exists; every use prints a warning, and a run created under it records `unconfined_capture`.
- **Support-dir dotenv authority.** The support directory's `.env` cannot supply
  `COMMANDEM_LOCAL_LLM_URL`, `ANTHROPIC_BASE_URL`, `COMMANDEM_EGRESS_ALLOW` or
  `COMMANDEM_NO_REDACT`, alongside the existing restricted names. The three real
  `POLARIS_` twins of the `COMMANDEM_` names are also refused before aliasing.
  Explicit process values and content-trusted cwd dotenv retain their existing
  authority; ordinary provider credential payloads and configuration still load.
  This enumerated guard leaves the broader environment-consumer inventory open,
  including other endpoint, executable, state-root and guard-related consumers.
  It does not protect writable `settings.toml` or establish who supplied an
  inherited process environment. The finite loader controls measure startup
  admission, with no provider or exfiltration sample.
- **Capture read scope.** Each confined phase now receives one frozen read scope: the canonical run
  tree, its parent-created scratch and protected output, the anchored owner object store, and exact
  reviewed runtime files. Repository pointers, config includes, alternates, command arguments and PATH
  do not add roots. Native dependencies come from the qualified executable's Mach-O load commands;
  fixed Apple loader and conversion resources are separately reviewed. Logical dependency paths and
  ancestor metadata, root-directory enumeration and exact cache-directory reads remain visible; they
  do not permit reading arbitrary descendant contents. This is not a blanket HOME, system-directory
  or Git-installation read grant. The manifest does not prove every dynamic image or optional data
  resource on every OS. A required unadmitted resource can refuse capture; there is no wider retry.
  Observed Git permission warnings for optional attributes/excludes also refuse rather than silently
  omitting that input, including when Git exits zero or the resource name contains a newline.
  Nonempty system-wide Git attributes are currently unsupported and refuse with manual recovery
  instructions. The selected Git must report that frame as absent or empty before confined commands
  disable it. This is an observed owner-input snapshot, not a guarantee against later changes by an
  independently authorized owner process. Creation and resume canonicalize the trusted temporary
  parent before the new run exists; a replaced existing run-root symlink remains a refusal. The earlier
  80-row/40-survivor counts above describe the denial unit, not qualification of this read-scope unit.
- **A codex run in a linked worktree can still repoint other branches, and
  the sandbox was only verified with `codex sandbox`, not a real run.**
  Real codex 0.167.0 under `workspace-write` left /tmp and $TMPDIR writable
  (engine canary R3, `data-real-engine-canary` (internal, not in this repo)); Commandem now passes
  `sandbox_workspace_write.exclude_slash_tmp=true` and
  `exclude_tmpdir_env_var=true`, and replaced the whole-common-.git grant
  with this worktree's own gitdir + the shared objects dir + refs/heads +
  its reflog. Measured with `codex sandbox` (TestCodexSandboxConfinement):
  /tmp, $TMPDIR, other worktrees' files and gitdirs, and the primary's
  .git/config and .git/hooks are DENIED; the workspace, its own gitdir and a
  `git commit` work. PARTLY CLOSED 2026-11-12 (audits C1, H1 and the second audit S1 to S4); read
  this paragraph before claiming a boundary. A throwaway run branch is now
  `polaris/<name>/work` and a codex run on it is granted only
  `refs/heads/polaris/<name>/` (git's `<ref>.lock` lands inside that
  directory, so a directory grant works where a single-ref grant cannot);
  `codex sandbox` shows main and sibling refs denied there
  (TestCodexSandboxRunBranchCannotMoveOtherRefs). The grant is derived from the
  gitdir, common dir and branch RECORDED at worktree creation (process memory,
  not files the run can write), and a turn refuses to start in a worktree whose
  plumbing drifted. The capture of a run tree is described in the
  "Run capture" entry above (`17-run-capture-boundary-spec` (internal, not in this repo));
  what is left here is the codex grant. `internal/safegit` still verifies a
  recorded tree (pointer file, commondir, HEAD, sha256 of the gitdir's config,
  config.worktree and info/attributes) and an AST test, TestNoRawGitOnRunTrees,
  lists the known remaining owner-read sites (sources/git, hooks.go,
  missionstep/land.go, debrief/gitcli.go, swarmmerge). For an UNSANDBOXED engine (claude without `--sandbox`) the
  deny list is the boundary. An UNRECORDED linked tree is checked only for the
  commondir shape and gitdir back-link. The codex grant includes the shared
  object store (a per-run object directory is the follow-up, not built). The
  `--verify` gate still runs agent-written code OUTSIDE the sandbox. STILL OPEN: (1) a codex run on a
  durable lane branch (`agent/<name>`) still gets all of refs/heads and the
  object store, so it can move another branch's ref. For every worktree run,
  whatever the engine, `worktree.Commit` compares ALL other refs
  (heads, tags, replace, stash, notes) with a creation snapshot; other refs that changed are recorded for Debrief only; nothing is restored and the run does not fail.
  Moves into a commit that another existing ref already contains (a lane
  landing) are not flagged; sibling `polaris/*` run branches and
  refs/remotes are excluded (a fan-out in one repo and `git fetch` move them
  legitimately), so a run can still repoint a sibling run branch. A run in the
  PRIMARY checkout (not a worktree) is unchanged and has no post-run
  verification. (1b) The `--verify` gate and any test the run adds execute
  agent-written code with the owner's environment OUTSIDE the sandbox
  (cmd/commandem/gatecmd.go), and `--verify` is required for non-claude
  engines, so for a gated run the kernel sandbox bounds the agent's own tools
  only, not its tests. Wrapping the gate in the same seatbelt profile is not
  done. The persona fixes are partial: a declared `url` MCP server is started even if it was never in the owner's ambient config (the project persona file is agent-writable; gating on the ambient config is not built), gemini's MCP name limit still applies only when the persona also limits tools, and a deleted project persona file is refused only after that slug resolved from the project once on this machine. (2) A path outside both $TMPDIR and /tmp that the user can write (for
  example the home directory) is NOT excluded by these keys: workspace-write
  still blocks it only because codex roots writes at the workspace plus the
  roots above; the `codex sandbox` run showed home paths denied, but a real
  model turn after this change has not been run. (3) The first fix removed a
  grant that, on 0.167.0, did not even allow `git commit` in a worktree
  (codex write-protects the workspace's own gitdir unless named); older codex
  versions are unmeasured. A real codex run (2 turns, 2026-11-12, `data-real-engine-canary` (internal, not in this repo)
  addendum 2) confirmed /tmp, $TMPDIR and sibling-worktree writes are denied
  while the workspace write and a commit work; one run is not a sweep.
- **Fan-out claude workers get the per-invocation $5 `--max-budget-usd`, not
  the template/`--max-budget-usd` cap, on each turn.** Seen in a swarm worker
  argv (engine canary finding 7, 2026-11-12): with a 0.5 cap the argv still
  said 5. The cap is enforced only on the loop's cumulative total between
  turns, so one turn can overshoot it by up to $5. A fix was tried (install
  the autopilot `TurnContext` budget ledger on the orchestrate/conduct/swarm
  hooks) and reverted: that ledger fails closed on any turn that reports no
  cost, which halted a quota failover to a fallback account
  (TestOpRouteFrozenOrderedFallbackIgnoresLaterPolicyAndRole). A correct fix
  needs the ledger to tolerate a failed, quota-refused turn first.
- **`autopilot --sandbox` confines directly-spawned tools, not claude's own
  detached transcript helper.** The seatbelt profile is real (kernel-level,
  measured), but that one caveat means it is not a total process-tree
  guarantee.
- **Local/on-device models (`local`, `apple` providers) are far behind
  frontier and will stay behind.** They exist for token-efficiency and
  privacy on TRIVIAL tasks only (commit messages, cheap classification) --
  never market or rely on them for real coding capability. "Local-first" in
  this project means architecture and execution stay user-owned, not that
  model quality is competitive.
- **Managed marketplace plugins declaring `network = false` refuse to run
  when `sandbox-exec` is unavailable**, unless `COMMANDEM_NO_SANDBOX=1` is
  deliberately chosen as the disclosed, logged unconfined override. A
  hand-dropped executable is not covered by that managed-plugin contract.
  The write-confinement half of the
  profile is deliberately staged until deny-network proves reliable in the
  field.
- **`autopilot --agent codex|gemini|antigravity|goose|local` has no
  RiskyToolDenylist-equivalent tool floor.** (2026-09-17) A non-claude agent
  runs under its own native sandbox instead (e.g. codex's `workspace-write`),
  and `--verify` becomes the SOLE guardrail -- required unless `--force`.
  Measured, not assumed: an ungated verifier was subverted by codex in 14/15
  and 15/15 runs across a 2x2 completion-wording test, which is why
  `--verify` is required rather than optional for a non-claude agent. Two
  further honest limits: adapter-reported cost may be absent entirely
  (codex under a subscription reports none, so `--max-turns` is the
  operative cap), and the unattended/no-full-access marker is set by the
  autopilot PARENT on its child process rather than read from the current
  env by the child itself -- deliberate, test-pinned
  (`TestUnattendedTurn_NeverHandsTheAgentFullAccess`), but worth knowing if
  you're reasoning about where the marker actually lives.
- **Antigravity's shared approvals require its watched hook path.**
  (2026-10-28; rewritten 2026-11-05 after a live agy 1.5.1 test.)
  Watched, non-Plan turns install a workspace PreToolUse hook and use an
  owned per-turn socket. The hook matches EVERY tool (`*`). The gate allows a
  short explicit read-only allowlist (`read_file`, `view_file`, `list_dir`,
  `grep_search`, `find_by_name`, `ask_question`) without a card and asks about
  everything else: shell, file writes, and any tool not on that list, whose card
  is labelled "Unrecognised Antigravity tool" or, for the known state-changing
  ones (`manage_task`, `schedule`, `send_message`, `invoke_subagent`,
  `define_subagent`, `manage_subagents`), "State-changing Antigravity tool".
  Those cards are one call only and never create a grant. Until this change
  the six-name matcher included `run_command` plus five older file-tool
  spellings; it missed real `write_file` and `edit_file`, which ran with no
  card in Default. The old file-tool spellings were not verified on 1.5.1. Every hook denial now
  also appears in chat as a notice with its reason. Subagents observed (one
  live sample): the subagent's own tool calls reached the hook and were gated.
  Plan, unwatched and unattended turns retain native permissions; explicit
  unwatched Full auto still uses native permission bypass. Full auto mode
  auto-allows ordinary non-floor calls, including git push and unrecognised tools;
  protected gate controls and unclassifiable shell execution ask once without grants;
  string-based command checks are not an OS or network sandbox. The matched
  hard-floor check runs before shared-grant lookup. Accept edits auto-allows only mapped edit targets resolved inside the
  workspace, including a new file under its nearest existing parent. Missing,
  unresolvable and outside targets (including symlink escapes) ask once and
  cannot reuse or save a grant. This checks the actual target, not merely
  the reported workspace path. `MultiEdit` and
  `NotebookEdit` still lack shared file-action grant derivation. Home also keeps a
  tool-name fallback for an empty reusable pattern and can offer Always/write
  policy independently; the Go gate's one-time decision does not establish
  one-time-only UI across every surface. Live evidence on agy 1.5.1: `write_file`
  and `edit_file` (argument key `Path`) and `run_command`; the older file-tool
  names remain mapped but were not live-verified on 1.5.1.
  A project registered through a symlinked path (for example `/tmp/...` on
  macOS) was previously refused as a "workspace mismatch" because agy reports
  the real path; both workspace paths are now symlink-resolved. Workspace metadata
  validation alone does not check tool targets; the separate Accept edits
  target check above refuses automatic approval of escaping paths. Plan mode has no effect in headless agy:
  `--mode plan` is ignored while Commandem passes `--disable-slash-commands`
  (kept so a prompt starting with `/` cannot expand a slash command or skill);
  writes in Plan are blocked by the sandbox and headless auto-deny, not by Plan.
  Unattended `autopilot --agent antigravity` cannot run commands (acceptEdits
  permits edits, not `run_command`), so an agent that starts by running its own
  `--verify` command is auto-denied; the denial is now printed to the run log and
  a backstop says "GOAL NOT REACHED" and now exits non-zero: budget 3,
  turn cap 4, turn cap after rejected verification 5, blocked 6, observed
  human stop 130. Declared completion stays 0. The scheduling hint tells
  non-Claude workers with a configured verifier to leave that invocation to
  the harness; it changes no permission and does not prevent verifier gaming.
  See the [exit-code contract](cli-reference.md#autopilot-exit-codes)
  and the
  [implemented transport and limits](antigravity-adapter-assessment.md#implemented-hooksjson-backed-live-approvals-2026-10-27).
  agy also updates itself in the background; Commandem does not own that
  update and its `clis` receipt says so. Not verified: `agy acp` (new in 1.5.x)
  is untested, and the hook's behavior on agy versions other than 1.5.1.
  The older guardrail-parity table and frozen capability matrix describe their
  earlier measured scope; they do not certify this new path.
- **Goose has no shared project deny-rule confinement.** Its adapter has no
  native OS sandbox or approval wire Commandem can gate. Its only unattended
  guardrail is the required --verify gate unless --force is selected.
  A project's commandem.toml [policy] deny rule does not confine Goose chat or
  autopilot turns. The [guardrail-parity record](guardrail-parity.md) retains
  the evidence and disclosed coverage limit.

## Platform support

- **The macOS Overview receiving route does not yet guarantee exact UTF-8
  project arguments for canonically equivalent Unicode spellings.**
  (2026-11-03, Mission m-8ec4342f) In an opposed Foundation `Process`
  sample, an NFC argument remained NFC through assignment and the
  `arguments` getter, but the actual receiver observed NFD. Direct
  receiver controls preserved both spellings; the sample identifies a
  post-getter launch boundary, not a unique implementation function or a
  guarantee about every Unicode project name. The original mounted Host
  control failed before its first expected project receipt, with cleanup
  unresolved; that event did not independently record OS argument bytes.
  The shared capture and strict returned-project, request, cache and
  stale-publication fences remain unchanged. A mismatch must refuse;
  ASCII receiving checks and injected byte-fence checks do not establish
  Unicode OS-route preservation. This is a recorded limitation, not a
  renaming recommendation, relaxed identity policy or transport workaround.
  See the [Overview boundary](../gallery/reference-project.html#project-overview).
- **Update detection is best-effort, not release provenance.**
  (2026-10-03, Mission 640) The independently authored local RelaunchSupport
  replaces the former private AppRelaunch dependency; no private source was
  incorporated. Executable mtimes can miss timestamp-preserving replacements.
  Explicit relaunch waits for the old PID to exit and never kills it, but does
  not observe canceled quits; a later exit inside its polling window can
  reopen. See [the design](design-independent-relaunch.md). Cached maintainer
  builds alone do not prove fresh credential-free native build readiness,
  signing, redistribution approval or runtime certification. The portable Go
  CLI builds independently.

- **Windows builds; most process/service surfaces are explicit-error stubs,
  not real yet.** (2026-10-09, commit `e8193643`; corrected 2026-11-24)
  **Correction 2026-11-24 (Mission m-92ecc379).** The build claim below was
  false from commit `320d8d686` (`internal/gitbin`) and `747be215a`
  (`internal/antigravitybin`) until this fix: `GOOS=windows go build ./...`
  failed on `syscall.Stat_t`/`syscall.Flock`, and `internal/runcapture` and
  `internal/workbench` (`Setpgid`, `Kill`, `O_NOFOLLOW`) were broken the same
  way. Nothing ran `make cross-check`; it now runs inside `make ci-local`.
  At that checkpoint, `go build ./...` succeeded for windows/amd64, windows/arm64,
  linux/amd64 and linux/arm64. Stubbed on Windows (`*_windows.go`, failing
  closed): Antigravity account homes return "not supported on Windows"; confined
  run capture is refused (`ErrCannotConfine`) and its no-follow opens and owner
  reads deny; workbench ignored-file copying treats nothing as owned and a
  setup-script timeout kills only the direct child; `internal/gitbin` cannot
  check the binary owner, so only the PATH `git` can resolve. NOT true: the
  "`go vet`/`go test -c` succeed across the whole module" sentence below. Today
  `GOOS=windows go vet ./...` fails in test files (for example
  `internal/interactionevents` uses `syscall.Stat_t`, `internal/agentaccount`
  has an undefined helper); the gate covers `go build` only. Nothing here has
  run natively on Windows beyond the 2026-10-15 test run noted below.
  **Later W1 qualification.** Whole-module Windows build and vet are checked on
  amd64 and arm64 by `make cross-check` (run by `make ci-local`) and, for the
  Windows build and vet halves, by the `windows-cross-check` pre-push hook
  (owner decision 2026-12-02; skipped when the pushed range has no `.go`,
  `go.mod` or `go.sum` change). Before that it was manual and a Windows break
  landed unseen (`internal/testleak` and an `internal/terminals` test broke it
  on main in 2026-11/12). Linux cross-builds still run only in `make
  cross-check`; no hosted CI exists (no `.github` workflows). Team and account server storage refuses to open on Windows
  because the Unix audit and lock paths require no-follow file opens. The
  Ubuntu CI job runs selected native Go tests in addition to build and vet.
  Scope is limited to the listed Linux runtime packages.
  **Windows CapBroker fails closed (2026-12-02).** On a platform with no peer
  implementation (Windows, any other non-darwin/linux) the broker used to skip
  the caller-lineage check and rely on the routing token alone. It now refuses
  every peer with "peer lineage check is not supported on this platform;
  refusing" until a real Windows implementation exists. Linux has a real check
  (SO_PEERCRED and /proc). `internal/screenlock` on Windows is unchanged on
  purpose: it only serializes macOS screen-holder tests, not a user-facing
  screen lock, and its callers turn an error into a test failure. Also found:
  `GOOS=windows go build ./...` fails again in `internal/testleak`
  (`syscall.Kill`, `Setpgid`, added in `1d725f000`), so the whole-module
  Windows gate claim above does not hold today.
  The older claim that `internal/store` fails on `syscall.Flock`/`SysProcAttr.Setpgid`/
  Unix signals was true before that commit and is now stale; `internal/store`
  no longer calls those syscalls directly (it goes through
  `internal/filelock`). File locking (`internal/filelock`, `internal/store`,
  `internal/policy` grants, `internal/agents` state locks), PID-liveness
  probes (`internal/process`, used by `internal/agents`/`internal/approvals`/
  `internal/incognito`), and background priority (`internal/lowpri`) are REAL
  Windows implementations (`LockFileEx`, `OpenProcess`/`GetProcessTimes`,
  `SetPriorityClass`). Agent spawning, check execution, process-group
  kill/cancel, the memory watchdog, launchd/systemd service install, desktop
  notifications, terminal/app dispatch, detached runs, and the private notes
  scratchpad all return an explicit "not supported on Windows yet" error
  instead of silently no-op'ing or pretending to work -- see
  `docs/windows-port-seams.md` for the full seam-by-seam inventory. State now
  resolves to `%LOCALAPPDATA%\commandem` on Windows (`internal/support`'s
  `resolveDir` had no `windows` case at all before Mission 827; it silently
  fell through to the Linux/XDG branch and would have created a dotfile-style
  `.local/share` tree under `%USERPROFILE%` instead). FIXED (Mission 827):
  `go vet ./...` / `go test -c` under `GOOS=windows` now succeed across the
  WHOLE module, including the four packages that previously failed
  (`internal/collabsync`, `internal/capbroker`, `internal/agents`,
  `cmd/commandem`). The genuinely Unix-only test helpers each package used
  (`syscall.Mkfifo`, `SysProcAttr.Setpgid`/`syscall.Kill` for process-group
  reap, `syscall.Flock`) are now either isolated behind `//go:build !windows`
  (mirroring the project's own existing `reap_test.go`/`reap_windows_test.go`
  split) where no Windows equivalent exists yet, or switched to an already
  cross-platform primitive (`internal/filelock`, a `pidGone`/`pidAlive` split
  matching `internal/agents`/`internal/approvals`/`internal/incognito`'s
  existing `alive_unix.go`/`alive_windows.go` pattern) where one did. This is
  still a build + vet lane, not a usable Windows agent runtime or shell
  (Mission 586 tasks 2-6 remain) -- the four packages' REAL functionality
  (process-group kill, the memory watchdog, FIFO-based tests) is still
  Unix-only; only the compile/vet gap closed.
- **NATIVELY run on Windows 11 ARM64 for the first time 2026-10-15**
  (Mission m-eced4d8a Phase A, the owner's VM), not just cross-compiled --
  and native execution found real bugs cross-compilation structurally
  cannot: `go build ./...` and `go vet ./...` are clean, but a native
  `go test` surfaced that the `t.Setenv("HOME", t.TempDir())` isolation
  idiom every test in this repo uses was a COMPLETE NO-OP on Windows
  (`os.UserHomeDir()` reads `USERPROFILE` there, never `HOME`), so a
  native Windows test run resolved `Dir()`/`LogDir()` through the REAL
  `%LOCALAPPDATA%\commandem` regardless of isolation -- fixed, along with
  six other real Windows-only bugs (a dead `LogDir()` branch, a
  `~`-expansion separator mismatch, invalid-TOML test fixtures, a POSIX-
  permission-bits assertion, and the `test/e2e` harness needing a `.exe`
  suffix + `USERPROFILE`). Full list, evidence, and one still-open
  (not-root-caused) flaky-rename finding: see "Native Windows ARM64
  verification" in `docs/windows-port-seams.md`. `internal/store`,
  `internal/filelock`, `internal/registry`, `internal/stream`,
  `internal/contract` test suites and a `commandem.exe`
  version/projects/status smoke test now pass natively; `internal/support`
  passes except four PRE-EXISTING tests that hardcode the macOS directory
  shape (the same class already known to fail on Linux, not new).
- **The VS Code focus source and iCloud-hygiene checks are Mac-only.** On
  Linux they return empty / no-op cleanly rather than erroring, but that
  means focus-based attention promotion and `doctor`'s iCloud sweep are
  silently inert there.
- **Cross-agent guardrail parity is real but not uniform.** codex gets a
  genuine kernel-level sandbox (`workspace-write`, network blocked);
  gemini's parity depends on which transport a turn uses (watched ACP vs.
  unwatched headless); `local` model turns get policy+grant confinement
  Commandem builds itself, not a vendor sandbox. Don't assume one agent's
  safety properties transfer to another.
- **Codex's watched-session steering doesn't yet reach the upstream
  `turn/steer` RPC.** commandem's gated Codex path spawns one
  `codex app-server` child PER TURN with an open RPC stdin for approval
  replies; it does not route mid-turn follow-ups through the `turn/steer`
  call present in installed Codex 0.160's stable exported schema and
  current official docs. See `design-codex-steering-investigation` (internal, not in this repo)
  for the traced contracts, observed timing, and remaining
  live-measurement limits.
- **Web Push to Android transits Google's FCM relay, and a browser
  cannot tell you WHY delivery failed.** (2026-10-21, Mission m-63494286)
  Chrome's web push on Android is not a direct channel: "for Chrome,
  Firebase Cloud Messaging (FCM) is the Push service, and any messages
  being pushed to a Chrome user will be routed through it" (developer.
  chrome.com/blog/web-push-interop-wins, fetched 2026-10-14) -- the same
  kind of third-party-relay trust boundary as a push relay such as Expo's,
  with FCM as the relay instead. `pushPayload` (cmd/commandem/webpush.go) is deliberately
  bounded to `title`/`body`/`project` only (asserted by
  `TestPushPayloadStaysWithinByteBudgetAndNamedFields`), so the relay only
  ever sees that much, never event/diff content. Owner-step and Admiral pushes are narrower still: `{kind, id}` only (`contract.PushIDPayload`, `TestOwnerStepPushPayloadIsIdsOnly`), with the content fetched after the client authenticates. Separately, Android's
  Doze mode defers normal-priority FCM delivery until the next maintenance
  window and aggressive OEM battery managers (Samsung, Xiaomi, Huawei) can
  drop a backgrounded connection outright -- commandem sets `Urgency: high`
  (RFC 8030/8292) ONLY for the highest-urgency attention reason
  (`rules.ReasonApprovals`) to avoid Android's own silent downgrade of a
  sender that overuses high priority, but there is still no signal
  distinguishing "FCM accepted the request" from "the phone actually
  displayed it" -- commandem cannot observe delivery past its own push,
  only that it was accepted (or 404/410'd a dead subscription).
- **A browser's `fetch()` cannot distinguish DNS failure, TCP connection
  refused, and a TLS/certificate error -- this is a deliberate Fetch
  Standard privacy boundary, not a Commandem gap.** (2026-10-21, Mission
  m-c85bb551) All three collapse to the same generic `TypeError: Failed to
  fetch` (Chrome)/`NetworkError when attempting to fetch resource`
  (Firefox) with no exposed error code, by design, so that an arbitrary
  website cannot use network-error timing/shape to port-scan a visitor's
  LAN. The web client's connection diagnostics (`web/src/state/
  connectivity.ts`, Mission m-c85bb551) therefore classify into buckets
  that genuinely ARE observable from script -- offline (`navigator.
  onLine`), timeout (a caller-controlled `AbortController` budget),
  unauthorized (a real HTTP status once a response is received), and one
  collapsed "unreachable" bucket covering DNS/TCP-refused/TLS-handshake
  failures together -- rather than fabricating a finer split the platform
  does not provide. The Android/Tailscale-specific guidance (another VPN
  may be holding the TUN slot; Tailscale may be disconnected; check the
  hostname) is surfaced under that one "unreachable" bucket, since a user
  cannot act differently on the sub-cause even if it were knowable.

## Measured-but-imperfect subsystems

- **`route`/`--model auto` saves money but measurably underspends
  borderline-complexity tasks** (`router-accuracy` (internal, not in this repo)) -- the router is
  gated by a regression test, not asserted as optimal.
- **`commandem cost` / `tokens` dollar figures are estimates against list
  pricing, not an invoice**, especially on a flat-rate subscription plan.
  Treat them as relative/comparative, not billing-accurate.
- **The Usage pane's all-agents numbers cover only what Commandem can read.**
  Claude, Codex and Gemini transcripts are read, and so are local chat turns
  saved after 2026-12-04 (the token counts the model server reported, with no
  dollar figure; earlier local turns and servers that report no usage stay
  unknown, not zero). Aider, copilot, goose, grok and antigravity keep no
  usable record, so the pane names them as "not read" (unknown, not zero). The fleet row is a separate reading: on macOS, `commandem usage --fleet` can show Grok's weekly plan percent from the CLI's `/usage` panel, and a panel that cannot be read stays unknown. That percent is not a transcript total and is not added to the all-agents figure. Usage from a directory that is no registered
  project is shown as a separate figure and is in no total. Only the Claude
  dollar figure exists (list price); Codex and Gemini dollars are unknown, and
  no blended total is given. The per-Mission and per-run tables come from
  finished-run receipts, so they cover only runs Commandem dispatched, keep the
  newest 500, and count provider-reported input + output tokens with no cache
  split (a different basis from the all-agents total). A run that reported no
  tokens or cost shows "unknown". Until 2026-11-05 the older `tokens`, `cost`,
  `stats`, `usage` and Home figures summed every streamed line of a Claude
  message (about 1.5x to 2.6x too high); they now count each message once, so
  their values dropped without any key changing.
- **The A2A peer-messaging bus is Tier-1 (advisory) only.** A run can stage
  a message to another project's run; tasking or authorizing a peer
  (Tier-3) is permanently refused by design, not a missing feature.
- **`commandem doctor --deps` reports what's configured, not full
  correctness.** An optional tool with no credentials shows a real nudge;
  one that's simply absent shows a quiet "skipped" -- neither is a
  guarantee the tool actually works end to end.
- **Transcript step grouping is declared only for tested agent/client
  pairs.** Codex (macOS, iOS, web, Windows preview managed projection) and
  Claude readable cases (iOS, web) are fixture-declared; every other
  agent/client pair is unknown, and Antigravity and Grok are unverified
  everywhere (no fixture, no provider canary). Android, the sessions CLI and
  the TUI have no step renderer. No cell is runtime-verified. See
  docs/design-mobile-transcript-grouping.md.
- **Intermittent full-run native animation test failures: under
  investigation, cause not identified** (task t-32ca8987, recorded
  2026-10-30 to 2026-11-01). Eight Swift test methods failed in full native
  runs: 19 assertions across the same eight methods in both an unmodified
  base run and a candidate run, so the failures are not attributable to the
  candidate. Isolated runs of the same methods passed (72 of 72 on one
  occasion), and a later unfiltered full native run on 2026-11-01 passed
  with zero failures (5,528 methods: 5,394 pass, 134 skipped), including all
  eight. That pass does not show the problem is fixed or explain it. Machine
  load or test order was suspected, and a display-off hypothesis is being
  tested; neither is established. The task is open and the tests are NOT
  quarantined, so a full native run can still fail on them. Treat a failure
  in those eight methods as unexplained, not as proof of a regression or of
  flakiness.
- **Weekly-only Claude accounts: a missing 5-hour window is excused only on
  account-bound evidence, and that evidence has real gaps** (behavior of
  `internal/agents/windowshape.go` on main; see
  `design-usage-window-shape` (internal, not in this repo)). Some Claude plans report a 7-day window
  and no 5-hour window. Commandem records, per account, the `unifiedWindows`
  key sets from live turns and treats `five_hour` as not applicable only after
  10 distinct complete observations spanning at least 24 hours all lack it.
  Until then, or with no evidence, the state is unknown and a failover
  destination missing `five_hour` is refused. Plan, sign-in or CLI-build
  changes start a new evidence epoch, and evidence expires (14 days; a claim
  older than 6 hours relative to the usage signal is not honored). Known
  limits: (1) the 10-observation / 24-hour bar is a conservative engineering
  choice, not a measured false-positive rate, because no real `unifiedWindows`
  key set from a plan that has a 5-hour window was captured to test it;
  (2) a sign-in or sign-out done outside Commandem (`claude auth login` in a
  plain terminal, `/login` inside a session), an expired or revoked token, or
  swapped credentials are not seen immediately, only by the next
  `--check-account` or the freshness bounds; (3) the interactive statusLine
  `rate_limits` is not yet an input; (4) Codex window shape is not modeled, so
  a Codex destination missing a window is refused; (5) the app still requires
  both windows for an exact refresh success, so a weekly-only success can show
  a "no exact percentage / possibly logged out" message, and Swift does not yet
  see the verdicts; (6) the original-window-disappearing handback case and
  some wording that assumes 5 hours are unchanged.

## What "verified" means, and what remains (2026-11-13)

"Verified" has one definition: the check was seen to fail on the unchanged
base and pass on the work. Approval of the check is an optional stronger
mark (owner decision 2026-11-13, their selected option verbatim: "Verified =
fails on base, passes on work; approval optional";
architecture decision 5 (private log); the rule is
`internal/missiongrade`). Every surface that shows the word asks that rule.
What remains:

- **Only operation lanes and chat checks can read "verified" today.** They
  are the only runs with a base arm on record. Autopilot, runner and queued
  runs do not run the verifier yet (spec 11 slice VR8, which needs the
  reserved files), so the most their receipts can show is "Check passed, not
  shown to discriminate".
- **No run can carry the approved mark yet** (`check_approved`, "Verified by
  an approved check"): nothing writes a check approval (check authoring,
  spec 14 slice GP3, is not built). When approval ships, its proof does not
  (spec 15), so "how it is known" will add "approval not confirmed" until
  that lands.
- **The card reads the verifier's outcome from an operation lane verdict's
  reason text**, not from a verifier record. The text sits in Commandem's own
  support directory; a process that can write there can write the word.
- **"How it is known" names a branch for the work arm, not a commit.** The
  base commit is read from the integrator's "baseline commit" line; a lane
  verdict stores no work commit id.
- **A problem newer than a verified result overrides it; an undated one
  does too if it is an integrity problem.** A lane verdict takes its time
  from the stage integration (`stacked_at`). A stage with no time gives
  undated findings: an undated tampered or untrusted record then wins over
  verified, and an undated failure does not.
- **The Done label rule is not aligned yet.** `missiongrade.DoneBasis` (no
  production caller until slice GP6) still grades only an approved check.
- **Frozen machine values keep their old spelling in `--json`.** The receipt
  verdict's `outcome: "verified"` (a gate passed on the work, no base run),
  the receipt stop reason `verified` (the in-loop verify command passed),
  the weekly review status `verified` (a done commitment has a linked run)
  and the chat check status (`unverified` for a pass on an unapproved check)
  are unchanged, so a script that reads them still sees the old word. The
  trust fields beside each one (`trust`, `trust_state`, `trust_label`,
  `known_by`, and `check_approved` where it applies) carry the rule's
  answer, and no human output renders the frozen value as the word. New
  code must not map any of them to "verified".
- **`queue --receipts` text output still prints the raw stop reason
  column**, so a row can show the bare word `verified` (the in-loop verify
  command passed). It is the one human output left that prints a frozen
  value. The print lives in `cmd/commandem/agentq.go`, a reserved file; the
  fix is to print the row's `verdict.trust_label` there.
- **Debrief's gate line reads a passed gate more strictly than the rule**
  (it wants every claim passed), so for a malformed gate result the "Gate:"
  line and the "Trust:" line can differ.
- **An older CLI sends no trust fields.** The app then says "Trust not
  reported" (receipts, Week) or counts the job as Unverified (Overview). It
  does not guess from the gate or grade.
- **In the macOS app the Roadmap list rows show no trust glyph** (that list
  was redesigned before this work; the glyph and words are on the Mission
  panel, the Plan board and the done document). On receipt rows, Week rows
  and Overview chips "how it is known" is a hover, so it is not reachable by
  keyboard alone.
- **The seal symbol is not exclusive app-wide.** For agent work it means
  verified by a check and nothing else. It is also still used as a plain
  "ok" icon in four unrelated places: all health checks passing in the
  window header, the live usage line, project creation finished, and the
  Reviews pane icon.

## Spotlight and Finder indexing can slow builds and the app

Observed 2026-11-12. After a day of heavy file churn (about 100 GB of
workbench folders removed, a 41 GB container build cache cleared, many Swift
builds), Finder sat near 190% of a core and Spotlight's indexers stayed busy
for a long time. Load average reached about 50 on 16 cores while only one of
two build slots was in use, so builds and commit hooks ran slowly through no
fault of their own. Commandem cannot control macOS indexing; this is a
property of the machine it runs on.

What causes it: every agent workbench is a full repository copy with its own
build output, and SwiftPM, Go and the snapshot harnesses write and delete many
thousands of files. Spotlight re-indexes each change unless the folder is
excluded.

What helps, cheapest first:

- **Exclude the churning folders.** An empty file named
  `.metadata_never_index` in a folder makes Spotlight skip it and everything
  under it. No admin rights needed. Worth excluding: the workbench parent
  folder (`~/Code/worktrees` by default), `menubar/.build`,
  `menubar/.snapshots`, `menubar/.live-snapshots`, `~/go/pkg`, and the
  support directory's `orchestration/evidence`, `research-archive` and
  `hang_samples` folders. The marker in `menubar/.build` does not survive a
  build that wipes that folder, so the workbench parent is the one that
  matters most.
- **Turn indexing off entirely:** `sudo mdutil -a -i off` (back on with
  `sudo mdutil -a -i on`). This needs an admin password, so Commandem never
  runs it for you. It costs Spotlight, Finder, Mail and Notes search.

What changes in Commandem when indexing is off or a folder is excluded:

- Screenshot detection loses its Spotlight backstop and relies on watching
  the configured screenshot folder. It reports this plainly rather than
  reading an empty Spotlight answer as "no screenshots"; see
  `screenshot-detection` (internal, not in this repo), "When Spotlight cannot answer".
- Nothing else in Commandem reads the Spotlight index. Code search
  (`commandem search`, `context`) uses git and its own index.

Not established: how much of the slowdown on that day was indexing rather
than the builds themselves. The CPU figures above are one observation from
`ps`, not a controlled measurement. Before a timing-sensitive run such as
`make soak`, check that Finder and the `mds` processes are quiet as well as
the load average.

## How to use this doc

- Add an entry when you hit a real "huh, that doesn't do what I assumed"
  moment -- dated, with the mechanism (not just the symptom), and a link to
  fuller context if one exists.
- This is not the place for a bug that's simply unfixed (that's an issue
  tracker's job, if this project used one for itself) -- it's for
  structural limitations a user should know going in, that a fix would
  change the architecture or dial back a safety posture to close.
- If a limitation here gets closed, move the entry to CLAUDE.md's own
  "Scope evolution" / roadmap history instead of deleting it silently --
  the causal-design directive applies to closing a gap too.

## Claude window-shape plan changes are noticed within about an hour, not instantly

Added 2026-11-03. The account-bound window-shape evidence
(`design-usage-window-shape` (internal, not in this repo)) learns a plan or login change from a
throttled `claude auth status` probe that runs from the chat observation path,
at most once an hour per account per process. The read-only status/check
handlers deliberately write nothing, so they cannot refresh it. Between a plan
change made outside Commandem and the next probe, a "not applicable" verdict can
be stale; failover destinations are protected only by the 6-hour freshness bound
on that verdict, and refusal is the safe failure.

### Antigravity shell floor scope (independent review follow-up)

The watched gate checks normalized command names before shared grants: simple
separators/pipelines, absolute executables, assignments/env and common wrappers,
and one sh/bash/zsh -c layer. Leading file-descriptor redirections are separated
from the executable, and output destinations (`>`, `>>`, `>|`, `&>`) remain
attached to the writer, including outer shell redirections. The narrow
`cd dir && git status`, `command -v git`, and `git -C . status` read shapes
classify normally; cwd-changing writer sequences still ask once.
Dynamic expansions, embedded interpreter code,
nested shell strings and unsupported syntax require one call's approval even
in Full auto, without grant reuse or persistence. Recognized hard-floor
names deny outright. This is best effort by name, not an OS security boundary;
scripts, aliases, executable replacement and other indirect behavior are not
comprehensively classified. Earlier Full-access blanket descriptions are
subject to this conservative unclassifiable-execution exception.

### Protected Antigravity controls (independent review follow-up)

Explicit edits to the resolved `.agents/hooks.json` (including ancestor removal)
and the running Commandem executable always require a one-call decision in all
hooked modes, including Full auto; shared grants cannot cover or be saved for
those calls. Literal path components are resolved in filesystem order, so a link is followed
before `..`; existing object aliases use file identity, with conservative
case-insensitive comparison for missing objects on macOS.
Recognized shell writes/redirections to these targets and explicit changes to
the approval-socket/unattended/binary environment controls are treated likewise;
so are explicit target keys in otherwise unknown tools. A bare agy child launch
asks instead of auto-approving. A human can still approve a destructive control
change for that one call: no immutable OS sandbox is claimed.

Remaining gaps: arbitrary scripts, executable behavior, hidden tool schemas,
filesystem replacement races and foreign hooks that rewrite arguments are
not comprehensively mediated. Whether agy reloads a changed hook file during a
turn or subagent launch remains unverified; there was no new live-provider turn.
The native response to hook-executable failure or malformed stdout also remains
unverified. These checks reduce known admission gaps, not prove confinement.

## Privacy gate: what is logged and what is refused

- **Personal data is logged, not refused.** (2026-11-13, owner decision:
  "Log-only everywhere for personal data; refuse only credentials and projects
  I marked restricted") An email address, SSN-shaped value or card number in
  the text of a request is sent, with a content-free privacy receipt and, in
  a watched chat, a quiet label. This holds for unattended runs too. It is
  refused only if you opt in (`commandem prefs privacy_owner_messages` or
  `privacy_other_messages` set to `ask` or `block`). Still refused: every
  credential; a confidential or restricted project whose provider does not
  meet its requirement; strict mode with a provider that is neither local nor
  no-training; your configured sensitive patterns and declared data
  categories. Detail: `design-545-privacy-suite` (internal, not in this repo), the 2026-11-13
  addendum.
- **In a confidential or restricted project the two message settings do not
  apply.** (2026-11-13) There the provider posture decides alone. If it does
  not satisfy the project, everything is refused. If it does, the request is
  sent, and personal data in the text is labelled and receipted like anywhere
  else (rule `posture_satisfied_label`); `ask` and `block` do nothing in such
  a project. `commandem privacy show <project>` reports `label` from
  `project_classification` for it. Before 2026-11-13 such a send carried
  finding counts on its receipt but no label and no kinds.
- **The chip on a message is lost after a relaunch or a resumed chat.**
  (2026-11-13) The label is a live event. Go replays no label when history is
  reloaded, so a message that showed "Personal data: email" shows no chip
  after the app restarts, the chat is resumed, or (web) the transcript is
  reloaded. The privacy receipt is unaffected and remains the record.
- **Privacy receipts are bounded per class, not kept forever.** (2026-11-13)
  `privacy_receipts.jsonl` keeps the last 2000 labelled sends, the last 500
  other allow decisions and the last 500 refusals or review decisions. Older
  rows of a class are dropped when a newer one is written. The run label
  record (`privacy_run_labels.jsonl`, finding kinds per unattended run) keeps
  its last 2000 lines; a Debrief of an older run then shows the label only if
  the run receipt carries it.
- **A value you allowed is remembered for one chat, in memory, for 12 hours.**
  (2026-11-13, opt-in `ask` only) "Send anyway" covers that matched value for
  the same project, provider and account in the same chat process. It is
  forgotten when the chat process ends, is not shared with another project or
  account, never applies to an unattended run or an agent process, and never
  overrides `block`. In the same chat, text you did not write that carries
  the same value is then also sent under `ask`.
- **Only the Mac app (or a terminal) on the chat's own input can answer a
  privacy question.** (2026-11-13) An acknowledgement is accepted only from
  the chat process's own standard input. A client attached to a shared
  session (the opt-in `unix-v1` transport), the web client and the phone are
  shown the refusal with no "Send anyway"; over the shared-session transport
  every message also counts as not owner-written. With that transport enabled
  in the Mac app, the app itself is such a client. The web request field
  `privacy_ack` is accepted and ignored. The CLI flag `--privacy-ack` works
  only when the chat's input is a terminal, and covers one refused request,
  not the whole session. Not narrowed: `commandem transition
  --acknowledge-privacy` still acknowledges the privacy preflights of its own
  one invocation, from any caller that is not an agent run or plugin. This is
  a rule for cooperating clients, not authentication: any local process can
  start `commandem chat` on a pipe.
- **The detectors are scored on a constructed corpus only.** (2026-11-13)
  Precision and recall are measured on
  `internal/privacy/testdata/owner_context_corpus.json`, which is author-built.
  It measures neither live prevalence nor live recall. A missed detection is a
  missed log line; a false positive is noise in a label.
- **An address after `ssh` or `git` on the same line is read as a login
  target when its host suffix is not public.** (2026-11-13) For example
  "ssh access for jane@acme.corp" is not labelled. Without the command word,
  `jane@acme.corp` is detected. Under log-only this costs a missed label, not
  a wrong send.
- **The gate sees outgoing text, not what an agent reads later.** Files a
  provider client opens after launch, and where it sends them, are outside
  this gate. `autopilot --sandbox` and the egress allow-list are the boundary.
- **Authorship is a client's declaration, not authentication.** A process
  with the owner's user id that can post events, or an agent inside a watched
  chat that pipes into `commandem chat`, can declare `owner_composed`. That
  changes which opt-in rule applies and nothing else: it never lifts a
  credential, posture, strict or configured-pattern refusal.

- **Permission wrapper recognition is bounded.** Literal execution prefixes
  are recognized for up to eight steps, with one shell unwrap. `xargs`,
  `sudo`, `eval`, `find -exec`, quoted/expanded environment assignments and
  deeper combinations are not parsed. The sandbox is the boundary.
- **Named-tool policy supports WebFetch only on mapped bridges.** ACP, Muse
  and Claude have mapped WebFetch requests; Codex, Antigravity and Local do
  not expose that named request through their current bridges. Read, Edit,
  search and MCP-like policy entries remain command prefixes, not named-tool
  enforcement (Mission `m-19e2a7ca`). Native operations that bypass approval
  mediation are not covered. Existing chats keep their launched gate code
  until their process restarts after a CLI update.

## Sidebar stream recovery

- **Reader retirement does not imply EOF or hard wall-clock closure.**
  (2026-11-16) The reader closes its own descriptor after an abandoned attempt
  or exited leader, including an inherited writer that stays busy. EOF is
  reported only from an actual zero-byte read; buffered output discarded at
  retirement is counted. Actual reader, watchdog and child-exit receipts are
  still required. A permanently hung MainActor can delay a pending line's
  return, and signal refusal or missing exit receipt leaves ownership pending.
- **An unfinished stream line still has no byte cap.** (2026-11-16)
  The bounded read chunk is not a bound on the accumulated NDJSON line. A live
  producer that never emits a newline can grow that buffer while keeping byte
  liveness fresh. This is an inherited limit; the lifecycle treatment adds no
  unbounded line queue and no new cap. A separate Mission must choose and test
  a limit that still accepts the observed monitor snapshots of at least
  318 KiB, with a named refusal and retained stale rows rather than truncated
  JSON or fabricated project errors.

## Dead input (menus, sidebar, Cmd+Q ignored while typing works)

Seen once, 2026-11-19 (build 147f724db); cause unknown. The freeze watchdog
logs no hang because the main thread is idle. Commandem now carries an
instrument, not a fix.

- **Capture it:** before force quitting, run `open -g commandem://diagnostics/input-state`
  in Terminal. It needs no menu. It appends one `INPUT-STATE` line to
  `diagnostics/input-state.log` in the support folder and writes
  `window-latest.png` beside it.
- **Passive line:** five mouse-downs within six seconds with no menu, drag,
  key-window or first-responder change log `INPUT-DEAD-SUSPECT` (same fields,
  at most one per two minutes). It can false-positive on clicks that only
  select text; read it with the `hostconstraints` counters and menu state.
- **Drag state is inferred** from mouse-down plus drag events, not from an
  `NSDraggingSession` hook.

### Suspect review (Mission 1150, source reading only, nothing reproduced)

Ranked. Every grade is a hypothesis; no suspect is convicted. No test was
written because none could be shown red without the live event.

1. **Codex resume and stuck-turn path on a named account: acquitted as a loop
   (confidence it is NOT the cause: medium-high).** At `147f724db`,
   `ChatUnplannedResume.beginUnplannedResume` runs once per ready event,
   reads one rollout off the main thread and applies a pure decision.
   `StuckTurnLocator.codexRollout` looked only under `~/.codex`, so a named
   account read `.unknown`; `unknown` mutates no state and schedules nothing
   (`CommandemChat.swift` `checkStuckTurn`, `applyStuckTurnVerdict` act only on
   `.ended`). The 5 s watchdog (`startStuckTurnWatchdog`) does repeat a
   detached directory walk while the chat stays busy, but off the main thread
   and without publishing state. No sheet, popover or modal is involved. The
   account-switch blanking (fixed in 9d55a1491) is a state-loss bug, not a
   loop. What it does explain: a Codex chat that looked busy and did not
   resume, which is the owner's context. To convict or clear: `ChatTrace`
   lines `UNPLANNED-RESUME`, `STUCK-TURN-RECOVERED`, `KEPT-ACROSS-*` in
   `chat_events.log` around the freeze time (a loop would show repeats).
2. **Cmd+Q waiting on a busy chat (`Snapshot.swift` `applicationShouldTerminate`
   returns `.terminateLater`; `CommandemChat.swift` `pauseForQuit`).**
   Mechanism: a chat stuck "busy" holds the quit open.
   The default is bounded at 8 s (`ChatPrefs.swift` `pauseOnQuit`), so only
   the owner's `drain` setting (unbounded) or a `terminateLater` reply that
   never fires would look like a dead Cmd+Q. It cannot explain dead mouse.
   Convict: read `commandem.chatPauseOnQuit` in the app defaults and look for
   `RELAUNCH-STEP should-terminate-entered` with no later exit. Confidence
   low-medium, only for the Cmd+Q half.
3. **Sidebar group header drag (`SidebarGroupOrder.swift` 119-146,
   `CommandemWindow.swift` 3738-3762).** Header HStack has `.dropDestination
   (for: String.self)` and `.contextMenu`; a child handle has `.draggable`;
   the enclosing List has `.onDrop(of: [.fileURL])` that returns true
   (`CommandemWindow.swift` 3816) and an outer window `.onDrop` (4255). There
   is no `onDrag` versus `.draggable` mix and no nested `.draggable`; the
   plain-string payload cannot be accepted by the fileURL handlers. A stuck
   drag session is the right SHAPE for dead mouse and menus (a drag runs in
   event-tracking mode), but it conflicts with the evidence that composer
   typing still worked: during a drag session or a menu or modal loop, key
   events do not reach a first responder. Timing is a correlation only (the
   merge is the build under test; the owner was not reordering groups per the
   report). Convict: the `INPUT-STATE` line must show a drag begun without
   end, and a `sample` of the process showing a nested
   `_NSDraggingSession` or `NSMenu` loop above `nextEventMatchingMask`
   (note: plain idle also shows `nextEventMatchingMask`, so the stack alone
   does not discriminate). Confidence 15 percent.
4. **Constraint counter is not evidence of a layout loop in the header.**
   `hostconstraints=swallowed` counts `needsUpdateConstraints = true` sets
   that the existing constraint-quiet cut absorbs by design
   (`AXQueryCounter.swift` 226-245). 135 to 37,600 in 15 minutes is about 40
   per second, the rate of some invalidation source (a busy chat's streaming
   or spinner, `dropTargeted` overlay toggling), and the plateau means the
   source stopped, which fits a frozen input state or a chat going idle. The
   group header has no size-dependent state of its own (fixed 18x14 handle,
   no preference or GeometryReader), so a self-feeding loop there is not
   supported by the source. Convict: a `RenderWatch` wedge line naming the
   region (`side:` versus chat) at the time of the climb. Confidence 10
   percent that the header is involved.
5. **Local event monitors (all enumerated).** None can swallow
   `.leftMouseDown`: `DesktopExtraButtonGestures.swift` 163 returns nil only
   for `otherMouse*` events; `ChatTabCycleController.swift` 71,
   `ProjectSwitcher.swift` 150 and `ThemePicker.swift` 100 return nil only
   for specific `keyDown`/`flagsChanged` (Option+Tab, the switcher binding,
   keys addressed to the theme panel); `MenuTrackingObserver.swift` 31 and
   `MouseHitLogger.swift` 80 and `InputDiagnostics.swift` 126 always return
   the event. `ProjectSwitcher` can eat Escape and a held-modifier release
   while `state.isActive`; a stuck-active switcher would swallow keys, which
   is the opposite of the symptom.
6. **Modal and sheet paths.** `runModal` (alerts and open panels in
   `LinkOpen.swift`, `CloudDispatch.swift`, `CLIInstall.swift`,
   `ACPPresetAgents.swift`, `AppUpdateWatch.swift` 273) and `beginSheetModal`
   (`ChatTabBarAppKit.swift`, `MissionDoneEvidence.swift` 161,
   `DirectoryPicker.swift` 42) would block ALL windows, including the
   composer, and normally show a window; "No overlay window was present"
   and working typing argue against them. `MouseHitLogger` already logs
   `sheet=` and `modal=` on every mouse-down, so `MOUSE-HIT` lines in
   `chat_events.log` convict or clear this class cheaply. Confidence 5
   percent.

Evidence still missing: a real `INPUT-STATE` capture, the `MOUSE-HIT` lines
(`modal=`, `mode=`, `beatAge=`) from the freeze window, and a process
`sample`. Prior from Apple behavior (unverified, from memory): an NSTableView
backed `List` with SwiftUI drag and drop has had stuck-highlight and
lost-mouse-up reports, and a lost `mouseUp` after a drag leaves AppKit in
event-tracking mode; neither is confirmed for this build.

## Teams preview limits (shared boards, `commandem org`)

These are known gaps in the Teams preview, from the pre-landing audit of the
rehearsal fixes. None is fixed in the preview.

- **A failed rotation that a hostile server partly kept.** `org rotate` saves
  the next epoch's key locally before it publishes. A retry now always draws a
  fresh key and replaces the unpublished one, so a server that accepted a
  packet but answered with an error cannot hand a later-removed member the key
  of the new epoch. What remains: such a server still holds that first packet
  (wrapping the abandoned key to everyone then active), and a partial rotation
  (roster stored, packet missing) is recovered only by rotating again, which
  leaves a gap in the back-link chain for that epoch. Treat a rotation that
  reported an error as unfinished until `org rotate` succeeds.
- **Recovery has no rollback anchor.** A recovering Mac syncs with no roster
  it already trusts, so a malicious server can serve an older root-signed
  roster in which a since-removed member is still active. Recovery then signs
  that roster forward, and the removed member, holding the old key, can
  re-wrap it to the recovered Mac. This needs a malicious server, a colluding
  removed member and an owner who lost every device. Planned fix: show the
  roster version and members at recovery and require confirmation, or keep the
  roster version next to the recovery code.
- **A non-owner re-wrap is not a no-op to repeat.** The owner's Mac republishes
  the root-signed packet, so a second `org rewrap` finds nothing to do; a
  member's re-wrap is stored beside the packet and can be sent again
  harmlessly.

## Named entries and going public: spellings the classifier misses

The named-entry and publishing classifiers (`internal/agentpolicy`) are
lexical and best effort; the boundary is the OS sandbox. Known misses, found
in Fable's review of the approve-all fixes (Mission m-9f0d252a, 2026-12-08):

- `gh api` with a glued method and a body file (`-XPATCH --input f`).
- `curl` to `api.github.com` with a visibility value from a variable.
- `gh api -f "$KV"` (the whole key and value in one variable) and GraphQL
  query forms that change visibility.
- Engine approve-all paths: `~/.ssh/config`, `tee ~/.ssh/authorized_keys`,
  and a relative `.zshrc` written from the home folder.

An owner who needs certainty keeps a Deny rule, which no mode overrides.

## Sandbox, Muse, usage, and CLI lag notes (2026-12-09)

These are the limits behind the behavior in `docs/agent-runtime.md`. The
generated list above is unchanged.

- **Codex Full stays in Codex's workspace-write sandbox unless the owner sets `[claude_sandbox] mode = "off"`.** Network and writes outside the project are blocked by that sandbox. An unattended watched turn ignores the lift. A widening request on a sandboxed Full thread is declined with a notice and no card. `GrantRoot` is accepted only while the lift is on. With the lift, file writes and network are not confined; Deny rules still apply on the watched transport. The exec transport does not enforce those Deny rules. The checks use fake app-servers and direct gate calls. A live Codex Full turn has not been run. The generated KI-014 symptom still says Full auto runs another agent's command-line tool, or `ssh`, without asking. The Full path now runs the named classifier, and the parity test covers `ssh`, editing an ssh file, and editing `policy.toml`. Spellings the classifier misses stay in the named-entries section above. KI-014's generated text was not rewritten.
- **Codex account carry can start a fresh chat.** Privacy, carry mode `never`, an unverified rollout, two different copies, a copy failure, digest mode, and an over-limit carry all leave the original thread under the departing account. The seeded digest is at most six clipped exchanges, with secrets redacted. The copy-and-resume check used a local app-server and a scratch `CODEX_HOME`, with no model turn and no signed-in account switch.
- **Codex automatic compaction confirms before it claims success.** The chat says the conversation is retained when the server does not confirm. A queued turn, a low-context turn, and a turn the provider already compacted do not send `thread/compact/start`. The check is a synthetic app-server. A live compaction has not been run.
- **Muse Ask still writes without a card.** KI-035 stays open. The spawn notice and the "Muse ran <name> without asking Commandem" line disclose and report a completed tool that skipped the gate. They do not prevent the write. `read_file` is the one tool left unreported. Proven against a fake `muse serve` fixture, not a signed-in Muse account.
- **The Grok fleet meter is a panel reading, not transcript usage.** The Usage pane still names grok "not read". `usage --fleet` can fill a weekly plan percent from the `/usage` panel on macOS. There is still no verified account-level `grok usage` command: the JSON verb needs a background leader that is not running here. A failed read, an ambiguous frame, and a cache from before the reset stay unknown, and the previous percent is not reused. The live pty probe was not verified on the landing machine. The reset clock is assumed to be local time. Other platforms leave the percent unknown.
- **`agent_cli_behind` measures observed lag, not every missed release.** Daily samples can skip releases between checks, and the first sample cannot say how long the CLI was already behind. Pinned CLIs, unknown versions, a channel change, and observations older than 48 hours stay quiet. Muse has no verified release channel. The settings are `lookout_cli_release_threshold` and `lookout_cli_pins`.
- **Codex and Grok chats can still read other chats' push keys under the app TMPDIR.** Every sandbox Commandem builds itself (the Claude chat floor, Gemini, Antigravity, custom ACP agents, and the runner's confined launches) denies reads of the app TMPDIR's `cmdm-chats` folder, where each chat's scratch and push signing key live. Codex runs in its own native workspace-write seatbelt, which reads everywhere, and Grok uses its own native sandbox profile; Commandem passes neither a read-deny list, and both can write the push queue (the build-slot store), so a Codex or Grok chat could read a sibling chat's key and file a validly signed push request as that chat. The push still goes only to the pinned destination, as a fast-forward of the victim chat's own project, with the hook in the victim's sandbox. The key is per chat and the request still passes the push verb's own validation, but the isolation is not claimed for those two providers. Proven for the Commandem-built profiles by `TestProviderSandboxesDenyChatScratchReads`; not tested against Codex or Grok.
- **Roadmap store readers trust a `$HOME`-pinned binary, best effort.** The pre-push, `commit-msg` and ticket-stamp hooks, `roadmap-guard.sh` and `land-small.sh` ask the first executable among `$HOME/go/bin/commandem`, `/opt/homebrew/bin/commandem` and `/usr/local/bin/commandem` where the roadmap store is. That stops a lookalike on `PATH` naming a store, but anything that can write to `$HOME/go/bin` can still answer for the store, so this is accidental-misuse protection, not a boundary against a process running as the owner. The `.store-id` stamp has the same limit. The `PATH` lookalike case exists only for the pre-push hook (`TestPrePushMissionTrailerValidatesAgainstStore`); the other readers share the lookup but have no lookalike case. A writer to the pinned directory was not tested.
