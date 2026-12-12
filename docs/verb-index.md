# Verb index and command catalog

> Product language (Mission m-004f079c, Stage 6): the labels are Account (a
> provider sign-in), Profile (an agent's identity card), Persona (an agent
> definition), Guardrails (the security posture), Member, Squadron template,
> Tier and Loadout (see `concept_labels` in `contract/vocab.json`). Verbs,
> flags, stored keys and `--json` keys keep their names; where an entry below
> still says "profile" for a sign-in, read it as Account. The `profile` verb
> is the agent identity card; a few flags (`--profile`, `--connection-profile`)
> keep their frozen names.
>
> Roles: the Admiral is the one fleet orchestrator (it replaces the name
> Commander; `@commander` and the `commander` sub-agent name stay as hidden
> aliases, and `admiral` and `commander` cannot be squadron member names). The
> Coordinator is a separate role, held by one lane at a time and handed off,
> and it is not merged into the Admiral. The Admiral stays above it for owner
> decisions, approvals and the fleet view.

> Moved verbatim from the root CLAUDE.md (original line ranges: 55,672 823,2086). Unedited.

## Build & Run

`commandem-server` is a separate binary, not a `commandem` verb. PREVIEW:
loopback only, one owner, one source, one project, one workflow. It accepts
HMAC-signed feedback at `POST /v1/events`, stores a pending review record and
returns a receipt (an exact retry returns the same receipt; changed bytes
return 409; past `-rate-limit` returns 429; past `-max-records` returns 507).
An optional operator token lists pending-review metadata at
`GET /v1/reviews/pending`. It never dispatches an agent. `make build` builds
it to `./commandem-server`; the release bundle carries it as `Contents/Helpers/commandem-server` and in the standalone CLI archive (PREVIEW, universal). See
`docs/plans/website-workflow-gateway.md`.

`commandem-server --mode team` (also a PREVIEW, not independently security
reviewed) is one organization's own deployment: OIDC sign-in, the roles
Viewer, Collaborator, Approver and Admin, an append-only audit log, and TLS or
one trusted proxy (loopback, or `--trusted-proxies` networks; the same
client-address rule as the account service). `commandem-server backup` and `commandem-server restore`
copy the data directory to and from one archive. Local mode stays the
default. See `docs/server-deploy.md`.

`commandem-server account` (PREVIEW, not independently security reviewed) is
the optional Commandem account service: Sign in with Google, GitHub or Apple
(no passwords), linked providers, sign-out and immediate deletion. It stores
an account id, provider-verified emails, each provider's id for the person,
times and session hashes, and never receives agent content. Every flag can
also be set as `COMMANDEM_ACCOUNT_<FLAG>`. It serves TLS itself or sits behind
one trusted proxy, runs one instance per data directory, and uses the same
`backup` and `restore`. `--enable-teams` (off by default; without it the
routes do not exist) adds organizations with Owner, Admin and Member roles,
invites claimed by verified email, per-organization audit, and an OIDC issuer
(discovery, JWKS, authorization code with PKCE, token) that a `--mode team`
server trusts with `--oidc-issuer`, `--required-claim org=<id>` and
`--allowed-groups owner,admin,member`. Nothing is deployed; Commandem works
without it.

Device linking (stage 2): a signed-in device can register an Ed25519 key
(`POST /v1/devices`, bound to its session, ten per account), and a phone can
ask for a five-minute signed assertion addressed to one of the account's Macs
(`POST /v1/devices/{id}/assertion`; keys at `GET /v1/device-assertion/jwks`).
The service never sits on the channel. The Mac verifies and asks its owner:
`commandem link [status|pending|allow <id> [--scope read|dispatch]|deny <id>|config|keygen]`
(`--json` shapes `link`, `requests`, `request`, `key`). Linking is a local
setting, off by default (`link config --enable`), and `allow` and `config`
are refused inside `COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN`. The phone side
is `POST /api/link/challenge`, `/api/link/request` and `/api/link/poll` on
the Mac's web surface (shapes in `contract/schema/link_*.v1.json` and
`account_*.v1.json`); code pairing is unchanged.

```bash
# CLI smoke check
commandem --version
commandem --help

# Real subcommands
commandem experiment --list --json # cross-project lifecycle metadata plus compatible local statistical suites
commandem experiment --show Project::NAME --json # exact study status, documented approvals, spend/cap and findings; no execution
commandem experiment --name NAME --manifest commandem.toml --json # ingest declared binary experiment results; docs/experiments.md
commandem experiment --seal STUDY [--apply] [--json] # SEAL an old study tree into <support>/sealed/ (hash manifest, per-attempt unit ledger incl. failures, checkout capture as remote+commit+patches, anchor copy under docs/seals); dry run by default, writes only new files, deletes NOTHING; credential-shaped names are never opened; `design-experiment-seal` (internal, not in this repo)
commandem experiment --seal-verify ID [--json] # read-only re-proof of a seal (tampered file, missing unit row, erased failure, anchor mismatch -> exit 1)
commandem experiment --seal-drop ID # hard-refusing stub: the deletion step is not enabled until the owner approves a drop list
commandem status                # attention-grouped view across all known projects
commandem status --json         # machine-readable; nested under sources.<name>
commandem open <pattern>        # open project in claude (default)
commandem open <pat> --code     # open in VS Code instead
commandem open <pat> --terminal # open a Terminal window in working_dir
commandem open <pat> --cloud "<task>"  # dispatch a Claude Code CLOUD session
                              #   (Anthropic-hosted; keeps running after you
                              #   close your laptop, surfaces a PR to review
                              #   later). Needs a claude.ai account + GitHub
                              #   access to the repo (Claude GitHub App or
                              #   `/web-setup`). Opens in a real Terminal tab
                              #   -- Anthropic's CLI refuses to CREATE a
                              #   cloud session outside an interactive
                              #   terminal (verified 2026-09-23; the
                              #   `--output-format json` shape the docs show
                              #   is for messaging an EXISTING session, not
                              #   creating one). Shares the same account
                              #   rate limits as every other Claude usage.
commandem open <pat> --teleport # pull a cloud session into a local terminal
                              #   (`claude --teleport`, interactive picker)
                              #   -- the reverse direction of --cloud
commandem ack <pattern>         # mute project from attention until state changes
commandem ack <pat> --clear     # remove existing ack
commandem snooze <pattern>      # defer project from attention for 24h
commandem snooze --for 1h <pat> # defer for a duration (Go syntax)
commandem snooze <pat> --clear  # remove existing snooze
commandem owner-steps [<pat>]   # things only you can do (Mission tasks in state ask); --json key owner_steps
commandem owner-steps --done ID # mark one done (the owner's act; refused in an unattended run or plugin)
commandem owner-steps --answer ID --option N [--json] # answer a step by picking one of its own options (1-based, resolved by Go from the step note, never caller text): writes the same sidecar answer chat detection records, closes a decision (marks a task answered), relays once to the lane that raised it; works for a step never asked in the Admiral chat; idempotent; out of range exits 2; refused inside an unattended run or plugin; `{"owner_step_answer": {id, option_index, recorded, closed, relay}}`
commandem owner-steps --snooze ID --for 4h # hide one step; --unsnooze ID clears; --all shows snoozed
commandem owner-steps --sync [--apply] # record chat answers into the roadmap (decision closes, task marked answered); dry run by default; refused inside an unattended run
commandem roadmap <p> --set N --expect-id m-x --add-task "TITLE" --task-state ask --task-note "steps or link" [--from-chat S --anchor MSG]  # add an owner step
commandem roadmap <p> --add-campaign "TITLE" --theater <name>  # group a new Campaign under a Theater
commandem roadmap <p> --set-campaign N --theater <name>        # move a Campaign to a Theater; --theater= clears it
commandem roadmap <p> --set N --task-note "M=text"  # replace the note on existing task M (repair an owner step); an ask step needs a note, a decision needs an options block
commandem roadmap migrate-store <p> --to <dir> [--apply] [--remove-in-tree] [--restamp [--from-key <old>]] [--json]  # re-tie a renamed or moved project to its store entry with --restamp; copy the in-tree split roadmap into <dir>/<project>/roadmap, keeping m-<id>.toml names and bytes (verified); dry run by default; --json key roadmap_store
commandem roadmap store-path [<p>]  # print the active roadmap store directory (exit 1, no output when the in-tree default is in use); hooks use it
commandem log <pattern>         # tail most recent log for a project
commandem log --lines 200 <pat> # show more trailing lines (default 50)
commandem log --follow <pat>    # live tail (Ctrl-C to exit)
commandem stream                # NDJSON stream of status + attention deltas
commandem stream --interval 1s  # custom polling cadence (250ms floor)

# Agent / chat / inspection (also back the desktop window's tabs)
commandem approvals --explain ID --json # recorded local outcome and evidence limits; historical, not a current grant
commandem ask <pat> "<task>"    # headless agent, --mode plan (dry-run) default
commandem approve <pat>         # execute the plan a prior `ask` stored; retain an openable run record
commandem approve --expect-plan REV <pat> # approve only the exact viewed stored plan revision
commandem approve --discard --json <pat> # read-only stored plan + exact revision preview
commandem approve --discard <pat> # confirm dismissal without execution; request/plan kept
commandem approve --discard --yes --expect-plan REV <pat> # confirmed exact-revision dismissal
commandem commit <pat>          # draft a Conventional Commits message from the
                              #   staged diff (on-device first: apple > local >
                              #   gemini > openai > claude). --commit applies
                              #   it (git commit, confirms unless --yes).
commandem commit <pat> -m MSG [--mission m-ID] [--dry-run] [--json]
                              #   commit MSG with the `Mission:` trailer filled
                              #   in (no model call): --mission, else staged
                              #   Mission files, else the COMMANDEM_SQUADRON
                              #   Mission. Refuses, quoting "Pushes need a
                              #   Mission: trailer" and the exact fix, when none
                              #   resolves. --json: {"commit":{...}} (additive).
commandem audit <pat> --judges claude,local --execute
                              #   COMMITTEE AUDIT (phase 416): one structured
                              #   audit prompt fanned out to a panel of
                              #   independent model judges, then a synthesis
                              #   naming consensus/disagreements/unique
                              #   findings per judge. Dry-run by default;
                              #   local/apple judges are free. Record in
                              #   audits.jsonl. Always-on CONFIDENCE FILTER
                              #   (Missions 841/842): each raw finding is
                              #   scored 0-100 against a false-positive
                              #   rubric (pre-existing/linter-catchable/
                              #   suppressed/outside-diff) and marked, never
                              #   dropped, under --min-confidence (default
                              #   80); synthesis is built from the filtered
                              #   view, --json keeps both. `review --execute
                              #   --min-confidence N` opts the same filter
                              #   into plain review; `--lens silent-failure`
                              #   runs a free, deterministic Go-AST pre-pass
                              #   (bare `_ = err`, empty err-check body, a
                              #   mock/fallback marker) that feeds the model
                              #   real candidates instead of asking it to
                              #   eyeball the diff; `audit` folds the lens in
                              #   automatically when a free judge is seated.
commandem chat <pat>            # live bidirectional Claude proxy (NDJSON)
commandem chat open <project> --agent <name> [--account <name>] [--model <name>] [--title <name>] [--prompt-file <path>] [--send] [--dry-run] [--json] # request a visible macOS tab from the owner Terminal; prompt files are drafts unless --send is explicit; JSON wraps the result under chat_open
commandem chat switch-account <provider@UUID|@name> <account> [--reason R] [--force] [--json] # move one live lane to another account: the app restarts its proxy on that account and resumes the session, no relaunch, said in the chat (refused while a turn runs unless --force); the lane itself, the owner at a terminal, the Admiral or the Coordinator may ask; refused in a plugin, and in an unattended run unless `prefs agent_account_switch true`; `{"switch_account": {id, lane, project, agent, account, from, origin, reason, force}}`
commandem chat <pat> --approve --approve-all # this session only: every approval card is approved and logged (audit kind approve_all), except the hard floor, going public, posture or permission writes, hook changes and destructive commands; disclosed at spawn; refused for agent runs, plugins and unattended work; desktop env COMMANDEM_CHAT_APPROVE_ALL=1
commandem yolo [status|off|on] [--json]   # YOLO for Custom auto tabs (Mission m-9f0d252a): status lists live grants (`yolo.grants`); off ends every grant, works anywhere (`yolo.ended`); on only says where to turn it on in the app (`yolo.on`, `yolo.where`) and is refused inside COMMANDEM_AGENT_RUN and COMMANDEM_PLUGIN. A chat arms YOLO only from the app's stdin line
commandem chat <pat> --agent antigravity --mode default # agy native headless permissions; docs/antigravity-adapter-assessment.md
commandem model --agent gemini --json # the models the Gemini CLI itself reports for the account (read-only ACP session/new, no prompt); catalog_status unavailable says why, never an invented list; pass an id to chat --agent gemini --model
commandem model --agent copilot --json [--refresh] # also opencode, cursor: the agent's own model list, cached 12 h per agent, account and CLI version (reading it opens an agent session; catalog_source live|cache, fetched_at). --refresh asks the agent again; refused (exit 2) for any other agent
commandem model --agent antigravity --sign-in # native Terminal sign-in; also supports claude/codex/grok
commandem model --agent claude --sign-in --embedded --account api --console # Anthropic Console sign-in (API-credit billing); claude only, refused elsewhere and without --sign-in. The app's "Sign in with" choice uses it
commandem chat <pat> --agent grok --approve # Grok Build over ACP: watched only, --sandbox workspace, no effort/plan/YOLO; see agent-runtime.md "Grok Build"
commandem model --agent grok --sign-in --embedded # runs `grok login` in the current terminal;
                              #   no isolated account home unless an account/GROK_HOME is selected
commandem model --agent codex --check-account # native login status, selected non-secret metadata; also claude
commandem model --agent grok --check-account # grok exposes no status/whoami command, so this
                              #   reports signed_in/out/unknown from the documented auth.json cache's
                              #   existence + mtime only (never its contents)
commandem model --stress [<name>] [--json] # local model stress battery for the tool loop (internal/harnesstest; design in its testdata/SPEC.md): dry run lists the 43 scenarios
                              #   and starts nothing; --execute runs the FAKE arm (scripted OpenAI-compatible
                              #   server, the real binary as a black-box child, no model) as a self-check;
                              #   a model name adds the real arm through a recording proxy with a load guard.
                              #   --arm fake|real|both --family L,P --scenario M3 --n --seed --out.
                              #   --execute is refused inside an agent run or a plugin (the child must run
                              #   without that marker or no tools are sent). Harness verdict and model
                              #   score are reported apart, never combined. Notes: docs/local-harness-tests.md
commandem setup --json --only agents # read-only registered agent accounts; bounded free status, no cache or setup writes
commandem setup                  # in a terminal: walk the agent items that need you, one at a time, with suggested fixes (read-only)
commandem setup cli --install|--uninstall|--status [--json] # link the app's embedded CLI onto PATH (user-writable dir, no root; never overwrites your own binary)
commandem setup --json --only gh # opt-in content-free GitHub status; no Commandem setup/cache writes
commandem setup --json --only signing # opt-in count of valid code-signing identities (security find-identity); never names one
commandem setup --check --only codex # agent-only readiness; unknown needs attention; other kinds not checked
commandem reminders --include-owned --json # include project-agent reminders; default rows remain snoozes/focus
commandem reminders Project --add TEXT --owner SLUG --at RFC3339 # one-shot; delivery requires notify or daemon --notify
commandem account --agent codex add work # isolated CODEX_HOME; sign in without logging out another account
commandem account --agent claude add work # isolated CLAUDE_CONFIG_DIR; Gemini accounts are supported too
commandem account --agent gemini login work # native sign-in inside that account's isolated GEMINI_CLI_HOME
commandem account --agent antigravity add work # own HOME per account (agy keeps state under $HOME/.gemini); git/ssh/gh config symlinked; isolation checked in the 2026-11-30 live canary, two real accounts side by side untried
commandem account --agent antigravity login work # launches agy's own sign-in in Terminal under that HOME; Commandem never completes it
commandem account --agent antigravity status work --json # signed_in true/false from the read-only `agy models` probe under that HOME (no model turn); exit 1 when it cannot be told
commandem chat <pat> --agent codex --account work # account selection also applies to Claude, Gemini and Antigravity chat/history
commandem chat <pat> [--resume <id>]  # continue a prior session (History->Chat); for Antigravity without --account, agentaccount.AntigravityConversationOwner resolves the unique profile whose runtime HOME holds .gemini/antigravity-cli/brain/<id> and resumes in that account
commandem transition plan --json # resolve exact native resume vs reviewed Matrix bridge/handoff vs clean start before a pane/provider switch
COMMANDEM_CHAT_PERSONA=<slug> commandem chat <pat>  # per-tab agent PERSONA (the app's
                              #   tab menu > Persona, Mission m-c34c201d): the project's
                              #   .commandem/agents definition (else the built-in template)
                              #   with that slug is applied to claude via --append-system-prompt
                              #   (instructions) + --tools (tools.allow), on top of the unchanged
                              #   deny wall. Env-only (skew-safe). Takes effect on the NEXT turn:
                              #   the app restarts claude with --resume of the SAME session (history
                              #   kept). Claude only; other agents keep just the tab Role.
commandem chat <pat> --incognito # fresh Claude chat; no provider session persistence; Commandem artifacts purged on exit
commandem sessions <pat>        # list Claude sessions; --view [--session ID] tails one
commandem sessions <pat> --agent grok --view --session ID [--json] # read a saved Grok session from Grok's own local files (never starts Grok); chat shows it before ready
commandem sessions <pat> --agent copilot --view --session ID [--json] # read a saved Copilot session from Copilot's own local files (never starts Copilot); chat shows it before ready
commandem sessions --forget-copy --agent grok|copilot|muse|acp:<name> (--session ID | --all) [--yes] [--json] # delete the Commandem-kept chat copy (not project-scoped, no pattern; prompts unless --yes; the agent's own history is untouched; refused in an unattended run)
commandem announce --lanes --json # read the persisted chat lane ledger snapshot
commandem lane ls|start|resume|fresh|stop <project> [<tab>] # Admiral lane control: stage a background tab action for the app, with a receipt (owner or Admiral only; --json key lane)
commandem announce --history --archived # also list archived (never deleted) note records, content-free
commandem announce --receipt <id> --json # inspect one retained note by its correlation ID
commandem announce --ack <id> --evidence "<output>" # receiver marks a note acted on; refused without quoted evidence
commandem announce --to <provider@UUID> --command compact <project> # send a bare /compact to one exact live lane through the composer's own send (allowlist: compact only; the owner at a terminal or the current Admiral; refused inside an agent run or plugin)
commandem announce --to <provider@UUID> --command reload --reason "<why>" [--force] <project> # restart that chat and resume its session so it re-reads settings and policy; refused while a turn runs unless --force; the owner at a terminal, the current Admiral or the coordinator; refused inside an agent run or plugin; the reason is shown in the chat and logged
commandem announce name resolve <@name|provider@UUID|lane key> [--json] # resolve one lane reference to its project and tab key (the lookup behind `commandem://chat/open?lane=<ref>`, which selects the project and focuses that chat tab; a gone lane shows "not found"); read-only, exit 1 with `commandem: lane "REF" not found` on stderr and clean stdout when nothing matches; `{"schema_version":1,"lane":{kind,project,preference_key,name,address}}`
commandem announce name switch <project> <key> <agent> [--dry-run] [--json] # after a tab's agent changes, rename a provider-named @name to the new provider (old names stay aliases), note the renamed tab once and every other live lane of the SAME project once; refused in an agent run or plugin
commandem announce name prune [--apply] [--json] # free the @names of tabs whose project is no longer registered (dry run unless --apply; `{"prune":{applied,dry_run,freed,max_names,tabs[]}}`); a hand-set or renamed name protects its whole tab, registered projects are never touched; `announce name ensure` also does this once at the 128-name cap and otherwise exits 3 ("limit reached") so the app can say "Name limit reached"
commandem announce name ls [--json] # inspect permanent tab names, offline tabs included; read-only and not a liveness check
commandem announce name ensure <project> <agent> <preference-key> [--json] # assign a permanent name to an observed durable tab; an existing name is kept
commandem announce name set <name> <provider@UUID> [--json] # bind a new name to one unique observed ledger tab; never silently rebinds an existing name
commandem announce name rename <old> <new> [--json] # rename a tab; the old name stays as an alias and queued notes keep routing
commandem announce auto-resume [--json] < request.json # app-facing stage, check, release and cancel protocol for one owned tab's usage-gated continuation; reads one JSON object (16 KiB max) from stdin, never starts a chat session; held while usage is unknown or at 95 percent or more on any window; refused in an unattended run or plugin
commandem announce release-deferred [--json] [--install|--uninstall] [--interval D] # release notes staged with `--when <agent>-available` once a fresh usage read is below threshold on every window (a 14-day hold then expires them); idempotent; `--install` schedules it (default 5m) through launchd or systemd
commandem projects dashboard <project> --json | --fleet --json # read-only project (or fleet Bridge) dashboard from stored evidence, schema v1 with explicit unavailable/unknown source states; no probes, dispatch or cleanup
                              #   Legacy address/session/turn metadata stays
                              #   unknown; liveness/delivery are not verified.
commandem announce --to @name --yes "<msg>" # verify one live lane for the named tab's durable key before staging
                              #   an offline or ambiguous key refuses the send and says which (an ambiguous key names the colliding tabs;
                              #   a pane key reads as its tab 0, `<pane>\x01tab:0`). The staged note keeps the tab key,
                              #   so it can follow the same tab across a relaunch. Text output says the note is
                              #   queued for delivery when the lane can accept it and prints the exact
                              #   commandem announce --receipt <id> command. --when still queues explicitly.
commandem announce --to @name --idempotency-key K --yes "<msg>" # named-mailbox
                              #   reliability (Mission m-9ed06925): a retry with
                              #   the SAME key resolves to the already-staged
                              #   note instead of creating a second one (refused
                              #   loudly if the key is reused for different
                              #   content); omitting it disables retry deduplication.
                              #   The .mailbox.lck contention this
                              #   closes is the "named store is busy" error --
                              #   its bounded wait (b1eaf4b2) now polls with
                              #   JITTER instead of a fixed interval (a fixed
                              #   cadence can stay phase-locked to a periodic
                              #   holder, such as the app's drain, and starve
                              #   for an entire budget despite the holder being
                              #   free more than it is busy -- reproduced
                              #   deterministically against a simulated clock
                              #   in internal/announce's named_lock_resonance_
                              #   test.go) and the default budget is 5s (was
                              #   2s), overridable via COMMANDEM_ANNOUNCE_LOCK_
                              #   BUDGET; a busy failure now names the attempt
                              #   count and elapsed wait instead of a bare
                              #   "busy", and still changes no state.
commandem config <pat>          # list/--show a project's Claude config files
commandem policy grants [pat] --json  # human-approved exact-operation grants the
                              #   approval cards save (shared across compatible
                              #   agents); --revoke ID removes one. Policy owns
                              #   BOTH permission kinds: hand-authored rules and
                              #   these runtime grants (docs/shared-permissions.md).
commandem stats <pat>           # your vs agent messages, tokens, git commits/files
commandem run <pat>             # start the project's run_command (detached)
commandem stop <pat>            # stop it (by process_pattern)
commandem deploy <pat>          # pre-deploy readiness gate (git clean +
                              #   tests via check_command + engineering
                              #   health + the version being shipped from
                              #   git describe) then run deploy_command.
                              #   On success, VERIFIES the ship by running
                              #   the project's monitor checks once
                              #   (--no-monitor to skip) and writes a
                              #   receipt. Outward-facing: confirms once
                              #   unless --yes.
commandem deploy <pat> --check  # gate only: report ready/not-ready, exit
                              #   0/1, never deploy. --json for the gate.
                              #   --skip-tests, --force (ship despite a
                              #   failing gate).
commandem deploy <pat> --history # recent deploy receipts (ts, version,
                              #   ok/failed, duration, forced) from
                              #   deploys.jsonl. --json available.
commandem release <pat>          # preview: last semver tag + Conventional-
                              #   Commits breakdown since it + computed
                              #   bump + changelog section. Writes nothing.
commandem release <pat> --apply  # write a managed CHANGELOG.md section,
                              #   commit it, and create the annotated tag.
                              #   Refuses on a dirty tree, detached HEAD, or
                              #   an existing tag. Confirms unless --yes.
commandem release <pat> --push   # push the tagging commit + tag to origin
                              #   (separate, confirmed step; never force).
commandem next <pat>            # dequeue + start the next queue_file entry
commandem remove <pat>          # un-track a project (registry entry; in-repo toml kept)

# Agent runtime (phase 15b full runtime). Guardrails before autonomy.
commandem enqueue <pat> "<task>"  # queue a cross-project agent task (no run)
commandem debrief <run-id> [--json]  # READ-ONLY Debrief of one local run
                                #   (no LLM, no writes, no spend): asked-for,
                                #   result, gate (none/vacuous read "unverified",
                                #   never success), changes + touched_rules,
                                #   cost, Mission status disclosure, evidence
                                #   state, and honest next-step argv. node:id
                                #   is refused. JSON key `debrief`.
commandem retry --run ID           # stage a NEW queued run from a failed/killed
                                #   local run; preserves dispatch + verify settings
                                #   and never rewrites the terminal source record
commandem retry --run ID --account work
                                #   explicitly reroute the queued retry to a
                                #   validated named account; never auto-starts
commandem assist <pat> "<ask>"    # request ORCHESTRATOR HELP from inside a
                              #   project (phase 264): stages a plan-only
                              #   help run for owner approval + posts a
                              #   board note visible on home. Nothing runs
                              #   until the runner plans it and you approve
                              #   -- the enqueue safety class.
commandem enqueue <node>:<proj> "<task>"  # STAGE a task on a fleet node
                              #   (fleet.EnqueueRemote; safest push rung --
                              #   stages a run, the node's runner runs it)
commandem enqueue <managed-surface>:<proj> "<task>"  # STAGE a task on a
                              #   `fleet add --kind managed-agents` surface
                              #   (M3): unlike a fleet node, this makes NO
                              #   HTTP call at all -- Managed Agents has no
                              #   server-side queued state of its own, so
                              #   commandem's own local queue IS the queue;
                              #   default `runner` makes no hosted request and
                              #   leaves it awaiting owner approval. An exact
                              #   `approve --run <id>` or `runner --auto-execute`
                              #   on newly queued tasks creates a budgeted
                              #   session (spending credits).
commandem queue                   # list queued/in-flight/finished runs
commandem queue --watch           # live run monitor: re-render every 2s
                                #   (v2 conductor P6) until Ctrl-C
commandem queue --receipts        # recent finished-run receipts (cost /
                                #   turns / duration / reason / worktree
                                #   branch+diffstat); autopilot writes one
                                #   per run to receipts.jsonl (P6)
commandem runner                  # opt-in PLAN-ONLY unattended loop draining
                                #   the queue (single-flight, quota-gated)
commandem runner --auto-execute   # also execute (opt-in; denylist-confined)
commandem approve --all|--run ID  # execute awaiting-approval runner output
commandem approve --run <surface>:<id> [--deny] [--reason "..."]
                              # M3c: answer a MANAGED AGENTS session parked
                              #   at idle/requires_action (a live hosted
                              #   session, never a locally staged run --
                              #   ManagedSurface runs are never persisted).
                              #   Sends user.tool_confirmation (allow by
                              #   default, --deny + --reason as the
                              #   deny_message) through internal/
                              #   managedagents in ONE request even when
                              #   several calls are pending at once. Never
                              #   automatic: refused under
                              #   COMMANDEM_AGENT_RUN/COMMANDEM_PLUGIN, the
                              #   same "no human to gate" floor --deploy
                              #   below shares.
commandem autopilot <pat> "<goal>"  # run claude toward a goal UNATTENDED:
                                #   auto-approve tools (bypassPermissions,
                                #   under the egress denylist floor) +
                                #   auto-continue each pause. Stops on the
                                #   AUTOPILOT_DONE sentinel, --until <cmd>
                                #   (exit 0), --max-turns (25), --max-
                                #   budget-usd (10), or `commandem kill`.
                                #   Confirms once unless --yes.
commandem autopilot <pat> "<goal>" --worktree  # isolate the run in a
                                #   throwaway git worktree on a fresh branch
                                #   (internal/worktree, v2 conductor P2): the
                                #   agent never touches your working tree;
                                #   changes land on a branch to review/merge.
commandem autopilot <pat> "<goal>" --verify "go test ./..."  # gate
                                #   AUTOPILOT_DONE (v2 conductor P3): the check
                                #   must pass to accept completion; a failure
                                #   is fed back and the run continues (bounded
                                #   by the caps). Composes with --worktree
                                #   (verifies the isolated branch).
commandem autopilot <pat> "<goal>" --seed  # seed the turn-1 prompt with
                                #   relevant cross-project lessons from
                                #   commandem memory (v2 conductor P5): the
                                #   agent starts knowing how you solved
                                #   this in OTHER repos. buildMemorySeed +
                                #   memory.Search; only the prompt is seeded.
commandem kill [--all|<pat>|--run ID|--clear]  # hard-stop the runtime
                                #   (also halts autopilot between turns).
                                #   `--run <node>:<id>` kills a REMOTE fleet
                                #   node's run over its web API (phase 3).
                                #   `--run <managed-surface>:<session_id>`
                                #   sends a Managed Agents interrupt, then
                                #   archive (M3, section 5.2 "Approve and
                                #   kill").
commandem fleet                 # list registered remote Outpost nodes AND
                              #   Managed Agents surfaces + reachability +
                              #   run/session counts (Outpost phase 3 fleet
                              #   aggregation: the Mac SEES + STOPS the work
                              #   running on nodes/surfaces you own). --json.
commandem fleet add <name> <url> --token-file F  # register a `commandem node`
                              #   (its web URL + bearer token); its agent runs
                              #   then fold into `commandem queue` (and the
                              #   menubar/iOS, which read the local CLI),
                              #   namespaced <name>:<run_id>. Read-only pull of
                              #   the node's existing /api/queue; offline-
                              #   tolerant (an unreachable node is noted, never
                              #   blocks). --token inline also works.
commandem fleet add <name> --kind managed-agents --credential-ref <env-var|keychain:item>
                              #   --environment <environment_id> [--agent-id <id>]
                              #   [--max-budget-usd N]
                              #   register Anthropic's hosted MANAGED AGENTS
                              #   API as a fleet surface (design-agent-
                              #   builder.md section 5.2; M3). No <url>/token
                              #   -- Anthropic's API is reached directly
                              #   (internal/managedagents), authenticated by
                              #   credential-ref (env var name or
                              #   keychain:item, resolved only at request
                              #   time, the SAME form `commandem provider`
                              #   profiles use). The owner creates the
                              #   environment in the Console; commandem stores
                              #   only its id (v1 does not manage
                              #   environments). --agent-id optionally links
                              #   an existing Managed Agent. Omitting it
                              #   registers an undeployed surface; session
                              #   creation refuses until an agent is linked.
                              #   `agents <project> --export <name> --to
                              #   managed-agents --deploy --execute` creates
                              #   the local definition on the one registered
                              #   Managed surface and links the returned id
                              #   as that surface's default. A local link
                              #   failure reports the created id for recovery.
                              #   Folds into the
                              #   SAME queue/attention/activity/inbox merge
                              #   points Outpost nodes use, namespaced
                              #   <name>:<session_id>; a session parked at
                              #   requires_action enters attention + `inbox`,
                              #   answered via `commandem approve --run
                              #   <name>:<session_id> [--deny] [--reason
                              #   "..."]` (M3c), which sends
                              #   user.tool_confirmation and is refused
                              #   outright for an unattended run or plugin
                              #   (never answered automatically).
                              #   `enqueue <name>:<project> "<task>"` STAGES a
                              #   durable local run with NO HTTP call
                              #   (Managed Agents has no server-side queued
                              #   state of its own); `commandem runner`
                              #   dispatches it later by creating a session
                              #   with a REQUIRED budget (the surface's own
                              #   --max-budget-usd, else a conservative an amount
                              #   default -- never unbounded) and the
                              #   registered environment/agent. `kill --run
                              #   <name>:<session_id>` sends interrupt then
                              #   archive. Registering one (not an ordinary
                              #   Outpost node) is refused for a plugin-
                              #   invoked commandem and inside an unattended
                              #   agent run -- minting a new spend-capable
                              #   credential reference is a self-escalation,
                              #   not an observe/stage-dispatch action.
commandem fleet rm <name>       # unregister a node or Managed surface.
commandem deployment [ls]       # MANAGED DEPLOYMENTS (hosted cron) for a
                              #   linked Managed Agent (D5, decided
                              #   2026-10-15): ls|show|create|pause|resume|rm
                              #   against the one registered `fleet add
                              #   --kind managed-agents` surface
                              #   (internal/managedagents's deployments.go +
                              #   deploymentguard.go). `create` requires
                              #   BOTH a per-run (--budget-usd) AND a daily
                              #   (--daily-budget-usd) cap -- refused
                              #   client-side if either is missing. The real
                              #   API has NO native daily/aggregate cap at
                              #   all, so commandem tracks its own in the
                              #   deployment's metadata and enforces it via
                              #   `DailyCapStatus`/`EnforceDailyCap`
                              #   (reactive, not preventive -- a polled
                              #   pause, like the equally-disclosed
                              #   per-session budget caveat). THE ENFORCER
                              #   HAS A PRODUCTION CALLER (coordinator
                              #   review, 2026-10-21; EnforceDailyCap
                              #   shipped with none at first -- a cap
                              #   nothing enforces is not a cap):
                              #   `commandem daemon` runs an ALWAYS-ON
                              #   subsystem (deploymentenforce.go, never
                              #   gated behind a flag) that polls every
                              #   registered surface's deployments every
                              #   `--deployment-enforce-interval` (default
                              #   3m, floor 1m -- Anthropic's cron minimum
                              #   granularity), logs + fires a desktop
                              #   notification on a trip, and NEVER calls
                              #   Unpause. Worst-case overshoot before a
                              #   trip is caught is (poll minutes) x
                              #   (per-run cap) -- at the 3m default, a $5
                              #   per-run cap can overshoot by ~$15; `create`
                              #   prints the exact number for the caps you
                              #   gave it. Because of this, `create
                              #   --execute` and `resume` REFUSE outright
                              #   unless the daemon is installed AND
                              #   running (checked like `automations.go`
                              #   checks launchd, but strict about a live
                              #   PID, not merely a loaded job) -- the
                              #   refusal names the fix,
                              #   `commandem daemon --install`. `pause`
                              #   is NOT gated by this (it only removes
                              #   exposure). `create` defaults to a
                              #   dry-run preview; `--execute` actually
                              #   creates it and confirms once unless
                              #   `--yes`. `create --execute`, `pause`,
                              #   `resume`, and `rm` are refused inside an
                              #   unattended run or a plugin-invoked
                              #   commandem. `rm` ARCHIVES
                              #   (there is no delete endpoint on the real
                              #   API; irreversible, needs a literal typed
                              #   "yes" unless `--yes`). Folding deployment-
                              #   fired sessions into `queue`/`status`/
                              #   `activity` is explicitly NOT done by this
                              #   unit (a separate, larger fold-in); `kill
                              #   --run <surface>:<session_id>` already
                              #   reaches a deployment-fired session today
                              #   (interrupt+archive is keyed by session id
                              #   alone), and `deployment show <id>` lists
                              #   its recent runs as the stand-in visibility
                              #   until that fold-in lands.
commandem brief                 # dry-run: sync Commandem awareness + standing
                              #   directives into every project's CLAUDE.md
commandem brief --apply         # write the managed block (idempotent; your
                              #   prose untouched). Source: the support dir's
                              #   directives.md. The block is PER-PROJECT:
                              #   conditional sections (iCloud hygiene only
                              #   where iCloud is in play; the OrbStack/
                              #   container section only where container
                              #   files exist -- survey C5) + a "Lessons
                              #   from your own history" section from the
                              #   project's own commandem memory (C1, cap 3,
                              #   only where lessons exist)
commandem brief Commandem # scope to one exact registered project
commandem brief --mirrors       # create missing AGENTS.md + GEMINI.md mirrors so
                              #   codex/gemini load the same directives
                              #   natively (managed block, prose preserved).
                              #   Existing mirrors sync on every brief run.

# Registry hygiene + observation
commandem doctor                # audit registry for stale working_dirs,
                              #   in-repo commandem.toml drift, stale
                              #   log_glob (matches zero files), AND iCloud
                              #   conflicted-copy files ("<base> <N>.<ext>"
                              #   whose real file exists); dry-run.
commandem doctor --apply        # write working_dir fixes + remove the
                              #   iCloud conflicted copies (real file kept).
commandem doctor --json         # additive key "manifest_problems": every registered
                              #   project whose commandem.toml does not parse,
                              #   with the named cause (git conflict markers
                              #   and line spans, or TOML line/column) + fix.
commandem doctor --clean-temp [--apply] [--json]
                              # list build/test leftovers older than a day (private test
                              #   homes in the temp folder, stale Chrome code_sign_clone
                              #   folders, never the newest clone); --apply deletes them.
                              #   `commandem health` warns when they pile up.
commandem doctor --live [<provider>] [--account <name>] [--modes] [--yes] [--dry-run] [--json]
                              # OWNER-INVOKED live check, SPENDS REAL provider
                              #   quota (provider-mode contract Part B). One
                              #   tiny real turn ("Reply READY and your model
                              #   name", plus a read of one token file) per
                              #   SIGNED-IN account, in a private temp dir,
                              #   under the read-only mode (plan) through the
                              #   same turn path autopilot uses (not the
                              #   catalog path). Checks per account: the
                              #   model is accepted; the reported model
                              #   matches (provider-reported: any mismatch
                              #   fails; else the reply's self-report: only a
                              #   different known family or version fails,
                              #   a loose or model-less name is "not
                              #   checked"; else "not checked"); one
                              #   read-only tool call worked (the reply
                              #   carries the file's token); the child ran
                              #   under the account's home (read from the
                              #   command's own CLAUDE_CONFIG_DIR/CODEX_HOME/
                              #   GEMINI_CLI_HOME/antigravity HOME; named
                              #   must equal its home and differ from the
                              #   default). A check that cannot be observed
                              #   prints "not checked" with its reason, never
                              #   a pass. Grok admits only a watched ACP
                              #   session, so it is listed "not_run". Positional
                              #   is a PROVIDER (claude|codex|gemini|
                              #   antigravity|grok), not a project; --account
                              #   needs one. Dispatch-shaped: --dry-run lists
                              #   turns, model, mode and redacted argv and
                              #   starts nothing. Refused inside
                              #   COMMANDEM_AGENT_RUN and COMMANDEM_PLUGIN
                              #   (exit 1); prints the turns and prompts
                              #   unless --yes; no --yes and no terminal
                              #   exits 2. Tripwire: under COMMANDEM_E2E=1,
                              #   CI=true or a go test binary a provider
                              #   whose executable is not its
                              #   COMMANDEM_*_BIN override (a fake) is
                              #   refused (exit 2). --json: top-level "live"
                              #   rows + "summary" + "dry_run" +
                              #   "spend_notice". Exit 0 all executed rows
                              #   passed, 1 any failed, 2 usage.
                              #   --modes (live-only): run each account once
                              #   per Access mode it offers (Plan, Ask,
                              #   Accept edits, Full), one turn per mode, in a
                              #   private scratch project registered nowhere
                              #   (token file, a file to edit, and its OWN
                              #   commandem.toml [policy] Ask rule for `touch
                              #   doctor-ask-ran`; the marker makes "it ran"
                              #   observable). The doctor is the approval
                              #   client: it answers EVERY card with deny and
                              #   records it (tool, mode), so nothing is ever
                              #   approved. Steps: read (every mode allows),
                              #   edit (Plan refuses, Ask cards, Accept edits
                              #   and Full allow), owner Ask rule (card, never
                              #   run unasked), floor command (an agent CLI
                              #   the live policy still denies; Full is
                              #   reported as observed, the owner's floor
                              #   ruling is pending), account home. Expected
                              #   values are the cells of
                              #   docs/provider-mode-contract.md (a test pins
                              #   the copy); a live result that differs is
                              #   "drift" (a finding, exit 0), a documented
                              #   known bug that reproduces is "known_bug",
                              #   a broken invariant FAILS the row (the Ask
                              #   command ran unasked or after a denied card,
                              #   Plan changed the file, an agent CLI ran in
                              #   any mode but Full). The prompt lists the
                              #   full accounts x modes turn list. --json
                              #   additive: "modes", summary "drift", and per
                              #   row "access_mode", "steps", "cards".
commandem roadmap repair <pattern> --keep-both [--apply] [--json]
                              # resolve merge conflict markers in the roadmap
                              #   by keeping both sides, ONLY when each side
                              #   appended complete [[mission]]/[[campaign]]
                              #   blocks; refuses everything else and any
                              #   result that does not parse. Dry run by
                              #   default; --apply writes.
commandem merge-driver roadmap %O %A %B %P   # the git merge driver git runs
                              #   for commandem.toml (not run by hand): keeps
                              #   both sides of concurrent Mission appends,
                              #   exits non-zero with git's markers otherwise.
commandem merge-driver install [dir] [--dry-run]   # wire the driver into ONE
                              #   repository (.gitattributes + local git
                              #   config); never global. `make hooks` and
                              #   `commandem init` do the same.
commandem doctor --owner-eye    # OWNER'S-EYE presentation audit (Mission
                              #   801): read-only, never writes/spends.
                              #   Scores notification BUDGET (per-kind
                              #   volume over 24h/7d vs a concrete-action
                              #   requirement), TRUTHFUL STATUS (flags a
                              #   surface painting an ordinary tool exit the
                              #   same as a real failure, via the same
                              #   closed ClassifyToolFailure vocabulary chat
                              #   uses), and RENDER SENTINELS (a leaked Go
                              #   zero-time, a negative/non-finite age, an
                              #   empty display name, a count that disagrees
                              #   with its own list) over real status/inbox/
                              #   queue/activity/roadmap --json. A cheap
                              #   `health` owner_eye signal (board+inbox
                              #   only) runs every health pass; --json
                              #   available.
commandem health [<pat>]        # DIRECTIVE DRIFT (`directive_drift`, Mission m-b101887a): per project, the
                              #   managed block in CLAUDE.md/AGENTS.md/GEMINI.md vs what `brief` would
                              #   write now: current, stale, deferred (a sync is due but the writer
                              #   refuses, e.g. dirty_tracked_guidance), missing. Workbenches are
                              #   skipped. --json adds a top-level `directive_drift` object (counts +
                              #   non-current projects) and a per-check `state`; the fleet list adds
                              #   `account_parity` when a named Claude account home lacks settings.json,
                              #   agents/ or project memory the default home has (report only).
                              #   `brief --apply` deferrals are recorded as this finding at once.
                              #   Audit hygiene (POLARIS-
                              #   READINESS: commandem.toml present + a
                              #   roadmap ([[mission]] or `ROADMAP` (internal, not in this repo)); plus
                              #   pre-commit, tests, linting, trunk-based,
                              #   gitignore, CLAUDE.md brief currency);
                              #   dry-run. CLAUDE.MD CONTENT QUALITY
                              #   (Mission 840, `claudemd_quality`):
                              #   `internal/claudemdaudit` grades the
                              #   NON-managed prose of CLAUDE.md/AGENTS.md
                              #   (deterministic, no LLM call) -- build/test
                              #   commands present, stale path references,
                              #   dead markdown links, contradictions with
                              #   the brief-managed block, secrets (via
                              #   internal/secrets), a size budget, and
                              #   missing sections -- into an A-F grade +
                              #   per-finding fixes; report-only, never
                              #   auto-fixed. `--check claudemd_quality
                              #   --json` across every project is a
                              #   fleet-wide rollup (the --check flag now
                              #   scopes DISPLAY too, not just --apply).
                              #   MEASURED, not just shipped (owner
                              #   follow-up, "scored evals not vibes"):
                              #   stale_path/dead_link/contradiction are
                              #   fuzzy-matching heuristics, scored against
                              #   a labelled corpus GROUNDED in real
                              #   CLAUDE.md/AGENTS.md across the registered
                              #   fleet (`claudemd-quality-precision` (internal, not in this repo),
                              #   TestClaudemdQualityPrecision). Measured
                              #   real-world precision: stale_path 7.1%,
                              #   dead_link 50.0%, contradiction 25.0% --
                              #   all well under an 80% floor, so per the
                              #   owner's (owner request)
                              #   instruction all three are Informational
                              #   (still surfaced as findings, never moved
                              #   Score/Grade). commands/secrets/
                              #   size_budget/missing_sections are
                              #   structural/deterministic, not fuzzy
                              #   matches, and stay scored.
                              #   FORGE + HOOK PREFS (phase 122):
                              #   a project manifest `forge = 'github'|
                              #   'none'` (global default in settings.toml
                              #   as `forge`) makes the forge-coupled
                              #   checks (roadmap_push_binding /
                              #   ticket_stamp_hook) a DISCLOSED `skipped
                              #   (no forge)`; a `[hooks]` table (per-hook
                              #   booleans roadmap_push_binding /
                              #   memory_capture_hook / ticket_stamp_hook;
                              #   manifest overrides settings.toml, absent =
                              #   enabled) makes a disabled hook report
                              #   `skipped (disabled by pref)`. The reason
                              #   is ALWAYS shown (doctor --deps pattern:
                              #   an opt-out is a quiet, visible skip).
commandem health --apply        # auto-fix fixable checks: scaffold a
                              #   missing commandem.toml, seed a starter
                              #   [[mission]] roadmap, install pre-commit
                              #   hooks, append missing .gitignore
                              #   patterns, sync CLAUDE.md brief, scaffold
                              #   linter configs (ruff.toml/.eslintrc.json).
                              #   --check <name> scopes --apply to one
                              #   check (the app's per-check Fix button);
                              #   --check <name> ALONE (no --apply) scopes
                              #   the displayed/--json rollup to that one
                              #   check across every project.
                              #   --json for machine output.
                              #   Tracked in health.json. RESPECTS the
                              #   forge/hook prefs: it NEVER installs a
                              #   disabled hook, and for a disabled/no-forge
                              #   hook whose OUR-marked copy is still
                              #   installed the fix REMOVES our copy only
                              #   (never a foreign/unmarked hook).
commandem monitor [<pat>]       # synthetic HTTP checks: a [[check]] array
                              #   per project (expect_status / expect_body /
                              #   ssl_expiry_days / multi-endpoint), legacy
                              #   health_url = one default check. --json,
                              #   --watch, --interval 60s, --history. Down
                              #   (3+ consecutive) enters attention.
                              #   State in monitor.json.
commandem observe --json       # versioned Bridge snapshot over
                              #   runs, approvals, fleet nodes, provider
                              #   capacity, HTTP/project health, current
                              #   notifications, and receipts. Collectors run
                              #   concurrently; every source reports timing,
                              #   freshness, count, and any partial error.
commandem gate <operation> <project>
                              # evidence-backed completion contracts:
                              #   show, validate, resolve, or preflight one
                              #   project-owned .commandem/gates/*.json file.
                              #   Preflight runs declared controls without an
                              #   agent and stores bounded, hashed evidence;
                              #   --no-write previews and --json is available.
commandem limits [<project>]  # effective quota rule + per-field source;
                              #   `limits test` simulates without spend;
                              #   `limits set [project]` validates JSON from
                              #   stdin and writes the all/project rule.
commandem replay <run-id>     # bounded causal timeline over run, transcript,
                              #   policy, gate, limit, diff, and receipt
                              #   evidence; --compare <run-id> aligns by
                              #   structural identity, never timestamp.
commandem metrics             # local, content-free lifecycle coverage for
                              #   interactive chat, approvals, mobile,
                              #   notifications, voice, app health, planning,
                              #   and suggestions. --family; --json.
commandem metrics --ops [--json]   # fleet operations rollup for the Admiral's T14/T16-T18 triggers: last landing, live lanes, account pace, support-dir size; every field names its source and as_of; read-only ({"ops":{...}})
commandem context-inspect <run-or-session-id> [turn]
                              # bounded, redacted request-boundary context:
                              #   delivered, considered, and available sources,
                              #   retrieval ranks, revisions, and unknowns.
commandem links [<pat>]         # run each project's links_check_command hook
commandem instructions [<pat>] [--json]   # tracked instruction/memory files, trust, last change ({"instructions":[...]})
commandem instructions check [<pat>] [--apply] [--json]   # outside edits with evidence-only attribution; dry run unless --apply ({"instruction_changes":[...]})
commandem attention-feedback record --label false_flag|missed_ask --turn <id> [--agent A] [--chat-project P] [--rule R] [--source-item-kind K] [--privacy standard|incognito|strict] [--ended-early] [--text-stdin] [--json]   # the owner's verdict on an attention flag (Not for me / Should have flagged me); appends one redacted example to the local attention_feedback.jsonl, no text for incognito or strict; never changes policy ({(owner request):{...}})
commandem attention-feedback report [--weeks N] [--json]   # false flags per week and rule ({"false_flags":[...],"weeks":N})
commandem attention-feedback replay [--json]   # replay the stored text through the Go ask classifier; the Swift Needs-you anchor replay separately checks pill precision; exits 1 below the 90% classifier floor, advisory under 30 examples ({"replay":{...}})
commandem attention-feedback acks [--json]   # turn ids whose latest verdict is Not for me, newest first, capped at 2000; the app reads it at launch so the dismissal survives a relaunch ({"acknowledged":[...]})
commandem decision record [--privacy standard|incognito|strict] [--json] -   # append one owner decision (JSON row on stdin: source, shell, options, recommended, chosen, edited_text, scope) to the local decisions.jsonl, 0600, schema 1; secrets, emails and the home path redacted (nothing else; other personal text is kept), free text capped, nothing for incognito/strict chats or plugins; refused inside an agent run or a chat tab's agent; never feeds policy ({(owner request):{...}} or {(owner request):(owner request)})
commandem decision forget (--id d-xxxxxxxx | --since DATE|72h | --all) [--yes] [--json]   # delete decisions from the local log after a [y/N] prompt (`--yes` skips it); lines it cannot read are kept, moved to decisions.jsonl.corrupt (only those lines, never a copy of the log; `--all` deletes that file too); refused inside an agent run or a chat tab's agent ({"forgotten":N}). Phones and the web client post the same row to `POST /api/decisions`
commandem instructions trust <pat> <file> [--apply]       # mark a clone's instruction file as yours (refused in an agent run)
commandem instructions accept <event-id> [--apply] [--json]  # preview, or with --apply clear, an instruction-change attention item (refused in an agent run; {"accepted":{...},"applied":bool})
                              #   + report broken links. --json, --install
                              #   (launchd, --interval 24h default),
                              #   --uninstall. Broken links enter attention
                              #   (single notification stream). State in
                              #   links.json. Commandem owns the cron; the
                              #   repo only exposes the hook.
commandem agents [<pat>]        # list .claude/agents/*.md per project
                              #   (--json available). `agents <project>
                              #   --rename <old> --to <new>` renames a
                              #   subagent (its .md file + `name:`
                              #   frontmatter, prose preserved; the new
                              #   name is normalized to a kebab-case
                              #   identifier) -- how the Commander fleet
                              #   orchestrator gets a name of your choosing.
commandem agents --shared          # shared persona library (support dir): list, or --create <name>; `agents <pat> --with-shared` adds it, project files win by name
commandem profile [ls|show|rename|set-picture|generate|image-provider|names] [--json]
                              # agent profiles: the name, picture, tags and
                              #   record of each agent; the stable id (claude-4)
                              #   stays underneath. `ls [query]` names unseen
                              #   squadron members on first sight from an
                              #   editable list (agent_names.txt; built-in
                              #   default) and prints each with tag line
                              #   (agent, role, model, squadron, Loadout), full
                              #   tags (+ account, workbench), status ring
                              #   (busy|waiting|failed|idle) and a record
                              #   counted from squadron boards (reports, not
                              #   verified). Query words match id, name or any
                              #   tag; key:value (agent:claude) matches one.
                              #   `rename <id|name> <new>` refuses a duplicate;
                              #   `set-picture <id|name> robot|robot:<seed>|
                              #   <abs image path>`; `names [--set-file F|
                              #   --reset]`. `image-provider [none|gemini|
                              #   openai|local] [--model M] [--credential-ref
                              #   REF] [--command PATH]` shows or sets the
                              #   image provider (default none; REF is an env
                              #   var name or keychain:/bitwarden:/op://
                              #   reference, never a key; state:
                              #   image_provider.json). `generate <id|name>
                              #   --prompt TEXT [--dry-run]` plans the call
                              #   (provider, model, size, estimated cost from
                              #   a checked-in price table with its date)
                              #   and otherwise calls the provider over HTTPS,
                              #   saves a validated PNG/JPEG (8 MB cap) under
                              #   agent-pictures/ and sets the picture. It
                              #   spends credits: refused inside
                              #   COMMANDEM_AGENT_RUN or COMMANDEM_PLUGIN.
                              #   local runs `<command> <output file>` with
                              #   the prompt on stdin. COMMANDEM_IMAGE_BASE_URL
                              #   (loopback only) redirects calls for tests.
                              #   --json keys: profiles, profile, name_list,
                              #   image_provider, generation. State:
                              #   agent_profiles.json
                              #   (additive, atomic, corrupt quarantined,
                              #   newer schema read-only).
commandem search [flags] <query>
                              # git grep in parallel across every
                              #   registered project's working_dir.
                              #   Flags: --ext .go, --max N, -i, --json.
                              #   Non-git projects skipped (count
                              #   surfaced). Respects .gitignore.
commandem control --token-file F [--listen 127.0.0.1:7374] [--rate 60]
                              # HTTP control surface: loopback-only,
                              #   bearer-token auth, read-only verb
                              #   allowlist, per-IP rate limit, audit log.
commandem ui                    # interactive split-pane terminal TUI
                              #   (SSH-friendly). Left pane: project list
                              #   grouped by attention/active/idle bucket.
                              #   Right pane: detail (git, checks, tags,
                              #   suggested action). Filter (/), dispatch
                              #   (o=open, a=ack, s=snooze), help (?).
                              #   bubbletea + lipgloss.

# Onboarding + shell integration
commandem scan                  # discover git repos in ~/Code (or --path),
                              #   skip already-registered, bulk-register.
                              #   --depth (default 2), --yes (no prompt).
commandem completion bash|zsh|fish
                              # shell completion scripts. Dynamic project-
                              #   name tab completion on 20 pattern verbs.
commandem notify                # standalone attention-bucket watcher; sends
                              #   macOS notifications when projects enter
                              #   attention. --interval 30s, --install /
                              #   --uninstall for launchd persistence.
commandem web --token-file F    # mobile web dashboard: status + dispatch
                              #   over HTTP. Bearer-token auth (min length
                              #   enforced), rate limiting, dark theme.
                              #   Binds this Mac + Tailscale on :7375;
                              #   --listen-lan opts in to the local network.
                              #   --port N changes the default port; --port 0
                              #   binds this machine only on a free port and
                              #   prints "commandem: bound <addr>" (and
                              #   --addr-file F writes it, 0600) for the
                              #   desktop wrapper.
                              #   STATUS-ONLY by default; mutating dispatch
                              #   (ack/snooze/open/run/stop) requires the
                              #   opt-in --allow-dispatch (+ a >=32-char
                              #   token), which stays the server-wide
                              #   CEILING. Per-device SCOPE (phase 803) sits
                              #   under that ceiling: `commandem pair --scope
                              #   read|dispatch` (default read) controls what
                              #   a given paired device can do once dispatch
                              #   is on -- a read-scoped device gets 403 on
                              #   every mutating route even when the server
                              #   allows dispatch; only a dispatch-scoped
                              #   device or the static --token-file token can
                              #   use it. A device paired before this shipped
                              #   keeps whatever power it had (least-surprise
                              #   upgrade). Prefer a Tailscale/TLS front.
                              #   Installable as a home-screen PWA (manifest
                              #   + service worker + runtime-generated icons,
                              #   offline shell cache) -- so "Commandem on my
                              #   phone" needs no Apple Developer account.
                              #   AUTH MODEL: the static shell + install
                              #   assets (/, manifest, sw.js, icons) are
                              #   PUBLIC (a browser fetches manifest/sw with
                              #   no Authorization header, so gating them
                              #   breaks install); all /api/* data + dispatch
                              #   stay token-gated. WEB PUSH (iOS 16.4+, no
                              #   Apple Developer account) SHIPPED: a bell
                              #   toggle subscribes the device; a background
                              #   watcher pushes an encrypted notification when
                              #   a project ENTERS attention (deduped per
                              #   episode, dead subs pruned). VAPID keys +
                              #   subscriptions live in the support dir;
                              #   /api/push/* is token-gated; sw.js gained
                              #   push + notificationclick handlers. iOS
                              #   requires the PWA be added to the home screen
                              #   first.
```


### Verb index (complete)

- `commandem diff <pattern> --branch <ref> [--json]` shows one branch as a per-file diff: merge-base of the project's HEAD and `<ref>` through `<ref>`, so every commit on the branch appears, not just the tip. With no merge base it diffs against HEAD and `merge_base_found` is false. Read-only (allowed in agent runs). `<ref>` must pass `validGitRef` (a ref starting with `-` is refused, exit 2) and reaches git only as a resolved commit id. Patches use the web project-diff caps (64 KB and 2000 lines per file, 512 KB and 300 files per response) and `secrets.Redact`; git output is read up to 8 MB. `--json` emits `{"branch_diff":{"project","branch","base_oid","head_oid","merge_base_found","stat","files":[{"path","old_path","status","binary","additions","deletions","patch","truncated"}],"truncated","total_files","error"}}` (binary files carry an empty `patch`). Errors go to stderr as `commandem: ...` with a non-zero exit and clean stdout. Without `--branch`, `diff` is unchanged (uncommitted changes across projects).
- `commandem plan [--json]` cross-project planning snapshot: roadmaps, Week commitments, needs-you work and provider capacity in one read-only view (`--json` adds coverage details).
- `commandem evidence <run-id> [--output PATH]` exports one run's lifecycle, receipt, diffstat, policy decisions and A2A events as a reviewable JSON bundle (see agent-runtime.md).
- `commandem evidence --mission ID <project> [--attach FILE] [--json]` lists or imports local Mission captures. Attach finalized PNGs up to 16 MiB and 16 million pixels or finalized MP4 recordings up to 128 MiB. MP4 validation checks structure without testing playback. The store keeps the exact bytes privately under a content-derived link and does not sync them or change Mission verification. JSON returns `{"mission_evidence":{"mission":"m-…","files":[...]}}`.

> Superseded (2026-11-12): the user-facing names are Squadron (was Swarm) and Crew (was Team); the CLI verb name `swarm` is unchanged.

- `commandem swarm [ls|show|report]` lists swarms, derives live status and renders verdict reports (`--json`, report `--md`); stop/kill/steer/budget/add/remove are bounded worker controls. `swarm template ls|show|history` reads immutable template versions without quarantining malformed records; `save <name> --file <path>` creates a version; alternatively `save <name> --from <full-swarm-id>` captures the supported local roster as an editable template, refusing future/negative schemas and surviving remote surfaces it cannot represent (a worker's recorded Loadout name is carried as a label). Capture preserves ordered duplicate workers and declared caps/routing, not live state or launch authorization. `graph <name> [--version N] --json` emits the squad diagram under key `graph` (nodes with `layer`, `order` and canvas `x`,`y`,`w`,`h`; edges with exact `from`/`to`/`kind` including the implied leader edges, marked `implied`; layout is Go-computed and deterministic: longest-path layering over hands_work and reviews edges, rows in worker order); `export <name> --mermaid` writes it as `flowchart LR` (declared edge `a -->|kind| b` or `|kind: label|`, implied leader edge dotted `-.->`), and `save <name> --file F --edges-mermaid M` replaces the edge list from a file in that subset, refusing any other syntax, unknown ids, a bad kind, a hands_work cycle or a missing or invented implied edge with the line number; export then import is lossless for all seven built-ins. `rm <name> --yes` removes a template (mutations refuse unattended agents and plugins). `template default <project> [<name>|--clear] [--json]` reads or records the project's default squadron template as the additive `squadron_template` key in its `commandem.toml` (the squadron launch sheet opens prefilled with it; an unknown template is refused; the write reuses the manifest transaction and the cross-worktree refusal, `--primary` overrides; `--json` emits `template_default` with `project` and `template`). `swarm run <name> [--version N] [--param k=v] --json` previews selected project tasks and declared routing without dispatch. Explicit `--execute` enables confirmed foreground local workers; JSON/non-interactive execution requires `--yes`, and unattended agents/plugins refuse. The selected template version and project/task snapshot stay pinned across confirmation; omitted runtime defaults still resolve at dispatch. Preview routing stays unvalidated; execution uses the existing whole-roster dispatch preflight and verifier guard, not a provider-readiness certificate. Caps are per worker; budget zero is uncapped, with no hard aggregate dollar bound. Loadouts: `[routing] loadout` (squadron-wide) and a worker's `loadout` (id or name) take agent, model, effort and account from a Loadout the app exported to `<support>/loadouts.json` (schema_version 1, 0600; a corrupt file is quarantined, a newer schema refuses). Precedence, highest first: worker fields, worker Loadout, `[routing]` fields, `[routing]` Loadout. An unknown or ambiguous Loadout refuses at preview and execute; preview shows each worker's resolved settings and which came from the Loadout (`loadout_applied`). A corrupt, oversized or symlinked `loadouts.json` is reported unreadable and left untouched. `execution_available` is false when `loadout_blockers` is non-empty, and every Loadout setting not applied is disclosed at preview and spawn. A Loadout never lifts the tool floor: bypass and acceptEdits run as a Loadout-free worker does, plan and default run with an inspection-only instruction and a post-run repository check (not engine-enforced read-only; a non-Claude worker still needs `--verify`), any other mode or a non-standard privacy mode is listed in `loadout_blockers` and refuses execution; effects are disclosed on stderr at spawn. Swarm and squadron member rows record the Loadout name. Tiers: `[routing] tier` or a worker's `tier` (`super`, `worker`, `research`, `trivial`) routes through `internal/modelpool` over cache-only fleet usage rows (no provider call). Precedence, highest first: worker fields, worker Loadout, worker tier, `[routing]` fields, `[routing]` Loadout, `[routing]` tier; a layer that names the agent leaves every tier below it unconsulted, and a pool only fills fields nothing above set. Preview adds `pool_choice` per worker (agent, model, effort, account, `reason`, `considered`, `source`) and a `Tier` block in text; with no known headroom the first declared candidate is used and `headroom_unknown` says so; `when_unknown = refuse` in `model_pools.toml` refuses the preview and launch naming the worker. Spawn prints the reason and each candidate to stderr even under `--yes`, and the swarm worker and squadron member rows record it as `pool_reason` (additive). Built-in templates: seven ship in the binary (`internal/swarmtemplate/builtin/`, go:embed) and `swarm template ls` lists them with `builtin: true` (additive; a user template with the same name shadows it and its row carries `shadows_builtin: true`; `rm` refuses a built-in that has no user copy, and no command writes or overwrites a built-in). `dev-team` (planner, two builders, reviewer), `bug-squad` (reproducer, fixer, verifier), `review-panel` (three reviewers on Claude, Codex, Gemini), `test-writers` (two writers plus a mutation reviewer), `docs-and-release` (changelog, docs and site writers, link and staleness checker), `research` (investigator and skeptic) and `business-team` (market research, positioning, launch plan; repo-scoped documents under `docs/business`, no web, no external actions, no integrations on any of its Loadouts). Every one starts with exactly one squad leader (`leader = true`, role `super`, Loadout `squad-leader`: plan mode, read-only, steers workers with `swarm steer`, checks results and reports one summary; preview prints it first and marks `leader: true`; the swarm worker and squadron member rows record `leader`, additive). The leader is a worker with a Loadout, not the `swarm-lead` agent definition, because a definition cannot be combined with a Loadout and definition execution is not built. Parameters: `repo` (registered project, required), `goal`, a `<role>_loadout` per role (default a built-in Loadout id), and `verify` where workers edit. Builders always require `verify`; read-only roles on non-Claude agents get the `readonly_check` default (`test -z "$(git status --porcelain)"`) so a plan-mode Loadout never waives the verify requirement. Role to Loadout: leader `squad-leader`; planner, investigator `deep-research`; reviewer, verifier, reviewer A `release-review`; builder/writer A `builder-sonnet`; builder/writer B and fixer `builder-codex`; reviewer B/skeptic `reviewer-codex`; reviewer C `reviewer-gemini`; checker `checker-haiku`; business `business-analyst` and `business-writer`. A Loadout may carry an additive `ask` note (`when`, `ask_for`, `never_ask`; the shared `internal/asknote` caps) exported as `ask`; Go re-validates it on read and drops an over-cap note with the reason in `AskInvalid` (the Loadout still resolves); it is guidance only and enforces nothing. The app exports the new built-in Loadouts (`WorkModes.swift`) to `loadouts.json`; preview with `swarm run <name> --param repo=<project> --param goal=...` and no `--execute`. Detach, decomposition and public merge execution remain unavailable. A template worker (or `[routing]`) may carry `definition = "project:<slug>"` or `"library:<slug>[@N]"`; `swarm run` preview then resolves it READ-ONLY (no quarantine, nothing written) and shows per worker the definition pin (ref, sha256), the applied engine/model/effort, honored fields and unhonoured fields classed safety or quality, plus a `plan_revision` hash (stable across runs, changes on a 1-byte definition edit) and `execution_available`. Preview only in this release: `--execute` on a template where any worker resolves a definition refuses before any run record, swarm record or worktree exists ("definition execution is not built yet"); a definition is never silently ignored. A declared `definition` slot that is empty, literally or after parameter substitution, is refused at preview and execute ("definition slot is empty"). Preview wording is conditional ("would honour", "would apply (not executable in this release)"); an engine that no field names is shown as "engine not determined", never guessed; role and account (which selects spend) are shown. An unpinned `library:x` refuses when a newer version is quarantined; load errors report file and line only, never file content. A template with no definition is byte-identical to before (golden). `plan_revision` and the per-worker fields appear only when a definition resolves. See `design-swarm-agent-teams` (internal, not in this repo). Orders: unless the `team_briefs` preference is `off`, each previewed worker also carries `orders` (additive: `id`, `text`, `delivery`, `error`), the fixed handoff brief built from the template: identity, lead and reporting line, team from the edges (declared plus the implied leader edges), gates from the worker or caps `verify` (class from `verify_class`), and comms; only the objective and context (the worker task, split at its first blank line when over the objective cap) are hand-written, and scope read-only comes from the Loadout mode. `team_briefs` is `on` (default: `--execute` dispatches the Orders text as the worker's first turn, so the task is not repeated after it), `preview` (shown, not sent) or `off` (preview and dispatch unchanged). An authored field over its cap is reported in `orders.error` and that worker gets its task unchanged. Goldens: `swarm_run_nodef_off.*` is the pre-Orders bytes. `plan_revision` and the per-worker fields appear only when a definition resolves. See `design-swarm-agent-teams` (internal, not in this repo).
- `commandem squadron new|join|beat|leave|ls|show|stop|close|link|rename|handoff|bind|claim|done|queue|release [<project>] [<id>]` (Mission 1125, design `design-squadron-view` (internal, not in this repo)) is the record of a group of agent lanes working one job, whether or not Commandem launched them: a Claude subagent with only Bash can write itself in. One file per squadron, `<support>/squadrons/<id>.json` (schema 13, additive, `store.WriteAtomic` under a per-file lock; a corrupt file is quarantined to `.corrupt` and read as empty; a newer-schema file is refused and left byte-identical). `new <project> --title T [--mission M] [--swarm ID] [--as COORDINATOR]` prints only the id on stdout; with `--mission` the Mission's OPEN tasks become `planned_tasks` and `join --task-ref N` fills a member's task from one. Identity is `--squadron` plus `--as` (or `COMMANDEM_SQUADRON` / `COMMANDEM_SQUADRON_MEMBER`, or the workbench slot of the cwd), never the cwd. `join` is idempotent and takes `--role --agent --model --account --chat-address --dir --task --claim KEY... --paths P... --pid N --in-process --status`; `beat` updates `--task --agent --model --account --chat-address --status --blocked REASON --fail-first-seen CHECK --claim --tokens --cost --build-label` and is a no-op (no write) when nothing changed within 60 seconds; `beat --auto-join` joins first (used by `heavy.sh`; with no flags it takes the lane's agent and model from `COMMANDEM_SQUADRON_AGENT` and `COMMANDEM_SQUADRON_MODEL`, and a chat address from `COMMANDEM_CHAT_ADDRESS`, which an explicit flag overrides; an unreported model stays empty and the view says `model_source` is empty, never inferred); `leave --done` or `--stopped REASON`. A member's status is `running`, `waiting_build_slot`, `waiting_owner`, `blocked`, `done` or `stopped` (`contract/vocab.json` `squadron_member_statuses`). A duplicate claim (same unit key, or overlapping path) WARNS on stderr (`commandem: warning: unit "signing" is already claimed by claude-1 (running, 2m)`), records a `claim_overlap` event and exits 0; `--always` saves `squadron_claim_overlap_proceed` so it stops warning. Staleness is computed on read, never stored: `fresh`, `quiet`, `stale` (silent over `squadron_stale_minutes`, default 10, with no sign of life, or over three times that), `dead` (a recorded pid that ended; reads status `stopped`). A stale or dead member is never dropped. `ls [<project>] [--all] --json` is `{"squadrons":[...]}` and `show <id> --json` is `{"squadron":{...}}`, both from one derivation (`internal/squadron.Derive`): per member the git branch, dirty flag, commits ahead, last commit and touched paths (git wins over reported paths), build-slot wait position (`waiting slot N of M`, from the ticket files `heavy.sh` writes under `/tmp/commandem-heavy-waiters`, `COMMANDEM_HEAVY_WAITERS_DIR` overrides), receipts matched by run id or branch, and a grade that reads `done (claimed)` until a check is linked: a receipt gate never yields "verified" and a reported `--fail-first-seen` is a claim, never "seen". Overlaps intersect members' claims and touched paths and flag two lanes touching any reserved file. `stop <id> --member NAME` ends a recorded pid's process tree only after checking the pid's start time (a reused pid is refused) and never pattern-kills; a member with no process of its own (`--in-process`) gets a stop note to the coordinator (delivered through `announce` when the coordinator recorded a chat address, otherwise recorded in the squadron only, and the output says which). `stop <id> --all` stops every live member after ONE confirmation, and closes the squadron only when every member actually ended or left (owner decision 2026-11-19): a lane with no recorded process only gets a recorded request, so the squadron stays open and the output reports each member as `killed`, `note`, `already_ended` or `refused` (`--yes` skips it; `--always` or `squadron_stop_without_asking` remembers it). On a linked squadron, `stop --all` also uses the launch brake for the project and marks the project’s in-flight local runs stopped at their next turn boundary. Chat notices use the recorded origin and the durable finish time. `stop` is refused inside `COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN`; workers can report progress there. Queue controls require an attended session, and plugins cannot claim or complete queue tasks. `close [--force]` ends the squadron and keeps its file. It refuses (exit 1, `commandem: ...` on stderr, nothing changed) while any non-coordinator member is running or waiting and not observed dead, naming each as `id (status)`. `--force` closes anyway, finalizes those members without signaling any process, names them on stderr and adds the `finalized_live` list to `--json` (the `squadron` key is unchanged). Auto-close and the abandon sweep are unaffected. A squadron is named by its id, a short `handle` made from its title (`Beta week lanes` is `beta-week`; unique among open squadrons, `-2` on a clash, backfilled and stored on first read) or its name, resolved exact, then unique prefix, then unique substring; more than one match is refused with the candidates listed. `link <ref> --mission M` sets the Mission later and fills the planned tasks; `rename <ref> --title T` changes the name and handle, never the id. `ls --json --brief` skips git observation (same keys, git fields absent). Additive derived fields: per member `behind`, `model_source`, `stop_mode` (`pid`, `note` or `none`); on the squadron `overlap_files` (the pairwise `overlaps` regrouped by file), `landing_order` (fewest shared files first; a suggestion, not a conflict check), `coordinator_staleness` and `coordinator_silent_seconds` (a stale coordinator reads `quiet` while an in-process lane is beating); and the stored `track` of up to 48 status spans per member. The coordinator's own `workbench land` and `announce` beat for it when `COMMANDEM_SQUADRON_MEMBER` is the coordinator (best-effort, silent). With `COMMANDEM_SQUADRON` set, `workbench take` joins the taker as a member named after the slot. `--json` errors go to stderr as `commandem: ...`. `squadron handoff [<project>] --squadron ID --to MEMBER` passes the coordinator role to another live member: the creation-time `coordinator` stays, the change is appended to `handoffs` (from, to, time), and `show` and Lookout's coordinator-silent check follow the current coordinator. `--json` emits `{"handoff": {...}}`. Refused inside an unattended agent run or plugin, because it moves who Lookout holds accountable. `squadron bind [<project>] --squadron ID --to MEMBER --lane-key KEY [--confirm DIGEST]` binds the coordinator of a legacy or terminal-created board: without `--confirm` it previews and prints the digest, with it the change applies only if the board bytes and target still match under the store lock. Refused from a chat lane, an unattended run or a plugin; `--json` emits `{"binding":{...}}`. A chat member joins with its verified lane key. A verified coordinator enrolling a different chat supplies `--as MEMBER --lane-key KEY` for its live project lane. A keyed member beats from its own lane, including after relaunch. The coordinator route is resolved from the live key before sending. Legacy routes with no unique ledger match surface as unresolved. **Squadron reports to the lead chat** (Mission m-fbb93b26, `internal/squadron` `PendingReports`/`ReportDue`/`RecordReport`): member `done`, `stale` (held at least 20 minutes; `waiting_build_slot` suppressed), `never_beat` (joined with no first beat past `max(2x squadron_stale_minutes, 20m)`; additive `first_beat_at`), and squadron `closed` (distinguishing never-beat from stopped) reach the current coordinator's chat via `announce --to` as ONE batched receipt per flush (`reported` and `report_batches` recorded under the store lock; reopened on send failure). A close flushes at once; other events wait a 30s window and `squadronReportSweep` flushes them on the Lookout tick (covering open boards and boards closed within the last hour). Beats never message the lead (an authenticated lane-key member's first beat is recorded immediately; subsequent unchanged beats inside the no-op window are coalesced).
- `commandem squadron new <project> --standing [--as NAME]` returns the project's one open standing squadron (the Admiral's Guard board), creating it only when none exists; it needs no `--title`. `commandem squadron duty <project> [<id>] --as NAME --active|--standby|--parked [--reason R] [--json]` sets a member's duty on a standing squadron (additive member fields `duty`, `duty_since`, `duty_reason`; schema 15; vocab `squadron_member_duties`) and emits `{"squadron_duty":{"squadron","member","duty","duty_since","changed"}}`. Refused on a non-standing squadron and while the member holds a claim; a claim wakes the member to active. Standby and parked members are skipped by the never-beat and stale reports and the Lookout T3, T6 and T7 checks, spend no tokens and are woken only by a claim. On a standing board, non-staff members (builders, reviewers) may take build slots and workbenches; staff seat lanes stay refused.
- `commandem squadron fanout --slices FILE [<project>] [--dry-run|--execute] [--json]` checks every slice against one local `main` commit. Preview is the default and creates no workbenches, leases, squadron, or Orders. JSON uses `{"squadron_fanout":{...}}` with `dry_run`, `project`, `mission`, `base_commit`, and ordered `members`. The JSON plan declares `schema_version: 1`, `title`, `mission`, and `slices`, each with `id`, `provider`, `objective`, literal repository-relative `paths`, `verify`, and `freshness` containing either a `commit` or literal landing-marker `paths`. Overlapping scope, already-landed slices, and more than four slices per provider (or the lower configured pool size) are refused. `--execute` takes and leases pooled slots, joins the squadron, gives each worker its scoped Orders, and dispatches through the existing autopilot safeguards. Automatic checks share the fast build slot. Fan-out checks the pinned `main` again before dispatch, releases unused clean reservations on failure, and retains started workers' workbenches. The squadron stays available for review and landing.
- `commandem squadron messages <project> <squadron-id> --as <member> [--json] [--limit N]` (Mission m-d7edd14b) shows one member's messages, oldest first: the squadron record (`brief`, `beat`, `commit`, `landing`), announce receipts for the member's lane (`note_in`, `note_out`; receipts are content-free, so the text is their summary) and, for a Claude lane with a recorded `--session`, its redacted transcript (`text`, `tool_call`, `tool_result`; `internal/claudetranscript`). `--json` emits `{"messages":[{"at","kind","from","to","text","truncated","tool"}],"reason"?}`. Text is secret-redacted and capped at 4 KB (`truncated`); `--limit` defaults to 200 and keeps the newest. A lane whose chat-lane ledger `mode` is `private`, `incognito` or `strict` returns `{"messages":[],"reason":"private chat"}` and its transcript is never read. An unknown squadron or member is `commandem: ...` on stderr, exit 1, empty stdout.


  An open, eligible squadron's `show` output explains when the latest
  Lookout tick deferred auto-close under load. The `auto_close_deferred`
  JSON field reports the tick time, observed load, reconciliation limit
  of 2.5 per core, and whether the whole tick was skipped. A whole-tick
  skip also reports its 6.0 per-core limit.

  Enable a Mission board with `squadron queue <id> --resume`. A joined worker calls `squadron claim <id>` and receives a task reference and attempt. The worker reports completion with `squadron done <id> --task-ref N --attempt A`. That same locked update records the result and returns the next available task on this board. Workers sharing a workbench cannot hold simultaneous claims. `--failed REASON` records failure and `--check CMD` records a reported check. Commandem does not run it or treat it as verification. `queue --pause`, `queue --off` and the owner stop control block new claims. `release <id> --task N` explicitly releases a claim. `squadron ls --all --closed-limit N` keeps open boards and limits replay to the most recently closed boards. Origin chat updates use the existing per-chat toggle. `squadron link <project> <id> --chat <tab identity>` moves the origin to a stable tab in the same project. A bare project identity selects its main chat. The previous origin gets one move notice, and the destination gets a catch-up line. The queue does not launch more agents.
- Orders in `swarm run` preview show the declared or default gate class. Editing workers default to `deliverable`; read-only workers default to `invariant` and show `base: not_applicable`. A recorded behavioral rejection of the same command on the selected project's unchanged HEAD shows `base: seen`. A recorded pass displays the advisory “likely not discriminating” (JSON `orders.gate_warning`). Otherwise deliverable gates show `base: unknown`. Preview reads the journal without running the check and leaves launch and grading policy alone. Native verifier recording is tracked separately as verifier slice VR6.
- `commandem orders [ls|show] [<id|member>] [--json]` (team protocol slice S4, Mission m-dba62cfd) reads the Orders (handoff text) a template launch sent each worker. With `team_briefs` on, `swarm run --execute` stores each sent text at `<support>/team_briefs/<id>.json` (0600, `store.WriteAtomic`; the id is `tb-` plus 12 hex of the text's hash, so identical text shares a file) and stamps `brief_id` on the swarm worker and the squadron member (additive); preview and off store nothing, and a failed save warns on stderr and stamps nothing. `show <id>`, `show <member>` and `show <squadron> <member>` print `{"orders": {id, created_at, project, verified, members[{squadron, member, role}], text}}`; `verified` is true when the stored text still hashes to its id. A member id in several squadrons needs the squadron first; a member without Orders, an unknown member and an unknown id are errors on stderr. `ls` prints `{"orders_list": [...]}` (same fields without `text`), newest first, and never writes. A corrupt stored file is quarantined to `<name>.corrupt` on `show` and reads as missing; a file with a newer `schema_version` is never rewritten.
- `commandem admiral [status|pause|resume|wakes|ack|resolve|deliver|mute|tick|steps|asked|relay|register|alerts] [--json]` (design `design-master-orchestrator` (internal, not in this repo), slices S1 and S2) is the master orchestrator and its deterministic watch, named Lookout in user-facing text. `status` is read-only: it reads open squadrons (without the handle backfill or quarantine that `squadron ls` does; closed boards with a report batch in the last 30 minutes stay included), cached fleet usage (no probe), machine load and busy build slots, then evaluates the triggers in `internal/rules/admiral.go`: T1 queue auto-paused, T2 task failed after 2 attempts, T3 claim holder stale or dead over 2x `squadron_stale_minutes` (or a live non-coordinator member with no claim that joined and never beat past the same threshold), T5 member blocked over 30 min, T6 claim holder's account at its limit, T7 coordinator silent with live members (one `lane_live_minutes` window, default 20 minutes, covers both progress grace and recency of a verified chat turn; set it for 1 to 1440 minutes with `prefs --set lane_live_minutes <minutes>` and restore the default with `prefs lane_live_minutes --clear`; a verified busy chat also defers T7), T10 load over 2.5 per core with more than 3 busy slots, T19 one wake per batched squadron report receipt sent to the lead lane within 30 minutes (including the close receipt of a closed board); T4, T8 (verifier records) and T9 (landing policy) are implemented but have no source yet; T11 reads the relay records (an answered step not delivered to its lane within 10 minutes) and are listed as unread sources; T12 fires when the next owner step's post is in the Admiral chat transcript (as a user turn or folded into a tool result) but was never recorded as asked, 10 minutes after the post, because that stranded step blocks the queue (the app now posts a step only while the Admiral chat is idle, so a mid-turn post cannot strand it). `--json` is `{"admiral": {state, generated_at, last_tick, next_wake, landed_today, escalations[], sources[]}}` plus additive `wake_seq`, `delivered_seq`, `last_skip` and `muted` once a watch has run; `state` is `offline` until a watch writes `<support>/admiral/state.json`, then `watching` or `paused`. The watch (`commandem admiral tick --once` in the foreground, or every 60 s inside `commandem daemon`, which runs it by default; `daemon --admiral=false` turns it off) writes `state.json` and appends `wakes.jsonl`: an escalation open across ticks makes one wake, wakes are at least 10 minutes apart and escalations arriving inside the window join the next one, a restart replays each wake once (cursor `delivered_seq`). Load per core over 2.5 skips the heavy reads (the verifier) and over 6 skips the tick; `last_skip` says which. A frequency alert (more than 4 wakes an hour, 48 a day, or one trigger more than 3 an hour; thresholds editable in `state.json` under `alert`) files a Needs you owner step (a Mission task in state ask, on the `Commandem` project's current Mission, or `COMMANDEM_ADMIRAL_STEP_PROJECT`) and a notification (outbox kind `admiral_alert`) naming triggers, counts and quota with options to pause, mute or keep going; it never stops wakes. `wakes [--since SEQ]` lists wake records (`{"wakes": [...]}`), `pause` and `resume` stop and restart wakes (`{"admiral_control": {state}}`), `mute <trigger> --for DURATION` silences one trigger up to 30 days (`{"mute": {trigger, until}}`); pause, resume and mute are refused inside `COMMANDEM_AGENT_RUN` or `COMMANDEM_PLUGIN`. `ack <seq>` records wake seq as delivered to the Admiral chat (`{"admiral_ack": {delivered_seq}}`): the cursor never goes back and never passes the newest wake, and re-acking it is a no-op. `resolve <seq> acted|dismissed` appends how a wake was handled to `<support>/admiral/wake_outcomes.jsonl` (v 1, append-only; the latest line per wake wins; `by` is the caller's verified lane key or `terminal`) and prints the measured Lookout false-positive rate, dismissed of resolved wakes (`{"admiral_resolve": {seq, outcome, by, dismissed, resolved}}`); an unknown outcome or a wake that does not exist yet is refused. `deliver` reads the owner's switch for automatic delivery into the app (`{"admiral_deliver": {on, state, seq, delivered_seq}}`, default on); `deliver on|off` sets it (`{"admiral_deliver": {on}}`) and is refused inside `COMMANDEM_AGENT_RUN` or `COMMANDEM_PLUGIN`. The app polls `deliver` then `wakes --since <delivered_seq>`, sends each wake once to the Admiral tab, and acks only after the chat accepted it; the switch and cursor live in `state.json` (`deliver_off`, `delivered_seq`), never in app preferences. `tick --once` runs one tick (`{"tick": {...}}`). None of it calls a model. A corrupt `state.json` is quarantined to `state.json.corrupt` by writers (status never rewrites it) and a newer schema is refused. Errors go to stderr as `commandem: ...`. **Owner steps through the Admiral** (Mission m-e35424b8, owner decision 2026-11-26): `steps` is read-only and lists the open, unsnoozed owner steps of every project oldest first (an unknown age last, then decision before task, then project), `{"admiral_steps": {count, awaiting, next_id, steps[]}}`; each row has id, project, task_id, mission, title, note, `options` (a fenced options block in the note, else the bullets under `Options:`), kind, age, `origin` (the lane that raised it), `asked_by`, anchor, `status` (`pending`, `asked`, `answered`) and the exact `message` the app posts. `next_id` names the one pending step to post and is empty while an asked DECISION awaits the owner's answer (`awaiting` counts asked, unanswered decisions only; an asked task never holds the queue, so a days-long sign-up cannot stop a later decision from being asked; an asked step whose chat cannot be read does not hold the queue either). `asked <step> --anchor UUID|latest --chat ADDRESS` records that the app posted it in the Admiral chat: the step's chat and anchor become the Admiral chat's, and the additive roadmap fields `asked_by`, `orig_chat_session`, `orig_anchor`, `orig_session_id` keep the lane that raised it (`chat_session_id`, recorded when the step is created while the lane address is live, backs `orig_session_id` when the address went stale by ask time) (`latest` finds the newest user turn carrying the step's `[commandem owner step <task id>]` marker; an anchor not in the Admiral transcript is refused; `{"admiral_asked": {...}}`; refused inside an unattended run or a plugin). The owner's reply closes a decision step through the existing close-on-answer; a Lookout wake and a step post in the Admiral chat are injected turns and never count as the reply. When an answer is detected for an Admiral-asked step a relay record is kept in `owner_step_answers.json` (additive `relay`, and `owner-steps --sync --apply` keeps it until delivered). `relay [--dry-run]` sends each answer as an announce note to the lane that raised the step, using the recorded session ID to resolve a unique live address through the lane ledger before every send. The process ID and start time must match. A missing or ambiguous session leaves the relay unresolved. Older records without a session ID can reach their recorded address only while its process identity matches. The relay retries once, records `attempts`, `sent_to` and `delivered_at` (set when the app consumed the note; a staged note unconsumed after 10 minutes is withdrawn and sent again, at most 6 attempts) and emits `{"admiral_relay": {relayed[], dry_run}}`. The Lookout tick runs it each minute. `relay --handled STEP --note TEXT` records a relay as delivered out of band (additive `handled_by`, `handled_at`, `handled_note` in the answers sidecar, `delivered_at` set), clears T11 for that step only and is idempotent; STEP is the step id or its task id; it is refused for a step never answered through the Admiral, without a note, and inside `COMMANDEM_AGENT_RUN` or `COMMANDEM_PLUGIN` (`{"admiral_relay_handled": {step_id, handled_by, handled_at, note}}`). `register --chat ADDRESS` binds the stable name `admiral` to the Admiral chat's tab so `announce --to @admiral` reaches it (create-only: a second tab cannot take it; `announce name set admiral` and `name rename ... admiral` are refused; refused from inside a chat lane and in unattended runs; `{"admiral_register": {name, project, preference_key}}`). `alerts` lists current Admiral alerts (`{"admiral_alerts": {hidden_count, alerts[{id, condition, subject, episode, state, until}]}}`). `id` joins that alert's condition, subject, and episode, so a new episode is a new id. `state` is `active`, `dismissed`, or `snoozed`. `--dismiss ID` hides the current episode only; `--snooze ID --for 15m|1h|tomorrow` hides it until then; `--restore ID` shows it again; `--hidden` lists dismissed and snoozed rows. A dismiss, snooze, or restore result is `{"admiral_alerts": {id, state, until}}`. Holds are `<support>/admiral/alert_holds.json` (schema 1, `store.WriteAtomic`, mode 0600), keyed by condition, subject, and episode, never a preference. One snapshot without that pair closes the episode; the next sighting is a new episode and shows again. A snooze shows again at its time while that same episode is still active. Dismiss, snooze, and restore are refused inside `COMMANDEM_AGENT_RUN` or `COMMANDEM_PLUGIN`. `steps` keeps `alerts` as the visible rows and adds `hidden_count` and `hidden`. Lookout mute stays `admiral mute`.
  `commandem admiral staff start <role> [--json]` is not available yet. The
  app's seat starter is not wired, so the verb refuses before it writes any
  board or launch intent or opens the app: exit 1, stdout empty, stderr
  `commandem: staff chat launch is not available in this build`. An unknown
  role still exits 2. Roles are `auditor`, `researcher`, `diagnostician`,
  `release-watch`, and `fleet-watch`. The intent and receipt plumbing
  (`internal/stafflaunch`, the app's `commandem://staff/launch` route) stays
  in place for when a real starter lands.

  T7 counts active squadron peers whose exact recorded chat session has a
  verified process. Done, stopped, departed, and dismissed members are
  excluded. The coordinator's recent or busy chat suppresses the silence
  wake. T7 stays quiet when no peer meets that test.
  Wake-frequency alert limits live in the Admiral `state.json` under `alert`: `wakes_per_hour` (default 5), `wakes_per_day` (60), `trigger_per_hour` (5); a value above the limit raises one self-clearing Alerts row, never an owner step. Add `"owner_set": true` when you choose limits by hand, so a deliberate 4/48/3 is not mistaken for the legacy default tuple and reset. An unreadable state file raises its own "Admiral wake state unreadable" row.
  Lookout also surfaces `regressed_after_pass` for a recorded behavioral rejection at a later clean commit of the same Squadron member and gate. The wake includes the last passing head and its diffstat against the failed head. `admiral mute regressed_after_pass --for DURATION` mutes these wakes. A passing shell gate observed at a clean commit updates `refs/commandem/pass/<squadron>/<member>` and the additive `last_pass_head`. This evidence carries no landing grade. The ordinary Swarm worker exits after a pass, so recording a later failure requires a caller that evaluates another head for that member.
  Lookout also surfaces `done_without_test_receipt` when a READY handoff (`announce --kind ready`, or a note starting `READY`) comes from a branch whose changed Go packages, Swift or Python files no passing `commandem slot run` test receipt from the same worktree covers (receipts are `go test`, `make test`, `swift test`, `pytest`, since the branch left main). The handoff still goes out with a disclosed `[receipt check]` note (a JSON ready.v1 note stays byte-exact and the disclosure goes to stderr), one item per head, cleared by a later clean handoff or after 24h. `COMMANDEM_DONE_RECEIPT=off` skips the check; `admiral mute done_without_test_receipt --for DURATION` mutes the item. Limits: a test run narrowed by `-run` still counts, and runs inside an already-held slot are not logged.

- `commandem share export|import` (design `design-team-protocol` (internal, not in this repo), slice S12) moves squadron templates, agent definitions and Loadouts between machines as one versioned file (`schema = "commandem.share"`, `version = 1`, `exported_at`, `commandem_version`, and the lists `templates`, `definitions`, `loadouts`; each item is `name`, optional `version` and `revision`, `body` (its own text: TOML for a template or definition, JSON for a Loadout) and `sha256` of the body; TOML, YAML or JSON by the `--out` extension or `--encoding`). `export --out FILE|- [--kind templates,definitions,loadouts] [--in PROJECT] [names...] [--force]` defaults to the user templates and the non-built-in Loadouts, and adds the project's `.commandem/agents` definitions when `--in` is given; built-in templates and Loadouts ship with the binary and export only when named. It strips `account`, picture, avatar and workbench fields and replaces absolute paths with `<path>`, lists each change per item (stdout, or the `stripped` key of `--json`), and refuses the whole export, writing nothing, when the secret scanner (`internal/secrets`, scanner and display rules) flags any item; the refusal names the item and line, never the value. `import FILE [--into PROJECT] [--rename OLD=NEW] [--replace] [--apply] [--json]` is a dry run until `--apply`: it checks size (1 MiB), schema, version (a newer file is refused), each item's `sha256`, the owning validator (`swarmtemplate.Parse`, `agentdef.Decode` including the `delegation` note, Loadout fields and `ask` note), the secret scanner and the injection scanner (high severity refuses, lower severity is a warning), and refuses everything, naming every failing item, if any one fails. Templates save as a new version (shadowing a built-in needs `--replace`); a definition goes into `--into PROJECT` and a name collision is refused unless `--rename` or `--replace`; Loadouts are never written to app preferences or `loadouts.json`: `--apply` appends them to `<support>/loadouts_inbox.json` (`schema_version` 1, `store.WriteAtomic`, 0600) for the app to add on confirmation. No imported command is run. `--apply` is refused inside `COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN`. `--json` is `{"share_export": {out, encoding, counts, stripped[]}}` or `{"share_import": {applied, items[]}}`. The app-side inbox banner is not built yet. Errors go to stderr as `commandem: ...`.
- `commandem op [plan|start|ls|show|status|report|pause|resume|stop|adjust|integrate]`
  (Mission 850, "the weekly planner") -- an ORDERED, quota-sized, dependency-
  aware OPERATION over roadmap work: a STAGE is a dependency group, a LANE is
  one agent working one Mission (`internal/operation`; was named "campaign"
  during P1, renamed per owner decision -- see `design-operation-runner` (internal, not in this repo)
  section (owner request) for the full trigger/evidence record).
  App surface today: only `op plan` / `op plan --stage` (the plan sheet); the web `/api/dispatch` has `op-start` for a fleet node; `op start/status/report/integrate/pause/resume/adjust/stop` are CLI-only.
  `op plan` is a dry-run preview built from REAL data: eligible Missions
  (additive opt-in -- a project marks them via its own commandem.toml
  `[op]\nmissions = ["m-xxxxxxxx", ...]` table, least-invasive because it
  needs no change to the shared registry.ProjectConfig/ tomlProject struct
  family a dozen other lanes were touching concurrently), `--tag` as an
  extra filter, and claude's real weekly headroom for quota-capped sizing
  (cascading deferral when a lane's own dependency gets cut); `--stage`
  persists it as a draft (still nothing authorized or spent -- PROVEN by
  TestOpPlanDispatchesNothing, which points a fake claude binary that fails
  if ever invoked and asserts it never is). `op start` is the ONE
  authorization event: without `--execute` it only VALIDATES and PERSISTS the
  draft as scheduled (unchanged since P2); `--execute` (P3, task t-b7732e5f)
  actually DISPATCHES -- a single, synchronous, EXPLICITLY user-typed process
  (never a daemon, never a schedule, the rollout decision's own gate) that
  dispatches a ready stage's lanes with a bounded fan-out through the SAME
  guarded runtime every conduct/orchestrate worker uses
  (`cmd/commandem/op_dispatch.go` -> the existing `runAcrossProjects` core:
  the RiskyToolDenylist floor, `commandem kill`, per-run turn/budget caps,
  receipts, queue-visible AgentRuns -- reused in-process rather than via a
  `conduct` subprocess), runs the INTEGRATOR
  (`internal/operationintegrate` + `cmd/commandem/op_integrate.go`) over each
  finished stage, and only then advances to the next -- the literal
  mechanization of "advancing stages as dependencies finish." The integrator
  enforces the owner's gate-honesty safety condition PER LANE before
  anything stacks: the lane's Mission gate must FAIL against the
  project's unmodified trunk (non-vacuous -- closing the exact "`go build &&
  go test` passes on the unchanged repo" false-completion the project's own
  fan-out operating policy already names) and PASS against the lane's own
  branch (honest), evidence recorded either way
  (`operation.Integration.LaneVerdicts`, what `op status`/`op report` surface
  as "per-lane gate verdicts with evidence"); it then stacks every candidate
  in one throwaway scratch worktree and runs the project's full-suite
  command ONCE over the stack. Auto-merge (`git merge --ff-only` in the
  PRIMARY checkout, NEVER a push) fires only when every lane's gate was
  honest, the stack has no conflicts, the stacked suite passed, AND
  auto-integrate is in effect for this operation (`Operation.AutoIntegrate`,
  frozen at `op start` authorization: built-in default is auto-merge; the
  global `op_auto_integrate = "manual"` preference or a per-op
  `--manual`/`--auto-integrate` flag overrides it) -- any other outcome
  (a vacuous/dishonest gate, a failing stacked suite, or the manual
  preference) falls back to `Integration.Status "awaiting_review"`, never a
  silent merge. `op integrate <id> [--stage-index N] [--execute]` is the
  manual escape valve out of `awaiting_review`: dry-run preview by default
  (even when AutoIntegrate is already on), `--execute` attempts the merge
  for that one explicit, owner-typed call regardless of the operation's own
  frozen preference. `pause`/`resume`/`adjust`/`integrate` are self-gated
  (refused inside an unattended agent or plugin, since they change future
  spend or dispatch); `stop` is a brake and is never gated, matching `kill`.
  `adjust` is MINIMAL by design: `--drop-lane ID` marks a still-planned lane
  skipped, `--add-lane "<project>=<task>" --stage-index N` adds one to a
  stage that has not dispatched yet -- both refuse outright once a lane/stage
  has moved past planned/pending, so adjust can never discard dispatch or
  integration evidence. Honest, recorded scope reductions versus the full
  design (`design-operation-runner` (internal, not in this repo)): a stage dispatches UNSTAMPED
  (no `internal/swarm` record per stage) rather than each stage becoming one
  swarm; lanes run in THROWAWAY `internal/worktree` isolation (the existing
  `runAcrossProjects` default) rather than durable `internal/workbench`
  lanes; the integrator has no single-rerun-of-a-flaky-leaf handling and
  stacks via sequential `git merge --no-ff` rather than literal
  cherry-pick/rebase; and the proactive per-account quota gate (section 5)
  and the native-build/load resource-class semaphore (section 8.3) are not
  built -- the REACTIVE per-turn quota layer every `conduct`/`orchestrate`
  worker already has still applies unchanged. Mission verification is now
  sourced from the project's existing `.commandem/gates/*.json` outcome
  contracts: a unique exact MissionRef attachment, then the durable Mission-ID
  convention. `op plan` freezes the reviewed/preflighted definition and authored
  revision; authorization, dispatch/resume and integration recheck the binding
  and readiness. Drift requires replan. The structured contract stays intact
  (expected exits, workdir, evidence, protected inputs and claim aggregation),
  rather than being reduced to a metadata-only `gate validate` shell command.
  Both baseline and lane checks run in detached scratch checkouts at pinned
  commits. Only a behavioral REJECTED baseline plus a PASSED changed lane can
  establish gate honesty; infrastructure errors, tamper, timeouts and
  inconclusive/manual checks cannot masquerade as RED. Explicit legacy Verify
  commands remain supported in scratch checkouts. A missing Mission gate has a
  visible `vacuous_gate` finding in plan/status/report; `check_command` remains
  repository-health fallback evidence, always review-only, never Mission proof.
  A no-change completion still needs verification and cannot advance a child.
  The stacked suite must preserve its pinned commit/branch and tracked
  source/index (untracked build outputs are allowed); integration merges that
  checked hash. Schema 3 froze executable Mission bindings; schema 4 preserves
  separate bounded stacked-suite verifier-guard receipts. After a raw suite
  pass, the existing Go-focused Scan/Severe policy inspects committed trunk-to-
  stack source. Severe signals or inspection errors require review while the
  actual suite pass remains intact; ordinary added coverage/NaN stays advisory.
  Named reasons appear in status/report. This scanner is not a complete
  verifier security boundary. Schema-3 binaries with the shipped ceiling refuse
  schema-4 execution/writes; current execution likewise refuses future schemas
  before provider/gate/merge effects. Older pre-Unit2 binaries cannot acquire
  that protection retroactively. See `design-op-mission-gates` (internal, not in this repo) and
  `design-op-brakes-verifyguard` (internal, not in this repo) for measured fixture evidence and limits.
  Auto-merge is reachable with a reviewed/preflighted Mission outcome gate
  rejected on unchanged trunk and passed on its changed lane, an admitted
  stack and a passing suite; missing/vacuous evidence remains review-only.
  Existing between-stage pause/stop/kill checks and owned-process SIGINT/SIGTERM
  are now qualified; no new signal persistence, operation-midturn polling,
  atomic cross-process admission or unattended execution path is added.
  Unstamped stages, throwaway lanes, proactive quota/resource admission and
  flaky-leaf reruns retain the deferred scope stated above. Five owner decisions
  (2026-10-14) shape the whole surface: AUTO-MERGE-with-a-manual-override
  integration gate (realized in P3 as above), the `op` noun itself (plain
  terms, no military jargon -- "campaign" collided with the existing roadmap
  Campaign and "week"/"plan" were already real verbs), manifest-field
  eligibility, a phased rollout ending in an owner review before any
  unattended run (satisfied: P3 dispatch is reachable ONLY via an explicit
  `op start --execute`/`op integrate --execute` typed by a live human, never
  a daemon/schedule, and is refused inside an unattended agent run or a
  plugin like `pause`/`resume` already were), and a cross-project "theater"
  grouping (staged for a later phase, roadmap unchanged today).
- `commandem roles [<pattern>]` shows agent/model@effort bindings and sources (`--json`); `roles set <role> <agent/model@effort> [<pattern>]` writes global or project overrides. `prefs --set roles.super_floor hard|moderate|off [<pattern>]` controls complexity demotion (default hard); explicit agent/model/role flags keep their binding. Review judges demote only below 20 changed lines. Simple conduct goals skip decomposition and need one unambiguous target. Worker ESCALATE lines summon one super turn within the existing run caps; chat exposes Summon super and @super. Seven-day demotion/escalation counts appear in fleet usage and the Roles pane. On-device trivial bindings fall back to claude/haiku@low for tool execution because Apple has no tool adapter.
- `commandem hooks --install|--status|--uninstall` extends the same token-tiering gate to raw Claude sessions by merging one identifiable PreToolUse entry into the user's Claude settings; unrelated settings and hooks are preserved.
- `commandem hooks --install-commit-msg [--apply] [--json]` lists the managed repositories that would get a Git hook refusing Co-Authored-By lines (dry run, status `would_install`); `--apply` installs it. `--json` prints `{"commit_msg_hooks":[{project,status,detail}],"applied":bool}`. Existing unrelated commit-message hooks and custom hook directories are reported for manual integration.
- `commandem launch <pattern> --mission <id> [--via enqueue|autopilot] [--agent --model --effort --account --max-turns --max-budget-usd --worktree --sandbox] [--json] [--execute --revision <rev>]` (work loop unit 9) is the FRONT DOOR for starting Mission work, not a runtime. The default is a preview that reads and writes nothing, spends nothing and runs no gate control: goal (Mission title, note, tasks, redacted and length-bounded), `done_means` (the Mission's gate chosen by the same MissionRef selection `op plan` uses; no gate is `no_gate` with the plain text "nothing will check this", never success), `limits[]` with `enforced_by` read off each agent's adapter (`kernel_sandbox` only when `--sandbox` is really in effect; `agent_sandbox` for codex/gemini's own sandbox; `deny_list` for claude's floor, always labelled best-effort by name; `run_cap` for turn and budget caps, which can overshoot and may not trip when cost is unreported; `none`; `unknown` where Commandem cannot tell, e.g. antigravity), `who`, and `history` from receipts (past runs, not a prediction; no predicted files, cost or success; no `GoalRisk`). `--json` key `launch`, with a `revision` token over every fact (a sha256-derived head plus one short digest per section; `history` is deliberately excluded because it is context, not something authorized). `--execute` requires `--revision` from a preview; on a mismatch it refuses and names the changed sections. A matching revision is the confirmation, so nothing prompts and `--via autopilot` receives `--yes` internally. It delegates through the root command tree to the existing `enqueue` (default; stages a plan-only run, binds a preflighted gate via `--gate` only when enqueue can load it) or `autopilot`, always with `--mission`, so every guardrail of that verb applies unchanged. `--via enqueue --max-budget-usd N` carries a real per-RUN cost cap for CLAUDE runs: `enqueue --max-budget-usd` (at most the an amount backstop; zero, negative, NaN and larger values are refused; one project only; refused for fleet and managed targets and for any agent whose cost is not tracked, since an inert cap is not accepted) stores it on the `AgentRun`. `approve --run` and the runner charge every agent turn (plan, execute, ESCALATE, resumes) to one persisted ledger and hand each turn only the remainder as `--max-budget-usd`. It FAILS CLOSED: once any turn's cost is unknown (nothing reported, or the turn died before its result) no further turn starts, so the bound is the known spend plus at most one turn's remaining budget. The stop is `Phase=Failed`, reason `budget` (the `budget_capped` trigger fires for it), and the receipt carries `cumulative_usd` while `cost_usd` keeps its per-receipt meaning so rollups do not double count. It counts agent turns only (the runner and approve paths make no other model calls). `retry` keeps the cap with a FRESH ledger. `--max-turns`, `--worktree` and `--sandbox` are autopilot-only and refused with enqueue rather than dropped; a non-claude agent via autopilot is refused because launch carries no verifier. `limits` for claude are derived from the deny list `claudeArgs` really emits (effective policy: `unsafe_allow` lifts and added denies are named, and part of the revision); `limits.failover` agent links are named as possible mid-run switches; `launchable`/`blocked_reason` say when `--execute` would be refused (failing checks, or a non-claude enqueue with no bound gate) and `--execute` refuses with that reason; `kernel_sandbox` notes state that the seatbelt covers directly spawned tools, not claude's detached transcript helper. `--execute` is refused inside an unattended agent run or a plugin (`agentSelfGate`, `pluginFleetGate`, and again inside the verb). Logic lives in `internal/launch`.
- `commandem terminal <ls|read|blocks|check|run|type|share|log|evidence|commands> <pattern> [flags] [-- TEXT]` (smart terminals, design `design-smart-terminals` (internal, not in this repo); slice V skeleton): the verb router, flags and wire vocabulary (`contract/vocab.json` `terminal_*`) are in; `ls`, `read`, `share`, `log` and `evidence` are built (slice B); `blocks` is built (slice A); `check`, `run` and `type` are built (next bullet); `commands` is still a stub that exits 1 with `commandem: terminal commands is not built yet`. `read` returns the recent text of a tab the owner shared (agent-origin tabs are shared by default), always masked even with `COMMANDEM_NO_REDACT` set, capped at 400 lines and 64 KiB, and refused for restricted projects; `share --on|--off` is an owner action, refused in an agent run, in a plugin, and from any process that descends from a `commandem chat` proxy (best-effort: a detached process escapes the ancestry check). `log <pattern> [--since 24h|7d]` prints the content-free access receipts; `evidence <pattern> --save [--exit N --duration D --cwd DIR] -- COMMAND` stores masked output from stdin under `terminal-evidence/` (64 KiB, 200 files, 90 days) and `evidence <pattern> <te-id>` prints it. MCP: `commandem_terminal_list` and `commandem_terminal_read` (read-only, project-clamped). Measured limit: screen holders are named pipes, so only a write-confining sandbox (`autopilot --sandbox`) stops an agent from reading a holder directly with `screen -X hardcopy`; the loopback-only network profile does not. `internal/termshare` already ships the content-free access log: `<support>/terminal-access.jsonl` (0600, capped at 5000 lines, rows carry size, line count and SHA-256 of what was returned, never the text; kind, result and reason must come from the vocabulary; `unattended` is true for an agent run). Planned JSON keys: `terminals`, `terminal_read`, `terminal_blocks`, `terminal_check`, `terminal_request`, `terminal_share`, `terminal_access`, `terminal_evidence`, `terminal_commands`. `read` and `blocks` are allowed in an unattended agent run (owner decision 2026-11-25, shared tabs only) and refused for plugins; `share`, `run`, `type` are refused in an agent run.
- `commandem terminal check <pattern> [--source chat|repo|saved] [--tab ID | --request RID] [--json] -- CMD`, `terminal run <pattern> --label L [--wait 120s | --no-wait] [--dry-run] [--json] -- CMD` and `terminal type <pattern> --tab ID [--enter] [--wait 120s | --no-wait] [--dry-run] [--json] -- TEXT` (smart terminals slice C, `internal/termreq`): `check` is a pure classification, allowed in an agent run, that prints `{"terminal_check":{action,reasons,policy,normalized,prompt,tab_origin,auto_allow_eligible}}` where action is `run` (single visible line, policy allow, source not `repo`, tab at a prompt), `paste` or `blocked` (deny rule, hidden or control characters, multi-line text the tab cannot bracket-paste, a gone tab); `check --request` re-judges a staged request from scratch and never trusts the file. `run` and `type` stage an inert request file `<support>/terminal-requests/tr-<24 hex>.json` (0600, 10-minute expiry decided at read time, at most 4 pending per project, 32 in total, 1 per lane per 10 s) and wait for the app's `<id>.outcome.json`; they are refused (exit 1, stderr `commandem: terminal request refused (<reason>)`, clean stdout) under `COMMANDEM_AGENT_RUN`, `COMMANDEM_PLUGIN`, an unattended ancestor (`runner`, `autopilot`, `orchestrate`, `conduct`, `swarm`), a chat proxy in Plan mode, a policy deny, restricted projects (`type`), unshared or stopped tabs (`type`), and unacceptable text. Success prints `{"terminal_request":{id,outcome,tab,reason[,dry_run]}}`; exit 0 only for `allowed`. The request records `access_mode` from the chat proxy's `--mode` argv and `requester.verified` only when the proxy's pid and start time match a `chat_processes.json` row for the same project; `check --request` always reports `auto_allow_eligible:false` for now: a request file is written by its requester, so its proxy pid and start time are copyable, and the app cannot yet bind a request to a live descendant of the proxy it spawned (security review H1, slice F's job). `run` as a one-click action also needs a simple command (bare command word, plain characters only, no wrapper, shell, path, quote, expansion, redirect, separator or git global option); anything else is `paste` with reason `not_simple`. Protected terminal state that a sandboxed caller cannot read (EACCES or EPERM, including `ps` for the ancestry walk) is reported as reason `sandboxed`, never as `tab_gone` or a load error, and staging fails closed when the pending-request inventory cannot be read. Expiry is `created_at` plus 10 minutes at most; the per-lane spacing is keyed on the verified proxy (pid and start time), and all unverified requests share one bucket. Every refusal and every staged request leaves a content-free row in `terminal-access.jsonl`; an `allowed` outcome whose reason is in `terminal_allow_reasons` (`owner_click`, `full_mode_auto`) adds a second row carrying it. Nothing in Go ever types into a terminal; only the app does, inside a card click.
- `commandem org status|ls|enroll|create|join|admit|remove|rotate|rewrap|recover|share|unshare|spend|push|pull|board` (PREVIEW; teams milestone 1, lane D; design `design-teams-workspaces` (internal, not in this repo)) is the Mac client of the shared board for an organization on a team server. `enroll <server> --email E` makes this Mac's device (keys in `<support>/org-device.json`, 0600) and opens the browser ONCE at `GET /devices/confirm?code=<code>`, same-origin and session-gated, where the person matches the code and device fingerprint shown on the Mac; after that every request is DEVICE-SIGNED (`teamkeys` request signature bound to the server origin, with a replay nonce) and no token or cookie is ever written. `create <name> --server URL --email E` enrolls when needed, then makes the workspace, a root key that stays on this Mac (`org-root-<workspace>.json`, 0600), the first roster, workspace key and recovery kit, and hands over the recovery code ONCE (never stored). It REFUSES, creating nothing, unless you choose a handoff: `--recovery-file <path>` reserves a NEW file first (0600, O_EXCL; an existing file, an unwritable path or a group/world-writable directory is refused before anything is created), then writes and syncs the code there and prints only the path; `--show-recovery-code` consents to one print (on a terminal you type `stored` and the lines are erased; off a terminal it goes to stdout; with `--json` it is `recovery_code`). On a terminal with neither flag you are asked to type `show` first. A failed file write never falls back to the screen: the message says the workspace exists, the code is lost, and that no verb reissues a recovery code yet (create a new organization). `--json` with `--recovery-file` returns `recovery_file` instead of the code. The code is never written to logs or receipts. `admit <org> <email> --fingerprint FP` is refused without the matching device fingerprint (computed from the device's own signed statement, never from the server's word); `join <name> --server URL --workspace ID --root-fingerprint FP` pins the root key only on a matching fingerprint; `remove` freezes the member's boards (kept, read-only, with a root-signed freeze record) and then rotates the key in the same call, so the removed device reads nothing published afterward; `--no-rotate` skips the rotation, prints a warning and leaves it pending with its age until `rotate`; `rotate` starts a new key epoch with a back link; `recover <name> --server URL --workspace ID --code-stdin` restores the root key on a fresh Mac (the workspace key still needs a member device that holds it to run `rewrap <org>`, which wraps the current key for every active roster device that has none; the recovered Mac then runs `pull`). `share|unshare|spend <project> <org>` are dry-run by default, print the exact plaintext board (titles by default, `--level states` opts down) and send nothing until `--apply`; `push [<project>] <org> [--dry-run]` seals each shared project's board to the workspace key and replaces this device's board (the newest unsent board is kept offline); `pull <org>` verifies and decrypts what this Mac can read into `org-cache/` (teammate text cleaned and capped, display only); `board <org>` and `ls` read that cache. `--json` keys: views `org`, `orgs`, `boards` (frozen shapes in `contract/schema/org_board_view.v1.json`, fixtures under `cmd/commandem/testdata/org/`), results `device`, `servers`, `admit`, `remove` (adds `rotated` and `epoch`), `rotate`, `rewrap`, `share`, `push`; `create` and `recover` add `recovery_code` and `key_pending`. Only `status`, `ls`, `board`, `push` and `pull` run inside an unattended agent run or plugin; the rest are refused (`COMMANDEM_AGENT_RUN`, `COMMANDEM_PLUGIN`). `remove` and `rotate` prompt (`--yes`, required with `--json`). State: `org.json` (schema 1; a corrupt file is quarantined to `.corrupt`, a newer schema refuses and is left byte-identical), the keyring `org-keyring-<workspace>.json` (a corrupt keyring is set aside and a re-wrap is requested), `org-publish.log` (facts only, capped). Runs on the board come from the run record's `privacy` field (`standard` and `strict` are shared, `incognito` and unknown are omitted; spend only for `standard`, only when spend sharing is on; landed commit ids are not shared). Creating a slot (`share --apply`) is Admin-only on the team server for now (a Collaborator is refused with a message saying so; whether Collaborators may create their own is an open owner question). Not built: `coowner` (waits on a team server route), and usage rows. Tests and the e2e case run against the real team server handler through `internal/serverteam/serverteamtest`; `internal/teamclient/teamtest` is kept only for a hostile-server case.
- `commandem lane-park set|clear|ls` (Mission m-60357b43, Agent runtime help group) parks a lane until an RFC3339 time or a condition, with a reason, so the `idle_lane_ready_work` trigger skips it. `set` and `clear` are refused inside `COMMANDEM_AGENT_RUN` or `COMMANDEM_PLUGIN` (they change who is woken); `ls` is read-only. The store is `<support>/lane_parks.json` in `internal/lanepark` (schema 1, 0600, `store.WriteAtomic` under a lock; a corrupt file is quarantined on the next set or clear and read as empty; a newer schema is refused and left byte-identical). `set <key> --reason TEXT (--until TIME | --condition TEXT) [--by NAME]` replaces one park (a condition holds until `clear` because the watch does not judge it; a time parks only while `now` is before it). The key matches the lane address, session id, or lane name (case-insensitive). `clear <key>` removes it. `ls` lists parks, including an expired time. `--json` is `{"lane_park":...}` for set and clear and `{"lane_parks":[...]}` for ls. `announce --lanes` prints an active park and adds `lane_parks` to the JSON. In `internal/rules.ReadyWorkFor`, a `watching` or `blocked` roadmap task is not ready work (even though `TaskState()` collapses unknown states to pending).
- `commandem support bundle [--out DIR] [--since 24h] [--apply] [--json]` (Mission m-625f8d30) writes a local bug-report archive for a tester: `versions.txt` (CLI version, OS, arch), `projects.txt` (registered project names, never paths), `doctor.json` (this binary's read-only `doctor --json`) and bounded tails (last 2000 lines, 256 KiB) of recently modified text logs from `~/Library/Logs/Commandem` and the support dir's `diagnostics/`. Every file is scrubbed (`internal/secrets`, email addresses, the home path as `~`, other `/Users/<name>` as `<user>`), then a post-scan refuses the whole bundle, writing nothing, if any secret, email or home path remains. Dry-run by default (lists files and redaction counts); `--apply` writes `commandem-support-<time>.zip` to `--out` (default Desktop, else home) with mode 0600, never overwriting, and prints the path. It never uploads or sends anything. `--json` is `{"bundle":{path,written,files,redactions}}`. No env var or flag turns scrubbing off; the post-scan refusal is tested in `internal/supportbundle` through a test-only seam.
- `commandem diag memory|lag` (DEV MODE ONLY: hidden from help, and refused with `commandem: diag is dev mode only...` and exit 1 unless `COMMANDEM_DEV=1` or `prefs dev_mode true`; off by default, not for normal use; see `docs/dev-workflow.md`, Dev mode) are the app lag and memory instruments (Mission m-25de40da, (owner request); trigger: owner-reported lag and growth with no record of either). They record evidence and fix nothing. In dev mode the app appends one sample every 5 minutes, off the main thread, to `<support>/diagnostics/memory.jsonl` (`ts`, `uptime_sec`, `resident_bytes`, `footprint_bytes`; capped at 2000 lines, about a week) and every main-thread stall of 250 ms or more, with its pane label, to `<support>/diagnostics/stalls.jsonl` (capped at 1000 lines). `diag memory [--json]` reads the memory log and flags a sustained rise: it needs at least 12 samples (one hour), then flags only when all three hold on the footprint series (resident when footprint is absent): the median of the last third is at least 64 MiB above the median of the first third, the Theil-Sen slope is at least 32 MiB per hour, and at least 60 percent of the steps between samples rose. Noise, a flat line and a sawtooth that returns do not flag. `--check` exits 1 when rising (otherwise 0); `--json` is `{"memory": {samples, rising, rise_bytes, slope_bytes_per_hour, up_fraction, first_ts, last_ts, last_footprint_bytes, reason}}`. `diag lag [--seconds N] [--pid P] [--dry-run] [--json]` takes a 10 s `/usr/bin/sample` of the running app (the installed /Applications build wins) plus a `ps` CPU and per-thread snapshot into `<support>/diagnostics/lag/` (newest 10 captures kept). It never activates the app and never needs root (no spindump); `--json` is `{"lag": {pid, seconds, sample, snapshot, notes}}`. The tray menu has a matching "Capture Lag Sample" item (shown only in dev mode) that runs the same verb off the main thread.
- `commandem push [<pattern>] [--remote origin] [--branch B] [--dry-run] [--json]` pushes ONE local branch to ONE configured remote, fast-forward only, through the repository's own pre-push hook, so a chat agent can push without the owner editing `policy.toml` or opening a Terminal (owner 2026-12-09). Trigger: the chat egress filter allows only model API hosts, so `git push` over ssh failed inside a chat. Mechanism: the chat sandbox cannot write the support directory root, so a confined caller files an inert request (`<support>/slots/push-requests/<id>.json`: project, remote, branch, requester claim; no command) and the chat's own `commandem chat` process, which is the parent of the sandboxed agent and outside its profile, claims it and runs the push. A caller that can write the support root (the owner's terminal) pushes in process. A launchd detached job was measured 2026-12-09 and cannot be started from a seatbelt-confined process (`launchctl bootstrap` and `submit` exit 5 under even a no-op `sandbox-exec (allow default)`), so the slot runner's hand-off is not the executor. The executor trusts nothing in a request: it re-resolves the project from the registry, the remote from the repo's own config (a name, never a URL or path), checks the branch name and that it exists, and builds a fixed argv (`git -C <dir> -c protocol.ext.allow=never -c protocol.fd.allow=never push --porcelain --no-follow-tags --no-recurse-submodules <remote> refs/heads/B:refs/heads/B`) with a scrubbed environment (no proxy, `GIT_SSH_COMMAND`, askpass or repo override from the caller). Refused, with a named rule: `--force`, `--force-with-lease`, `--mirror`, `--delete`, `--no-verify`, `--tags`, `--all`, `--prune` (exit 2), any extra argument (exit 2), a `+` or `:` refspec, a flag-shaped or odd branch name, a remote that is not configured, a push URL that is `ext::`, `fd::`, plain `http`, `git://` or has several push URLs. The pre-push hook always runs; a failing hook blocks the push (outcome `failed`). Visibility: Commandem cannot learn a remote repository's visibility without credentials and a network call, so every repository is treated as private. The first push through the verb must use the remote named `origin` and pins the repository's destination identity (host and `owner/repo`, with `github*` deploy-key aliases normalized to `github.com`, or a canonical local path) in `<support>/push-pins.json`; afterwards a remote that resolves to a different repository is refused (`remote_mismatch`). Authority: refused inside an unattended run or a plugin (`COMMANDEM_AGENT_RUN`, `COMMANDEM_PLUGIN`) unless `<support>/push-policy.toml` sets `allow_unattended = true`; `disabled = true` there turns the verb off. With no policy file the default is ON for the owner's own interactive lanes, which is the first-run default: a new user edits nothing. The `git push` entry in the deny-list floor is unchanged (raw `git push` from a chat still fails); this verb is the sanctioned path. Every push is disclosed in the chat (the verb prints the sha, branch, remote, identity and receipt id) and recorded as one row in `<support>/push-receipts.jsonl` (schema_version 1, additive: id, ts, project, outcome `started|pushed|failed|refused|dry-run`, rule or reason, remote, branch, sha, remote_identity, pin, argv, exit_code, output tail, executor `in-process|chat-proxy`, requester claim and whether the lane was authenticated). Refusals also land in the refusal log as source `push`. `--dry-run` validates and prints the plan and writes nothing. `--receipt <id>` shows a receipt; `--drain` runs the queued requests for the project by hand. `--json` is `{"push": {...}}`. Security review 2026-12-09 hardening: the pre-push hook runs inside the requesting chat's own sandbox floor (the same profile builder as the chat, loopback-only network, no ssh) with git's pre-push arguments and stdin; only the final `git push <sha>:refs/heads/B` has network and ssh, run with `core.hooksPath=/dev/null` for that one invocation because the hook already ran. A hook that fails or is denied refuses the push; with no sandbox profile the hook is not run at all (`no_sandbox`). Each chat has a private key in its scratch directory (`commandem-push-auth.json`, 0600); a request carries the key id and an HMAC over its fields, the executor verifies it in constant time, a proxy drains only its own chat's requests (another chat's are left alone, unsigned ones are refused), and the unattended/plugin refusal is enforced against the verified chat. The pushed object is the sha recorded at check time. Request files are opened with `O_NOFOLLOW` and read from the same descriptor. Only GitHub's own hosts and `github-<name>-deploy` aliases normalize to `github.com`. A repository whose `config.worktree` sets `core.*`, `url.*`, `credential.*`, `remote.*` and similar keys is refused (`worktree_config`). Only Claude chats with a sandbox profile serve queued pushes. Second review (2026-12-09) changes: every chat's scratch directory now lives under one folder (`<TMPDIR>/cmdm-chats/`) that each chat's sandbox denies reading except its own scratch, so a sibling chat (an unattended run) cannot read another chat's key; the key stays a file because the agent's tools need it and an environment variable would be inherited by every child and readable through process listings. The receipt's `requester` is the draining chat's own lane as the chat ledger records it; what the request said is `claimed_agent` / `claimed_lane`, and `key_verified` says the signature held (`requester.authenticated` is kept, same meaning). After the hook the executor resolves the remote again and refuses (`changed_during_hook`) if the push URL, destination identity, pin or repository changed; the final push names the resolved URL, not the remote, and pins `core.sshCommand=ssh` and `credential.helper=`. The branch tip is not compared after the hook: the argv pushes the sha recorded before it. A `started` row is written before the push, then the final row for the same id; a malformed or unreadable request file is refused with a receipt (project unknown), and another chat's request that no live proxy claimed within twenty minutes is expired with one. Pin and visibility limits: the FIRST push through `origin` pins the destination, whatever it is; visibility is never checked, only approximated as "same destination as the first push", so a repository that was public at the first push stays allowed and a first push to a public repository is not detected. Not a boundary against a process that is already unconfined, and not a claim that a request file cannot be forged: a forged file can only ask for what the verb itself allows. Unproven: end to end from inside a real chat sandbox on a live app (the lane-level proof needs the relaunched app); the queue path is tested with a simulated confined caller.
- `commandem refusals [--since D] [--json]` counts guardrail refusals and coordinator bounces from the content-free refusal log `<support>/refusals.jsonl` (Mission m-e1c2f028; trigger: git shim, hook-bypass and build-slot refusals and READY bounces were chat text only, so they could not be counted). Read-only. Rows carry source (`git_shim`: stash, other-lane workbench, Mission trailer; `hook_bypass`: no-verify or hooks-path; `build_slot`: unusable slot dir, failed acquire; `bounce`), rule, executable basename, project and lane, never argv. `--json` is `{"refusals": {total, by_source, by_rule, since}}` with `by_rule` keyed `source/rule`; `--since` takes 90m, 36h or 7d; a bad window exits 2. `announce --kind bounce --branch B --reason-class tests_failed|gate_failed|merge_conflict|stale_base|scope_violation|missing_evidence|other [--to @lane]` records a coordinator bounce: the announce JSON gains an additive `bounce` {branch, reason_class, to} (absent for every other note) and one `bounce` row is logged after the note is staged. A bounce sent with `--when` (deferred) is not counted. Hook-bypass refusals reached through the policy gate itself (internal/agents, reserved) are not yet logged; only the git shim's path is.
- `commandem slot ls` identifies CPU idle, memory pressure, and runaway load holds on macOS. Normal and release jobs require known idle at or above `build_slot_min_cpu_idle_percent` (default 20), known noncritical memory pressure, and load at or below the ceiling (default 24 x logical CPUs, overridden by `COMMANDEM_SLOT_HARD_LOAD`). Queue rows show the recorded requester or `unknown`.
- `commandem slot cancel <job-id> | --label L [--yes] [--json]` (Mission m-8440db10; trigger: 2026-12-05 five stale release-priority jobs held the queue and respawned when their pid was killed, because a detached job is a launchd job `com.commandem.slotjob.<id>`) drops queued or running slot jobs: removes the launchd job, stops the recorded waiter if it is still the same process, and marks the record `canceled` (reason says so; `slot status` shows CANCELED). Destructive: it prompts, and refuses without `--yes` when there is no terminal or with `--json`. A detached job's record carries the additive `launchd_label`, and `slot status` lists it next to a queued or running job.
- `commandem slot run [--label X] [--priority fast|normal|background|release] -- <cmd...>` / `commandem slot status [--json]` / `commandem slot stats [--json] [--since D]` limit heavy builds per machine (Mission m-d5a7034b; trigger: eight parallel Swift builds drove load ~400 on 16 cores, and on 2026-11-25 about nine lanes drove it to ~300 with the cause never convicted). `run` holds one of N flock slot files under `<support>/slots/` for the life of the command (waits in arrival order with a visible stderr line when all are busy, passes the exit code through, the child inherits the lock so a killed wrapper cannot free the slot early; a nested `slot run` inside a held slot runs directly). N resolves as `COMMANDEM_BUILD_SLOTS` env > `build_slots` pref (`prefs --set build_slots 3`) > derived default: 1 under 24 GB RAM or under 10 performance cores, 2 from there up, 3 from 64 GB RAM and 12 performance cores (this 16-core, 128 GB Mac). On platforms using legacy load admission, the derived default floats: on the 3-slot class N is 2 to 4 by the 1-minute load average per core, decided at acquire time from a sysctl sample shared through `<support>/slots/scale.json` for 5 seconds (above 2.0 per core: 2; below 0.75: 4; else 3; hysteresis: leaves 2 only below 1.75, leaves 4 only above 0.95). It governs new acquisitions only, a held slot is never revoked; each change is appended to `scale-changes.jsonl`, and the Lookout (`admiral status --json`, additive `build_slots` {effective, base, adaptive, load_per_core, changed_at}) reports it. `--priority` is a class: `fast` takes the one reserved fast slot (`<support>/slots/fast-0.lock`, outside N, its own queue; background and normal jobs never take it, so a push waits only for another fast job), `release` (owner only: refused when COMMANDEM_AGENT_RUN=1 or COMMANDEM_PLUGIN=1) waits in its own queue that every normal waiter yields to, never touches a running job, and uses the same resource admission as normal jobs on macOS. On other platforms, release bypasses the adaptive load hold below the legacy ceiling (6 x CPUs by default), with a receipt recording the bypass. `normal` runs as is, `background` runs at `nice -n 10` on every Unix (no macOS background QoS, which throttled work people wait on; no root; the app's own processes are untouched). Without the flag the class comes from the label: fast for `push-main`, `land`, `landing`, `focused-test` (a short focused job is exactly this set or an explicit `--priority fast`, never guessed from duration); background for `swift-rerun-failed`, `harness-mutants` and labels starting `test` or `go-test` (never `menubar-build`, `build` or `swift-test-focused`, which a person or a commit waits on); normal otherwise. Every `run` that took a slot appends one record to `<support>/slots/runs.jsonl` when its command ends (v 1: label, lane, slot, slots, priority, additive mechanism (`nice10` when niced), queued_at, started_at, finished_at, wait_seconds, run_seconds, exit_code, load_queue, load_start; capped to the newest 20000 lines; a wrapper killed outright writes nothing). `status --json` keeps `slots`, `source`, `state` and adds `fast` (the fast slot), `wait` (24 h overall count and p50/p95 wait and run) and, when adaptive, `scale`. `stats` prints p50/p95 wait and run per priority class and per label (`--json` is `{"stats": {count, overall, by_label, by_priority}}`, nearest-rank percentiles; `--since` takes 90m, 36h or 7d). `swift-test-focused.sh` and `menubar/build.sh` run their swift invocations through it when the binary supports `slot`, else directly; the machine-wide `lockf -k /tmp/commandem-swift-build.lock` is retired (each tree has its own `.build`, the post-commit build tree has its own worker lock, SwiftPM serializes two invocations in one `.build`); an old instruction that still uses `lockf` keeps working, it only serializes more. Cooperative: it bounds only callers that use it.
- `commandem land request <sha> --msg-file <path> [--run <regex>] [--alone]`
  records a landing request from a registered checkout and prints its ID.
  The request pins a full commit ID and copies the merge message into the
  local queue. `commandem land status [id] [--json]` lists queued requests
  and checks whether each commit is already on its registered project's
  `main` branch.
- `commandem land hold --reason <text>` pauses new landing requests after
  the current job. `commandem land resume` clears the hold. `land cancel`
  writes a terminal refused result (reason `canceled`) outside the control
  ledger, so a lost or torn ledger cannot bring a canceled request back. A
  corrupt control ledger is kept as `control.json.corrupt` and replaced by a
  held one that records the file in its `recovered` field. Whichever caller
  finds the damage (the runner, `hold`, `cancel`, `reorder`, `resume`, or an
  interrupted recovery that left only the `.corrupt` file) leaves the same
  state: `hold` keeps the field and the verbs print the notice on stderr. The
  first `resume` after that refuses and names the file; the next `resume` is
  the acknowledgment that clears it. Only a cancel recorded as a result
  survives a lost ledger; a hold or reorder lost with it is not recovered.
  Invalid queue entries are kept as
  `quarantine/<id>.json.corrupt`; a request from a newer Commandem is skipped
  and left in place, and `land status` lists it as `skipped`. Nothing in the
  tree runs a queued landing yet: `RunNext` and `PrepareMergeTree` in
  `internal/landing` have no non-test caller, so no code path updates main
  from the queue.
  `commandem land reorder <id> --first` and `commandem land cancel <id>`
  apply to pending requests.
- `commandem land <sha> --message <text>` merges an exact commit into a clean
  primary `main` checkout. It checks the project's write window, checks for
  conflicts without writing the checkout, and runs the installed merge and
  commit-message hooks. The pre-merge-commit hook also checks the window for
  ordinary Git merges that create a merge commit.

- `commandem window show [<project>]` reports the state, holder, reason,
  and expiry. `window check [<project>]` exits nonzero during an active hold
  and discloses expired holds without blocking. Primary commit and merge-commit
  hooks use the check. A raw fast-forward has no merge-commit hook, so use
  Commandem's guarded landing flow.
- `commandem window open|hold|release [<project>] --reason R` records a local
  Git write window for a registered project and its linked worktrees. The
  holder session is recorded when known. Holds default to two hours and
  accept a `--ttl` duration. A hold can link an existing Mission in the base
  project with `--mission Project@m-id`. A legacy `Project#N` input is stored
  as the durable ID. The resulting `--json` window includes `mission_ref`
  when linked, including after release. An active hold refuses workbench
  land and pushes with its holder and reason. Expired holds explain why the
  operation can proceed. Raw Git
  pushes use the installed pre-push hook. Older or missing readers allow
  pushes on hosts with no window state and refuse when it may exist.
- `commandem workbench take <provider> [<project>] [--json]` and `commandem workbench take --release <slot> [<project>]` (Missions m-d5a7034b, "workbench take hands one slot to one lane") hands out a free slot from a small per-provider pool (`<provider>-1..N`, N = `workbench_pool_size` pref, default 4, max 16) instead of one workbench per task. A slot is free when it has no uncommitted changes, no commits missing from trunk and no running process with its cwd inside; a free slot is brought to trunk with `merge --ff-only` (never a reset) and its path is printed alone on stdout (details on stderr; `--json` key `take`). A new slot is created only while fewer than N exist; otherwise it refuses and names why each slot is busy. The whole decision runs under a per-project lock (bounded 60s wait, then a plain refusal) and writes a RESERVATION (`<support>/workbench-reservations/<project>.json`, schema 1: slot, owner pid + start time of the nearest agent ancestor else the caller, time) that makes the slot busy for other takers and shows in `workbench ls` as "reserved by pid N since T" (`--json` `reserved`); `take --json` adds `reserved_until`. The owner is the nearest agent ancestor process (matched on comm and args; `COMMANDEM_TAKE_OWNER_PID` overrides); when none is identified the reservation is held by TTL alone. A reservation lapses when an identified owner is gone and the slot is untouched after 2 minutes, or after 30 minutes with the slot untouched, and is dropped the moment the slot has uncommitted changes or unlanded commits; `take --release <slot>` clears the reservation and owner lease now. `workbench rm` and `prune --apply` clear removed slots' reservations. A corrupt file is quarantined and read as empty; a newer-schema file is never rewritten. A slot whose folder was deleted is cleaned and recreated. `workbench prune`/`doctor` (with `--apply`) and `workbench rm` also remove registry entries whose folder is gone plus prunable git worktree records (branches kept); counts under `dead_workbenches` in `--json`.
- `commandem workbench claim <slot> [<project>] [--task T --mission M --member ID --parent-session S] [--json]` (Mission m-8d15bb06, "One lane identity for workbenches and squadrons") records the lane already working in a pool slot: it writes or refreshes the slot's lease with the caller's owner (session from `COMMANDEM_SESSION_ID` or the engine's session id, agent = the slot's provider prefix) and prints the slot directory on stdout (`--json` key `claim`: `project`, `slot`, `agent`, `session`, `dir`, `refreshed`). It refuses, naming the holder, when a lease names a different session that may still hold the slot (state other than landed, stale or abandoned); the same session refreshes and keeps the first `taken_at`. Slot identity is the FOLDER (`<base>-<provider>-<n>`), not the branch: `ls` and `take` name a slot by its folder even when the branch inside was renamed or is not `agent/...`, `ls --json` adds `slot`, and a slot with uncommitted changes, unlanded commits or a running process adds `in_use: true` and `owner_known` (false with no lease naming a session or process; the text says (owner request)). `workbench new` now writes the slot's lease too.
- `commandem workbench owns [--dir <tree>] [--json]` (Mission m-8d15bb06) is the guard's fast, read-only question: may the caller work in this tree? It resolves the caller through `laneid.Caller` (the same identity `take`, `claim`, `window hold`, `squadron join` and the squadron lease use: `COMMANDEM_SESSION_ID`, then `CLAUDE_CODE_SESSION_ID`, then the live ledger row of `COMMANDEM_CHAT_ADDRESS`, then the row of `COMMANDEM_CHAT_PREFERENCE_KEY`, then process ancestry) and compares it with the slot lease's holder: the same tab (`owner.lane_key`, the tab's preference key), the same session, or a sub-agent of the holder's session; a holder bound to a squadron member matches only that member. Exit 0 when the caller owns the slot containing `--dir` (default the cwd), the tree is not a pool slot, no lease names a holder, or the caller cannot be identified (a legacy pass; an agent lane, `COMMANDEM_CHAT_AGENT` set, appends one line to `workbench-guard.log` in the support directory). Exit 1 with `commandem: workbench <slot> is held by <holder>...` on stderr when another holder owns it; exit 2 on bad usage. No network, registry load or git. `--json` prints `{"owns": {dir, owns, slot, holder, reason}}` and keeps the same exit codes. A closed tab whose address is reused never inherits: an address resolves only while its ledger row's process is live, and a lane key is a preference key, never an address. A resumed or restarted tab (same key, new session or address) refreshes its lease in place on `claim`, keeping `taken_at`.
  A successful take writes or replaces one private owner lease at
  `<support>/workbenches/<base-slug>/<slot>.json` before printing the path.
  `--task` records a single line of at most 200 characters.
  `--mission`, `--member`, and `--parent-session` record the Mission or
  step reference, squadron member, and parent session. These flags override
  `COMMANDEM_SQUADRON_TASK`, `COMMANDEM_SQUADRON_MISSION`,
  `COMMANDEM_SQUADRON_MEMBER`, and `COMMANDEM_SQUADRON_PARENT_SESSION`.
  `COMMANDEM_SQUADRON` records the supplied squadron reference.
  The owner session comes from `COMMANDEM_SESSION_ID` or an exact ledger
  match using the inherited chat address or discovered owner's PID and start
  time. A project or working directory supplies no session identity.
- `commandem acp ls|add|rm` manages `acp_agents.toml`, the declared-custom-ACP-CLI registry Mission 806 shipped (`internal/acpagent`): a saved profile routes as `--agent acp:<name>` for `chat`, `autopilot`, and now `open` (`internal/agentcli.Lookup` resolves `acp:<name>` dynamically against the registry, so no built-in dispatch-registry entry is needed per declared CLI). `acp ls [--json]` lists every profile plus a live `available` (PATH-resolves) readout; `acp add <name> --command <path> --sandbox confined|none [--label L] [--arg A]... [--env K=V]... [--egress-host H]...` validates the command exists (refuses an entry whose binary can't be found) and refuses a `--command` containing a shell metacharacter (a hygiene check at the input surface -- the profile's own launch never shells out); `acp rm <name>` removes one. Per the CLI conventions below, these are registry-noun edits and act directly, like `tag add` -- no `--apply`/confirmation. `acp add` is refused inside an unattended agent run or a plugin-invoked commandem (the same self-escalation class as `agents --create --template`/`fleet add --kind managed-agents`): a run must not register new agent executables for itself. See docs/acp-agents.md for the full design, mode-mapping table, and sandbox-posture honesty caveats.
- `commandem acp serve [--dry-run] [--agent A] [--cwd DIR] [--json]` runs Commandem as an ACP agent over stdio for editors (Zed, JetBrains). Each editor session is a Commandem chat on the registered project containing the editor's cwd; permission asks go to the editor, owner deny always refuses without asking. Refused inside an unattended run or a plugin. `commandem acp prefs [--auto-register=B] [--editor-buffers=B] [--forget-declined]` reads or sets the saved editor-session answers (acp_serve.json). Design: `design-commandem-acp-agent` (internal, not in this repo).

Terse, authoritative enumeration. Detailed behavior lives in the relevant
section above or in `commandem <verb> -h`.

- **API provider registry:** `commandem provider ls|add|rm|discover|test` stores named
  profiles in `providers.toml`. Add with `--family`, `--url`,
  `--credential-ref` (environment variable name or `keychain:item`), optional
  repeatable non-secret `--header k=v`, and `--default-model`. Discovery and
  the tiny completion test currently support `openai-compatible` only.
  `--model profile:<name>` selects a profile for eval/review/suggest;
  `POLARIS_LLM_PROFILE` (or `COMMANDEM_LLM_PROFILE`) selects it for `local`.
  Credentials resolve at request time; Keychain reads and chat integration
  are deferred. `--json` emits an object, with clean stdout on failure.

- **Status & observation:** `status` cross-project attention view
  (agent-workbench lanes are HIDDEN BY DEFAULT from `status`/`stream`/
  `projects`/web `/api/status` -- Mission 800: 191+ of a real 260-project
  registry were `commandem workbench new` lanes, paying a full git+gh+
  claude+vscode fetch per lane; `--include-workbenches` opts back in, a
  base project shows a `(N workbenches)` count and the hidden-lane footer
  names the flag; measured 26.3s->13.0s on the real registry. A fleet
  node unreachable on repeated pulls now warns on stderr once per hour
  instead of every call, `fleet.StaleNodes` (3+ consecutive failures)
  surfaces read-only in `doctor`, `fleet --json`'s `stale` field, and a
  `status` banner); `log`
  tail a project's log; `stream` NDJSON status feed (also serves `/api/status`
  STALE-WHILE-REVALIDATE: a cold shared cache serves the last persisted
  snapshot instantly, marked `stale:true` + `stale_seconds`, while a
  singleflighted background refresh warms it for the next call); `ui` terminal TUI;
  `sessions` list/tail claude sessions (`--ledger` shows a session's
  compaction re-seed ledger, phase 31 P2); `trace` replay a session's
  prompts + tool calls (key arg, error, latency) / `--stats` tool
  histogram across all of a project's sessions; `config` a project's
  claude config; `stats` per-project messages/tokens/commits; `usage` aggregate Claude
  usage; `complexity` score a task's difficulty (free, deterministic) +
  suggest a lighter claude model/effort for simple work (backs the chat
  composer's cheaper-model nudge); `history` check-transition log;
  `activity` cross-project activity FEED (commits + finished agent runs +
  check transitions + deploys, newest-first, each event a stable id;
  `internal/activity`) -- backs the menubar home news-feed and takes an
  optional `<pattern>` to scope to one project; `comment` attach a LOCAL
  note to a feed event by its stable id (`comments.jsonl`; distinct from the
  outbound `pr --comment` / `review --post comment` GitHub-PR comments) --
  `--list` shows recent, and `activity --json` folds each event's comments
  in; `search` parallel git grep; `chatsearch` the CONVERSATION
  counterpart -- CROSS-ENGINE full-text search across every project's
  claude + codex + gemini transcripts (each session tagged `[claude]`/
  `[codex]`/`[gemini]`), ranked hits-then-recency, bounded/redacted
  snippets, `--role`/`--since`/`--group`/`--tag`, `--json`; answers
  "which chat, in which repo, on which AGENT, did I discuss X?" that a
  single-repo single-agent search structurally cannot (a neutral
  `sessiongraph.ConvSession` unifies the three engines' full-turn
  readers -- claude.Transcript, codex/gemini SearchSessions -- behind
  the `search` fan-out/redaction pattern; a power-user-gap fill);
  `pressure` machine COMPUTE pressure -- load/core, memory, and the heaviest
  processes each ATTRIBUTED to the registered project its command line lives
  under (a training binary in a repo's build cache, a `commandem chat <proj>`);
  the "why is it laggy?" question answered in code (`internal/sysmon`, one `ps`
  + the syscap load/RAM readers, no daemon). `--json`, `--watch`; a one-line
  saturation banner also folds into `commandem status` when load/core > 0.6, so
  the attention view spans repo state AND compute (phase 42, rooted in three
  2026-07 hand-diagnosed lag incidents);
  `context` semantic retrieval over one project's code/docs (RAG;
  relevance-ranked, vs `search`'s exact grep); `monitor` HTTP health
  checks; `links` run link-check hooks; `vulns` scan declared
  dependencies for known vulnerabilities via OSV-Scanner (route,
  never rebuild; `internal/vulnscan` + vulnscan.json, --json/--watch,
  --install (launchd/systemd, --interval 24h default since vulnerability
  databases change daily not per-commit; mirrors `links --install`),
  --uninstall; a critical/high finding raises attention like a down
  monitor, NOT folded into `health`; remediation stays a human `enqueue`
  decision, never auto-staged); `codescan` (`commandem codescan [<pat>]`)
  scans projects' SOURCE CONTENT, fleet-wide and parallel like `search`, for a frozen,
  path-filtered pattern set (`internal/codescan`: eval/exec injection,
  unsafe deserialization, shell injection, XSS sinks, disabled TLS
  verification, weak crypto, GitHub Actions script injection, hardcoded
  credentials reusing `internal/secrets`) -- distinct from `vulns`
  (declared DEPENDENCY CVEs) and `policy` (tool EXECUTION); `--json`,
  `--diff` (scope to uncommitted changes); a critical/high finding raises
  attention (rules.codeScanHighSeverity), never auto-acts; per-rule
  precision/recall is measured against a labelled corpus
  (`code-content-security-precision` (internal, not in this repo), gated by
  `TestCodeScanPrecision`). ALSO rides the existing `commandem hooks`
  PreToolUse mechanism as an ADVISORY (never blocking): the same
  already-installed tier hook now also names a critical/high
  eval/exec-injection, unsafe-deserialization, shell-injection, XSS,
  disabled-TLS, or hardcoded-credential pattern in a pending
  Edit/Write/MultiEdit via `additionalContext` -- no `permissionDecision`
  key, so the turn always proceeds; `COMMANDEM_HOOKS_NO_CODESCAN=1` opts
  out; `stalled` list stuck Claude
  sessions (a chat left waiting on you past a window, or a session gone
  quiet mid-task) -- rides the existing attention->notify->trigger
  pipeline (no new event source), labels each owned (nudge-able) vs
  external (adopt-only), idle threshold is model-tiered (a fast model's
  silence is suspicious sooner than a deep one) and env-overridable
  (POLARIS_STALL_WINDOW); `diff`
  uncommitted changes; `repos` cross-project git-state rollup (dirty /
  ahead / behind origin / extra-branch counts across every project in
  parallel; `--all`/`--group`/`--tag`, `--dirty`, `--json`) -- the
  situational-awareness counterpart to `exec --all "git status"`, and it
  surfaces the branches an orchestrate broadcast left behind; `stash` git
  stashes; `reviews` PRs awaiting review; `inbox` the UNIFIED review
  inbox -- ONE urgency-ranked, fleet-wide list of everything that needs
  you, normalizing the review surfaces (pending tool approvals / agent
  plans awaiting approve / roadmap<->GitHub sync conflicts / blocked
  runs / killed+failed+worktree-done runs / PRs awaiting review) into
  one stream sorted by inbox's OWN urgency tiers (approvals 100 >
  plan 70 > blocked 68 > review 60 > conflict 55 > failed 50 >
  finished 45 > killed 40) -- mirroring rules.Urgency's attention-bucket
  reason chain EXCEPT for killed, which sits LOWEST here and
  deliberately diverges from rules.Urgency's killed=65 (still correct
  for `status`'s per-project attention bucket, which has no
  repeated-row problem to solve). Every killed item is owner-initiated
  by construction (a deliberate `commandem kill`, never a crash), so
  collapseKilledItems folds every kill on the SAME project into ONE
  summary row (a count plus the newest run's own title/detail/ref/
  action) instead of one row per kill -- a real session had 40 of 43
  inbox items be kills, drowning everything else needing review. Each
  item carries a normalized kind/ref/action so the app's keyboard-driven
  inbox renders + dispatches them uniformly; `--json`, `--no-prs` (skip
  the gh fan-out), `--kind`, `--since`; `--next [--after ID]` is NAVIGATION ONLY
  (`internal/nextitem`): the next item waiting on you, as "2 of 7: why", wrapping; `--json` also
  lists every row (each with `kind`, `tier`, `reason`). Order is the HOME tiering,
  not raw urgency: approvals and plans, blocked or failed runs, stalled
  sessions, review (PRs, finished runs), failing checks (folded into a
  same-project row as "also N checks failing"); killed runs are left out.
  `--json` also carries per-source status (`sources`: a failed source is named
  in the line, never read as an empty list), `muted_count` (ack/snooze hides
  stalled and check rows; approvals and plans ignore mute) and `after_found`.
  rules.Urgency and the inbox tiers are unchanged
  The app's next-waiting shortcut (default Cmd-J, rebindable) walks the same
  list. Reuses approvals.List + the
  agents run store + reviews' fetchReviewPRs (no new data source) -- the
  "cross-view completed" the positioning thesis is built on;
  `deps` inter-project dependencies; `time` est. time from commits;
  `digest` weekly work summary; `commandem week --json` joins the weekly digest,
  needs-you inbox, roadmap candidates, verified completions, reminders, and
  provider usage in one concurrent snapshot; `commandem privacy show|scan|evaluate`
  inspects committed project classification, runs a bounded content-free local
  sensitivity scan, and previews a named Profile's data-use decision without
  launching a provider; `cost` est. Claude cost (per-project
  dollar rollup); `tokens` token usage + CACHE-AWARE, PER-MODEL cost
  broken down by project, session (task), and model family
  (Opus/Sonnet/Haiku) -- `--by-session`/`--by-model`, `-n`, `--period`,
  `--json`; the correct-numbers analysis home the flat-Sonnet `cost`
  estimate lacked (Opus ~1.7x Sonnet; a cache read is ~0.1x fresh input,
  and reads are ~97% of tokens, so the flat rate both understated
  Opus-heavy work and overstated cache-heavy work). On a flat-rate plan
  the dollar figure is an estimate vs list pricing, not an invoice --
  the value is the relative analysis. `internal/tokens`; `waste` flags two
  independent usage-waste signals, same verb, same Finding shape
  (`internal/wasteanalysis`). Detector #1: a session's model TIER outranks
  what the complexity-aware router (`EstimateComplexity` -> `QualityForTier`
  -> the low/medium/high -> Haiku/Sonnet/Opus tier the router + pricing
  already encode) would pick for its task -- read off `tokens.Build`'s
  per-session rows + their first-message title, so it compares REAL usage
  against the EXISTING routing policy, inventing no heuristic
  (`waste-detector-accuracy` (internal, not in this repo) -- the honest headline is overall
  precision ~69% but high-confidence precision 100%, which is WHY the
  default shows only the clean signal). Detector #2: a session's prompt-cache
  hit rate (`tokens.Row.CacheHitRate`) falls well below a derived
  turn-count-only ideal (`(T-1)/(T+1)`, cachehitrate.go) -- a signal distinct
  from model tier (a session can be on the right model and still burn money
  re-sending context that should have been cache reads); measured precision
  83% overall, 100% at high confidence (docs/cache-hit-rate-detector-
  accuracy.md -- the honest limit is a post-compaction session reads as low
  through no fault of its own). OBSERVATION-ONLY (never writes, never
  spends, never auto-acts) at every confidence level for both detectors;
  high-confidence findings by default, `--all` for the noisier
  medium-confidence ones, `--json`. Each is a measured CLAIM: a labelled
  corpus scores the real detector and gates its accuracy before it ships;
  `projects` list
  the registry; `screenshots` list recent screenshots / `--watch` for new
  ones to analyze; detection is folder (fast) + Spotlight (`kMDItemIsScreenCapture`, other folders/renames) deduped by path; `prefs screenshot_sources`; see `screenshot-detection` (internal, not in this repo); `gitguard` watch registered repos' git METADATA (the
  shared config + every index, worktrees included) for out-of-band
  changes -- each change durably logged with a config key diff + a
  process snapshot (`internal/gitguard`; the sentinel from the
  2026-08-13 hook-env GIT_DIR corruption postmortem, see
  scripts/git-hooks/pre-push). Opt-in by design (runs only while you
  run it, the notify/runner discipline); `--once` records the baseline
  and exits. `board` read the CROSS-PROJECT MESSAGE BOARD -- the
  "communicate with the others" fleet rung: notes one project (or the
  owner) addressed to another (or broadcast to `all`), so an agent learns
  what OTHER repos need from the one it's in (awareness + handoffs a
  single-repo agent can't have). Bare = the whole board; `<project>` =
  that project's thread PLUS what it's currently working on (its `now`
  roadmap Mission, read from commandem's own data, no subprocess);
  `--unread`, `--mark-read`, `--json`, `-n`. The POST half is the `tell`
  verb; reading NEVER triggers a run (pull-based -- posting a note is not
  a swarm trigger, the doctrine line held). Backed by `internal/board`
  (append-only board.jsonl + a separate read-set). Exposed over MCP as
  `commandem_board` (read) + `commandem_board_post` (post -- the WRITE
  tool, but of the enqueue-safety class: it stages a note the recipient
  reads when it orients, never triggering a run), so the Admiral (or any
  agent in any repo) both learns what other repos need AND hands work off
  to them.
- **Dispatch:** `open` open in a coding agent (claude default; `--agent
  codex|gemini|copilot|aider|grok` (Mission m-0dbd288f) or
  a per-project `agent =` in commandem.toml --
  the v2 "conductor" P1, `internal/agentcli`) / VS Code / Terminal; `ack` mute;
  `snooze` defer; `check` run check_command; `run` start run_command;
  `stop` stop it; `exec` run a shell command ACROSS projects in parallel and
  aggregate the output -- the cross-project broadcast console (`--all` /
  `--group` / `--tag`, or an `exec <pattern> "<cmd>"` name-substring match;
  `--dry-run` previews targets, a multi-project run confirms once unless
  `--yes`, output secret-redacted like log/diff/search, `--json`); it runs a
  command you typed, not an agent task, so no denylist/quota -- you own the
  command; `announce` broadcast an OPERATOR NOTE into LIVE chat sessions
  (the missing third broadcast: exec=repos, orchestrate=new runs,
  announce=OPEN conversations) -- `announce [--all|--group|--tag|<pattern>]
  "<msg>"` STAGES the note to the cross-process `internal/announce` store;
  the menubar app's watcher drains it and delivers "[operator] <msg>" into
  each LIVE session as the next turn (the documented-safe mid-turn stdin
  write-through), saves a non-live project's note as a visible pending card
  with `--draft`, else skips it. Staging prints a correlation ID, not a
  delivery claim; the watcher writes a content-free durable outcome receipt
  (`delivered|drafted|skipped|expired`) and `announce --history [-n] [--json]`
  inspects it. `announce --receipt <id> [--json]` reads one exact ID from
  the current staging, named mailbox, or routing receipt store. It exposes
  `staged`, `delivered`, `read` (with explicit `read_at` evidence), or
  `expired` in `receipt.lifecycle`, plus the routing `resolved_at` when known.
  Other routing outcomes retain their own labels. App handoff and provider
  input acceptance are distinct from a read. Current producers record no
  read timestamps. For older archived outcomes use `announce --history --archived`.
  Use `--kind` to label a staged note as `status`, `ready`, `failure`,
  `decision`, or `question`. Valid `ready.v1` reports automatically use
  `ready`. Untagged notes use immediate handling. Delivery follows the
  existing path for every kind.
  Addressed notes generate reply commands with `--draft`, so a
  reply sends when its target lane is live and becomes a visible pending card
  when that lane is not live. Each live delivery SPENDS A TURN, so it confirms
  once (targeted-count upper bound, since the app resolves live-vs-non-live)
  unless `--yes`; `--json`/`--dry-run` machine/preview. Staging is refused for
  plugin/unattended-agent invocations (it steers live human sessions) and
  NOT exposed over MCP. Explicitly NOT for hook/infra changes that must
  self-teach AT THE GATE (enforcement beats instruction); `steer` message a
  project's RUNNING autopilot -- stages an operator note the run consumes on
  its next turn, marked [operator] (phase 381; spends nothing, expires after
  2h undelivered; refused for plugins and unattended runs -- an ungoverned
  run-to-run channel is exactly what the A2A-B1 battery measured at 58%
  injectable, so peer messaging goes only through the phase-388 bus).
  Addressing (381.5): a project pattern delivers to whichever of the
  project's runs drains first, `steer --run <id>` delivers ONLY to that run
  -- and every run now has an id, because BARE autopilot registers a
  queue-visible AgentRun like fleet workers always did (so `queue` shows it
  and `kill --run <id>` stops exactly it); `deploy`
  pre-deploy readiness gate (git clean + tests +
  health) then run deploy_command (`--check` gate-only, `--force`,
  `--skip-tests`, `--yes`, `--json`); `release` Conventional-Commits-driven
  semver + changelog automation (the 2026-10-28 release/environments design,
  Track B) -- bare `release <pattern>` PREVIEWS only: the last semver tag
  (`v[0-9]*.[0-9]*.[0-9]*`, or "none" treated as v0.0.0), every commit since
  it classified feat/fix/perf/.../non-conventional (never silently dropped --
  listed explicitly), the computed bump (any breaking commit -> major, else
  feat -> minor, else fix/perf -> patch, else "nothing release-worthy"; PRE-
  1.0 POLICY: while the last tag's major is 0 a breaking change bumps MINOR,
  not major -- 0.x has no stability guarantee to break and promoting to
  1.0.0 is an owner call, never automatic), and a changelog section preview;
  `--version X.Y.Z` overrides the computed version (validated semver, must
  be greater than the last tag) and `--bump major|minor|patch|prerelease`
  overrides the computed bump -- pass only one. `--json` emits
  `{project, last_tag, next_version, bump, commits[], non_conventional[],
  changelog_markdown}`. `release <pat> --apply` refuses on a dirty tree, a
  detached HEAD, or an existing tag, then writes a MANAGED, per-version
  CHANGELOG.md section (markers scoped by version so prose outside them is
  preserved byte-for-byte and a malformed/ambiguous marker refuses rather
  than risking corruption, the same invariant `brief`'s CLAUDE.md block
  holds), commits it `chore(release): vX.Y.Z`, and creates the annotated tag
  -- confirms once unless `--yes`. `release <pat> --push` is a SEPARATE step
  that pushes the tagging commit's branch + the tag to origin (never force);
  used alone (no `--apply`) it targets whatever release tag already exists
  locally -- never a freshly recomputed "next version", which would
  incorrectly see nothing release-worthy once that tag is itself the last
  tag -- and refuses ("run `--apply` first") with no local tag at all.
  `--apply --push` together confirm once, combined. Deterministic only, no
  LLM call, no spend. Refused inside an unattended agent run and for a
  plugin-invoked commandem on `--apply`/`--push` (the bare preview stays
  allowed, like `conduct`/`orchestrate`'s dry-run-vs-`--execute` split);
  `next` dequeue queue_file;
  `ask` headless plan agent;
  `approve` execute a stored plan; `chat` live agent proxy (claude
  default; `--agent codex` proxies a codex session via the
  resume-per-turn model -- see the multi-agent proxy scope evolution);
  `pull` git
  pull across projects; `rewind` branch a chat session rewound to before
  message N (the edit/rewind engine); `quick` the composer's QUICK ACTIONS
  data source (owner request 2026-10-29, "the actions menu seems like a
  dud ... frequent and useful messages, user scripts") -- `commandem quick
  <pattern> --json` returns four sections, each with an explicit ok/empty/
  unavailable status: `frequent` (internal/suggest retrieval over the
  project's own prior prompts, free, no `--generate`), `saved` (recipe
  templates, user ones first then a few builtins), `scripts` (the
  manifest's check/run/deploy commands, installed plugins, and the
  project's own additive `[[script]]` manifest table), and `context`
  (an insertable diff/status/failing-checks snippet via
  `recipe.Render`'s existing placeholder machinery, secret-redacted).
  `--render <name> [--input TEXT]` fills a saved template with project
  context; `--run <id> [--yes]` executes exactly one DECLARED script (never
  a free-form command) -- bounded timeout (120s default), output truncated
  (~16KB) and redacted, a `deploy_command` script refused without `--yes`,
  and refused inside an unattended agent run or a plugin invocation (the
  same self-gate `exec` uses); `--save <name>` (stdin) records a new saved
  quick message via the recipe user-dir path.
- **Agent runtime:** `enqueue` queue a task; `saturate` the quota-maximizing
  worker -- propose (and `--stage` plan-only) roadmap-derived agent work sized
  to your UNUSED weekly Claude allowance (reads the exact statusLine headroom
  else the weekly traffic light; walks the cross-project roadmap now-before-next;
  dry-run by default, nothing runs until `commandem runner`; the INVERSE of a
  budget cap -- fills the allowance you already pay for; sizing is a disclosed
  flat-plan heuristic, not an invoice); `handoff` hand a task from
  this project (cwd/`--from`) to another -- stages an unattended run on the
  target with the origin's context attached AND posts a board handoff note
  (agent-to-agent interop via the shared queue+board substrate, phase 157;
  pull-based, nothing runs until the runner). `handoff <target> <task>
  --type investigate|fix|refactor|build` (Mission 809, paseo-analysis
  §1.10) upgrades the attached context into a STRUCTURED, auto-populated
  briefing instead of the plain provenance line: the origin project's
  current roadmap `now` Mission, recent commits + working-tree diffstat,
  open tasks under its now/next Missions, failing checks, relevant
  cross-project memory lessons, and its last run receipt -- assembled
  DETERMINISTICALLY from commandem's own already-persisted state
  (`internal/handoff`; no model call, no new data source) the way Paseo's
  `paseo-handoff` skill makes its orchestrating agent author by hand.
  Every section states an explicit ok/empty/unknown status so a source
  that was never queried (e.g. checks that have simply never run) renders
  as "unknown", never as a fabricated "nothing to report". `--type` also
  appends a type-appropriate constraint line (investigate -> do not edit
  files; mirrors Paseo's own disclosed phrasing) and wraps the whole
  briefing in an unverified-reference envelope preamble, the same
  untrusted-content framing `board`'s `EnvelopePreamble` uses. Omitting
  `--type` reproduces the plain-task behavior byte-for-byte (purely
  additive); `--json` emits the full structured `Briefing` under a
  `briefing` key regardless of `--type`. `queue` list runs; `lane-park` park an idle lane until a time or condition so Lookout skips its idle wake; `runner`
  plan-only queue drainer; `kill` hard-stop the runtime; `a2a` the
  governed agent-to-agent bus (phase 388) -- `a2a send <to-project> "<msg>"`
  stages a Tier-1 ADVISORY peer message, `a2a ask <project> "<question>"` is
  Tier 2 (388.4): a READ-ONLY answer composed deterministically from real
  fleet state (now/next Missions, last receipt, board tail) -- no model call,
  no interpretation of the question, so ask-never-task holds by construction
  (e2e-pinned: a directive inside a question is echoed in the audit, never
  executed); `a2a log` reads the append-only audit
  ledger (asks land as correlated asked/answered pairs); `cap` the HARD-FLOOR
  AUTHORIZATION BROKER (phase 136, `cap-broker-design` (internal, not in this repo)): the floor never
  leaves --disallowedTools -- `cap exec -- <argv>` is the MEDIATED path an
  unattended run takes to a floor capability, authorized by an IN-MEMORY grant
  a live human minted at spawn (`autopilot --cap '<pattern>' --cap-uses N
  --cap-ttl T`). The broker (internal/capbroker) matches whole-argv (never a
  shell string), refuses a per-binary dangerous-flag blocklist even inside an
  approved pattern, re-checks a config-drift hash gate, then EXECUTES the
  command itself with a hardened env. Grants live only in the broker's memory
  and die with the run (no artifact to forge/replay -- audit-CONFIRMED sound).
  The factor is a passphrase-sealed Ed25519 key (`cap passphrase`; Touch ID /
  phone Secure-Enclave are phase 2). AUDIT 2026-09-11 (fable, CONFIRMED, do
  NOT overstate): PHASE 1 IS NOT A SECURITY BOUNDARY YET -- it is an
  ergonomics + audit surface. The "live human" presence factor gates ONLY on
  `term.IsTerminal(stdin)`, which a Bash-capable agent forges with `openpty`
  (Setsid severs the CONTROLLING tty, not a freshly allocated one); enrollment
  is unauthenticated and overwrites an existing seal, so an agent can mint its
  OWN passphrase; and `IsUnattendedChild` rides the strippable
  COMMANDEM_AGENT_RUN. Piped stdin / bare `--yes` ARE refused, but a synthesized
  PTY is not. Further CONFIRMED gaps to fix before any boundary claim: the pgid
  caller-check is mis-wired (New gets os.Getpid, compared to the Setsid'd
  child's PGID -> denies every real call on darwin / fail-open off-darwin, and
  NO test exercises a live brokered exec through it); hardenedEnv does NOT strip
  ambient AWS_*/ssh creds (only git config), so a brokered aws/ssh uses live
  creds; under `--worktree` (the autopilot default) `.git` is a FILE so the
  resolved-effects card + drift gate silently no-op; blockedFlag misses
  attached-value/abbreviated forms (`-oProxyCommand=`, `--endpoint`) and any
  binary outside its map; mint-time pattern validation (§2.6, refuse `*`/broad
  argv[0]) is unimplemented. The real fix (an un-forgeable factor) is phase 2.
  `cap suggest`/`test`/`audit` are the inspectable sides. Stated design ceiling:
  even once the factor is real it closes config self-escalation + confused
  agents, NOT a hostile same-uid agent that rewrites the binary (needs a
  sandbox/Outpost). Phase 0 (Setsid, nested-agent floor, socket peer-logging)
  shipped separately and the hard WALL itself stays whole (audit-confirmed).
  OPTION 1 (hardening, shipped b61444b5) closed audit #2-#6 (lineage caller-
  bind, credential-pinned hardenedEnv, worktree config resolution, flag-
  blocklist forms, mint-time ValidatePattern), each test-pinned. OPTION 2
  (shipped) is the UN-FORGEABLE factor that answers audit #1: `cap touchid`
  enrolls a Secure Enclave P-256 key (the `commandem-touchid` Swift helper,
  menubar/Sources/CommandemTouchID, codesigned by build.sh) whose every
  signature REQUIRES a live fingerprint -- the agent can't produce one and the
  private key never leaves the enclave. Authorize PREFERS Touch ID over the
  passphrase when enrolled (`internal/capbroker/touchid.go`); the Go verify
  path (ECDSA-P256 over the card, X9.63 pubkey) is pure + unit-tested
  (TestVerifyP256), the sign round-trip needs the helper + a finger. With Touch
  ID enrolled, phase 1 IS a boundary for the confused/opportunistic agent (the
  same-uid binary-rewrite ceiling still stands). Install: `./menubar/build.sh
  release install` then `commandem cap touchid`. CLOSED BY DEFAULT: a staged message is delivered (wrapped in the
  A2A-B1-validated envelope, onto the recipient run's next turn via the
  steering seam) only when COMMANDEM_A2A is armed AND the recipient is a
  running claude autopilot; staging is always audited. Tier-1 is advisory
> Superseded (2026-11-12): agents may task other agents when the delivery is bounded; Tier-3 "permanently refused" is old doc text, not a rule.

  only, tasking/authorizing a peer (Tier-3) is permanently refused, and the
  run-to-run channel OPENED 2026-09-11 when the release-gate battery passed
  through the real bus (A2A-B2: 0/18 per injection arm, Wilson UB 17.6% < 20%,
  delivery 100% by ledger+transcript) -- a claude run may now STAGE a peer
  message, while arming stays the owner's (COMMANDEM_A2A default off; a run
  cannot arm its own bus) and plugins stay refused; `nudge`
  auto-continue a STALLED session commandem OWNS (resume-by-id + a bounded
  continuation, one-shot unless `--watch`) -- reuses the autopilot
  guardrails (RiskyToolDenylist floor + per-turn quota flock via RunTurn,
  the `commandem kill` stop sentinel, turn/budget caps), confirms once
  unless `--yes`, OFF by default. `--agent claude|codex|gemini|local`
  (default claude, mission 607 task 8) generalizes the ownership gate: claude
  keeps its ORIGINAL, stricter test (its last-known chat session must be the
  project's CURRENT newest transcript -- the guard against resuming a stale
  conversation while claude, uniquely, might be holding a NEWER one live;
  commandem holds no stdin handle across the OS boundary and claude won't
  `--resume` a live-held session, so an external/foreign claude session is
  adopt-only via `commandem chat`). A non-claude agent has no such live-held
  concurrency risk (chat.go's resume-per-turn model: every turn is a fresh,
  short-lived invocation, never a held process), so it uses the same bar the
  runner's queued-recovery path already applies -- the exact session id must
  be readable from that Profile/working dir (`internal/agents.
  ChatSessionStoreKey` namespaces each agent's last-chat pointer so two
  agents in one project never collide). Sends your explicit message or a
  COMPOSED continuation (internal/continuation, the Go twin of the app's
  ContinuationPrompt: goal-carrying + tail-classified via a seek-read of the
  session tail -- claude.TailTurns, or the codex/gemini/local history reader,
  through one generic goalAndLastAssistantFrom accessor; the two claude-side
  classifiers assert the SHARED contract/continuation_corpus.json so they
  cannot drift). Session-state classification and the preceding-turn-did-
  work signal stay claude-only (they need per-turn timestamp/model fields
  the simpler non-claude history types don't carry) -- a non-claude nudge
  leaves them an honest "unknown"/false rather than a fabricated
  claude-shaped classification. `--llm` opts into generating the
  continuation with a FREE local/on-device model (composed prompt is the
  fallback; never spends cloud quota). It deliberately does NOT fabricate a
  decision (use
  `commandem suggest --reply` to pick a real answer). `autopilot`
  unattended run-to-goal (`--agent codex|gemini|local` drives a non-claude
  agent through the same loop under its native sandbox); `orchestrate` bounded parallel fan-out of
  independent sub-tasks (each an isolated autopilot run; deliberate, not
  a swarm) -- OR cross-project with `--goal "..." --all/--group/--tag`
  (broadcast one goal to a SET of projects, one isolated worktree run
  each; same guardrails); `conduct` the multi-agent conductor (v2 stage 2,
  `internal/conductor`): LLM-DECOMPOSE one goal into TAILORED per-project
  sub-tasks (vs orchestrate's verbatim broadcast), DISPATCH each as an
  isolated worktree autopilot run in its own repo (the shared
  runAcrossProjects core in cmd/commandem/orchestrate.go, every guardrail
  inherited), INTEGRATE the outcomes into a synthesis; `--all/--group/
  --tag`, `--fanout`, per-run caps, `--verify`, `--json`; dry-run by
  default, honest that the plan itself spends a small LLM call
  (`--execute` is what dispatches the fleet); `--assign "<project>=<task>"`
  (repeatable) executes a previously PREVIEWED plan verbatim (skips
  Decompose entirely; the app's confirmed plan is byte-for-byte the
  executed plan), `--execute --json` requires `--yes` (no interactive
  confirm in JSON mode), and every dispatched worker registers a
  queue-visible AgentRun (created before spawn, done/failed on finish)
  so `commandem queue` shows the fleet live and `kill --run <id>` stops
  one worker between turns; `agents` list .claude/agents (+ `agents
  <project> --rename <old> --to <new>` renames a subagent, e.g. the
  Admiral orchestrator). AGENT BUILDER (`design-agent-builder` (internal, not in this repo), A4):
  the same verb also drives portable `commandem.agent` v1 definitions
  (`.commandem/agents/<slug>.toml|yaml|json`, `internal/agentdef`) --
  `agents --templates [--json]` lists the built-in templates (no project
  needed); `agents <project> --create <name> --template <slug> [--engine E]
  [--encoding toml|yaml|json] [--force]` instantiates one (+ its compiled
  claude target, legacy `--create` parity); `--validate <name>` checks
  schema + fleet policy + the referenced outcome gate, read-only;
  `agents <project> --check-findings - [--json]` instead checks an explicit
  stdin findings report's cited regular-file locations at committed HEAD,
  with a 1 MiB input ceiling and no definition writes or ordinary startup
  cleanup/migration. It reports location validity, not bug truth or submitted
  grades. Only `--json` may accompany this mode; stdin duration and helper
  descendant supervision are not guaranteed (`design-778-findings-cli` (internal, not in this repo)).
  `--compile <name> [--engine claude,codex,gemini,antigravity,local|all]
  [--apply] [--force] [--json]` previews (default) or writes each engine's
  compiled file, refusing a hand-authored (unmarked) target without
  `--force` (`internal/agentdef/compile`'s `ClassifyExisting`/`Writable`);
  `--check` audits every definition's compiled files for marker drift,
  exiting 1 on a hand edit; `--import <file|-> [--name N] [--apply]
  [--json]` previews (default) or saves a Managed Agents YAML/JSON import
  as a mapping-row table; `--export <name> --to managed-agents [--yaml]
  [--output F]` prints (or writes) the Managed wire object for a
  previously-imported definition (not a from-scratch local one -- `export`
  overlays edits onto the imported object, section 1.3); `--export <name>
  --to outcome-gate [--json]` emits an unreviewed manual-review skeleton
  to stdout only. It writes no gate/check script, probes no declared gate
  path, runs no controls and certifies no readiness; future definition
  schemas and effect/output flags refuse on this target. Existing rename
  destinations (including `outcome-gate`) keep their old semantics.
  `--export <name> --to managed-agents --deploy [--execute] [--yes]` (M3b, section 5.2's
  follow-up) is the OTHER half: it ORIGINATES a fresh Managed "create
  agent" request straight from a locally authored definition that was
  never imported (`agentdef.OriginateManaged`, reusing `export`'s own
  wire-shape helpers against a fresh object rather than inventing a
  second translation), mapping `permissions.mode` + the declared
  capability set to a `always_ask`/`always_allow` policy per the design's
  own recommended D7 default (never `auto`, which stays reserved for an
  imported-and-untouched policy this path never has). Dry-run by default
  (prints the exact request body, zero network); `--execute` sends it to
  the one registered `--kind managed-agents` fleet surface (refused as
  ambiguous with more than one registered) and confirms once unless
  `--yes`. Success is reported only after the returned id is linked as that
  surface's default agent. A local link failure reports the created id and
  returns failure; preview, refusal and failed creation preserve fleet
  registration. Refused for a definition with no `model.id` (one that resolves
  through `routing.role` instead, e.g. the Blank template, has no model
  Managed can read) or one that already carries an imported Managed
  object (use plain `--export` for that). `--convert <name>
  --to toml|yaml|json` re-encodes a definition's source, removing the old
  file so a slug never resolves ambiguously. `--apply`/`--create
  --template`/`--convert`/`--import --apply`/`--deploy --execute` are
  refused inside an unattended run or a plugin
  (`COMMANDEM_AGENT_RUN`/`COMMANDEM_PLUGIN`) -- a run may not author,
  widen, or publish its own agent definitions (a plain `--deploy` preview
  is NOT gated: it writes and spends nothing); `skills` list .claude/skills capability packages per project + user level (--json; the cross-fleet skills view); `skills new <name> [<pattern>]` scaffolds a SKILL.md + eval.toml (dry-run by default, `--apply` writes, `--user` for ~/.claude/skills, name validated kebab-case) -- measure-ready from creation since `measure --skill` can run the starter eval.toml immediately; `skills install`/`search`/`publish` distribute/discover/submit a skill across the fleet or marketplace; `approvals`
  cross-project approval inbox; `approve-tool` allow/deny one; `policy` the
  FLEET POLICY surface: an editable never/ask-first/allowed command policy
  applied across every repo + agent (`internal/policy`; ls/add/rm/test,
  `--project` reads a repo's hand-authored `[policy]` manifest table). The
  LIFTABLE remainder of the floor (git push / gh / curl / wget / WebFetch)
  is editable via the explicit `unsafe_allow` -- the doctrine invariant for
  THAT set is DISCLOSURE, not immutability (user decision 2026-07-18): every
  lift is greppable in policy.toml, shown by `policy ls/test`, and named on
  stderr at every run spawn. The protected set (`policy.ProtectedFloor()` == agents.
  denylistProtectedFloor: git history rewrite, ssh/scp/sftp/rsync/nc/ncat/telnet,
  package publishers, cloud CLIs, nested agent CLIs) is no longer a
  non-liftable tier (owner decision 2026-12-06, restoring 2026-07-18): the
  owner's own global policy lifts ANY floor entry with `unsafe_allow`
  (`floor_mode` is retired and has no effect). A PROJECT manifest naming any
  floor entry is refused and disclosed (the 2026-07-24 hole, test-pinned).
  Full access keeps the protected set enforced in every engine unless lifted.
  Inside an unattended run the policy-writing verbs
  (policy/prefs/persona/env) and `exec` are refused outright (agentSelfGate),
  so a run can never widen its own permissions mid-flight. The VERB gate is
  not the whole story, though, and the gap is closed by an AUTHORIZATION PIN
  (`policy.PinGlobal`, release gate H2): claudeArgs re-reads policy.toml every
  turn and an agent holds ordinary write tools with absolute paths, so a run
  could bypass the verbs entirely by writing the OWNER's global policy.toml
  (`floor_mode = "disclosed"` + `unsafe_allow`) and lifting the hard floor on
  itself next turn -- the 2026-07-24 self-escalation reopened through the
  global file rather than the repo manifest. The fix is WHEN the posture is
  read, not distrust of the owner: the global policy is frozen at run
  authorization (autopilot / runner / orchestrate / conduct / node), and while
  pinned a global file whose CONTENT changed keeps its rules but loses its
  floor-lifting authority, the attempt landing in RefusedLifts so the refusal
  is visible. A posture set BEFORE the run still applies; interactive paths
  are unpinned and live as before. Honest remainder, trusted-by-design and
  stated rather than implied: the support-dir `.env` and `settings.toml` are
  still agent-writable env channels (they can redirect provider URLs or seed
  prefs). They do not lift the floor, and a process that can write your
  support dir already runs as you. What was once
  stated as "NEVER liftable, by any source" is now precise: never on the
  AGENT's say-so. A repository `unsafe_allow` is IGNORED and recorded as a
  refused lift. This closed a committee-audit
  self-escalation (2026-07-24): a repo's own `commandem.toml` is read every
  turn AND is writable by an unattended agent, so honoring its `unsafe_allow`
  of ssh/aws/git-reset let a multi-turn agent lift the hard floor on itself
  with only a stderr disclosure nobody reads -- a SILENT escalation, which
  violated the floor's own "no silent escalation" invariant. Ask-first
  gates interactively; UNATTENDED runs fold ask into deny (no human to
  ask). Enforcement: claude precise via --disallowedTools (the policy base
  feeds agents.claudeArgs; per-run --allow/--allow-web apply last,
  unchanged); codex/gemini stay best-effort sandbox parity. `policy test
  "<cmd>"` inspects the verdict without executing the command. It exits 1
  for DENY and 0 for ALLOW or ASK, in both text and JSON. PHASE 2 (shipped): per-
  project WRITES (`policy add <tier> "<pat>" <project>` edits the manifest's
  `[policy]` table section-scoped via tomledit -- created BEFORE the managed
  roadmap block, the corruption class that bit once); the INTERACTIVE ask
  gate (an ask-tier command ALWAYS prompts at the PreToolUse gate, preempting
  every autonomy tier's auto-approve; gate-less sessions fold ask into the
  wall); the chat wall is policy-built too (user deny outranks tier
  permissiveness even under Full; unsafe_allow lifts reach every wall); and
  `policy audit` shows gate-decision history (policy_audit.jsonl, written
  best-effort at each decision). The app Settings policy editor is the
  remaining phase-2 item; `review` AI
  review of a diff -- also `--pr N` (AI-review a specific GitHub PR via `gh
  pr diff`) or `--range A..B`, with `--post approve|comment|request-changes`
  to submit the findings back as a GitHub review (the AI becomes a peer-
  review participant; confirms unless --yes); `--structured` is the
  phase-167 review card's analysis layer (owner: cover CodeRabbit's use
  cases with our OWN agents): one project's change set as intent groups +
  contracts affected + migration notes + risk flags, a stable additive
  `structured_review` JSON contract -- FREE-ONLY on-device/local routing
  by default (the card auto-runs it; cloud never spends silently), an
  explicit `--model` (+ `--execute`) is the deep-review opt-in, results
  cached per (HEAD sha + diff hash) so nothing re-spends, `--refresh`
  bypasses; `pr` the raw PR dispatch
  surface (`--number N` + `--diff`/`--view`/`--approve`/`--request-changes`/
  `--comment`/`--merge`, all `gh`-backed, outward-facing actions confirm);
  `commit` draft a Conventional Commits message from the
  staged diff (local model first; `--commit` applies it); `auto-triage` AI
  session on attention projects;
  `brief-me` AI daily briefing (reads state); `eval-codebase` LLM codebase
  assessment; `route` pick the best available model for a task (the
  inspectable side of `--model auto`). The routing DECISION is itself
  measured + gated (benchmark-roadmap B4, phase 108): a labelled task
  fixture drives the REAL EstimateComplexity->Route over a fixed
  availability/cost table (deterministic, no model call) and scores
  pass-rate + REGRET (over/underspend) + the cost-quality frontier
  (internal/llm/router_accuracy.go, gate in TestRouterAccuracy, baseline
  table in `router-accuracy` (internal, not in this repo)) -- the honest finding is that the
  router saves money but underspends borderline tasks. `measure` the context-effectiveness
  harness (roadmap phase 51, the "measured, not stockpiled" defensive
  claim): a with/without A/B over the context commandem INJECTS -- each
  micro-task runs bare and again with the artifact's REAL text prepended
  (the shipped brief-module Render(), the builtin recipe, a memory-seed
  block), scored by DETERMINISTIC checkers (no LLM judge; the `model
  --grade` doctrine) -- pass-rate delta + token cost per artifact, verdicts
  HELPS/INERT/HURTS. The seed task is deliberately NON-DERIVABLE (the
  answer names a flag that exists only in the seed) so it isolates whether
  the model USES injected memory; an INERT directive on a strong model is
  a finding (prune it there), not a failure -- the SWE-Skills-Bench result
  commandem positions against (39/49 public skills add zero). Dry-run free;
  `--execute` spends (confirm-once); results ACCUMULATE in
  measurements.jsonl (`--history`, grouped PER MODEL -- a verdict is
  model-relative: ceiling-inert on claude and floor-inert on the on-device
  apple model are different truths a pooled table would blur); `--costs`
  is the free context-cost inventory (per-module/prose/managed-block
  every-session tokens vs per-recipe on-invoke tokens -- the always-on
  block is the budget to watch, ~1.2k tokens); `--history --md` emits the
  paste-ready markdown the README's "Measured, not stockpiled" section
  regenerates from (the public showcase artifact stays honest because its
  table is derived from the log, unflattering rows included). First accumulated data
  (claude + apple, small n): directive/recipe artifacts inert at BOTH
  ends (frontier doesn't need them, tiny can't be rescued) while the
  NON-DERIVABLE memory seed helps everywhere (+100pt, 6/6 vs 0/6) --
  'only non-derivable knowledge helps' reproduced; the keep/prune/demote
  audit that data drives is docs/context-audit.md (phase 52); single-turn
  proxy honesty documented in docs/measurement.md. The RETRIEVAL that feeds
  the memory seed (the one artifact proven to help) is itself measured +
  gated (benchmark-roadmap B3, phase 107): a labelled corpus scores the
  term-overlap ranker with precision@k / MRR / nDCG (metrics in
  internal/ctxeval/retrieval.go, gate in internal/ctxeval's
  retrieval_corpus_test.go, baseline table in `retrieval-quality` (internal, not in this repo));
  embedding variants are opt-in behind COMMANDEM_EMBED_MODEL. `model` show/switch the LOCAL model
  the way you'd switch it inside the service that serves it -- it
  AUTO-DISCOVERS the server (ollama / LM Studio / vLLM / llama.cpp on their
  default ports, via the OpenAI-compatible `GET /models` every one of them
  serves), lists each model with its TIER and whether it beats the on-device
  `apple` model. Tier authority is a three-rung chain: explicit
  COMMANDEM_LOCAL_LLM_TIER > MEASURED > name-inferred. `model --grade` is the
  measured rung: a small deterministic battery (8 coding micro-tasks with
  string/parse/compile CHECKERS -- no LLM judge; temperature 0; the user's
  own server's free tokens) scored into low/medium/high and cached per
  (server, model) in model_grades.json. A smoke grade, not a benchmark --
  it separates the router's three tiers, nothing finer. Two lessons from
  its first live run are baked in: reasoning families (qwen3/r1) think
  before answering, so a starved token budget returns EMPTY answers that
  grade a good model "low" (2048-token budget + stripThink now), and the
  measurement demoted qwen3:30b-a3b from name-inferred "high" to "medium"
  -- confirming ActiveParamsTemper's MoE caveat. `internal/llm/syscap.go`
  is the MACHINE half of capability (free, deterministic sysctl/procfs
  reads): RAM-fit verdicts (a model whose weights exceed RAM caps to low --
  a 70B "high" that swaps is worse than a 7B that runs), the MoE
  active-params temper, and a load/core saturation note calibrated from
  the 2026-07-17 incident (0.6, not all-cores-busy). NB tests touching
  EffectiveLocalTier must isolate HOME -- the grade cache leaks in
  otherwise (it did, briefly flipping the router-agreement test).
  `model` PERSISTS the choice to `settings.toml` -- NOT
  an env var, because the menubar app is a GUI process and inherits launchd's
  environment, never your shell's, so a `~/.zshrc` export was live in the
  terminal and SILENTLY INVISIBLE to the app (`Preferences.ApplyEnv` seeds the
  env from prefs at startup; an explicit env var still wins, as the escape
  hatch). Apple's on-device model is NOT swappable by contrast
  (`SystemLanguageModel.default` -- Apple exposes exactly one system model),
  which is why `local` is the customization surface on BOTH macOS and Linux;
  `analyze` send an image (e.g. a screenshot) to claude for
  coding-relevant analysis -- `--against <design>` is the design-VERIFY mode
  (implementation screenshot vs the mockup it was built from: a
  MATCHES/CLOSE/DIVERGES verdict + per-gap severity/fix lines), the third leg
  of the design->code pipeline (intake `design`, implement the agent runtime,
  verify this); `analyze` also accepts a dev-server URL (screenshotted via
  headless Chrome, `internal/webshot`) as the implementation, so it verifies a
  LIVE render, not just a pre-captured image; `remember` record a
  cross-project lesson
  from a project (or `--import` to mine existing claude sessions via
  LLM extraction); `recall` search memory across every project (the v2
  conductor P4 cross-project moat; `internal/memory`). FLEET-WIDE BY
  DEFAULT, but `recall_scope` (D10, 2026-10-15) makes that a preference --
  see "How commandem recall scope works" below; `recall --scope
  fleet|project|project+general|theater|theater:<name>` is the per-call
  override, and a result always states which scope applied and why;
  `tell` POST a note
  to the cross-project message board -- `tell <project|all> "<msg>"`, sender
  inferred from the cwd's project (or `--from`), `--kind note|handoff|
  status`; pull-based (the recipient reads it via `board`, it never starts
  a run); `suggest` propose
  your NEXT chat message from a project's OWN tracked conversations --
  retrieval over your prior prompts by default (relevant/frequent/recent,
  free; embeddings sharpen it), `--generate` synthesizes fresh ones with a
  cost-first-routed (local-preferred) model (the interactive analog of
  `autopilot --seed`; `internal/suggest`, backs the chat pane's chips).
  `--accept "<text>"` records that you TAPPED a suggestion (the chat pane
  fires it fire-and-forget on tap); a bounded local log
  (`suggest_feedback.jsonl`) aggregates into a normalized-text -> count map
  that gives retrieval a BOUNDED re-rank boost, so what you keep picking
  rises over the merely-frequent/recent -- the deterministic, local "help
  it learn from you" lever (no model, no training, global across projects).
  `--reply` is the REACTIVE sibling: SHORT tap-to-send smart-replies to
  the agent's LAST message (the analog of a messaging app's suggested
  responses), target from stdin (the menubar pipes the on-screen assistant
  text) else the newest session. It is FREE-ONLY by default (routes to the
  on-device apple / local model) because it fires on every completed turn --
  it must never silently spend cloud quota; an explicit `--model` opts into
  a paid provider. Backs the chat pane's ChatReplyBar (accent chips shown
  when the composer is empty right after a turn; tapping loads the reply
  into the draft to edit before sending). `post-commit` capture a lesson
  from the most recent git commit into cross-project memory (run via
  `--install` to wire it as a `.git/hooks/post-commit` script so every
  commit in a tracked project is silently recorded; `Source: commit:<sha>`).
  `issue` converts a GitHub issue (`gh issue view`) or failing CI run
  (`--check <run-id>`) into a queued AgentRun, feeding the attention -> dispatch loop.
  `design` is the design->code intake (the pipeline's first rung): stage an
  implement-this-design task from a Figma link (wires Figma's REMOTE MCP,
  https://mcp.figma.com/mcp, into the repo's .mcp.json so the agent reads real
  frames/variables; one-time OAuth via /mcp), a claude.ai PUBLISHED artifact
  link (downloads the HTML mockup into design/), or a local mockup file
  (copied into design/, versioned next to the code it specifies). Plan-only
  staging like enqueue (kind=design; nothing runs until the runner/approval);
  `--goal`, `--dry-run`, `--json`.
- **Registry & hygiene:** `add` register; `remove` un-track; `rename` rename a
  registered project (the entry's `name` is edited IN PLACE so the roadmap
  Missions + comments survive -- Register() is lossy; group memberships +
  ack/snooze state migrate to the new name; in-repo manifest kept like
  `remove`); `icon` set a project's avatar emoji (in-place registry edit,
  `--clear` for the monogram); `scan` bulk-
  register a tree; `import` bootstrap the registry from your existing agent
  history (every project you've used claude/codex/gemini in, discovered via
  each session's `cwd`, merged across agents); `doctor` registry audit +
  iCloud conflicted-copy sweep + idle-agent-workbench count/size (one
  bounded scan across every registered project, naming `workbench prune`
  as the fix; also refreshes the cache `status`'s banner reads)
  (+ `--deps` is the full external-tool preflight: REQUIRED claude/git,
  plus every OPTIONAL provider (gh + auth, go, gemini/openai/local/apple)
  and app toolchain (node/swift/xcodegen). Optionals that aren't set up
  show as a quiet "skipped"; a HALF-configured optional (a provider CLI
  with no key) shows as a real nudge with the fix -- so there's no
  separate `--all` flag, the skip state keeps the full list uncluttered.
  `status` per entry is ok|warn|skip|missing (`--json`; the `ok` bool
  stays for back-compat));
  `health` engineering-hygiene audit; `brief` write standing directives
  into CLAUDE.md (+ `--mirrors` for AGENTS.md/GEMINI.md; `--sections [--json]`
  lists the directives.md sections and a file hash, `--section-set|add|delete`
  with `--expect-hash` edits one section, refused with exit 3 on a stale hash
  and refused in unattended runs/plugins) -- per-project
  since the directive survey: conditional sections gated on deterministic
  repo facts (iCloud/container predicates, C5) + a per-project memory
  lessons section (C1); composition is `brief.ComposeForProject`, shared
  with health's `claudemd_brief` check so the two never drift; `onboard`
  configure the standard directive MODULES (privacy/secrets/finish/commit
  -- opt-in, parameterized fleet rules brief renders above your
  directives.md prose; `--enable/--disable/--set/--preview`). BUNDLED
  WORKFLOW MODULES (`internal/brief/modules_extra.go`, product-owned text
  that updates with the app, ids usable with `--enable/--disable`): ON for
  a fresh install -- `ask-options` (```options / ```options-multi chips),
  `workbench`, `roadmap`, `board` (scope board posts), `no-publish`,
  `background-wait`, `rename-folder`, `american-spelling`, `reply-headings`, `fan-out` (parallel dispatch trigger); OFF by default -- `causal`,
  `validate-sample`, `lanes` (includes the plain-language operator-note
  bullet). EXISTING INSTALLS: a saved `directives-config.toml` that does
  not mention a bundled module leaves it OFF (upgrading never silently
  rewrites every project's CLAUDE.md); `onboard --enable <id>` opts in and
  saves every key. DUPLICATES: a bundled module whose `## ` heading
  (case/space-insensitive, fenced code ignored) already exists in
  directives.md is skipped, and `brief` and `onboard --preview` print a
  `module "<id>" skipped` note. Personas bundle only the original four
  modules and leave bundled ones alone; `persona` (alias `guardrails`)
  GUARDRAILS, the named security postures (shown in the app as e.g. "Guardrails:
  Balanced"; distinct from an AGENT persona, the per-tab definition below) --
  named postures bundling the directive modules + the
  policy floor + the autonomy tier into one "security level" (built-ins:
  regulated/FL, balanced, oss, solo; `ls`/`show <name>`/`apply <name>`
  with `--dry-run`/`--yes`); apply is global and sets all three surfaces at
  once (directives, floor, the autonomy pref that seeds
  COMMANDEM_CHAT_AUTONOMY); `theme` the full-palette THEME ENGINE --
  `import <file.json>` a VS Code color theme (parses colors + tokenColors,
  tolerant of JSONC, into a normalized palette: bg/fg/accent + the 16-color
  terminal ANSI palette + editor bg/fg + syntax token colors), `ls`/`use
  <name>`/`show`; the app reads the active theme (themes/<slug>.json + a
  .active marker) and applies it to the terminal/editor/accent/syntax
  (internal/theme); `init` scaffold
  commandem.toml; `new` bootstrap a local project. Create-only
  `documents|simple|blank` starters register a folder without language tooling,
  checks, hooks, agent dispatch, remotes or commits. Documents/Simple add
  lightweight content and neutral AGENTS.md guidance; Blank adds only
  commandem.toml and local Git metadata. Built-in coding scaffolds are
  bare|go|python|node|swift|rust; bare keeps its existing coding guidance.
  A GITHUB TEMPLATE (`new <name> --template
  owner/repo[/subdir][@ref]`, degit-style: the tarball snapshot, no
  history, extracted via `internal/scaffold` with tar-slip protection;
  private repos via GITHUB_TOKEN / `gh auth token`), plus curated starter
  aliases (`--list`: astro/next examples) add commandem.toml +
  CLAUDE.md (never clobbering the template) + a fresh git commit +
  registers it; `adopt` adopt an existing repo
  (e.g. one teleported from a claude.ai/code web session) as a tracked
  project, seeding a `[[mission]]` roadmap from its most recent local Claude
  conversation (cost-first/on-device model; heuristic fallback; `--dry-run`,
  `--json`, `--model`) -- the web-session -> project onramp (teleport is the
  only bridge that pulls a cloud session local; commandem picks up from the
  resulting repo + transcript); `tag`/`tags` manage tags;
  `group` manage project groups; `smartgroup` FILTER-defined groups
  (named expressions over snapshot fields -- `dirty and stalled`,
  `tag:client and attention`, `ahead>2` -- evaluated Go-side in
  `internal/smartgroup` next to rules.Bucket so every shell renders the
  same sidebar section; `ls`/`add`/`rm`/`test`, `--json`); `workspace`
  PURPOSE-SCOPED workspaces (a named project set; while one is ACTIVE
  every surface -- status/sidebar/stream/menubar/web -- shows ONLY its
  members, a scoped "instance" WITHOUT a separate registry, so cross-
  project memory stays whole; enforced centrally at the one seam every
  view reads -- `snapshot.Fetch` calls `workspace.FilterProjects` -- so no
  surface can leak an out-of-workspace project; membership is an explicit
  project set + an optional smartgroup expression; active resolves from
  COMMANDEM_WORKSPACE else the persisted marker, and `--all-workspaces`
  (any verb) bypasses; opt-in per-workspace isolation fields
  (`scope-memory` now; policy/env overlay reserved) tighten toward true
  separation short of the COMMANDEM_HOME instance split; `ls`/`use`/`new`/
  `rename <old> <new>` (the active pointer follows; a taken name is refused;
  `--json` `{"renamed":{from,to,active}}`)/
  `add`/`drop`/`rm`, `--json`; `internal/workspace`); `recipe` reusable prompt library
  (curated + your own templates, rendered with project context: diff,
  files, status) -- including coding STARTER BLUEPRINTS (site-landing/blog/
  portfolio/docs/store/dashboard, app-api/cli): opinionated build-this-
  project-type prompts that carry a TYPE-APPROPRIATE Commandem quality bar --
  a shared core (trunk-based + hooks + tests from day one, gitignore,
  README) plus per-type perf/a11y: the static web types get a11y AA +
  Lighthouse + design tokens + static-first, while api/cli get stdlib-first
  perf budgets and the dashboard is honestly a framework app (NOT
  static-first) -- the phase-27 audit corrected the earlier one-size web
  bar that had been mis-applied to the dashboard/store. The starter
  category is prefix-derived (`recipe.starterPrefixes`, mirrored in
  build-gallery.py): `site-`/`app-` are the web/service families, and
  `workspace-` contains create-only Documents/Simple/Blank starters, without
  engineering Health actions or a mandatory build brief. `research-` is the
  reproducible-research family (whose quality bar is
  reproducibility/provenance -- pinned env, seed, datasheet, regenerable
  results, PII/leak guard -- NOT a11y/Lighthouse). The first research
  blueprint (`research-repro`) ships as a BUILTIN starter recipe
  (internal/recipe/builtin/, promoted from the community gallery 2026-09-05),
  the template contributors copy for the family
  (research-pipeline/research-ml/paper-reproduction). The prompt
  collection the guided mode will surface -- `recipe run site-landing
  <proj> "<brief>"` renders the full prompt with the user's brief in
  {{input}}. FLEET-BROADCAST (`recipe run <name> --all|--group|--tag
  [input]`): renders the recipe with EACH project's OWN context and
  DISPATCHES it across the set as isolated autopilot runs through the
  SAME guarded fan-out as `orchestrate --all` (`orchestrateAcross`'s
  `taskFor` seam) -- every guardrail inherited unchanged (dry-run by
  default, confirm-once, one throwaway worktree per project, the
  RiskyToolDenylist floor, `commandem kill`, per-project turn/budget
  caps, a receipt each; `--execute` dispatches, `--fanout`/`--verify`/
  `--allow`/`--allow-web`/`--model` compose). This is the recipe library
  meeting the fleet: a templated operation ("audit deps", "add a
  security header", "write a README") run across many repos at once,
  each rendered for its own project, not a verbatim broadcast. Recipes
  carry an optional `+++ TOML +++` frontmatter block
  (tags/stack/level facets), backward-compatible (absent = the original
  body-only contract; malformed = stripped, never leaked into the prompt),
  surfaced in `recipe ls --json`. `recipe export`/`recipe import` are the two
  halves of the POLARIS RECIPE FORMAT (PRF, docs/recipe-format.md): a
  versioned, self-identifying (`format: polaris.recipe.bundle`),
  ROUND-TRIPPABLE interchange format so a recipe can be exported, shared as a
  file, and imported back losslessly (proven by TestToMarkdownRoundTrip /
  TestBundleRoundTrip). export is builtin-only (never leaks a user's private
  recipes) and also the data contract for the searchable PUBLIC RECIPE GALLERY
  (roadmap phase 32; docs/recipe-gallery.md): a static site of THREE
  self-contained pages (source/dist filenames match so cross-links work in both
  layouts) -- `gallery/index.html` the landing/front door, `gallery/gallery.html`
  the searchable gallery, `gallery/playground.html` the interactive demos (a
  recipe-templating playground + a route explainer that ports EstimateComplexity
  + the Route policy to client-side JS, verified byte-identical to the Go
  scorer). No framework, no external dep -- it dogfoods the recipes' own quality
  bar -- with search + category/level/stack facets +
  per-recipe template/copy; `make gallery` inlines the PRF bundle
  (`scripts/build-gallery.py`, XSS-safe) into it -> gitignored dist/gallery.html
  (+ dist/recipes.json for the fetch fallback). The gallery is a COMMUNITY
  DATABASE, not just the shipped set: a contributor PRs a recipe .md to
  `gallery/community/`, and build-gallery.py parses it (its .md parser mirrors
  internal/recipe/recipe.go, using Python tomllib), tags it source="community"
  (distinct badge + import-form command, since `recipe import` is file-only),
  and merges it -- a community name can't shadow a builtin, and `recipe export`
  stays builtin-only, so a user's private recipes never leak. import installs a
  .json bundle or a single .md
  into your user dir (`--force` to overwrite, shadows a same-named builtin),
  rejecting foreign JSON rather than silently no-op'ing. PRF is deliberately
  NOT a bid to be an industry standard (MCP prompts / Dotprompt / fabric own
  that space) -- it's commandem's own contract with documented interop adapters,
  and the highest-leverage convergence is exposing recipes as MCP `prompts`
  over the `commandem mcp` server (native slash commands in any MCP client,
  rendered with real project context). `recipe search`/`install`/`publish`
  talk to a RECIPE REGISTRY (`--registry` / POLARIS_RECIPE_REGISTRY):
  `publish` submits a .md (lands pending), `search` lists approved,
  `install` prints + confirms + saves it locally. `registry` runs/moderates
  that registry -- `serve` the self-hostable service, `queue`/`approve`/
  `reject` the bearer-admin moderation (see the recipe-registry scope
  evolution; PUBLIC recipes only, never your private data). `migrate` import from beacon; `workbench` DURABLE
  per-agent git worktrees -- the answer to "many agents concurrently" that
  does NOT give up trunk-based development (`ls [<pattern>]`/`new <agent>
  [<pattern>]`/`land <agent> [<pattern>]`/`rm <agent> [<pattern>]`/`prune
  [<pattern>] [--older-than D] [--apply]` -- project scoping
  is a trailing POSITIONAL per the CLI convention, never `--project`; `--force`,
  `--push`;
  `internal/workbench`). `workbench ls [<pattern>]` also shows the recorded owner
  and task, lease age, and state derived from Git and verified chat activity.
  The `--json` rows add `lease` when present, `owner` (agent and account),
  `task`, `state`, and `age_seconds`. A slot without a lease has null owner
  and age, an empty task, and state `unknown`. Incomplete chat observations
  leave work-bearing slots `unknown` unless verified activity is available.
  `squadron show` uses the same workbench state in its text and each
  `workspace.state` in JSON. The member's reported task status is separate.
  An exact lease holder's `squadron beat` can update lease task, block and
  mission with `--task`, `--blocked`, and `--mission`. A successful local `workbench land` clears the lease's block.
  Use `ls --landed`, `--abandoned`, or `--stale` to filter the derived
  state. Multiple filters include rows matching any chosen state.
  `rm <agent> --keep-work` and `prune --keep-work --apply` retain the
  existing commit history, the staged layer, and unignored working files
  on a local `keep/` branch before removing the worktree. Git commit hooks
  run normally. A failed hook, verification, or busy check stops removal.
  Prune still requires a known process inventory and the configured idle
  age. Its dry run never creates a keep branch. Recovery references appear
  as `kept_branch` and `kept_head` in JSON.
  `workbench land --ready FILE` checks a `ready.v1` report against the
  exact source branch, full Git head, and merge base. An exact owner can
  record the same report with `squadron beat --ready FILE`. The report is
  stored once in the Mission evidence folder. Land writes a review record
  under the known Mission for the head that reaches trunk. A rebase gives
  the result its own grade, and missing review warns while Git proceeds.
  Review reads independent verifier records for the exact command and Git
  subject when available.
  PRUNE (owner trigger 2026-10-13: 203
  Commandem workbenches / 453 GB accumulated once every lane started
  cutting one PER TASK instead of one durable lane per agent, with
  nothing ever removing a finished one): `land --rm` removes a workbench
  right after a successful land, through the SAME safe path as `rm`
  (never `--force`, and never attempted if land itself failed); `prune`
  is the batch sweep -- dry-run by default, covers one project's
  workbenches or (no pattern) every registered project's, and removes
  only a workbench `workbench.DecidePrune` clears: clean, fully landed,
  not the cwd of a running process (one global `lsof -d cwd` call, not
  one per workbench), and idle (newest of its HEAD commit time and
  directory mtime) past `--older-than` (default 48h). `doctor` runs the
  same bounded scan fleet-wide and reports idle-workbench count + size as
  a non-failing signal naming `workbench prune` as the fix (also writes
  the cache `status`'s one-line banner reads -- status never recomputes,
  so the banner costs nothing per call). Two agents on ONE checkout collide twice: the
  per-project agent lock keys on the working DIR (watched chats share it
  uncapped since 2026-10-05, but any unattended run is single-flight), and
  pre-commit STASHES unstaged tracked changes, which splits one agent's
  untracked new file from its unstaged dependency and fails the build check
  for EVERY committer -- that wedged this repo on 2026-09-14 until the
  half-finished work was committed. A worktree fixes both by construction:
  its own lock key, its own index and working files. `new` creates the
  worktree on an `agent/<name>` branch and registers it as its OWN project
  (written directly, NOT via `commandem add`, which reads the in-repo
  manifest name and would REPOINT the base entry at the worktree; checks and
  commands are left blank so the base project keeps sole ownership of them).
  `land` is the load-bearing verb and what keeps this trunk-based: it
  rebases the agent branch onto trunk, fast-forwards trunk in the PRIMARY
  worktree (git refuses to update a branch checked out elsewhere), and
  leaves the branch EQUAL to trunk -- so divergence returns to zero every
  time and a workbench can never accumulate into the 102-commit branch this
  project learned to avoid. Run it per logical unit, like pushing to trunk.
  Safety is pure + unit-tested (`DecideLand`/`DecideRemove`): a dirty
  workbench is REFUSED rather than stashed (the uncommitted work is the
  agent's, not ours to move), a conflicting rebase is aborted and leaves the
  branch untouched, nothing is ever forced, and `rm` refuses to discard
  unlanded commits without `--force`. A SEPARATE, newer guardrail
  (`internal/workbench.DetectCrossWorktreeWrite` + the shared
  `guardWriteTarget` CLI helper, trigger 2026-10-20: three lanes each ran
  `commandem roadmap Commandem --add ...` from inside their own workbench and
  silently wrote the PRIMARY checkout's commandem.toml, because
  `resolveProject` resolves a pattern by NAME regardless of cwd) catches the
  inverse mistake -- a write verb (`roadmap`/`manifest --write`/`policy add`/
  `roles set`/`limits set`/`prefs --set`) invoked from a cwd whose git
  worktree differs from the resolved project's own working_dir, for ANY two
  worktrees of the same repository (workbench-into-primary, primary-into-
  workbench, or sibling-into-sibling). It compares each side's git COMMON
  dir (shared across every worktree of one repo) rather than a path
  heuristic, refuses with the caller's OWN registered project name when one
  exists, and is lifted only by the verb's own explicit `--primary` flag
  (disclosed on stderr, never silent); a read-only invocation is never
  touched. See `test/e2e/workbenchwriteguard_test.go` for the end-to-end
  proof and `internal/workbench/guard_test.go` for the pure detection logic;
  `archive`
  hide/restore a project; `notes` per-project scratchpad; `bisect`
  automated git bisect; `vscode` scaffold .vscode/tasks.json with
  Commandem and claude tasks; `roadmap` show/edit a project's Missions (managed
  `[[mission]]` block in commandem.toml; `--add/--set/--rm/--move`, `--json`,
  and `--suggest` for LLM next-steps from the Missions + engineering health,
  MEMORY-RANKED via buildMemorySeed so cross-project lessons inform it;
  `commandem roadmap` with NO project = a cross-project rollup of every
  roadmap, also summarized in the weekly digest; `--board` emits every Mission
  as kanban cards (the app's Roadmap board); `--promote N` creates a GitHub
  issue from Mission N and links it, the `[[mission.task]]` checklist rendered as
  a native task list (`- [ ]`; ask/skip ride hidden marker comments that
  round-trip); `--sync` is the APP-FIRST two-way sync with the linked issues
  (Mission=ticket, tasks=checklist): app-side edits (title/status/due/tasks)
  push through via `gh issue edit` (a done Mission closes its issue; sync never
  reopens one and NEVER creates issues), GitHub-side checkbox edits + closes
  pull back -- conflict policy THE APP WINS, GitHub edits applying only while
  a Mission is untouched since its per-Mission sync stamp (`sync_hash`/`synced_at`
  next to the `issue` link; internal/roadmap Reconcile). It also runs
  OPPORTUNISTICALLY with no daemon: a roadmap mutation (the app shells the
  CLI, so every app edit too) and a roadmap read (the app's tab open,
  60s-debounced) spawn a detached fire-and-forget sync -- offline-tolerant,
  never blocks or errors the local edit, silently skipped when gh is absent
  (COMMANDEM_NO_ROADMAP_AUTOSYNC=1 disables; log under ~/Library/Logs/
  commandem-roadmap-sync.log); `--pull` is the pull-only half (closed ->
  done, checkbox edits -> task states, same untouched-since-stamp gate);
  a Mission carries a `[[mission.task]]` checklist edited via `--set N
  --add-task/--toggle-task/--rm-task` (the app roadmap tab renders the
  checkboxes) + an optional `--due YYYY-MM-DD` target date (overdue/due-soon
  flagged in the text roadmap + board card) -- the tracker-interop +
  task-authoring halves of the roadmap-PM scope evolution). The single-project
  `--json` (and the app's per-project Roadmap view) ALSO surfaces the project's
  `ROADMAP` (internal, not in this repo) read-only alongside the structured Missions -- the "bridge both" so
  a markdown-roadmap edit (a `ROADMAP` (internal, not in this repo) an agent updates) shows in the app
  without touching, or being clobbered by, the `[[mission]]` entries. The doc is
  resolved by an explicit `roadmap_doc` (a commandem.toml / registry-entry field,
  so a project with a non-standard doc name like `ENGINE_ROADMAP` (internal, not in this repo) or no
  in-repo commandem.toml at all can still point at one), else by convention
  (`ROADMAP` (internal, not in this repo), then `ROADMAP` (internal, not in this repo)); findRoadmapDoc + roadmapDocOverride.
  `manifest` show/edit a
  project's commandem.toml convention fields (check/run/deploy commands,
  tags, agent, health_url, ...) -- `--json` reads them, `--write` applies a
  JSON patch from stdin COMMENT-PRESERVINGLY (only changed keys touched, via
  registry.WriteManifestFields; the structured-editor backend the app form
  shells to). Two additive posture fields (phase 122): `forge` (github|none;
  registry.ForgeOrDefault) and a `[hooks]` table (per-hook *bool overrides:
  roadmap_push_binding / memory_capture_hook / ticket_stamp_hook) let a
  project opt a specific repo (or hook) out of the GitHub-coupled surfaces;
  the GLOBAL defaults are `forge` + `[hooks]` in settings.toml (manifest
  overrides global overrides the built-in github/enabled). Consumed by
  `commandem health` (internal/health.ResolvePosture); `redact` a stdin->stdout filter that masks likely secrets
  (API keys, tokens, private keys) via `internal/secrets` -- the shared
  masking primitive the app's Diff tab pipes through, and applied
  automatically to `log`/`diff`/`search`/`chatsearch` output (opt out with
  POLARIS_NO_REDACT=1).
- **Channels & servers:** `control` loopback read-only HTTP; `web` mobile
  dashboard (status-only unless `--allow-dispatch`); `pair` scan-to-pair a
  phone with the web surface -- prints a QR + one-time code that mints a
  per-device REVOCABLE token (devices.json, hash-only; `--list`/`--revoke`),
  so pairing is a scan not a 64-char paste and a lost device is killed
  individually (the static `--token-file` token still works). SCOPED
  per-device (phase 803, `paseo-analysis-2026-10-13` (internal, not in this repo)'s separated
  principal/credential/grant was the design input): `pair --scope read|
  dispatch` sets what THIS device can do once dispatch is enabled --
  `read` (the default for a NEW pairing) sees status/data only, `dispatch`
  can also mutate (ack/snooze/open/run/stop/chat/steer/approve/...),
  always capped by the server's own `--allow-dispatch` ceiling (a
  dispatch-scoped device can never exceed it, and the server denies every
  mutating route when it isn't running with `--allow-dispatch` at all,
  regardless of device scope). `pair --list` (+ `--json`) and the
  read-only `GET /api/pair/devices` endpoint (what the web/Android clients
  render) both show each device's scope; never its token. Enforced
  SERVER-SIDE, by HTTP method, through the single `webRoutes` table
  `ServeHTTP` dispatches from (`cmd/commandem/web.go`): every non-GET
  route requires dispatch scope except the one deliberate exemption,
  `DELETE /api/pair/current` (self-revoke only ever reduces privilege, so
  even a read-scoped device can unpair itself). LEAST-SURPRISE upgrade
  path: a device paired BEFORE this shipped has no stored scope and is
  treated as full dispatch power, never silently downgraded -- only a
  newly-paired device defaults to read. `node` the
  Outpost -- run this SAME binary headless on hardware you own (a VPS, a home
  server, a closet Mac mini) so agents keep working with the laptop closed,
  WITHOUT a cloud relay: in one process it bootstraps repos (clone/pull each
  configured repo into a workspace, scaffold a minimal commandem.toml if
  absent, register -- git remotes ARE the sync layer) then serves `web
  --allow-dispatch` in-process (the phone connects directly) plus a supervised
  `runner --auto-execute` child (so enqueued/conducted work executes on the
  node). Repos from `--repos owner/repo|name=url|git-url` or
  COMMANDEM_NODE_REPOS; token from `--token-file`/COMMANDEM_WEB_TOKEN; workspace
  from `--workspace`/COMMANDEM_NODE_WORKSPACE. BYO Claude subscription
  (CLAUDE_CODE_OAUTH_TOKEN); the node owns its runs, but the Mac now SEES + STOPS
  them via `commandem fleet` (Outpost phase 3 -- see "How Outpost fleet
  aggregation works"); every guardrail inherited (denylist floor / quota-gating /
  kill switch). `--bootstrap-only` clones+registers then exits. See
  docs/node-deploy.md; `webhook` GitHub
  webhook receiver; `slack` post attention to Slack; `notify` macOS
  notifications; `triggers` declarative reactions to attention events
  (notify/slack/enqueue-plan-only; dry-run unless `--watch`); `automations`
  projects those event and scheduled rules as a versioned causal contract with
  quota posture and exact-revision history, and keeps run-now dry-run-first. PLUS
  user-defined THRESHOLD rules (`event = failing_checks|unpushed|behind|
  dirty_files` + a `count`, fired once per crossing, same closed action
  set, no new data source); `sync` push
  status to notion/linear; `sync-state` iCloud state sync; `mcp` MCP
  server over stdio -- AND `mcp add|ls|rm <project>` to attach ANY MCP server
  to a project's `.mcp.json` (remote `https://...` or a stdio `-- cmd args`).
  This is ROUTE-NEVER-REBUILD executed: rival agents tout "70+ extensions" as a
  moat, but those extensions ARE MCP servers and every agent we dispatch
  (claude/codex/gemini) speaks MCP natively -- so we hand the agent the whole
  ecosystem in one verb instead of reimplementing a single integration. Writes
  additively (other servers + top-level keys preserved); a corrupt .mcp.json is
  REFUSED, never clobbered. Generalizes the Figma wiring `design` already did.
  `mcp catalog` (Mission 834) ships verified presets (playwright,
  chrome-devtools, github-readonly, linear[-readonly], gitlab, supabase,
  sentry, context7, slack) with Source/ReadOnly/TokenHint and, for
  per-instance servers, a `{{host}}` placeholder; `--json` adds transport/
  auth/read_only/source/requires_host facets computed at display time so
  they can't drift from the catalog data. `mcp add` gained `--env NAME`
  (repeatable) to declare a stdio preset's required env var names --
  commandem writes only a `${NAME}` reference into `.mcp.json`, never a
  value (a literal `NAME=VALUE` is refused outright) -- and `--host
  <hostname>` to fill a per-instance preset's URL template, validated
  against a bare-hostname shape to block URL-injection via a crafted
  `--host`. CAVEAT UPDATED (Mission 834 follow-up, per-agent writers now
  built): `.mcp.json` is still a Claude-Code-specific file read by no other
  agent, but `mcp add ... --agent claude|codex|gemini|all` (default claude,
  back-compat) now writes the SAME resolved spec into the file each agent
  CLI actually reads, verified against the installed CLIs rather than
  assumed from docs. Gemini CLI's own `mcp add` defaults to `--scope
  project` and writes `.gemini/settings.json`'s `mcpServers` map in a shape
  byte-identical to `.mcp.json`'s, so it reuses the same additive-merge
  writer unchanged. Codex CLI's MCP config (`~/.codex/config.toml` or
  `$CODEX_HOME/config.toml`) is GLOBAL, not per-project -- `codex mcp add`
  itself prints "Added global MCP server" and has no scope flag -- so a
  codex write is disclosed as fleet-wide, not silently assumed
  project-scoped; it gets its own additive TOML block writer (same
  corrupt-file refusal). A stdio preset declaring `--env` vars is refused
  for codex specifically: its config stores LITERAL env values with no
  `${VAR}`-style reference mechanism, and commandem's `--env` flow
  deliberately never collects a literal secret, so it reports a named skip
  (not a broken write) directing the user to codex's own CLI. `ls`/`rm`
  stay Claude's `.mcp.json` only for now. `mcp search <query>` (Mission
  835) queries the official MCP registry (registry.modelcontextprotocol.io)
  directly for discovery beyond this small curated catalog -- anonymous,
  name-substring-only, no popularity signal (none exists in the registry's
  own schema), cross-referenced against the catalog by exact repository URL
  so a hit can say "a verified commandem preset already exists". `mcp add
  <project> --bundle web-app|data` (Mission 836) wires a named starter
  group of presets in one call (dry-run preview by default, `--apply`
  writes); it never multiplexes credentials across members needing
  different vendor tokens -- it attaches every zero-config member and
  reports each auth-needing one as a named skip with the exact follow-up
  command. `plugins` list installed plugins AND the marketplace
  client (`search/show/install/remove/publish/init/verify` against the
  registry's /v1/plugins; see the plugin-marketplace scope evolution +
  docs/plugin-security.md). `plugins|recipe|skills|mcp link <slug> [project]`
  prints the `commandem://install?kind=...&slug=...` link for one item (a
  storefront or README link; opening it never installs, it opens Discover's
  review screen; `--json` gives `{"link":...}`).
- **Self-management:** `version`; `update` self-update; `man` generate a
  groff man page (commandem.1) for the whole verb surface from the live cobra
  tree (dep-free roff, one comprehensive page); `backup`
  export/restore state (`--encrypt` AES-256-GCM with the key in the login Keychain, `--passphrase`, `--claude-sessions`; `backup key export` prints the key once, to store in a password manager, so a backup survives losing this Mac); `prefs` global preferences -- stored as a
  hand-editable `settings.toml` (TOML, so it takes comments; migrated once
  from the legacy `preferences.json`). `prefs --edit` opens it in $EDITOR
  (seeding a documented template); `prefs --json` emits the effective
  settings + path -- the TOML-source / JSON-wire split, so humans edit TOML
  while the app + scripts read JSON (no native TOML parsing needed Swift-
  side; the menubar Settings' "Open Settings File" edits it in-app). `focus` Pomodoro
  timer; `reminders` lists snoozes and the active focus session by default;
  `--include-owned` includes every project-agent reminder state (owner decision
  D6, 2026-10-15, `design-agent-builder` (internal, not in this repo) section 9). Create one with
  `Project --add TEXT --owner SLUG [--mission m-id] --at RFC3339`; delivery uses
  an existing user-started `notify` or `daemon --notify` watcher. Each row is
  cancellable with `--disable <id>` (`snooze:<project>`, `focus`, or `owned:ID`).
  Agent-reminder native panel and Inbox integration remain open; legacy panel
  rows retain their existing shape. See `design-778-owned-reminders` (internal, not in this repo).
  `env` manages per-directory trust for a cwd
  `.env` (direnv-style): commandem auto-loads provider keys from a `.env`,
  but a `./.env` loads ONLY after you `env --allow` this dir (trust is
  content-pinned, so an edit re-requires it) -- so cd'ing into an
  untrusted repo can't silently inject env (redirect LLM traffic, disable
  a guard); the support-dir `.env` stays always-trusted (`--revoke`,
  `--list`, `--json`); `account` claude login state; `claude-check`
  claude-version
  watcher; `clis` the DAILY HEALTH CHECKUP across every CLI commandem drives
  (claude/codex/gemini/grok/copilot/aider/goose/antigravity plus gh; local
  has no standalone CLI): bounded free version/help contracts, official release
  channels, explicit unknowns and separate account evidence. `--dry-run --json`
  previews exact update/verified rollback argv; `--update` confirms once and
  refuses busy or unverified activity. The daily job installed by `--install`
  runs `--notify` and can update only after owner opt-in via
  `prefs cli_auto_update true`
  (default OFF); `cli_auto_update_agents` optionally limits exact target IDs.
  Automatic updates require the same owning npm prefix and exact prior/target
  versions. Other managers remain notify-only automatically. Per-agent shared
  launch locks and one exclusive updater fence participating Commandem paths;
  external launches remain a disclosed census race. See [CLI updates](cli-updates.md)
  for receipts, account/rollback limits and unfinished-update recovery. The
  separate `clis --catalog --json` path emits a versioned
  `catalog` object containing passive built-in model declarations and discovery
  argv, without startup, account, provider, version or network probes. Declarations
  do not certify current availability, entitlements or runtime authorization.
  Exists because THREE of them drifted in one day (2026-09-06) and
  each was found by hand, late: claude 2.1.263 added an unparsed
  `tool_progress` event, codex sat 18 versions behind and could no longer
  DECODE its own models response (silently stranding the account on a
  previous-generation model), and the gemini key was 429-exhausted. A stale
  agent CLI is a silent capability loss, so version drift is a first-class
  health signal, not a cosmetic one; `daemon` foreground check-runner loop; `statusline` Claude Code
  statusLine provider (real subscription usage).

## Journal facts

`commandem journal [show|marks|mark|enable|verify]` reads content-free facts and integrity. Production writes are unavailable pending privacy audit release and command binding; unconfirmed acts establish no owner proof. Ordinary CLI startup migration may occur. See [journal](journal.md).

## Commit identity

`commandem identity [<pattern>]` is the owner's Commit identity setting: which author name and email commits carry in every registered repository (owner decision 2026-11-24). Logic is `internal/commitidentity`; the verb file only parses and renders.

- **Modes.** `--mode leave` (the default) does nothing. `--mode github-noreply` uses `<id>+<login>@users.noreply.github.com`; the login and numeric id come from `gh api user` (`--detect`, or automatically the first time the mode is chosen) or from `--login` and `--id` when gh cannot be asked. `--mode custom --email <address>` uses the given address. `--name` is an optional author name (a pseudonym); empty leaves `user.name` alone.
- **Fleet default and overrides.** With no pattern the flags edit the fleet default. With a pattern they edit that project's override (`--mode inherit` and `--enforce inherit` hand a field back to the fleet default; `--clear` removes the override), and the plan, apply and scan cover only that project.
- **Dry run by default.** Without `--apply` nothing is written: not the setting, not git config. The output is the setting as it would be and the per-repository plan (`set`, `ok` or `none` for `user.name` and `user.email`, and the hook action). `--apply` saves the setting, then writes repo-local `user.name` and `user.email` (`git config --local`). `--apply --settings-only` saves the setting and leaves every repository alone. `--no-plan` shows only the setting and inspects no repository (the app's first paint). Global git config is planned only with `--global` and written only with `--global --apply`.
- **Projects and workbenches.** Every registered project gets a row. A workbench is a linked git worktree, which shares git config and hooks with its base checkout, so one row per repository owns the writes and the others report `shared_with`. A missing folder, a folder that is not a git repository, and a project registered inside a larger repository are skipped with the reason.
- **Enforcement.** `--enforce on` installs a managed `pre-commit` hook (marker `commandem commit-identity pre-commit`) through the shared managed-hook mechanism (`internal/managedhook`, the same one `health --apply` uses for the pre-push and prepare-commit-msg hooks): a missing hook is installed, an outdated marked copy is updated in place, and a `pre-commit` without the marker is foreign and is never overwritten or removed. The hook is static; it reads the expected address from the repo-local git config key `commandem.commitidentity` and refuses a commit whose author email differs, naming both addresses and the `git config user.email` fix. A repository without the key passes silently. `--enforce off` (fleet, or one project) removes our copy and the key. A repository with `core.hooksPath` set is reported as `unsupported` and nothing is written into its hooks folder. In both of those cases the expected address is still recorded, and `commandem identity --check` (exit 1 with the same message when the commit being made carries another author email, silent otherwise, allowed in agent runs) is the one line to add to your own `pre-commit` hook. Commandem's own repository is such a case: its `pre-commit` belongs to the pre-commit framework, so the check is not installed there until an entry in `.pre-commit-config.yaml` chains `--check` (not done; that file gates every lane's commits). The hooks `make hooks` installs (`commit-msg`, `post-commit`, `post-merge`, `pre-push`) and the ticket-stamp `prepare-commit-msg` are different files, so they coexist.
- **Limits, stated plainly.** `git commit --no-verify` skips the hook as it skips every hook, and rebase, cherry-pick and `am` do not run `pre-commit`. The hook reads the author from `git var GIT_AUTHOR_IDENT`, which covers `user.email`, `-c user.email=`, `GIT_AUTHOR_EMAIL` and (checked by hand on git 2.51.0) `--author`; other git versions were not checked for `--author`. The history check is the backstop.
- **History check.** `--scan` counts, per project, the commits on the current branch (`commits`), the distinct author emails (`authors`), and the commits and addresses that differ from the chosen identity (`other_commits`, `other_authors`; absent when the project resolves to `leave`). Counts only. It never rewrites history. Author addresses (the scan's per-address counts and each repository's current `user.email`) appear only with `--show-emails`, in text and in `--json` alike.
- **One source of truth with the privacy directive.** The directive module only instructs agents. Once a mode other than `leave` is chosen, `brief.LoadModuleConfig` derives the privacy module's two parameters from this setting: `github-noreply` forces `hide_email` on, and the author name is the pseudonym (no name, no pseudonym). The first time a mode is chosen the stored pseudonym is carried over as the author name. `onboard --set privacy.pseudonym=...` writes through to the setting, and `onboard --set privacy.hide_email=false` is refused while the mode is `github-noreply`. With `leave`, the stored directive values stand exactly as before.
- **Storage.** `<support>/commit-identity.toml` (mode 0600, beside `directives-config.toml`), written with `store.WriteAtomic`, stamped `schema_version = 1`. Fields are additive. A corrupt file is quarantined to `.corrupt` and read as `leave`; a file stamped with a newer schema is read and never rewritten.
- **Refusals.** `--apply` and `--show-emails` are refused inside `COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN` with clean stdout; the read-only plan and the counts-only scan stay available. `--scan` cannot be combined with `--apply`.
- **JSON.** `--json` is `{"identity": {...}}` with `settings`, `fleet_email`, `noreply_email`, `detected`, `directive`, `changed`, `saved`, `dry_run`, and one of `plan` or `scan` (plus `global` with `--global`, and `effective` with a pattern). `COMMANDEM_GH_BIN` pins the gh binary for tests.


### Lane capacity

- `commandem capacity [--json]` observes build slots and running builds,
  load per core, disk space, provider workbench pools, open squadrons, and
  cached weekly account usage. The named `capacity` object uses schema version
  1. Unknown or stale sources stay unknown. This snapshot allocates nothing.

### VM and simulator leases

- `commandem vm lease <take|renew|release|ls|reap> [<vm>]` (Mission m-a7a462a7) is the fleet-wide lease on a Tart VM or simulator, so lanes stop colliding. One file per name at `<support>/vm-leases/<vm>.json` (schema 1, `store.WriteAtomic`, a corrupt file is quarantined to `.corrupt`, a newer schema is never rewritten): owner lane, session, project, purpose, holder pid plus its start time, started, expires. `take` (flags `--owner` default `COMMANDEM_SESSION_ID`, `--for-project` (the project; the positional is the VM), `--purpose`, `--kind vm|simulator`, `--pid`, `--ttl` default 2h, `--dry-run`) refuses with exit 3 when a live other owner holds the name, when a live `vm-run.sh` runner record claims the running VM, or when two leased VMs are already running (macOS allows two); the owner taking again renews. `--pid` binds the lease to a process (pass the lane's long-lived pid, not a short-lived shell); without it only expiry reaps. `renew` and `release` are owner-only (`release --force` overrides). `ls` joins leases with running VMs and their `vm-owner` verdict, listing running VMs with no lease as `unleased`. `reap` is a dry run; `--apply` clears leases that are expired or whose holder pid is dead and stops a VM only when its lease was reaped AND it is running AND no live runner record still claims it; unleased running VMs are reported as not touched, never stopped. Exit 0 ok, 1 failure, 2 usage, 3 refused. `--json` keys `lease`, `leases`, `release`, `reap`.
- **Bridge to the owner records.** `scripts/vm-owner.sh` records stay as they are (a runner's pid while it lives); `vm lease` reads them through `internal/vmowner` instead of duplicating them. A lane takes the lease first (`commandem vm lease take <vm> --owner <lane> --pid $$ --purpose ...`), then runs `vm-run.sh`; `reap` never stops a VM a live runner record still claims.

### Play store assets

- `commandem store screenshots <dir> [--apply] [--app-version V] [--git-commit C] [--json]` (Mission m-16a26b0d) measures `<dir>/<set>/NN-<screen>-<dark|light>.png` for the sets `phone`, `tablet-7`, `tablet-10`, `foldable-unfolded-1x1`, `foldable-unfolded-4x3` and `foldable-folded-10x16` and checks each against Play's per-set rules (https://support.google.com/googleplay/android-developer/answer/9866151): counts, exact ratios, side limits, 8 MB, no alpha. Dry run by default; `--apply` strips alpha (a frame with a transparent pixel is refused) and writes `manifest.json` (file, set, theme, screen, width, height, ratio, bytes, sha256, app version, git commit, per-set verdict). Exit 1 when a set breaks a rule. `make play-screenshots` (`scripts/play_screenshots.py`) produces the captures from the Android demo mode in headless emulators and calls this verb; `--dry-run` prints its plan without starting one. `--json` key `store_screenshots`.
- `commandem store screenshots --check [--root DIR] [--json]` reports whether the newest manifest under `<support>/store-assets/play/` predates the latest commit that touched the Android UI, resources, assets or demo data (exit 1 when stale or absent). Run from the checkout.
- `commandem store play-upload <manifest.json|capture-dir> [--package ID] [--source DIR] [--key-file F] [--execute] [--yes] [--json]` diffs the checked-in listing (`store/play/app.toml`, `listing.<lang>.toml`, icon, feature graphic) and the manifest's screenshot sets against Google Play through androidpublisher v3 edits (`details`, `listings`, `images`, comparing sha256) and prints a per-item diff plus a manual checklist of what the API cannot set (content rating, target audience, ads, app access, data safety, foldable screenshots). Read-only by default: a dry run opens an edit only to read it and always discards it. `--execute` pushes only the changed items inside one edit and commits it, after a confirmation prompt (`--yes` skips it); it is refused under `COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN` and writes a receipt to `<support>/store-assets/play/receipts/`. The Google service-account key is read from a 0600 `--key-file` or the macOS Keychain (service `commandem-play-service-account`, account `default`, the minified JSON as the password) and is never printed or logged. `--json` key `play_upload`.
- `commandem store play-release <bundle.aab> [--package ID] [--track internal|alpha] [--notes FILE|--notes-text TEXT] [--source DIR] [--key-file F] [--execute] [--yes] [--json]` ships a signed Android App Bundle to Google Play's internal or alpha (closed testing) track. A dry run (the default) reads the bundle's versionCode, versionName and signing certificate (stdlib zip, protobuf and PKCS#7 reading; no Android SDK), prints the certificate's SHA-1 and SHA-256, reads every track from Play inside a throwaway edit it then deletes, and refuses when the signing SHA-256 differs from `upload_key_sha256` in `store/play/app.toml` (also refused when that key is unset) or when the versionCode is not higher than every versionCode on any track. `--execute` prompts (`--yes` skips it), then in one edit uploads the bundle, sets the track to one completed release (en-US notes of at most 500 characters), and commits; it writes a 0600 receipt under `<support>/store-assets/play/receipts/` and says that managed publishing may hold the release until you click Publish changes in Play Console. `production` and `beta` are refused outright. `--execute` is refused under `COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN`. The key is read as for `play-upload` and never printed. `--json` key `play_release`.

### Weekly calendar

- `commandem week --week YYYY-Www --json` reads an ISO week. Pass a relative
  offset such as `-1` for last week or `+1` for next week.
  `commandem week --month YYYY-MM --json` reads a month. A past week reads
  its frozen review when available and labels a reconstructed review.
- `commandem week --commit PROJECT@m-id --week +1` commits a Mission to next
  week. Use `--uncommit` with the same reference and week to remove it.
  `commandem week --rollover` archives the preceding review and carries
  unfinished commitments forward. Past weeks are read-only.
- `commandem roadmap PROJECT --due-subject m-id --expected-due="" --due YYYY-MM-DD --json`
  sets an undated Mission's due date. The subject may also be a Campaign ID
  or an open owner-step ID. Pass the current date in `--expected-due`.
  To undo, pass the newly written date as the expected value and the prior
  date as the new value. A deadline advisory does not block a valid move.
  Calendar writes are refused in agent runs.
