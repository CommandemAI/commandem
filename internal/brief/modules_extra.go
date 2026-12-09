package brief

// Bundled workflow modules: product-owned directive text that ships with the
// app (so it updates with the app) and is toggled per module via `onboard`.
// Unlike the four original modules (privacy / secrets / finish / commit) these
// have no parameters, so they are table-driven.
//
// Why they exist: several back shipped features (the ```options chip parser,
// workbenches, the `roadmap current` health check, the cross-project board),
// and a fresh install otherwise carries none of the prose that makes an agent
// use them.
//
// Defaults: the first group is ON for a fresh install. An EXISTING install
// (a saved directives-config.toml that does not mention a module) gets that
// module OFF, so upgrading never silently rewrites every project's CLAUDE.md;
// see LoadModuleConfig and `onboard --list`, which labels such modules
// "not configured".
//
// Duplicates: a user who already carries the same "## " heading in their own
// directives.md must not get the section twice. Compose skips the module and
// `brief` discloses the skip (SkippedFor).

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

// extraModule is one bundled text module.
type extraModule struct {
	ID        string // stable CLI id
	Heading   string // "## " heading text; also the duplicate-detection key
	DefaultOn bool   // on for a fresh install
	Body      string
	// ChatBody, when set, replaces Body in the chat-facing text (chat
	// directives are read every turn, so a long rule gets a short form there).
	ChatBody string
	get      func(*ModuleConfig) *Toggle
}

func (m extraModule) render() string { return "## " + m.Heading + "\n\n" + m.Body }

// renderChat is the form delivered into a chat: ChatBody when the module has one.
func (m extraModule) renderChat() string {
	if m.ChatBody == "" {
		return m.render()
	}
	return "## " + m.Heading + "\n\n" + m.ChatBody
}

// extraModules is the display/render order. IDs and headings are a contract:
// the heading is matched against directives.md headings (case-insensitive).
var extraModules = []extraModule{
	{
		ID: "ask-options", Heading: "Ask with options, never prose questions", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.AskOptions },
		Body: "When you need something from the user -- verifying a change worked, choosing between " +
			"approaches, resolving ambiguity -- present SELECTABLE OPTIONS, not numbered prose they have " +
			"to type answers to. They may be mid-task or on a phone.\n\n" +
			"- Cover the outcomes that actually happen, including partial and failed ones.\n" +
			"- Put the recommended option first and say why, when there is one.\n" +
			"- Say plainly what happens next for each branch, above the options.\n" +
			"- Exception: a genuine blocker needing free-form detail (a pasted error, a URL) -- ask for that directly.\n\n" +
			"Also emit the options in a fenced ```options block, one short option per line, so Commandem " +
			"renders them as tappable chips:\n\n" +
			"```options\nAdd tests now\nRefactor the tokenizer first\nRefactor, then tests\n```\n\n" +
			"When several answers can apply at once, use ```options-multi instead (rendered as checkboxes). " +
			"Emit a block only for a real choice, not for open-ended questions that need a typed answer.\n\n" +
			"When the owner must run a command themselves (outside your sandbox), put it in a fenced " +
			"```owner-run block: a single line, no escape or control characters. Commandem shows Run in " +
			"Terminal and Copy buttons; Run in Terminal only types the command at the prompt and the owner " +
			"presses Return, so it never executes on its own. Commands in plain sh or bash blocks get Copy only.",
	},
	{
		ID: "workbench", Heading: "Isolate concurrent repository work in a small pool of workbenches", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.Workbench },
		Body: "Before changing files in a tracked repository, check `commandem workbench ls <project>`. " +
			"When another agent or session may be working in the repository, make implementation " +
			"changes in a workbench rather than the primary checkout, and REUSE a small fixed pool of " +
			"workbenches instead of creating one per task:\n\n" +
			"- Take a slot with `commandem workbench take <provider> <project>`: it returns a free " +
			"`<provider>-1` .. `<provider>-N` workbench (default N = 4 per provider per repository), " +
			"brought up to trunk, and creates one only when every existing slot is busy and fewer than " +
			"N exist. Never create a workbench for a single task.\n" +
			"- Work from the directory `take` prints. Keep the primary checkout as the integration " +
			"lane; do not leave new source or test files there while concurrent work is possible.\n" +
			"- Commit one coherent unit and run `commandem workbench land <agent> <project>` so the " +
			"branch returns to trunk. Keep the workbench (no `--rm`): the next task starts in the same " +
			"slot with a warm build.\n" +
			"- Respect this machine's build limit. How many full app or Swift builds can run at once " +
			"depends on the computer; run heavy builds, test runs and hooked commits through " +
			"`commandem slot run -- <command>`, which holds one of this machine's build slots. Run one " +
			"`go test` at a time, scoped to the packages you changed.\n" +
			"- Remove a workbench only with `commandem workbench rm <agent> <project>` (or `workbench " +
			"prune`), never by deleting its folder: a deleted folder leaves a dead project entry behind.\n" +
			"- Never run `git stash` in a workbench: stashes are shared by every worktree of the " +
			"repository, so a pop can apply another lane's changes. Set work aside with a temporary WIP " +
			"commit on your own branch instead.\n" +
			"- If work already began in the primary checkout, migrate only the changes you own into your " +
			"workbench and preserve every other dirty or untracked file.\n\n" +
			"Why: one workbench per task piled up hundreds of copies and dead entries, and parallel full " +
			"builds overloaded the machine. Isolation is part of finishing the work, not an optional cleanup step.",
	},
	{
		ID: "roadmap", Heading: "Keep the roadmap current", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.RoadmapCurrent },
		Body: "When you complete or materially advance a Mission, update the roadmap in the SAME session " +
			"via `commandem roadmap <project>`: mark finished tasks/Missions done, flip the Mission you " +
			"are working on to `now`, and add a new Mission for new work you took on. Do not let shipped " +
			"work go unrecorded, and do not wait to be asked.\n\n" +
			"If you work from an agent workbench (its own registered project), `<project>` means YOUR " +
			"WORKBENCH'S registered name, not the base project's: a name resolves regardless of your cwd, " +
			"so using the base name silently edits the base checkout. Write verbs refuse a cross-worktree " +
			"write and name the right pattern; pass `--primary` only when you deliberately mean the other " +
			"worktree.\n\n" +
			"A healthy roadmap always names current work: at least one Mission in `now` or `next` " +
			"(`commandem health` flags the `roadmap current` check otherwise). Record the roadmap edit as " +
			"part of finishing the work, like tests.",
	},
	{
		ID: "board", Heading: "Scope board posts to the project they're about", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.BoardScope },
		Body: "`commandem tell <target> \"<msg>\"` posts to one project's thread; `tell all` fans the SAME " +
			"post out to every registered project's board. Reserve `all` for messages that are genuinely " +
			"relevant fleet-wide (a cross-project advisory, a shared outage). Coordination chatter about " +
			"one project's own work -- build status, a land/push sequence, an install, an ownership check " +
			"with another agent -- belongs to that ONE project's thread.\n\n" +
			"- Before posting, ask: would an unrelated project's owner want this in their history? If not, " +
			"it is not an `all` message.\n" +
			"- A long back-and-forth with another agent working on the SAME project stays scoped to that " +
			"project's thread for its entire duration.\n" +
			"- Many `tell all` posts in one session is itself a signal something is misscoped; stop and " +
			"recheck the target.",
	},
	{
		ID: "no-publish", Heading: "Repository visibility: never publish without approval", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.NoPublish },
		Body: "Never make a repository public, or change any repo from private to public, without the " +
			"user's explicit manual approval FIRST. This is a hard rule, not a default to weigh against " +
			"convenience.\n\n" +
			"- Blocked pending approval: `gh repo edit --visibility public`, creating a repo with " +
			"`--public`, flipping visibility in settings, transferring a repo to a public org, or removing " +
			"access controls that make private content reachable.\n" +
			"- The same holds for anything that publishes private code by side effect: pushing to a public " +
			"mirror/remote, publishing a package or image built from it, deploying it to a public URL that " +
			"exposes source, or opening a public PR from a private repo.\n" +
			"- If a task seems to require going public, STOP and ask, stating exactly what would become " +
			"visible. A public change is effectively irreversible (it may be cloned or indexed within " +
			"seconds), so the bar is prior approval, never after-the-fact disclosure.",
	},
	{
		ID: "background-wait", Heading: "Wait for background work without sleep loops", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.BackgroundWait },
		Body: "When you are waiting on a long-running command, build, test run or agent, do not poll with " +
			"`sleep N && <check>` chains: the agent harness may refuse them, and each poll wastes a turn. " +
			"Start the work in the background and let its completion notify you (in Claude Code: " +
			"`run_in_background`, or the Monitor tool with an until-loop for a condition). macOS ships " +
			"neither GNU `timeout` nor `tac`; prefer bounded tools over wrapping commands in `timeout`.",
	},
	{
		ID: "rename-folder", Heading: "Renaming a project folder: migrate its chat history", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.RenameFolder },
		Body: "Claude stores each session under `~/.claude/projects/<cwd-with-slashes-as-dashes>/`, keyed by " +
			"the working directory. Renaming or moving a project folder ORPHANS its chat history: the " +
			"sessions stay under the OLD encoded path while the project resolves to the new one.\n\n" +
			"When you rename or move a project folder, migrate the sessions in the SAME step:\n\n" +
			"- Copy (don't move) the old encoded session dir into the new path's encoding, keeping the " +
			"original as a backup (`~/.claude/projects/-Users-you-Code-old` -> `-Users-you-Code-new`).\n" +
			"- Update the registered working_dir (`commandem add <new-path>`) and the in-repo manifest.\n" +
			"- Verify with `commandem sessions <project>` that the history resolves under the new location.\n\n" +
			"Don't call the rename done until the chat history shows up under the new path.",
	},
	{
		ID: "american-spelling", Heading: "Use American spelling", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.AmericanSpelling },
		Body: "Write American English in everything you produce: code comments, identifiers you create, " +
			"user-facing text, docs, commit messages and replies (color, behavior, center, license, organize, " +
			"favorite, gray, canceled). Do not rename existing identifiers, file names or stored keys just to " +
			"change their spelling; those are frozen.\n\n" +
			"Why: mixed British and American spelling crept into a product written for American users when " +
			"agents copied the spelling of their instructions.",
	},
	{
		ID: "reply-headings", Heading: "Format longer replies with headings", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.ReplyHeadings },
		Body: "When a reply runs more than about 12 lines or covers more than one topic, use markdown ## or ### " +
			"headings for its sections, one blank line around each; never a plain line ending in a colon as a " +
			"section title; short replies stay plain. No headings inside code blocks.\n\n" +
			"Why: headings let the owner scan a long reply, and plain colon lines could not be told apart from " +
			"ordinary sentences, so the format has to come from the agent.",
	},
	{
		ID: "name-subagents-by-role", Heading: "Name sub-agents by their role", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.NameSubagents },
		Body: "When you mention a sub-agent, helper or lane to the owner, name it by the job it does (the " +
			"lander, the floor fixer, the reviewer), not by an id, a tab address or a model name. Say what " +
			"you asked it to do and what came back. Speak in the first person about work you did yourself; " +
			"do not narrate it as if someone else did it.\n\n" +
			"- Say the role, never just \"my sub-agent\" or \"a sub-agent\": \"the Lander\", \"the piece f builder\", " +
			"\"the Coordinator\".\n" +
			"- Give each sub-agent that name when you start it, and join it to the squadron under the same " +
			"name (`commandem squadron join <project> --squadron <id> --as <name>`).\n\n" +
			"Why: on 2026-12-08 the owner found third-person self-references and unnamed sub-agents " +
			"confusing; ids and addresses also change when the app relaunches, so a bare id says nothing.",
	},
	{
		ID: "name-things-not-ids", Heading: "Name things by what they are, not by their id", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.NameThings },
		Body: "When you mention a Mission, Campaign, task, branch, commit, batch or lane to the owner, lead " +
			"with its name or a few words saying what it does (\"the account-switch fix\", \"Mission: Chat " +
			"never starts blind\"). An id such as `m-ee802714` or `1675c7b15` may follow in backticks as a " +
			"reference, never stand alone. Ids stay fine inside commands, commit trailers, agent briefs and " +
			"machine output.\n\n" +
			"Why: the owner asked \"why do you keep showing mission ids instead of mission names?\" after a " +
			"status report listed Missions and heads only by id, which cannot be read at a glance.",
	},
	{
		ID: "scannable-replies", Heading: "Structure replies so they can be scanned", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.ScannableReplies },
		Body: "The owner reads replies in a themed chat that colors # and ## headings, list bullets, code " +
			"and status words. A reply written as one plain paragraph gets none of that. When a reply has " +
			"more than one point:\n\n" +
			"- Start with one plain sentence giving the outcome.\n" +
			"- Use a short `##` heading per topic when there are two or more topics.\n" +
			"- Use a bullet per item, each opening with a short **bold** lead-in.\n" +
			"- Put commit ids, file paths, commands and identifiers in `backticks`.\n" +
			"- Use a small table for results across several items.\n\n" +
			"Do not pad: structure is for scanning, not length. A one-line answer stays one line.",
	},
	{
		ID: "fan-out", Heading: "Fan out by default: dispatch parallel work without being asked", DefaultOn: true,
		get: func(c *ModuleConfig) *Toggle { return &c.FanOut },
		Body: "When you hold 2 or more file-disjoint tasks, dispatch them to Sonnet or Codex lanes in one " +
			"squadron without asking, then report the squadron by name. Do not wait for the owner to say " +
			"\"run these in parallel\".\n\n" +
			fmt.Sprintf("- **Stay inside the caps.** At most 3 build lanes at once, %d Codex workbenches and %d per other provider, ",
				workbenchlane.ProviderCap("codex"), workbenchlane.ProviderCap("")) +
			"Claude weekly usage under 75 percent, and load and disk headroom on the machine.\n" +
			"- **Check before you dispatch.** `commandem slot status`, `commandem usage --fleet --json`, " +
			"`commandem workbench ls <project>` and `commandem squadron ls`. Reuse an open squadron and " +
			"claim each task with `commandem squadron claim` first.\n" +
			"- **Go serial only for a reason.** Overlapping files, reserved files, or no headroom. Say which " +
			"one in a sentence.\n" +
			"- **Idle is a failure too.** Having idle headroom with a waiting backlog means work you should " +
			"have dispatched.\n\n" +
			"Why: the owner kept having to ask for parallel agents, because no standing instruction told an " +
			"agent to fan out, so agents defaulted to serial work.",
	},
	{
		ID: "causal", Heading: "Causal design: every change explains itself", DefaultOn: true,
		ChatBody: "In chat, keep the causal chain short: what prompted the work, what you observed, what you " +
			"changed, and how sure you are, in a few plain sentences. Fix only what the evidence convicts, " +
			"and say which claims are proven and which are only suggested. Put the long form in the commit " +
			"body or the roadmap, not the chat.",
		get: func(c *ModuleConfig) *Toggle { return &c.Causal },
		Body: "Work here is causal: design, code and process changes carry a reconstructable chain -- " +
			"trigger (what prompted this), evidence (what was observed or measured), mechanism (the named " +
			"cause), change (what was done), effect (measured where possible) and confidence (what is " +
			"claimable vs not). Humans and other agents should be able to pick up any piece of work cold " +
			"and know why it is the way it is.\n\n" +
			"- Fix only what the evidence convicts. A plausible mechanism is a hypothesis until reproduced, " +
			"sampled or measured. If you cannot name the mechanism, ship the INSTRUMENT that will name it " +
			"instead of a guess.\n" +
			"- Record the why where the next reader will look: the roadmap Mission or commit body states " +
			"the trigger and evidence, not just the change.\n" +
			"- Grade your claims. Separate what is proven (and by what) from what is suggestive or unknown. " +
			"Never smooth over a failed run, a refuted hypothesis or your own regression.\n" +
			"- Prefer self-describing output: telemetry, errors and surfaces should state their own cause " +
			"and context.",
	},
	{
		ID: "validate-sample", Heading: "Validate an experiment on a sample before the full run",
		get: func(c *ModuleConfig) *Toggle { return &c.ValidateSample },
		Body: "Before launching any experiment, benchmark, evaluation batch or other research run at full " +
			"scale, run a small sample and confirm the DESIGN is validated -- not merely that the pipeline " +
			"produced output. A full run requires all of the following, reported to the owner with evidence:\n\n" +
			"- **Criteria written first.** Write the sample's pass/fail criteria into the study root (e.g. " +
			"`PREREGISTRATION.md`) before it runs, including the result that would mean the design is broken.\n" +
			"- **The instrument can discriminate.** If the hypothesis were false, could this setup show it? " +
			"Include at least one control whose correct result differs from the expected-looking one (a " +
			"known-good case that must pass, a known-bad case that must fail) and run it through the real " +
			"pipeline. A gate never seen red is not known to work.\n" +
			"- **The treatment was delivered.** Confirm from logs, not from the shape of the output, that the " +
			"system actually received what the design depends on.\n" +
			"- **A verdict per criterion.** State pass/fail for each with evidence. \"Matches the pattern I " +
			"expected\" is not a verdict.\n" +
			"- **Owner go-ahead.** When the full run spends real quota, money or hours, present the " +
			"validation verdict and get approval before scaling.\n\n" +
			"If the sample contradicts the design or a criterion fails, stop and fix the design. Never scale " +
			"an unvalidated design to see what happens.",
	},
	{
		ID: "lanes", Heading: "Coordinating lanes: a silent lane is a usage problem until proven otherwise",
		get: func(c *ModuleConfig) *Toggle { return &c.Lanes },
		Body: "When you coordinate other agent lanes and one goes quiet, stops replying or reads as \"idle\", " +
			"check its ACCOUNT USAGE LIMIT first, before you wait, re-send status pings, or tell the owner " +
			"you are \"waiting on\" it.\n\n" +
			"- Map the lane to its process and account (for example the `--account` on its `commandem chat " +
			"--agent ...` process) and check that account's usage.\n" +
			"- \"Accepted by a live lane\" in announce history means the note reached a chat process. It does " +
			"NOT mean the agent can act on it.\n" +
			"- If the lane is usage-limited, say so to the owner immediately, hand its remaining work to a " +
			"lane on an account WITH headroom (preferably one already holding the context), and tell the " +
			"limited lane to stand down so the work is not done twice.\n" +
			"- Never leave owner-visible work stalled behind a lane you have not confirmed can act.\n" +
			"- Re-resolve every lane address immediately before EACH send: an app relaunch changes addresses, " +
			"and a stale one can report \"accepted\" while delivering to a different lane. Map address to " +
			"session (`commandem announce --lanes --json`), session to account, and account to usage " +
			"(`commandem usage --fleet --json`), and re-check usage before every reassignment.\n" +
			"- Operator notes are for a person, so write them in plain sentences: lead with the outcome, " +
			"spell out abbreviations, put hashes and paths at the end, and stay under about 5 sentences.",
	},
}

// ExtraModuleDefaultOn reports whether a bundled module is on for a fresh install.
func ExtraModuleDefaultOn(id string) bool {
	for _, m := range extraModules {
		if m.ID == id {
			return m.DefaultOn
		}
	}
	return false
}

// extraByID looks a bundled module up by id.
func extraByID(id string) (extraModule, bool) {
	for _, m := range extraModules {
		if m.ID == id {
			return m, true
		}
	}
	return extraModule{}, false
}

// normHeading is the duplicate-detection key: lowercased, whitespace-collapsed,
// "## " prefix removed.
func normHeading(h string) string {
	h = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(h), "#"))
	return strings.ToLower(strings.Join(strings.Fields(h), " "))
}

// proseHeadings returns the normalized top-level headings of directives prose
// (fenced code is ignored, via splitSections).
func proseHeadings(prose string) map[string]bool {
	out := map[string]bool{}
	for _, s := range splitSections(StripLeadingComment(prose)) {
		if s.heading != "" {
			out[normHeading(s.heading)] = true
		}
	}
	return out
}

// ModuleSkip records an enabled bundled module that was NOT rendered because
// the user's directives.md already carries the same heading.
type ModuleSkip struct {
	ID      string `json:"id"`
	Heading string `json:"heading"`
}

// renderExtras renders every enabled bundled module not already present in
// prose, returning the text parts and the skipped modules.
func (c ModuleConfig) renderExtras(prose string) ([]string, []ModuleSkip) {
	have := proseHeadings(prose)
	var parts []string
	var skipped []ModuleSkip
	for _, m := range extraModules {
		if !m.get(&c).Enabled {
			continue
		}
		if have[normHeading(m.Heading)] {
			skipped = append(skipped, ModuleSkip{ID: m.ID, Heading: m.Heading})
			continue
		}
		parts = append(parts, m.render())
	}
	return parts, skipped
}

// SkippedFor lists enabled bundled modules suppressed as duplicates of a
// heading already in the given directives prose (for `brief`/`onboard`
// disclosure).
func (c ModuleConfig) SkippedFor(prose string) []ModuleSkip {
	_, s := c.renderExtras(prose)
	return s
}

// RenderFor is Render with duplicate suppression against the user's
// directives prose: the original four modules render exactly as in Render;
// bundled modules whose heading the prose already has are skipped.
func (c ModuleConfig) RenderFor(prose string) string {
	parts := c.renderCore()
	extra, _ := c.renderExtras(prose)
	return strings.Join(append(parts, extra...), "\n\n")
}

// Core returns the config restricted to the four original modules (bundled
// modules zeroed). Personas bundle only these, so persona matching and apply
// leave the bundled workflow modules to the user's own choices.
func (c ModuleConfig) Core() ModuleConfig {
	return ModuleConfig{Privacy: c.Privacy, Secrets: c.Secrets,
		FinishHonestly: c.FinishHonestly, CommitHygiene: c.CommitHygiene}
}

// WithCore returns c with the four original modules replaced by core's.
func (c ModuleConfig) WithCore(core ModuleConfig) ModuleConfig {
	c.Privacy, c.Secrets, c.FinishHonestly, c.CommitHygiene =
		core.Privacy, core.Secrets, core.FinishHonestly, core.CommitHygiene
	return c
}
