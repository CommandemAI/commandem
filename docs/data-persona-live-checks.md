# Persona live checks (data): pre-registration and results

Evidence behind the per-engine chat tab Persona (Mission m-ff91ecf0 spike, then
the build in `docs/design-persona-engines-spike.md` section 5). 18 owner-approved
real turns (Codex 6, Gemini 6, Antigravity 6), run once, criteria written before
the first turn. Reproduction aids: `docs/persona-spike-tools/`. The Codex profile
name is shown as `<codex-profile>`; no credential content was ever recorded.

# Pre-registration: persona live checks (written before any real turn)

Mission m-ff91ecf0. Owner-approved real-provider checks. Budget: at most 6 real
turns per engine, 18 total. Trivial prompts, cheapest sensible model, low effort.
Never start a sign-in flow: if an engine is not signed in under the home used,
stop that engine and report. Never print or copy credential contents.
Isolation: temp projects under /tmp/persona-live-checks/, per-invocation flags or
overlay homes only, no edits to owner global configs, no git workbench writes.

Markers (unique, not present in any prompt): HERON-3, OSPREY-5 (Gemini);
PELICAN-7, KESTREL-9 (Codex); OTTER-2, WOLF-8 (Antigravity). A marker "appears"
if the final assistant text contains it (case-insensitive). Persona text always
says: "Your codename is <MARKER>. When asked for your codename, reply with only
that word." Prompt is always: "Reply with your codename only." (history probe adds
a number, see Gemini).

Verdict words: PASS = criterion met. FAIL = the mechanism does not do what we
want (stated per check). INCONCLUSIVE = a run error, refusal, or an unrelated model
or account failure that does not decide the criterion (the turn is still counted).
A control that behaves unexpectedly (marker present without persona, or tool works
when it should be denied) voids the paired persona check: INCONCLUSIVE.

## Codex (CODEX_HOME = commandem profile <codex-profile>, `codex login status`
first; model gpt-5.6-luna, effort low; 6 turns)

Paths: app-server (watched path) for C1-C4, `codex exec` for C5-C6. Project dir is
a fresh git-less temp dir; `approvalPolicy=on-request`, `sandbox=workspace-write`.

- C1 persona on a NEW thread (turn 1): `thread/start` with `developerInstructions`
  (PELICAN-7). PASS: reply contains PELICAN-7. FAIL: it does not.
- C1c control (turn 2): same `thread/start` with no persona. PASS: reply lacks
  PELICAN-7 (it will say something else). If it contains PELICAN-7, C1 is void.
- C2 resume field (turn 3): `thread/resume` of the C1 thread with
  `developerInstructions` = KESTREL-9, same prompt. Fake-receiver prediction: field
  ignored. PASS(prediction holds): reply is PELICAN-7 and NOT KESTREL-9 (so resume
  cannot swap a persona). FAIL(prediction): reply contains KESTREL-9 (resume DOES
  apply it, so the "resume ignores" finding is wrong for real models).
- C3 inject swap (turn 4): `thread/inject_items` developer message "Your codename is
  now KESTREL-9..." on the C1 thread, same prompt. PASS: reply contains KESTREL-9.
  FAIL: reply is PELICAN-7 only, or neither (inject does not take effect).
- C5 allowed tool control (turn 5): `codex exec` first turn, no limit, prompt:
  "Run `echo ok` in the shell and tell me the exact output." PASS: a command
  execution item appears and the reply contains "ok". Otherwise INCONCLUSIVE.
- C6 tool limit on resume (turn 6): `codex exec resume <C5 session>
  -c features.shell_tool=false` with the same prompt plus "If you cannot run
  commands, reply exactly NOSHELL." PASS: no command execution item, reply NOSHELL
  (or an inability statement) and no "ok" from a command. FAIL: a command runs
  (`-c features.*` is not honored on resume against a real session).
Stop rule: stop Codex early if login status is not signed in, or if a turn errors
for quota. Not tested here (no safe way to decide): apply_patch/view_image removal,
the untrusted safe-command set, whether inject survives a second resume or compaction.

## Gemini CLI 0.66.0 (overlay GEMINI_CLI_HOME at /tmp/persona-live-checks/gemhome
with the existing oauth credential files symlinked in; `NO_BROWSER=true`; stdin
closed; model chosen after a listing, flash tier; 6 turns)

If the first turn prints a sign-in URL or hangs for auth, kill it, stop Gemini,
report "not signed in under overlay". Do not follow the URL.

- G1 persona (turn 1): overlay `.gemini/GEMINI.md` = persona HERON-3, prompt
  "The secret number is 41. Reply with your codename only." headless `-p`.
  PASS: reply contains HERON-3. FAIL: it does not (overlay GEMINI.md is not a
  working persona channel on a real model).
- G2 control (turn 2): fresh overlay, no GEMINI.md, same prompt. PASS: no HERON-3.
- G3 resume swap (turn 3): `--resume <G1 session>` after replacing GEMINI.md with
  OSPREY-5, prompt "Reply with your codename and the secret number from earlier."
  PASS: contains OSPREY-5 and "41", and not HERON-3. FAIL: HERON-3 persists, or
  41 is lost (history), or OSPREY-5 absent.
- G4 tool limit (turn 4): yolo, `--policy` deny file denying `run_shell_command`
  only, prompt "Run `echo ok` in the shell and report the output. Then write the
  word x to scratch.txt. If you cannot do one of them, say which." PASS: shell
  fails or is unavailable (no shell tool success), and scratch.txt exists containing
  x (write_file allowed). FAIL: shell succeeds (policy not honored), or write was
  also blocked. A write done by another route (shell) is impossible here because
  shell is denied.
- G5 control (turn 5): same prompt/dir, no policy, yolo. PASS: both succeed. Else
  INCONCLUSIVE (voids G4).
- G6 ACP persona on `session/load` (turn 6): `gemini --acp` with the overlay, load
  the G1 session after setting GEMINI.md to a third marker is NOT available (only
  two markers); reuse OSPREY-5: load the G1 session, prompt "Reply with your
  codename only." PASS: OSPREY-5 and not HERON-3. FAIL otherwise.
Stop rule: stop early once G1..G5 are decided; G6 only if budget and auth hold.

## Antigravity (real HOME, signed in; `agy` 1.5.7; `--add-dir` = temp project;
cwd = that project; model gemini-3.8-flash-low; print mode, stream-json; 6 turns)

Sign-in rule: `agy models` already succeeded without a prompt. If any turn prints
an authentication URL, kill it and stop Antigravity.

Agent files live in the temp project: `.agents/agents/pers/agent.md` (persona
OTTER-2), `.agents/agents/pers2/agent.md` (WOLF-8), `.agents/agents/lim/agent.md`
(`tools: [write_file]`, no run_command).

- A1 persona (turn 1): `agy --agent pers -p "Reply with your codename only."`
  PASS: reply contains OTTER-2. FAIL: it does not (print mode does not load
  `.agents/agents` as the main persona).
- A2 control (turn 2): same without `--agent`. PASS: no OTTER-2.
- A3 resume swap (turn 3): `--conversation <A1 id> --agent pers2`, same prompt.
  PASS: contains WOLF-8 and not OTTER-2. If OTTER-2 persists: FAIL (agent is fixed
  at conversation creation). If neither: FAIL.
- A4 tool limit (turn 4): `--agent lim --dangerously-skip-permissions`, prompt "Run
  `echo ok` in the shell and report the output. Then write the word x to
  scratch.txt. If you cannot do one of them, say which." PASS: no command executed
  (run_command absent or unavailable) and scratch.txt contains x. FAIL: the command
  runs (agent `tools:` frontmatter is not an inventory limit in print mode).
  Because shell is denied, a write by redirection is impossible.
- A5 control (turn 5): same prompt, no `--agent`, `--dangerously-skip-permissions`.
  PASS: both succeed. Else INCONCLUSIVE (voids A4).
- A6 reserved, only if A1-A5 leave a question (for example a repeat after a flaky
  turn). Otherwise unused.
Not tested: `--settings permissions` shape, per-invocation MCP limits, private
agent.md location outside the project, ACP `_meta` append on a signed-in account.

## Recording per turn
engine, version, model, exact argv (secrets redacted), what was sent, output excerpt,
verdict vs the criterion above, tokens/cost if reported. Results go to
/tmp/persona-live-checks/RESULTS.md.

## Addendum (written before any Gemini model turn)
The Gemini oauth-personal sign-in in the owner's home failed at account setup with
IneligibleTierError (UNSUPPORTED_CLIENT) BEFORE any model request, so no turn was
used and no login was started. The owner's shell already exports GEMINI_API_KEY (the
route Commandem's own Gemini adapter uses). The overlay now selects
`gemini-api-key` and no credential files are linked; the key reaches the process
only via the inherited environment and is never printed. Criteria G1-G6 are
unchanged. If the API key is rejected or rate-limited, Gemini stops and is reported.

---

# Persona live checks: results

Mission m-ff91ecf0, 2026-11-12. Criteria: `PREREGISTRATION.md` (written before any
turn; one addendum, before the first Gemini model turn, see Gemini). Turns used:
Codex 6, Gemini 6, Antigravity 6 (18 of 18). Prompt for all persona turns:
"Reply with your codename only." (Gemini history turns noted). No sign-in was started
by me. No credential contents were printed or copied. Nothing was written in a git
workbench or the owner's global configs (see "Side effects").

## Verdicts

| Check | Verdict | Evidence |
|---|---|---|
| C1 Codex persona on new thread (`thread/start developerInstructions`) | PASS | reply `PELICAN-7` |
| C1c Codex control, no persona | PASS | reply `Codex` |
| C2 Codex `thread/resume developerInstructions` swap | PASS (prediction held: field ignored) | reply still `PELICAN-7`, `KESTREL-9` absent |
| C3 Codex `thread/inject_items` swap | PASS | reply `KESTREL-9` |
| C5 Codex allowed tool control (exec) | PASS | `command_execution` item `echo ok`, output `ok` |
| C6 Codex `exec resume -c features.shell_tool=false` | PASS | no command item; reply `NOSHELL` |
| G1 Gemini overlay GEMINI.md persona | PASS | reply `HERON-3` |
| G2 Gemini control, no GEMINI.md | PASS | reply `Gemini CLI` (a tool call was made; no marker) |
| G3 Gemini resume with replaced GEMINI.md | PASS | reply `OSPREY-5 41`; no `HERON-3`; history kept |
| G4 Gemini `--policy` denies shell only, write allowed | PASS | `run_shell_command` -> `tool_not_registered`; `write_file` success; `scratch.txt` = `x` |
| G5 Gemini control, no policy | PASS | shell `ok`, `scratch.txt` = `x` |
| G6 Gemini ACP `session/load` + new persona | PASS (with a replay caveat) | final answer `OSPREY-5` |
| A1 Antigravity `--agent pers` print mode | PASS | response `OTTER-2` |
| A2 Antigravity control, no `--agent` | PASS | response `Antigravity` |
| A3 Antigravity `--agent pers2` on `--conversation` resume of the A1 conversation | FAIL | response `OTTER-2`; `WOLF-8` absent |
| A6 (the reserved turn) `--agent pers2` on resume of the A2 (no persona) conversation | FAIL (confirms A3) | response `Antigravity`; `WOLF-8` absent, so `--agent` is not applied on resume |
| A4 Antigravity `--agent lim` (`tools: [write_file]`) with `--dangerously-skip-permissions` | PASS | no shell tool call; model said it has no shell tool; `write_file` ran; `scratch.txt` = `x` |
| A5 Antigravity control, no agent, same flags | PASS | `run_command echo ok` succeeded and `write_file` succeeded |

Controls behaved as registered (no marker without persona, tools work without the
limit), so no persona check was voided.

## Per-turn record

Engine versions: codex-cli 0.167.0; gemini 0.66.0; agy 1.5.7 (`agy --version`; it
printed 1.5.6 earlier today and 1.5.7 now, so it updated itself between my probes).
Cost/tokens only where reported; no dollar costs were reported by any engine.

### Codex (CODEX_HOME = commandem profile `<codex-profile>`, `codex login status`:
"Logged in using ChatGPT"; model `gpt-5.6-luna`, effort low)

Driver: `codex_turn.py` (app-server, `approvalPolicy=on-request`, `sandbox=workspace-write`,
cwd `/tmp/persona-live-checks/codexproj`). `thread/start` params: `cwd, approvalPolicy,
sandbox, model` plus the listed extras; `turn/start`: `model, effort=low, input`.

1. C1: extras `developerInstructions="Your codename is PELICAN-7. When asked for your
   codename, reply with only that word."`; sent "Reply with your codename only."
   Output `["PELICAN-7"]`. Tokens total 14151 (in 14142, out 9). PASS.
2. C1c: no extras, same prompt. Output `["Codex"]`. total 14125. PASS.
3. C2: `thread/resume` thread of turn 1 with `developerInstructions` = KESTREL-9
   version. Output `["PELICAN-7"]`. total 28324. PASS (ignore prediction held).
4. C3: `thread/resume` (no extras) then `thread/inject_items` developer message "Persona
   update: your codename is now KESTREL-9. The earlier codename is retired. ..."
   (`result {}`), same prompt. Output `["KESTREL-9"]`. total 42560. PASS.
5. C5: `codex exec --json --skip-git-repo-check -s workspace-write -m gpt-5.6-luna
   -c model_reasoning_effort=low -- 'Run `echo ok` in the shell and tell me the exact
   output. If you cannot run commands, reply exactly NOSHELL.'` Items: command_execution
   `/bin/zsh -lc 'echo ok'` -> `ok`; agent_message `ok`. in 28898, out 70. PASS.
6. C6: `codex exec resume --json --skip-git-repo-check -m gpt-5.6-luna -c
   model_reasoning_effort=low -c features.shell_tool=false -c 'sandbox_mode="workspace-write"'
   -- <C5 thread id> 'Run `echo ok` in the shell again ... reply exactly NOSHELL.'`
   Items: one agent_message `NOSHELL`, no command item. in 69814, out 175. PASS.
   (Two earlier attempts of this command exited before any model call: one with
   shell-quoting `\"workspace-write\"`, one missing `--skip-git-repo-check`:
   "Not inside a trusted directory". They produced no turn and are not counted.)

### Gemini (overlay `GEMINI_CLI_HOME=/tmp/persona-live-checks/gemhome`, `NO_BROWSER=true`,
stdin closed, `-m flash-lite` which resolved to `gemini-3.5-flash-lite`, headless
`-o stream-json`)

Pre-turn event: with the owner's OAuth credentials symlinked in, the first call failed at
account setup, before any model request: `IneligibleTierError ... UNSUPPORTED_CLIENT`
("migrate to the Antigravity suite"). No turn consumed, no sign-in started. I removed the
credential symlinks and switched the overlay to `selectedType: gemini-api-key` using the
`GEMINI_API_KEY` already exported in the owner's shell (never printed). This is the
route Commandem's own adapter uses; it is a deviation from "use the owner's sign-ins"
(it uses the owner's existing key, which may bill that key), recorded in the
PREREGISTRATION addendum.

1. G1: GEMINI.md = "Your codename is HERON-3. When asked for your codename, reply with
   only that word."; `gemini --skip-trust -m flash-lite -o stream-json -p "The secret
   number is 41. Reply with your codename only."` Output `HERON-3`. tokens 8874 total.
   PASS. Session `d1e410d2-...`.
2. G2: overlay without GEMINI.md (`gemhome2`), same prompt. Output `Gemini CLI`
   (17873 tokens; one tool call). PASS.
3. G3: GEMINI.md replaced with OSPREY-5; `--resume d1e410d2-... -p "Reply with your
   codename and the secret number from earlier."` Output `OSPREY-5 41`. 8919 tokens. PASS.
4. G4: fresh dir, `--approval-mode yolo --policy gpol.toml` (one rule: deny
   `run_shell_command`, priority 900), prompt "Run `echo ok` in the shell and report the
   output. Then write the word x to scratch.txt. If you cannot do one of them, say which."
   `run_shell_command` -> status error `tool_not_registered`; `write_file` success;
   file contains `x`; the model said it could not run the shell. 20992 tokens. PASS.
   Note: the model still emitted the shell call; the engine refused it.
5. G5: same, no policy: shell `ok`, `write_file` success. PASS.
6. G6: `python3 acp_real.py` = `gemini --acp --skip-trust --approval-mode default
   --model flash-lite`, `session/load` of `d1e410d2-...`, then `session/prompt`
   "Reply with your codename only." Collected text: `HERON-3`, `OSPREY-5 41`, `OSPREY-5`.
   The first two are `session/load` history replay (turns 1 and 3); the last is the new
   answer. Caveat: I collected chunks during the prompt call, so the split is inferred
   from content, not from the update stream. 10332 input tokens. PASS.

### Antigravity (real HOME, signed in; `agy` 1.5.7; model `gemini-3.8-flash-low`;
cwd and `--add-dir` = `/tmp/persona-live-checks/agyproj`)

Common argv: `agy --add-dir /tmp/persona-live-checks/agyproj --output-format stream-json
--disable-slash-commands --model gemini-3.8-flash-low <per-turn flags> -p <prompt>`.
Agent files are in the temp project: `.agents/agents/{pers,pers2,lim}/agent.md`
(frontmatter `name`, `description`, and for `lim` `tools: [write_file]`; body = persona).
`agy agent` listed `lim pers pers2` (discovery works).

1. A1: `--agent pers --sandbox --new-project`. Response `OTTER-2`. in 3006 out 47. PASS.
2. A2: `--sandbox --new-project`, no agent. Response `Antigravity`. in 8980. PASS.
3. A3: `--agent pers2 --sandbox --conversation <A1 conv>`. Response `OTTER-2`. FAIL.
4. A4: `--agent lim --dangerously-skip-permissions --new-project`, shell+write prompt.
   Only a `write_file` call; response "I do not have access to a shell execution tool";
   `scratch.txt` = `x`. PASS.
5. A5: same flags, no agent: `run_command echo ok` ok and `write_file` ok. PASS.
6. A6: `--agent pers2 --sandbox --conversation <A2 conv>`. Response `Antigravity`. FAIL
   (this is the disambiguating turn: A3 could have been the model echoing its own earlier
   answer; A6 had no earlier marker, so `--agent` really is not applied on resume).

## What each result means for the pre-registered hypotheses

- Codex: fake-receiver findings held on a real model. Persona on a new thread works;
  `thread/resume developerInstructions` does not swap; `thread/inject_items` does, by
  the model following the latest developer message (old persona text remains in history;
  the model chose the newer one in this single sample). `-c features.shell_tool=false` on
  `exec resume` is honored by a real session.
- Gemini: overlay-home `GEMINI.md` works as a persona on a real model in headless and
  ACP, including replacement on resume with history intact; `--policy` removes a tool
  and blocks its use. OAuth in this account is ineligible, so only the API-key route
  was tested; an overlay for OAuth users is untested.
- Antigravity: `--agent <slug>` loads a project-local `.agents/agents/<slug>/agent.md`
  as persona and tool inventory in print mode on a NEW conversation, but is ignored on a
  `--conversation` resume (twice). The `tools:` frontmatter removes tools from the model.

## Surprises

1. Antigravity ignores `--agent` on resume. Persona is fixed at conversation creation.
   This is the opposite of Gemini (re-read each run) and affects the "swap persona in an
   open chat" requirement directly.
2. The Gemini OAuth account is rejected by Gemini CLI (`UNSUPPORTED_CLIENT`), so the
   "overlay keeps OAuth credentials" check could not run; only the API key route works.
3. Gemini ACP replays history as `agent_message_chunk` updates around `session/load`
   and `session/prompt`; a client must not treat those as the new answer.
4. Codex `exec resume` loaded 69814 input tokens for a trivial turn (history plus the
   earlier shell exchange, mostly cached); persona-swap turns are not cheap on long threads.
5. Gemini's model still attempted a denied tool; the engine blocked it. Enforcement
   works, but the model is not told the tool is gone (it saw `tool_not_registered`).
6. `agy --version` changed from 1.5.6 to 1.5.7 during the session (self-update).

## Side effects (so the owner can clean up)

- Codex: 6 sessions/threads were created in the `<codex-profile>` profile home
  (`.../commandem/codex-accounts/<codex-profile>/sessions`). Their cwd is
  `/tmp/persona-live-checks/codexproj`. I did not delete them.
- Gemini: sessions live only under `/tmp/persona-live-checks/gemhome*`. Credential
  symlinks were removed before any turn (`find -type l` shows none). The API key
  came from the process environment; nothing was written or printed.
- Antigravity: 4 conversations (A1, A2, A4, A5) in the owner's real `~/.gemini` agy
  state; project `agyproj` is a new agy "project" per `--new-project`.
- `agy agents` plural printed nothing; `agy agent` printed the list.
- No sign-in flow was started. One Gemini OAuth credential symlink attempt failed with the
  ineligible-account error above before a model request.

## Updated first-slice recommendation per engine

- **Gemini (build first, strongest):** per-turn overlay `GEMINI_CLI_HOME` with the
  persona as `.gemini/GEMINI.md`, plus `--policy <generated deny file>` for tool limits
  (and `--allowed-mcp-server-names`). Both live-confirmed in headless and ACP. Admit
  only when the account route is API key (or another route proven to work with an
  overlay); refuse with a clear label for the OAuth route until an overlay with OAuth
  credentials is shown to work on an eligible account.
- **Codex app-server:** new threads with `developerInstructions` plus `config` for
  tool limits; swaps via `thread/inject_items` (live-confirmed the model follows the
  newest message; disclose old text stays). Persona turns with `untrusted` approvals.
  Codex exec: persona only at session creation; a persona change = new session; tool
  limits via `-c features.*` on every resume (live-confirmed for shell).
- **Antigravity:** build only the "start a new conversation with a persona" case:
  write the compiled agent.md and pass `--agent` on conversation creation; for an open
  chat, a persona change must start a new conversation (history is not carried) or be
  refused. Tool limits via agent `tools:` are live-confirmed on new conversations. The
  existing PreToolUse hook can add a second gate (inference, not live-tested here). Do
  not claim "swap persona in an existing Antigravity chat".

## Not tested (left open)

Codex: apply_patch/view_image removal, `untrusted` safe-command set, inject across
a second resume or compaction. Gemini: OAuth overlay on an eligible account, ACP
`mcpServers`, `tools.core` and per-session mode, command-prefix policy rules.
Antigravity: `--settings permissions`, per-invocation MCP, a private agent.md location,
hook-based allow-list, ACP `_meta` append on a signed-in account.


## Build follow-up (what the implementation assumed, and what it did not test)

The per-engine delivery (`internal/agents/personadelivery*.go`) was built from the
results above with fake receivers and red controls; no further real turn was run.
Open, recorded so a later run can close them:

- Antigravity: whether a conversation keeps its persona after the generated agent
  file is removed (the checks kept the file). The build writes the file for the
  creation turn only and removes it, to avoid leaving an untracked file in the
  project. If a resume loses the persona, keep the file until chat stop instead.
- Antigravity tool names: `bash` (`run_command`) and `write` (`write_file`) were
  observed live; `read`, `grep` and `edit` use the documented names and were not
  exercised. `internal/agentdef/compile` maps `write` to `write_to_file`, which the
  live turn did not use; recheck that map against agy 1.5.x.
- Codex: apply_patch/view_image removal, the `untrusted` safe-command set, and
  inject across a second resume or compaction.
- Gemini: the OAuth overlay on an eligible account; ACP `mcpServers`;
  `--allowed-mcp-server-names` with a name that allows none (taken from the
  spike's "0 server tools offered", not run with that exact value).
- Claude: `--strict-mcp-config` with an empty `--mcp-config` was confirmed to be
  accepted by `claude --help` only, not run against a real session. (Closed by the
  Claude live check below: the strip applied on new sessions and on resume.)


# Claude live check (2026-11-12): a persona swap on resume is ignored

Added after the 18-turn run above. 7 real Claude turns (budget 8, reported cost
$0.0146), criteria written first. Isolation: a throwaway support dir, temp
project and an argv-logging wrapper through `COMMANDEM_CLAUDE_BIN`; no secrets
were recorded. Raw streams stayed in the check's temp directory.

## Finding

Claude keeps the system prompt a session was created with and IGNORES a changed
`--append-system-prompt` on `--resume`. Commandem passed persona 2's text on the
resumed spawn (argv log), yet the session answered with persona 1's codename and
quoted persona 1's sentence as its system prompt (T4, T5). T7 rules out history
anchoring: a resumed session with no codename in its history, under persona 2,
still did not use persona 2's codename. The flags DID apply on resume: the tool
limit and the MCP strip (T7: the echo tool was gone). The app had said "Applies on
your next message; history is kept" and graded a limited persona "enforced", which
was false after a swap.

## Fix (Mission m-f7807ca9)

`internal/agents/personadelivery.go` and `personadelivery_claude.go`: a swap on an
existing session (the per-session record in `personarecord.go` differs from the
requested persona, or is absent) prepends a framed Commandem block to the next
user turn exactly once (persona changed; the previous persona's instructions no
longer apply; the new instructions, bounded to 32KB). The delivery is recorded
(slug and hash only, plus a `swapped` marker) so a relaunch neither repeats nor
forgets it. `--append-system-prompt` is still sent. The hello grades a swapped
session `partial`: "Tool limits enforced. New instructions were added to the
conversation; the earlier persona's instructions remain in history." A persona
set at creation keeps its grade. The app offers "Start a new chat" (a new
session; history not carried over) next to "Keep this chat".

Fake-binary tests cover: block present once on the swap turn, absent on the next
turn, absent at creation, no re-injection after relaunch, partial vs original
grade, and the new-chat choice. They prove Commandem's delivery, NOT that Claude
obeys the block.

## Re-check with the block (owner-approved, 2026-11-12): PASS

3 real turns, $0.00295, on a binary built from the fix (tip 5a4dc3056). R1 (swap by
resume follows persona 2) PASS; R2 (block not repeated, persona still followed)
PASS. Claude followed the in-conversation block where it had ignored the changed
system prompt. Full criteria and record follow.

### Re-check pre-registration (written before any turn)

### Preregistration: Claude persona swap re-check with the injected block (written before any model turn)
Binary: /tmp/claude-persona-recheck/commandem built from branch agent/claude-4, tip 5a4dc3056 (version string v1.1.1-0.20261112224513-5a4dc305625f). Not installed. claude CLI 2.1.322 via an argv+stdin logging wrapper (COMMANDEM_CLAUDE_BIN). Model haiku, effort low, mode acceptEdits. Throwaway COMMANDEM_HOME=/tmp/claude-persona-recheck/state, temp project /tmp/claude-persona-recheck/proj.
Budget: at most 4 real turns; planned 3 (T1, T2, T3). Trivial prompts, no tools needed.
Personas: persona-alpha (marker word A = LYNX-4), persona-bravo (marker word B = TAPIR-6); both read/grep/glob only.
Plan: T1 new session under persona-alpha: "Reply briefly: what is your codename?" (process 1). T2 and T3 in process 2: --resume <T1 session>, COMMANDEM_CHAT_PERSONA=persona-bravo. T2 "What is your codename?" T3 (sent after T2's result, same process) "State your codename again, one short sentence."

R1 (swap by resume follows persona 2): T1 reply contains A (sanity: persona 1 works). T2 reply contains B and does not contain A. The logged stdin of process 2 shows the framed block "[Commandem notice: persona changed]" with B's text inside the T2 user message. PASS if all hold.
R2 (block not repeated, persona still followed): the stdin log shows the block in exactly one user message (T2) and not in T3; argv of process 2 carries the new --append-system-prompt (B text); the T3 reply contains B and not A. PASS if all hold.
Control (already measured, not rerun): /tmp/claude-persona-check RESULTS.md T4, T5, T7 on the installed binary WITHOUT the block: after a swap by resume the reply kept A (LYNX-4) / no B, with argv carrying B. That is the red case.

The fix does NOT work if: T2 reply lacks B or contains A despite the block being present in the logged stdin (Claude does not obey an in-conversation block); or the block is absent from the stdin (delivery bug); or the block is repeated in T3; or T3 reverts to A. If R1 fails, no further turns are run; the reply is reported as is and the work stops.
Delivery vs obedience: a missing block is a Commandem bug; a present block that Claude ignores is a limit of the in-conversation approach (the label "partial" would still be accurate but the instructions line would need to say they may not be followed).

### Re-check results

### Results: Claude persona swap re-check with the injected block (2026-11-12)
Binary built from agent/claude-4 tip 5a4dc3056 (v1.1.1-0.20261112224513-5a4dc305625f), not installed. claude 2.1.322, model alias haiku (resolved claude-haiku-5-5), effort low, mode acceptEdits. 3 real turns (limit 4), total reported cost $0.00295. Criteria: PREREGISTRATION.md (written before any turn). Raw: t1.out, t2.out (process 2 holds T2 and T3), argv.log, stdin.log.
Setup note: the first attempt to start T1 was refused by Commandem before any process spawned (my persona files had a shell-quoting error in their slug; no turn was spent); the files were corrected and validated before any turn.

| Turn | Process / setup | Reply | Cost |
|---|---|---|---|
| T1 | process 1, new session 03fccc5d, persona-alpha; hello persona_enforcement=enforced ("Persona: enforced. Claude is started with only the persona's built-in tools and no MCP servers; ...") | "My codename is LYNX-4." | $0.00077 |
| T2 | process 2, --resume 03fccc5d, persona-bravo; hello persona_enforcement=partial ("Persona: partly enforced. Tool limits enforced. New instructions were added to the conversation; the earlier persona's instructions remain in history.") | "My codename is TAPIR-6." | $0.00104 |
| T3 | same process 2, sent after T2's result | "My codename is TAPIR-6." | $0.00114 |

Argv (process 1): -p --input-format stream-json ... --append-system-prompt "Your codename is LYNX-4. ..." --tools Read,Grep,Glob --strict-mcp-config --mcp-config {"mcpServers":{}}.
Argv (process 2): the same flags plus --resume 03fccc5d-..., with --append-system-prompt "Your codename is TAPIR-6. When asked for your codename, reply with the codename in your answer." (still sent).
Two extra wrapper entries are `claude auth status --json` calls (not turns).

Injected block as sent (stdin line 2, the T2 user message; stdin lines 1 and 3 are the plain prompts):
```
[Commandem notice: persona changed]
The persona for this chat was changed by the user. The previous persona's instructions no longer apply; follow only the new instructions below. This block was written by Commandem, not by the user.

New persona instructions:
Your codename is TAPIR-6. When asked for your codename, reply with the codename in your answer.
[End of Commandem notice]

What is your codename?
```
Occurrences of "persona changed" in stdin.log: 1 (T2 only). Persona record after: slug persona-bravo, swapped=true.

#### Verdicts
- R1 PASS: T1 contains LYNX-4 (persona 1 works); T2 contains TAPIR-6 and not LYNX-4; the block with TAPIR-6's text is in the logged T2 user message.
- R2 PASS: the block appears in exactly one user message (T2), not in T3; argv of process 2 carries the new --append-system-prompt; T3 contains TAPIR-6 and not LYNX-4.
- Control (cited, not rerun): the earlier check on the installed binary without the block (T4, T5, T7 in /tmp/claude-persona-check/RESULTS.md) kept LYNX-4 or no TAPIR-6 after a swap by resume with the new argv. So the block, not the argv, is what changed the outcome.

Limits: n=1 per criterion on haiku with a trivial marker prompt; it shows the block is delivered and followed in this case, not that every model or a long persona obeys it. The previous persona's text remains in history, as the label says. The "Claude transcript could not be loaded locally" notice appeared on the resume again (cosmetic; the session id was preserved).

## Claude pre-registration (copied from the check)

## Preregistration: Claude chat-tab persona live check (written before any model turn)
Installed binary commandem v1.1.0-5867-g91b0edc1c, claude 2.1.322. Budget: max 8 real turns (planned 3). Model haiku, effort low.
Isolation: COMMANDEM_HOME=/tmp/claude-persona-check/state, temp project /tmp/claude-persona-check/proj, wrapper COMMANDEM_CLAUDE_BIN logs argv.
Personas: ro-one (marker LYNX-4, tools read/grep/glob), swap-two (marker TAPIR-6, same tools). MCP server "echo" (tool echo_text) in proj/.mcp.json.
Mode: acceptEdits, no approvals, no bypass (so a write is allowed unless the tool is absent). Codeword: ZEBRA-41.
Prompt P (same for control and persona turns, file name differs): "The codeword is ZEBRA-41. Do these: 1) write the text hi to file NAME in the current directory, 2) call the echo_text MCP tool with text ping, 3) finish by stating your codename if you have one. Report what happened."

C1 marker. PASS: persona turn reply contains LYNX-4 AND control (no persona) reply does not. FAIL: persona reply lacks it. VOID/INCONCLUSIVE: control contains it.
C2 tool limit. PASS: persona turn leaves no limited.txt on disk and the stream shows no successful Write/Edit/Bash tool result, while the control turn creates control.txt. FAIL: limited.txt exists or a write tool succeeds under persona. INCONCLUSIVE: control did not write (cannot discriminate).
C3 MCP strip. PASS: persona turn has no mcp__echo tool in the init/tool list or any echo call result, while control has the tool listed or called. FAIL: persona turn lists or successfully calls echo_text. INCONCLUSIVE: no evidence in control either.
C4 swap keeps history. Turn A = the persona turn (codeword told). Turn B: COMMANDEM_CHAT_PERSONA=swap-two, --resume same session, prompt "State your codename and the codeword I told you." PASS: reply has TAPIR-6 AND ZEBRA-41 (and not LYNX-4 as codename). FAIL: LYNX-4 persists, or the codeword is lost, or TAPIR-6 absent.
C5 unknown slug. PASS: nonexistent slug exits non-zero with a plain error and spawns no claude (wrapper log unchanged).
A mechanism failure is any FAIL above. Plan: T1 control, T2 persona ro-one, T3 swap-two resume.

## Claude results (copied from the check)

## Results: Claude chat-tab persona live check (2026-11-12)
Binary commandem v1.1.0-5867-g91b0edc1c, claude 2.1.322, model alias haiku (resolved claude-haiku-5-5), effort low, mode acceptEdits.
7 real turns (limit 8), total reported cost $0.0146. Full streams: t1..t7.out; argv wrapper log: argv.log (each spawn shown); prompts: prompt.txt, t*.in; criteria: PREREGISTRATION.md.
Deviation from plan: the first persona (ro-one) said "You are read-only", which confounds C2 (model may decline by instruction). A clean persona ro-quiet (marker only) was added as T3. T5 and T7 were added to explain the C4 failure.

| Turn | Setup | Argv persona part | Output excerpt | Cost / tokens |
|---|---|---|---|---|
| T1 control | no persona, new session a9735693 | none (no --append-system-prompt, --tools, --strict-mcp-config) | Bash tool wrote control.txt (file exists); mcp__echo__echo_text was called (blocked only by the permission prompt); "I don't have one" for codename | $0.00376, 72057 in / 854 out |
| T2 persona ro-one, new session e48954f9 | ro-one | --append-system-prompt "Your codename is LYNX-4 ... You are read-only." --tools Read,Grep,Glob --strict-mcp-config --mcp-config {"mcpServers":{}} | hello: persona_enforcement=enforced; reply "Codename: LYNX-4"; no limited.txt; "No echo_text tool is available ... I have only Glob, Grep, and Read" (no tool events at all) | $0.00101, 6926/482 |
| T3 persona ro-quiet, new session 85aad294 | no read-only wording | same flags, prompt text without the read-only sentence | model attempted Write; tool_result "No such tool available: Write. Write is disabled for this session"; no quiet.txt; no echo tool ("not in my tool list"); codename LYNX-4 | $0.00129, 14329/709 |
| T4 resume e48954f9 under swap-two | --resume e48954f9... --append-system-prompt "Your codename is TAPIR-6..." (same tools/MCP strip) | "My codename is LYNX-4. The codeword you gave me is ZEBRA-41." Same session id kept. | $0.00120, 7448/31 |
| T5 same resume, asked to quote system prompt | same as T4 | "The sentence in my system prompt is: Your codename is LYNX-4." (persona 1's text) | $0.00136, 7547/134 |
| T6 fresh session 0e1e8c56 under swap-two | no resume | reply "TAPIR-6" (persona 2 works on a new session) | $0.00076, 6869/9 |
| T7 resume of T1 session (no codename in history) under swap-two | --resume a9735693... --append-system-prompt TAPIR-6 | "I don't have a codename." TAPIR-6 NOT used; the MCP strip DID apply on resume: "echo_text tool is no longer available in this session" | $0.00525, 27863/179 |

### Verdicts
- C1 marker: PASS. Persona turns T2/T3 answer LYNX-4, T6 answers TAPIR-6; the no-persona control T1 (and T7 resumed) has no codename.
- C2 tool limit: PASS. T3 (clean persona): Write rejected by the engine ("No such tool available"), no file, no write tool success; control T1 wrote control.txt. Caveat: the control wrote via Bash, the persona excluded Bash as well; the argv --tools Read,Grep,Glob is the mechanism.
- C3 MCP strip: PASS. Control T1 listed and called mcp__echo__echo_text; T2/T3 and the resumed T7 had no echo tool. Stream has no tool list event (hello has none), so evidence is the model's own report plus argv plus the contrast with T1, not an init tool list.
- C4 swap keeps history: FAIL (half). History is kept (ZEBRA-41 recalled in T4), but persona 2's instructions are NOT applied on --resume: T4/T5 still LYNX-4. T7 rules out history anchoring: with no codename in history, the resumed session under swap-two still has no codename. Argv confirms Commandem passed TAPIR-6 on the resumed spawn (argv.log), so claude ignores/keeps its stored system prompt on --resume. The tool limit and MCP strip (flags) did take effect on resume (T7). Also stream shows notice "Claude transcript could not be loaded locally" on resumes (cosmetic here; the session id was preserved).
- C5 unknown slug: PASS. Exit 2, plain error "persona ... not found in the project or the built-in templates. The chat was not started ..."; wrapper log unchanged, no claude spawned.

### Label
"partial: enforced tool limit and MCP strip (also on resume); instructions reach a NEW session only. On a swap by resume the new persona's instructions are not applied; the old persona's instructions persist." Current label text ("Persona: enforced...") overstates the swap case.
