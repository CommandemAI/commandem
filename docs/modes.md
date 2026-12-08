# Modes: what runs on its own, what asks, what is refused

Every chat tab runs in one mode. The mode decides which of the agent's actions
run on their own, which ones show you an approval card first, and which ones
are refused. The picker offers Plan, Ask, Auto and Custom auto. Ask has one
option, Allow edits without asking. On a Custom auto tab, the YOLO toggle can
lift most of the remaining stops for a set time.

Custom auto is the default.

## The modes side by side

| | Runs on its own | Asks you first | Always refused |
|---|---|---|---|
| **Plan** | Reading and searching the project. | Nothing. Plan never changes anything, so there is nothing to approve. | Every edit, command that changes something, and outward action. |
| **Ask** | Reading and searching the project. | Every edit and every command. | Your Deny rules and the guardrail floor. |
| **Ask + Allow edits without asking** | Reading, searching and editing files in the project. | Every command. | Your Deny rules and the guardrail floor. |
| **Auto** | Whatever the agent's own judge decides is safe. | Whatever that judge sends back to you. | Your Deny rules and the guardrail floor. |
| **Custom auto** (default) | Ordinary work: reading, editing, building, testing, git. Outward tools you lifted run and are logged. | Your Ask rules and the approval list (erasing your home folder or a disk, changing Commandem's own permission files or its approval gate). | Your Deny rules, publishing and going public, and floor entries you have not lifted (or a card when you are watching). |
| **Custom auto + YOLO** | Almost everything, including floor entries such as other agent tools, history rewrites, remote shells, cloud tools, and changes to git hooks and agent settings. Every call is logged. | The approval list only. | Your Deny rules, and publishing and going public unless you also turn on "Include publishing and going public". |

The difference between Auto and Custom auto is who decides. In Auto the agent's
own model judges each action. In Custom auto your written rules decide, and
the same rules apply to every agent. Auto is not offered on any agent yet;
the table at the end says why.

The guardrail floor and the publishing check read commands by name. They are
a tripwire, not a wall: a script or a program can do the same thing under
another name. The real boundary is the agent's sandbox.

## What Custom auto can do

Custom auto runs ordinary work without cards and stops only where a rule says
so. The rules live in two places: your global `policy.toml` (in the Commandem
support folder) and each project's `commandem.toml` under `[policy]`. List the
merged result with `commandem policy ls`, and check a command before an agent
runs it with `commandem policy test "<command>"`.

### Allow, ask and deny rules

Each rule names a command, a path or a tool.

- **Command rules** match the start of a command, word by word. `git push`
  matches `git push origin main`.
- **The most specific rule wins.** Deny `git push` and Allow
  `git push origin main` together let only that one push through.
- **Ties stop.** When two rules are equally specific, Deny beats Ask, and Ask
  beats Allow.
- **Tools** are named the way the agent names them, for example `WebFetch`.
- **Paths** are judged on the resolved target. A file edit that resolves
  inside `.git/hooks` counts as a hook edit, whatever path the agent typed.

A saved approval card (Always allow) is a grant for that exact command or file,
not a rule. List grants with `commandem policy grants` and remove one with
`commandem policy grants --revoke <id>`.

### Prefix lifts

The guardrail floor is a list of outward or risky commands (for example
`git push`, `gh`, `curl`, `ssh`, cloud CLIs, other agent CLIs) plus two named
entries judged on targets: `critical-rm` (recursive deletes outside the
workspace) and `protected-paths` (git hooks and config, agent settings, shell
startup files). In Custom auto an unlifted floor entry is refused, or shows a
card when you are watching.

You lift a floor entry by naming it in `unsafe_allow` in your global
`policy.toml`. A lift matches exactly: lifting `ssh` does not lift `scp`, and
lifting `critical-rm` does not lift `approval:wipe`. A project's
`commandem.toml` cannot lift anything. Commandem lists such an attempt as a
refused lift.

### What still stops

Some entries hold in every mode:

- **Your Deny rules** refuse in every mode, YOLO included.
- **Your Ask rules** show a card in Custom auto. YOLO allows past them and logs
  that it did.
- **The approval list** always shows a card: erasing your home folder, a disk
  or Commandem's own data; changing Commandem's permission files; changing the
  file that runs the approval gate for this chat. No mode, YOLO, saved grant or
  other lift skips it. Only naming the exact entry in `unsafe_allow` does.
- **Publishing and going public** (publishing a package, changing a
  repository's visibility, deploying to a public site) are refused in Custom
  auto and in YOLO, unless YOLO's publishing option is on.

### Project pins

When a run starts, Commandem pins the project's policy for that run. If the
agent rewrites its own `commandem.toml`, it can add stricter rules, but it
cannot delete a Deny or Ask rule for the rest of the run.

### Disclosure at spawn

Nothing is lifted silently. When a Custom auto chat starts, the transcript
shows which outward tools will run and be logged, which stops still hold, and
the sandbox. A lifted approval entry is named as well. A YOLO grant prints a
start notice, an end notice and a receipt counting the calls it allowed past
the guardrail list.

### Worked examples

Assume this global `policy.toml`:

```toml
deny = ["git push --force"]
ask = ["make release"]
allow = ["git push origin main"]
unsafe_allow = ["git push", "gh"]
```

| The agent runs | Custom auto | Custom auto + YOLO |
|---|---|---|
| `go test ./...` | Runs. | Runs. |
| `git push origin main` | Runs and is logged (`git push` is lifted). | Runs. |
| `git push --force` | Refused by your Deny rule. | Refused by your Deny rule. |
| `make release` | Card (your Ask rule). | Runs, logged as allowed past an Ask rule. |
| `curl https://example.com` | Refused, or a card when you are watching (`curl` is on the floor and not lifted). | Runs and is logged. |
| `npm publish` | Refused (publishing). | Refused unless the publishing option is on. |
| `rm -rf ~` | Card (approval list). | Card (approval list). |
| Edit `.git/hooks/pre-commit` | Refused, or a card (`protected-paths`). | Runs and is logged. |

## YOLO

YOLO is a toggle on a Custom auto tab, not a separate mode. You turn it on for
this tab or for every tab, and it ends in 1 hour, in 4 hours, when you leave,
or when you turn it off. It ends when Commandem restarts, and the tab goes back
to Custom auto. An unattended run, an agent run or a plugin can never turn it
on.

## Each agent's native setting

Each mode starts the agent's own permission setting. Commandem adds its
approval gate and sandbox around it. Some agents do not offer every mode; the
table says why.

<!-- BEGIN GENERATED agent table: edit contract/agent_modes.json, not this table -->
| Agent | Plan | Ask | Ask + Allow edits without asking | Auto | Custom auto |
|---|---|---|---|---|---|
| Claude | `--permission-mode plan`. | `--permission-mode default`, with the Commandem approval hook deciding each tool call. | `--permission-mode acceptEdits`; shell commands still go to the Commandem hook. | No (not offered yet: verification pending) | **Default.** `--permission-mode bypassPermissions` behind the Commandem hook and a `--disallowedTools` wall built from your Deny rules and the floor. |
| Codex | `read-only` sandbox. | `workspace-write` sandbox with approval policy `on-request`; Commandem answers each request. | No (not offered: the native setting still asks for edits) | No (not offered yet: verification pending) | **Default.** `danger-full-access` sandbox with approval policy `untrusted`, so commands still reach Commandem, which allows them without a card unless a rule says otherwise. |
| Gemini | No (not offered: the agent does not reliably stay read-only) | `--approval-mode default` over ACP; Commandem answers each request. | `--approval-mode auto_edit` over ACP; shell and outward requests come to Commandem. | No (not offered: the agent has no judge of its own) | **Default.** Shown as "YOLO". Gemini's own bypass, `--yolo`, with your shell Deny rules and the floor passed as a native wall, and a shell Ask rule refused. |
| Antigravity | `--sandbox`; Antigravity's own plan mode is inert headless, so the Commandem gate refuses every change. | `--sandbox` (macOS sandbox). | `--sandbox --mode accept-edits`. | No (not offered yet: verification pending) | **Default.** Shown as "Custom auto (Preview)". `--dangerously-skip-permissions`, kept inside a Commandem macOS sandbox profile, with the Commandem gate and the floor still on. |
| Grok | No (not offered: the agent does not reliably stay read-only) | Grok's mode flag left unset, `--sandbox workspace`; Commandem answers each ACP request. | No (not offered: the agent has no edits-only setting) | No (not offered yet: verification pending) | **Default.** Grok's mode flag left unset, `--sandbox workspace`; Commandem allows ordinary ACP requests without a card, and your rules and the floor still apply. |
<!-- END GENERATED agent table -->

Gemini's picker shows its Custom auto choice under the label that Gemini's
own command line uses for its bypass setting. Whether that label changes is
an open owner decision. Either way the choice behaves as Custom auto: your
shell Deny rules and the floor are passed to Gemini as a native wall, and a shell Ask rule is refused.

## Legacy modes

Modes that have been removed from the picker, such as Don't ask, are Legacy.
The picker no longer offers them. A tab whose saved setting names one opens in
your default mode for that agent. A chat still set to one shows Legacy in the picker,
with no current mode ticked. Pick a current mode to change it.

## Antigravity's Custom auto (Preview)

On Antigravity, Custom auto is a Preview. Antigravity's only headless setting
that answers every native confirmation is its own permission bypass, so
Commandem runs that setting inside its own macOS sandbox profile (the project
or workbench, a few Commandem coordination folders, Antigravity's own state,
and temp) with the Commandem approval gate and the guardrail floor still on.
The sandbox fails closed. It is a Preview because the gate's coverage of every
Antigravity tool is still being verified.

The per-mode test results for every agent are in
[provider-mode-contract.md](provider-mode-contract.md).
