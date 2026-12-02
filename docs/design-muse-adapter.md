# Meta Muse chat adapter (EXPERIMENTAL)

Mission m-983e9ee8. Status: built and tested against a schema-validated fake
host only. No signed-in Muse model turn has ever been run by Commandem.

## 1. What was learned from the binary (muse 1.4.15, `Muse Code 1.4.15 (1.4.15-R8339.1)`)

Sources: `muse --help`, `muse exec --help`, `muse serve --help`, `muse schema`,
`muse usage --json` (signed out), and one offline handshake against
`muse serve --provider echo --no-session-log` under a throwaway HOME. The echo
provider is a built-in local stub, not a model; no network, account or spend.

- `muse schema generate-json-schema --out DIR` exports the Muse Session
  Protocol (MSP) v1 schema. For a live check, export to the gitignored
  directory `.muse-local-capture/`. The checked-in
  `internal/agents/testdata/muse/schema/msp.schema.json` is a synthetic
  contract covering the adapter's fake-peer tests.
- `muse serve` speaks JSON-RPC 2.0, one JSON object per line, over stdio. The
  client owns the process. Observed handshake: `initialize` (reply carries
  `schema.version`, `sessionDurability`, `sandboxAvailability`, `museHome`),
  then a client `initialized` notification (without it every other method
  returns `notInitialized`), then `session/start` or `session/resume`, then
  `turn/start`. Every command id must be a UUIDv7.
- Turn events (observed with echo): `turn/started`, `item/started` and
  `item/delta` (field `text`, streamed assistant text), `item/completed`,
  `session/tokenUsage`, `turn/completed` (`terminal` completed | failed |
  cancelled). Tool calls are `item` kind `toolCall` (`tool`, `args`, `callId`,
  `visibleOutput`, `status`, `failureReason`).
- **Approvals (schema only; the echo provider never asks):** the host sends the
  server request `approval/request` (and the `approval/requested`
  notification, same params) carrying `approvalId`, `availableChoices`
  (`choiceId`, `decision`, `scope` once|session|localPersistent),
  `currentRequirementId` and a `subject`
  (`kind`: shell | fileAccess (`access` read|write, `path`) | network |
  unixSocket | process | tool | computerUseTakeover; unknown kinds must never
  be auto-approved). The client answers the request with an empty receipt and
  settles it with `approval/decide` (`choiceId` from the offered set,
  `requirementId` unchanged, UUIDv7 `commandId`). A shell command is split into
  stages that are decided one at a time (`terminal: false` until the last).
  `approval/resolved` reports `resolvedBy`: user | policy | llmJudge.
- Approval modes (closed enum, selected per session): `allowAll`,
  `promptUnmatched`, `onRequest`, `denyUnmatched`. Sandbox posture is fixed at
  `serve` start (`--disable-write`, `--disable-shell`, `--disable-sandbox`,
  `--sandbox-network`); `--trust-workspace` is what loads workspace rules and
  skills. Sessions are durable unless `--no-session-log`.
- `muse exec` (headless) has `--approval-mode untrusted|on-request|never`,
  `--approval-judge off|on`, `--yolo`, `--json`, but no way to answer an
  approval from outside, so a prompt-bound call can only be settled by Muse
  itself.
- Auth: `muse login` (browser code approval), `muse logout`, `muse auth set
  --api-key-stdin`, `META_API_KEY` takes priority over a login. `muse usage
  --json` runs no model turn; signed out it prints `muse usage: not logged in:
  run `muse login` first` on stderr and exits 1 (verified). Signed-in output is
  unknown (see section 7).
- Not found: any `serve` flag or `-c` key that disables the LLM approval judge.
  The exec-only `--approval-judge` is not a `serve` option, and guessed keys
  (`approval_judge`, `approval.judge`, `approvalJudge`, ...) were refused as
  "unknown key". This is the largest open risk (section 6).

## 2. Transport: `muse serve` (MSP), one process per turn

`muse exec` cannot route approvals through Commandem, so only `serve` can honor
"approval cards go through the shared denylist/grant path". The engine is the
Muse analog of the ACP engine (`internal/agents/acpengine.go`) and follows the
Grok shape: one `serve` child per user turn, durable Muse session resumed by id
(resume-per-turn), a native `TurnAgent` binding (`museTurnAgent`) that
`runAgentTurnPreflighted` intercepts before any plain `Command`.

Per turn: `initialize` -> verify `schema.version == 1`, `sandboxAvailability ==
available` (fail closed; Muse's own sandbox is the layer under the card) and,
for a resume, `sessionDurability == durable` -> `initialized` -> `session/start`
(with the approval mode) or `session/resume` (`excludeItems`, then
`session/setApprovalMode`, verified) -> workspace root must equal the project
(a foreign-project session is refused) -> `turn/start`.

Launch argv: `muse serve --disable-request-user-input [--model M]` and, in plan
mode, `--disable-write --disable-shell`. Never `--disable-sandbox`,
`--trust-workspace`, `--yolo` or `--no-session-log`. Child env is the caller's
minus Commandem server tokens (Muse needs its own login and `META_API_KEY`).
Binary resolution: `COMMANDEM_MUSE_BIN`, then PATH, then `/opt/homebrew/bin`,
`/usr/local/bin`, `~/.local/bin` (`internal/musebin`).

## 3. Mode mapping

| Commandem | Muse approval mode | Muse host switches | Commandem enforcement |
| --- | --- | --- | --- |
| default (watched, `--approve`) | `promptUnmatched` | sandbox on | every approval classified; shared deny/grants first, then a card |
| plan | `denyUnmatched` | `--disable-write --disable-shell`, sandbox on | every non-read approval is denied by Commandem even if a human would allow; in-project reads allowed, outside reads denied |
| acceptEdits, bypassPermissions, autonomy above standard, elevation, override | n/a | n/a | refused at admission, no process spawned |

`chat` normalizes its own fallbacks (an unset `--mode` that fell back to bypass,
a default guarded autonomy, env elevation) to the qualified posture and says
so on stderr; an explicit unqualified flag is refused, not adjusted.

## 4. Approval path (default mode)

`museClassify` maps the subject onto the shared policy vocabulary:

- `shell`: `policy.GrantCommand` actions, then `sharedDenied` (explicit
  deny rules refuse before any card), then `policy.GrantsAllow` /
  `legacySharedCommandAllowed`, then a card.
- `fileAccess` write: refused before asking if outside the project root
  (symlink-safe `policy.ResolveLiteralPath`) or if Muse flags `protectedWrite`;
  otherwise `policy.GrantFiles` and a card. `fileAccess` read: a card (no
  standing grant shape exists for reads).
- `network`, `unixSocket`, `process`, `tool`: card, no standing grants (no
  precise shape), so a "remember" scope is denied with a notice.
- `computerUseTakeover` and any unrecognized kind: denied, never carded.

Decisions only ever select a once-scoped approve/deny choice the server
offered. Commandem never selects Muse's `approvedForSession` or
`localPersistent` choices; a standing permission is Commandem's own shared grant
(`policy.AddGrant`), exactly as for Gemini/Grok. A later stage of an already
decided command reuses the decision. Card timeout, cancellation and a missing
approval channel fold to deny. `approval/resolved` with `resolvedBy` other than
`user` for a call Commandem never carded is disclosed as a notice, because the
shared policy did not see it. `userInput/request` and any other server request
get a JSON-RPC error and a notice; `--disable-request-user-input` and
`userInputDialogs:false` are both set.

## 5. Refused outright (rather than degraded)

Unattended/autopilot (`autopilot --agent muse` and `COMMANDEM_AGENT_RUN`);
bypassPermissions and acceptEdits; elevated/override/full autonomy; incognito
and any non-standard privacy mode; fork; `resume` of "latest"; named accounts
and agent homes; effort selection; steering; an unwatched default-mode chat; a
resume of a session that belongs to another directory or whose id the host does
not echo; a host with the sandbox unavailable or an unknown schema version.
`--model` is passed through only if it has a plain identifier shape; validity is
Muse's to judge.

Not built (no verified on-disk transcript format, so nothing is guessed):
History/sessions listing, history replay on resume, `chatsearch` and token
archive reads for Muse sessions. `tokens` reports Muse as "not read", never
zero. A resume works only when the caller already holds a Muse session id.

Autopilot is refused because the guardrails do not demonstrably hold: Muse can
settle approvals itself (section 6) and nothing verified stands in for a live
human.

## 6. Residual risk (disclosed, not closed)

Muse has its own LLM approval judge (default on for exec) and saved policy
rules. A request they settle never becomes a card, so Commandem's deny rules
and grants never see it. The adapter cannot prevent this; it only observes
`approval/resolved` and says so in a notice. The guard-parity matrix therefore
covers only the requests that reach Commandem (`museClassify`'s shell path is
proven equivalent to the `gemini-acp` column by
`TestMuseShellGateMatchesGeminiACPOnTheParityCorpus`).

## 7. Unverified until a signed-in live check

| Claim | State |
| --- | --- |
| Echo-provider handshake, schema shapes, `initialized` requirement, UUIDv7 | Observed offline |
| Fake host checks the tested requests and notifications against the synthetic contract | Tested |
| A real prompt-bound tool call arrives as `approval/request` and `approval/decide` is honored (allow runs it, deny blocks it) | Unverified |
| Real `subject` shapes (shell command text, file `path` normalization, `access` values) | Unverified |
| `promptUnmatched` and `denyUnmatched` do what their names say; whether the LLM judge fires under them | Unverified |
| Whether `serve` honors saved rules before prompting, and how often | Unverified |
| Sandbox actually confines writes under default mode; `--disable-write/--disable-shell` in plan | Unverified |
| `session/resume` with `excludeItems` returns the same id and keeps the workspace root | Unverified |
| `turn/interrupt` stops a running tool and is acknowledged | Unverified (cancel is reported "acknowledgement unverified") |
| `muse usage --json` signed-in shape; Commandem reads exit 0 + JSON object as signed in | Unverified |
| `--model` ids, `model/list` | Unverified (needs sign-in) |
| Token usage fields in `session/tokenUsage` (cost is not reported) | Unverified |

## 8. Live check (owner signs in; no autonomous model spend)

1. Owner: `commandem model --agent muse --sign-in` (opens `muse login` in a
   Terminal tab; approve the browser code).
2. `commandem model --agent muse --check-account` should report `logged_in:true`.
3. In a scratch project: `commandem chat <scratch> --agent muse --approve`; ask
   it to create `probe.txt` (expect a card; Allow once creates it), then to run
   a harmless shell command (card; Deny leaves no effect), then to write
   `/tmp/outside-probe.txt` (expect a refusal before any card).
4. `commandem chat <scratch> --agent muse --mode plan`: ask it to create a file
   (expect denial and no file), then to read `README` (allowed).
5. Resume: send a second turn in the same chat (same session id).
6. Record whether any call was settled by `llmJudge`/`policy` without a card;
   that outcome decides whether the experimental label can ever be dropped.
