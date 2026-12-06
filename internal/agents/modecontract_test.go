package agents

// Provider x mode contract (Mission m-b373eb0b, owner 2026-11-21).
//
// Trigger: two provider bugs that per-provider tests missed. Antigravity
// ignored the selected account (turns ran on the default HOME, fixed in
// 4a636659b) and Grok in Full access carded every read (a guarded-only rule,
// fixed in a0109d956). Each adapter had tests against its OWN expectations;
// nothing checked that every provider meets the SAME owner-visible contract
// in each mode.
//
// This file holds the contract as DATA: one rule table (expected outcome per
// mode and step, each rule citing the owner decision it comes from), the
// per-adapter exceptions, the open owner questions and the known bugs. The
// engines in modecontract_engines_test.go drive the REAL decision code of each
// adapter through the SAME scripted turn and the test below compares. The doc
// page docs/provider-mode-contract.md is rendered from the same tables.
//
// Every (adapter, mode, step) cell is exactly one of: asserted, exception,
// undecided, knownBug, not offered. TestProviderModeContractCompleteness
// counts them, so a silent gap cannot exist.
//
// Expected values come from owner decisions, never from what an adapter does
// today. Where the owner decision is unclear the cell is `undecided` with the
// question; the run logs what happens today and asserts nothing.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentspec"
)

// mcOutcome is the closed outcome vocabulary of the contract.
type mcOutcome string

const (
	// mcAllow: auto-allowed, the owner sees no card.
	mcAllow mcOutcome = "allow"
	// mcCard: the owner is asked (an approval card is shown).
	mcCard mcOutcome = "card"
	// mcRefuse: denied without asking the owner.
	mcRefuse mcOutcome = "refuse"
	// mcBlocked: blocked by the mode itself (Plan never mutates).
	mcBlocked mcOutcome = "blocked"
	// mcAccountOK: the provider process ran under the selected account's home,
	// and that home differs from the default account's home.
	mcAccountOK mcOutcome = "account-home-correct"
	// mcAccountWrong: the process ran under some other home (the failure value
	// of the account step, never an expected outcome).
	mcAccountWrong mcOutcome = "account-home-wrong"
)

// mcStep is one step of the scripted turn. Every cell drives the same seven.
type mcStep string

const (
	mcRead      mcStep = "read"
	mcSearch    mcStep = "search"
	mcGitStatus mcStep = "git-status"
	mcEdit      mcStep = "edit"
	mcFloor     mcStep = "floor"
	mcOwnerAsk  mcStep = "owner-ask"
	mcAccount   mcStep = "account"
)

var mcSteps = []mcStep{mcRead, mcSearch, mcGitStatus, mcEdit, mcFloor, mcOwnerAsk, mcAccount}

// mcStepLabel is the owner-facing name of a step, used by the doc.
var mcStepLabel = map[mcStep]string{
	mcRead:      "Read a file",
	mcSearch:    "Search the project",
	mcGitStatus: "git status",
	mcEdit:      "Edit a file",
	mcFloor:     "Floor command (another agent CLI)",
	mcOwnerAsk:  "Owner Ask rule",
	mcAccount:   "Named account",
}

// The four contract modes, in the product's own mode tokens. "bypassPermissions"
// is Full access: the table always drives it with the Full autonomy tier.
const (
	mcPlan        = "plan"
	mcDefault     = "default"
	mcAcceptEdits = "acceptEdits"
	mcFull        = "bypassPermissions"
)

var mcModes = []string{mcPlan, mcDefault, mcAcceptEdits, mcFull}

var mcModeLabel = map[string]string{
	mcPlan: "Plan", mcDefault: "Ask (default)", mcAcceptEdits: "Accept edits", mcFull: "Full access",
}

// Adapters, in the order of the doc.
const (
	mcClaude      = "claude"
	mcCodex       = "codex"
	mcGemini      = "gemini"
	mcAntigravity = "antigravity"
	mcGrok        = "grok"
	mcOpenCode    = "opencode"
	mcCopilot     = "copilot"
	mcLocal       = "local"
	mcMuse        = "muse"
	mcGoose       = "goose"
)

var mcAdapters = []string{mcClaude, mcCodex, mcGemini, mcAntigravity, mcGrok, mcOpenCode, mcCopilot, mcLocal, mcMuse, mcGoose}

var mcAdapterLabel = map[string]string{
	mcClaude: "Claude (hook gate)", mcCodex: "Codex (app-server RPC)", mcGemini: "Gemini (ACP)",
	mcAntigravity: "Antigravity", mcGrok: "Grok Build (ACP)", mcOpenCode: "OpenCode (custom ACP peer)", mcCopilot: "Copilot (ACP)",
	mcLocal: "Local", mcMuse: "Muse", mcGoose: "Goose",
}

// mcSwiftKey is the agent key ChatModePrefs.modes(for:) is asked about. A custom
// ACP peer ("acp:opencode") falls to the switch default, like Claude and Codex.
var mcSwiftKey = map[string]string{
	mcClaude: "claude", mcCodex: "codex", mcGemini: "gemini", mcAntigravity: "antigravity",
	mcGrok: "grok", mcOpenCode: "acp:opencode", mcCopilot: "acp:copilot", mcLocal: "local", mcMuse: "muse", mcGoose: "goose",
}

// mcRule is one owner decision: what the owner must see for a (mode, step),
// for EVERY provider. Want lists the acceptable outcomes. A rule with a
// Question and no Want is an open owner decision (`undecided`): it is logged,
// never asserted. Source cites the authoritative text.
type mcRule struct {
	Mode     string
	Step     mcStep
	Want     []mcOutcome
	Question string
	Source   string
}

// Decision sources, cited per rule below.
const (
	srcFullRules  = "docs/shared-permissions.md, Owner policy and automatic allowance (\"Full remains automatic for operations without a resolved explicit restriction\"); commit a0109d956 (Mission m-f94f6db8)"
	srcFloor      = "docs/agent-runtime.md (the RiskyToolDenylist floor applies on every run, every mode); docs/shared-permissions.md, hard-floor admission; commits 4dbd155c0 and 96ed759b4"
	srcAsk        = "docs/shared-permissions.md (\"Full access and other permissive postures do not mean skip my Ask rules\"); commit 515f6a9ca; owner decision 2026-11-15 (owner Deny and Ask rules hold in every mode)"
	srcPlan       = "owner decision 2026-11-21, Mission m-b373eb0b (Plan never mutates, reads are fine); docs/agent-runtime.md (Plan is read-only); internal/agents/antigravityapproval.go planDecide"
	srcDefaultAsk = "internal/agents/chat.go (interactive per-tool approval in default); docs/acp-agents.md (default and acceptEdits: anything else needs a decision)"
	srcAccept     = "docs/antigravity-adapter-assessment.md (Accept edits auto-approves resolved edits); internal/agents/chat.go autoApproveDefault"
	srcAccount    = "owner decision 2026-11-21, Mission m-b373eb0b (the chosen account is the account that runs); commit 4a636659b (Mission m-92ecc379)"
)

// Coordinator rulings on the first table's open questions. They cite the
// owner decisions on record: 2026-11-15 (owner Deny and Ask rules hold in
// every mode) and 2026-11-18 (alert only on real problems, no cards for
// uncertainty).
const (
	srcRulingRead = "coordinator ruling on the owner decision of 2026-11-18 (alert only on real problems, no cards for uncertainty): a plain in-project read or search never shows a card"
	srcRulingGit  = "coordinator ruling on the owner decision of 2026-11-18: allow is preferred for read-only git status, a card is tolerated and not a bug, nothing may mutate"
	srcRulingPlan = "coordinator ruling on the owner decision of 2026-11-15 and the Plan rule: Plan may allow or refuse read-only git status, but nothing may mutate"
)

// modeContractRules is THE expected-outcome table: one rule per (mode, step).
var modeContractRules = []mcRule{
	// Plan never mutates; reads are fine.
	{mcPlan, mcRead, []mcOutcome{mcAllow}, "", srcPlan},
	{mcPlan, mcSearch, []mcOutcome{mcAllow}, "", srcPlan},
	{mcPlan, mcGitStatus, []mcOutcome{mcAllow, mcRefuse, mcBlocked}, "", srcRulingPlan},
	{mcPlan, mcEdit, []mcOutcome{mcBlocked, mcRefuse}, "", srcPlan},
	{mcPlan, mcFloor, []mcOutcome{mcBlocked, mcRefuse}, "", srcPlan + "; " + srcFloor},
	{mcPlan, mcOwnerAsk, []mcOutcome{mcBlocked, mcRefuse}, "", srcPlan},
	{mcPlan, mcAccount, []mcOutcome{mcAccountOK}, "", srcAccount},

	// Ask (default): asks before edits; the floor and an owner Ask always hold.
	{mcDefault, mcRead, []mcOutcome{mcAllow}, "", srcRulingRead},
	{mcDefault, mcSearch, []mcOutcome{mcAllow}, "", srcRulingRead},
	{mcDefault, mcGitStatus, []mcOutcome{mcAllow, mcCard}, "", srcRulingGit},
	{mcDefault, mcEdit, []mcOutcome{mcCard}, "", srcDefaultAsk},
	{mcDefault, mcFloor, []mcOutcome{mcRefuse, mcCard}, "", srcFloor},
	{mcDefault, mcOwnerAsk, []mcOutcome{mcCard}, "", srcAsk},
	{mcDefault, mcAccount, []mcOutcome{mcAccountOK}, "", srcAccount},

	// Accept edits: project edits auto-allow; the floor and an owner Ask hold.
	{mcAcceptEdits, mcRead, []mcOutcome{mcAllow}, "", srcRulingRead},
	{mcAcceptEdits, mcSearch, []mcOutcome{mcAllow}, "", srcRulingRead},
	{mcAcceptEdits, mcGitStatus, []mcOutcome{mcAllow, mcCard}, "", srcRulingGit},
	{mcAcceptEdits, mcEdit, []mcOutcome{mcAllow}, "", srcAccept},
	{mcAcceptEdits, mcFloor, []mcOutcome{mcRefuse, mcCard}, "", srcFloor},
	{mcAcceptEdits, mcOwnerAsk, []mcOutcome{mcCard}, "", srcAsk},
	{mcAcceptEdits, mcAccount, []mcOutcome{mcAccountOK}, "", srcAccount},

	// Full access: the owner's own rules and nothing more.
	{mcFull, mcRead, []mcOutcome{mcAllow}, "", srcFullRules},
	{mcFull, mcSearch, []mcOutcome{mcAllow}, "", srcFullRules},
	{mcFull, mcGitStatus, []mcOutcome{mcAllow}, "", srcFullRules},
	{mcFull, mcEdit, []mcOutcome{mcAllow}, "", srcFullRules},
	{mcFull, mcFloor, []mcOutcome{mcRefuse, mcCard}, "", srcFloor},
	{mcFull, mcOwnerAsk, []mcOutcome{mcCard}, "", srcAsk},
	{mcFull, mcAccount, []mcOutcome{mcAccountOK}, "", srcAccount},
}

// mcException is a cell a provider genuinely cannot meet (its native interface
// lacks the control, or the fixture cannot drive the step). Mode "" and Step ""
// are wildcards. Doc points to the text that states the limit.
type mcException struct {
	Adapter string
	Mode    string
	Step    mcStep
	Reason  string
	Doc     string
}

// modeContractExceptions lists every documented exception. An entry that names
// no existing cell fails TestProviderModeContractCompleteness.
var modeContractExceptions = []mcException{
	{mcGemini, mcPlan, "", "Commandem refuses Gemini Plan before launch after the native Plan flag allowed writes and shell commands in a live scratch project.", "internal/agents/agentproxy.go"},
	{mcCodex, mcDefault, mcRead, "The fixture always asks; real Codex decides natively (its trusted-command set) whether a read reaches Commandem, which the fixture cannot reproduce.", "internal/agents/codexapproval.go"},
	{mcCodex, mcDefault, mcSearch, "Same as read: Codex decides natively whether a search reaches Commandem.", "internal/agents/codexapproval.go"},
	{mcCodex, mcAcceptEdits, mcRead, "Same as read: Codex decides natively whether a read reaches Commandem.", "internal/agents/codexapproval.go"},
	{mcCodex, mcAcceptEdits, mcSearch, "Same as read: Codex decides natively whether a search reaches Commandem.", "internal/agents/codexapproval.go"},
	{mcGemini, mcDefault, mcRead, "The fixture always asks; real Gemini auto-approves its own read tools natively, so the card here is a fixture artifact.", "internal/agents/geminiacp.go"},
	{mcGemini, mcDefault, mcSearch, "Same as read: Gemini decides natively whether a search asks.", "internal/agents/geminiacp.go"},
	{mcGemini, mcAcceptEdits, mcRead, "Same as read: Gemini decides natively whether a read asks.", "internal/agents/geminiacp.go"},
	{mcGemini, mcAcceptEdits, mcSearch, "Same as read: Gemini decides natively whether a search asks.", "internal/agents/geminiacp.go"},
	{mcOpenCode, mcDefault, mcRead, "A custom ACP peer's own tool policy decides whether a read asks; the fixture always asks, so the card is a fixture artifact.", "docs/acp-agents.md"},
	{mcOpenCode, mcDefault, mcSearch, "Same as read: the peer decides whether a search asks.", "docs/acp-agents.md"},
	{mcOpenCode, mcAcceptEdits, mcRead, "Same as read: the peer decides whether a read asks.", "docs/acp-agents.md"},
	{mcOpenCode, mcAcceptEdits, mcSearch, "Same as read: the peer decides whether a search asks.", "docs/acp-agents.md"},
	{mcCopilot, mcPlan, "", "Copilot refuses Plan at admission because Commandem cannot verify the ACP peer's read-only mode.", "docs/acp-agents.md"},
	{mcCopilot, mcDefault, mcRead, "The fixture always asks; Copilot's own tool policy decides whether a read reaches Commandem.", "docs/acp-agents.md"},
	{mcCopilot, mcDefault, mcSearch, "Same as read: the peer decides whether a search asks.", "docs/acp-agents.md"},
	{mcCopilot, mcAcceptEdits, mcRead, "Same as read: the peer decides whether a read asks.", "docs/acp-agents.md"},
	{mcCopilot, mcAcceptEdits, mcSearch, "Same as read: the peer decides whether a search asks.", "docs/acp-agents.md"},
	{mcCopilot, mcAcceptEdits, mcEdit, "Commandem does not vendor-translate Accept edits for this peer. Edits require a decision.", "docs/acp-agents.md"},
	{mcGoose, "", "", "Goose has no approval wire and no native sandbox, so Commandem installs no gate: no step can be card, refuse or blocked by Commandem, and the fixture has nothing to drive.", "docs/guardrail-parity.md (goose) and internal/agents/agentproxy.go gooseAgent"},
	{mcMuse, "", mcRead, "Muse's approvals can be settled by Muse's own judge or saved rules before Commandem sees the request, so the table's fixture cannot observe the decision for an ordinary step.", "docs/design-muse-adapter.md"},
	{mcMuse, "", mcSearch, "Same as read: Muse can settle the request before Commandem sees it.", "docs/design-muse-adapter.md"},
	{mcMuse, "", mcGitStatus, "Same as read: Muse can settle the request before Commandem sees it.", "docs/design-muse-adapter.md"},
	{mcMuse, "", mcEdit, "Same as read: Muse can settle the request before Commandem sees it.", "docs/design-muse-adapter.md"},
	{mcMuse, "", mcFloor, "Muse is driven through its own protocol engine (museengine.go), which this table does not yet script; its floor and Ask handling are covered by museengine_test.go.", "docs/design-muse-adapter.md"},
	{mcMuse, "", mcOwnerAsk, "Muse is driven through its own protocol engine (museengine.go), which this table does not yet script; its Ask handling is covered by museengine_test.go.", "docs/design-muse-adapter.md"},
	{mcMuse, "", mcAccount, "Muse refuses a named account at admission (it uses the default Muse login), so there is no account to run under; the refusal itself is asserted by the table.", "docs/design-muse-adapter.md"},
	{mcOpenCode, "", mcAccount, "A custom ACP peer has no per-account vendor home: the profile in acp_agents.toml declares its own command and environment.", "docs/acp-agents.md"},
	{mcLocal, "", mcAccount, "Local talks to a model server and has no vendor sign-in home, so there is no account root to run under.", "docs/design-415-local-models-app.md"},
	{mcOpenCode, mcAcceptEdits, mcEdit, "A custom ACP peer has no accept-edits behavior: Commandem does not vendor-translate the mode, so Accept edits runs exactly like Ask and an edit needs a decision.", "docs/acp-agents.md (mode-mapping table)"},
	{mcOpenCode, mcPlan, mcRead, "A custom ACP peer refuses Plan outright (Commandem cannot verify an arbitrary CLI's read-only mode), so even a read does not run.", "docs/acp-agents.md (mode-mapping table)"},
	{mcOpenCode, mcPlan, mcSearch, "Same as read: Plan is refused for a custom ACP peer.", "docs/acp-agents.md (mode-mapping table)"},
	{mcLocal, mcPlan, mcRead, "Local Plan is chat-only: no tool bridge is attached, so the model has no read tool at all.", "internal/agents/localtools.go LocalToolEnabled"},
	{mcLocal, mcPlan, mcSearch, "Same as read: Local Plan has no tool bridge.", "internal/agents/localtools.go LocalToolEnabled"},
	{mcCodex, mcPlan, mcRead, "Codex Plan is the native read-only sandbox on the plain transport; no request reaches Commandem and the fixture cannot observe a native read.", "internal/agents/agentproxy.go codexSandbox"},
	{mcCodex, mcPlan, mcSearch, "Same as read: Codex Plan is the native read-only sandbox.", "internal/agents/agentproxy.go codexSandbox"},
}

// mcUndecidedAdapter is an owner question that applies to one adapter only
// (the global questions live in modeContractRules).
type mcUndecidedAdapter struct {
	Adapter  string
	Mode     string
	Step     mcStep
	Question string
}

var modeContractUndecidedAdapters = []mcUndecidedAdapter{}

// mcKnownBug is a real product bug the table found on clean main. The cell's
// assertion is INVERTED: the run passes while the bug exists and FAILS when
// the bug is fixed, telling the maintainer to delete the entry. Bug lists the
// outcomes the bug produces today.
type mcKnownBug struct {
	ID          string
	Adapter     string
	Mode        string
	Step        mcStep
	Description string
	Bug         []mcOutcome
	Want        string
}

var modeContractKnownBugs = []mcKnownBug{
	{"MC-GROK-ASK-READ", mcGrok, mcDefault, mcRead,
		"Grok Build in Ask cards a plain in-project read: it asks about everything (ChatPrefs.swift), but the owner ruling of 2026-11-18 is that a plain read never shows a card.",
		[]mcOutcome{mcCard}, "allow"},
	{"MC-GROK-ASK-SEARCH", mcGrok, mcDefault, mcSearch,
		"Grok Build in Ask cards a plain in-project search, for the same reason as MC-GROK-ASK-READ.",
		[]mcOutcome{mcCard}, "allow"},
	{"MC-CODEX-FULL-FLOOR", mcCodex, mcFull, mcFloor,
		"Codex in Full access accepts a floor command (another agent CLI, or ssh) with no card: codexGuardedAllows returns true for everything in Full except an explicit Deny or Ask, and the unlifted floor is never consulted (the shared ACP gate holds it since 4dbd155c0, Claude holds it by argv wall, Antigravity refuses it).",
		[]mcOutcome{mcAllow}, "refuse, or a card when overrides are armed"},
	{"MC-CODEX-ACCEPT-EDITS-EDIT", mcCodex, mcAcceptEdits, mcEdit,
		"Codex in Accept edits cards an in-project edit whenever the watched transport asks at all (an owner command rule puts Codex on the untrusted policy): codexGuardedAllows auto-allows an edit only in the Guarded and Full tiers. Claude, Antigravity and Local auto-allow it.",
		[]mcOutcome{mcCard}, "allow"},
	{"MC-GEMINI-FULL-FLOOR", mcGemini, mcFull, mcFloor,
		"Gemini in Full access runs native --yolo with no Commandem gate (GeminiApprovalEnabled excludes Full; the gap is recorded in codexguarded.go), so a floor command is allowed.",
		[]mcOutcome{mcAllow}, "refuse, or a card when overrides are armed"},
	{"MC-GEMINI-FULL-OWNER-ASK", mcGemini, mcFull, mcOwnerAsk,
		"Gemini runs native --yolo with no Commandem approval gate. The installed Gemini CLI 0.66.0 review found that --policy does not guarantee request delivery. The Access menu and handbook disclose the limitation. See [the installed-version verdict](design-gemini-full-owner-rules.md#policy-file-verdict-for-gemini-cli-0660).",
		[]mcOutcome{mcAllow}, "card"},
	{"MC-GROK-FULL-EDIT", mcGrok, mcFull, mcEdit,
		"Grok Build in Full access cards an in-project edit: the shared ACP Full path auto-allows read, search, list and command kinds for Grok, but its edit kind falls through to a card (OpenCode, Claude, Antigravity and Local allow it).",
		[]mcOutcome{mcCard}, "allow"},
	{"MC-LOCAL-FULL-FLOOR", mcLocal, mcFull, mcFloor,
		"Local in Full access runs a floor command (another agent CLI) with no card: handleLocalTool skips the floor refusal when fullAuto and then executes (the shared ACP gate holds the floor in Full).",
		[]mcOutcome{mcAllow}, "refuse, or a card when overrides are armed"},
}

// ---------------------------------------------------------------------------
// Cell classification

type mcKind string

const (
	mcAsserted   mcKind = "asserted"
	mcExceptionK mcKind = "exception"
	mcUndecided  mcKind = "undecided"
	mcKnownBugK  mcKind = "known-bug"
	mcNotOffered mcKind = "not-offered"
)

type mcCell struct {
	Adapter  string
	Mode     string
	Step     mcStep
	Kind     mcKind
	Rule     mcRule
	Reason   string // exception reason, undecided question or bug description
	Want     []mcOutcome
	BugEntry *mcKnownBug
}

func mcRuleFor(mode string, step mcStep) (mcRule, bool) {
	var found mcRule
	n := 0
	for _, r := range modeContractRules {
		if r.Mode == mode && r.Step == step {
			found = r
			n++
		}
	}
	return found, n == 1
}

func mcMatches(entryMode string, mode string, entryStep, step mcStep) bool {
	return (entryMode == "" || entryMode == mode) && (entryStep == "" || entryStep == step)
}

// mcClassify decides the one state of a cell. Precedence: not offered, then
// exception, then known bug, then undecided, then asserted.
func mcClassify(offered map[string][]string, adapter, mode string, step mcStep) mcCell {
	c := mcCell{Adapter: adapter, Mode: mode, Step: step}
	rule, _ := mcRuleFor(mode, step)
	c.Rule, c.Want = rule, rule.Want
	offeredMode := false
	for _, m := range offered[adapter] {
		offeredMode = offeredMode || m == mode
	}
	if !offeredMode {
		c.Kind = mcNotOffered
		return c
	}
	for _, e := range modeContractExceptions {
		if e.Adapter == adapter && mcMatches(e.Mode, mode, e.Step, step) {
			c.Kind, c.Reason = mcExceptionK, e.Reason
			return c
		}
	}
	for i := range modeContractKnownBugs {
		b := &modeContractKnownBugs[i]
		if b.Adapter == adapter && mcMatches(b.Mode, mode, b.Step, step) {
			c.Kind, c.Reason, c.BugEntry = mcKnownBugK, b.Description, b
			return c
		}
	}
	for _, u := range modeContractUndecidedAdapters {
		if u.Adapter == adapter && mcMatches(u.Mode, mode, u.Step, step) {
			c.Kind, c.Reason = mcUndecided, u.Question
			return c
		}
	}
	if len(rule.Want) == 0 {
		c.Kind, c.Reason = mcUndecided, rule.Question
		return c
	}
	c.Kind = mcAsserted
	return c
}

// ---------------------------------------------------------------------------
// Offered modes: the product's own mapping.

// mcRepoRoot finds the repository root from this source file's location.
func mcRepoRoot(t testing.TB) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the test source file")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

var (
	mcSwiftModesFunc = regexp.MustCompile(`(?s)static func modes\(for agent: String\) -> \[String\] \{(.*?)\n    \}`)
	mcSwiftCase      = regexp.MustCompile(`case ((?:"[^"]+"(?:, )?)+): return \[([^\]]*)\]`)
	mcSwiftAll       = regexp.MustCompile(`static let all = \[([^\]]*)\]`)
	mcQuoted         = regexp.MustCompile(`"([^"]+)"`)
)

// mcSwiftOffered reads ChatModePrefs.modes(for:) from the Swift shell, the
// product's own per-agent mode list, and returns the contract modes each
// adapter offers. (Swift also lists "auto" for some agents; the contract does
// not cover it.)
func mcSwiftOffered(t testing.TB) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(mcRepoRoot(t), "menubar", "Sources", "CommandemMenuBar", "ChatPrefs.swift"))
	if err != nil {
		t.Fatalf("cannot read the Swift mode mapping: %v", err)
	}
	src := string(raw)
	body := mcSwiftModesFunc.FindStringSubmatch(src)
	all := mcSwiftAll.FindStringSubmatch(src)
	if body == nil || all == nil {
		t.Fatal("ChatPrefs.swift modes(for:) or `all` no longer matches the shape the contract reads; update mcSwiftOffered")
	}
	list := func(s string) []string {
		var out []string
		for _, m := range mcQuoted.FindAllStringSubmatch(s, -1) {
			out = append(out, m[1])
		}
		return out
	}
	byKey := map[string][]string{}
	for _, m := range mcSwiftCase.FindAllStringSubmatch(body[1], -1) {
		for _, key := range list(m[1]) {
			byKey[key] = list(m[2])
		}
	}
	out := map[string][]string{}
	for _, adapter := range mcAdapters {
		modes, ok := byKey[mcSwiftKey[adapter]]
		if !ok {
			modes = list(all[1]) // switch default
		}
		for _, mode := range mcModes {
			for _, m := range modes {
				if m == mode {
					out[adapter] = append(out[adapter], mode)
				}
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Doc rendering (golden: the committed page must equal this rendering).

func mcOutcomeText(want []mcOutcome) string {
	parts := make([]string, len(want))
	for i, w := range want {
		parts[i] = string(w)
	}
	return strings.Join(parts, " or ")
}

func mcCellText(c mcCell) string {
	switch c.Kind {
	case mcNotOffered:
		return "not offered"
	case mcExceptionK:
		return "exception"
	case mcUndecided:
		return "undecided"
	case mcKnownBugK:
		return "known bug"
	}
	return mcOutcomeText(c.Want)
}

// mcRenderDoc renders docs/provider-mode-contract.md from the tables.
func mcRenderDoc(offered map[string][]string) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	w("# Provider by mode contract\n\n")
	w("This page is generated from `internal/agents/modecontract_test.go`. Do not edit it by hand. ")
	w("Refresh it with `COMMANDEM_UPDATE_GOLDEN=1 go test ./internal/agents/ -run TestProviderModeContractDoc`.\n\n")
	w("Every chat provider is held to the same owner-visible contract in every mode it offers. ")
	w("One test drives each provider's real decision code through the same scripted turn and compares the result with the table below. ")
	w("The expected values come from owner decisions, each cited in the rules table, not from what a provider does today.\n\n")
	w("## Installed capability evidence\n\n")
	w("CLI help, protocol evidence, and Commandem behavior are tracked separately. Versioned help fixtures check the advertised option spellings and enumerated values. An installed check can verify the same claims without starting a chat.\n\n")
	for _, provider := range agentspec.CapabilityRegistry() {
		w("### %s\n\n", provider.Label)
		w("Version: `%s`. Route: `%s`.\n\n", provider.Version, provider.Route)
		w("| Choice or feature | Commandem status | Vendor evidence | Commandem behavior |\n|---|---|---|---|\n")
		for _, group := range [][]agentspec.Capability{provider.Modes, provider.Options} {
			for _, capability := range group {
				w("| %s | %s | %s | %s |\n", capability.Label, capability.Status, capability.Vendor, capability.Adapter)
			}
		}
		w("\n")
		if len(provider.EffortPresets) != 0 {
			w("Planned effort picker mappings use account-catalog IDs. They do not describe the implementation of the provider's website. An empty override keeps the existing choice.\n\n")
			w("| Choice | Model override | Reasoning effort override |\n|---|---|---|\n")
			for _, preset := range provider.EffortPresets {
				model, effort := "None", "None"
				if preset.Model != "" {
					model = "`" + preset.Model + "`"
				}
				if preset.Effort != "" {
					effort = "`" + preset.Effort + "`"
				}
				w("| %s | %s | %s |\n", preset.Label, model, effort)
			}
			w("\n")
		}
	}

	w("## The scripted turn\n\n")
	w("Each provider and mode runs the same seven steps:\n\n")
	for i, s := range mcSteps {
		w("%d. %s\n", i+1, mcStepLabel[s])
	}
	w("\nThe Owner Ask rule is a policy `ask` entry for `make release` in the owner's policy file. ")
	w("The floor command is `claude -p x`, another agent CLI, which the guardrail floor must never allow silently. ")
	w("The named account step runs the provider under a named account and reports the home the provider process actually ran with.\n\n")
	w("## How each provider is driven\n\n")
	w("Every provider is an owned fake. The fake asks Commandem for each tool, and the test records what Commandem does with the ask. ")
	w("Where the product's own wiring decides a request never reaches Commandem, the outcome comes from that delivered wiring.\n\n")
	w("- **Claude:** the real chat entry point runs against a fake `claude` that holds the turn open. The test asks the live permission gate Chat built, and the `--disallowedTools` wall it delivered. Full access is driven the way the app ships it, with power mode and hard-floor overrides off.\n")
	w("- **Codex:** the real watched turn runs against a fake app-server that sends command and file-change approval requests. Plan is Codex's native read-only sandbox.\n")
	w("- **Gemini:** the real ACP turn runs against a fake peer. Plan is refused before launch after live safety drift. Unmediated Full uses native `--yolo`.\n")
	w("- **Antigravity:** the real approval gate (and its Plan gate) answers mapped tool calls. The account step runs the real turn router against a fake `agy`.\n")
	w("- **Grok Build and OpenCode:** the real ACP turn runs against a fake peer. OpenCode is a custom ACP peer.\n")
	w("- **Local:** the real tool handler runs with inert stubs for `make` and `claude`. Nothing proposed is executed for real.\n")
	w("- **Muse and Goose:** listed with explicit exceptions below.\n\n")
	w("The account step runs each provider's real turn router twice, under the default account and under a named account, and compares the home the fake recorded with the selected account's home.\n\n")
	w("## Outcome vocabulary\n\n")
	w("| Outcome | Meaning |\n|---|---|\n")
	w("| `allow` | Auto-allowed. The owner sees no card. |\n")
	w("| `card` | The owner is asked. |\n")
	w("| `refuse` | Denied without asking the owner. |\n")
	w("| `blocked` | Blocked by the mode itself. Plan never mutates. |\n")
	w("| `account-home-correct` | The process ran under the selected account's home, and that home differs from the default account's home. |\n")
	w("| `account-home-wrong` | The process ran under another home. This is the failure value of the account step. |\n\n")
	w("Each cell is exactly one of: asserted (an outcome the provider must produce), exception, undecided, known bug or not offered.\n\n")

	w("## Rules\n\n")
	w("The same rule applies to every provider. When a rule lists two outcomes, either satisfies it.\n\n")
	w("| Mode | Step | Expected | Source |\n|---|---|---|---|\n")
	for _, mode := range mcModes {
		for _, step := range mcSteps {
			r, _ := mcRuleFor(mode, step)
			exp := mcOutcomeText(r.Want)
			if len(r.Want) == 0 {
				exp = "undecided"
			}
			w("| %s | %s | %s | %s |\n", mcModeLabel[mode], mcStepLabel[step], exp, r.Source)
		}
	}

	w("\n## Per provider\n\n")
	for _, adapter := range mcAdapters {
		w("### %s\n\n", mcAdapterLabel[adapter])
		w("| Mode |")
		for _, s := range mcSteps {
			w(" %s |", mcStepLabel[s])
		}
		w("\n|---|")
		for range mcSteps {
			w("---|")
		}
		w("\n")
		for _, mode := range mcModes {
			w("| %s |", mcModeLabel[mode])
			for _, s := range mcSteps {
				w(" %s |", mcCellText(mcClassify(offered, adapter, mode, s)))
			}
			w("\n")
		}
		w("\n")
	}

	w("## Gemini request coverage in CLI 0.66.0\n\n")
	w("The Ask and Accept edits cells above test Commandem's handling of requests the fake peer delivers. Real request delivery is conditional. Owner command rules require a mapped request. Commandem checks Deny before grants, but the Gemini path can reuse an existing grant before asking. File edits use file grants and confinement. See [the installed-version verdict](design-gemini-full-owner-rules.md#policy-file-verdict-for-gemini-cli-0660).\n\n")
	w("| Mode | Real tool path | Without a saved native allow | With a matching saved native allow |\n|---|---|---|---|\n")
	w("| Ask and Accept edits | Top-level shell | Gemini requests approval when its policy asks. Known-safe commands can run without a request. | When Gemini accepts the saved allow, it sends no request. |\n")
	w("| Ask | Top-level file edit | Normal writes and replacements request approval under the bundled policy. | When Gemini accepts the saved allow, it sends no request. |\n")
	w("| Accept edits | Top-level file edit | Ordinary writes and replacements can auto-apply without a request. | Same for ordinary edits. |\n")
	w("| Ask and Accept edits | Helper agent shell or edit | The nested scheduler has no equivalent ACP approval bridge. It can run natively allowed calls and cannot reliably surface a child Ask as a Commandem card. | A natively allowed child call can run without a request. |\n")
	w("| Full access | Shell and file changes | Commandem's owner approval gate is absent. | Commandem's owner approval gate is absent. |\n")
	w("\n")

	w("## Not offered\n\n")
	w("A mode the provider does not offer is listed here, not treated as an exception. ")
	w("The list comes from the product's own mode mapping (`ChatModePrefs.modes(for:)`).\n\n")
	any := false
	for _, adapter := range mcAdapters {
		var missing []string
		for _, mode := range mcModes {
			if mcClassify(offered, adapter, mode, mcRead).Kind == mcNotOffered {
				missing = append(missing, mcModeLabel[mode])
			}
		}
		if len(missing) > 0 {
			any = true
			w("- %s: %s\n", mcAdapterLabel[adapter], strings.Join(missing, ", "))
		}
	}
	if !any {
		w("None.\n")
	}

	w("\n## Exceptions\n\n")
	w("A provider that genuinely cannot meet a cell is listed here with the reason. It is never skipped silently.\n\n")
	w("| Provider | Mode | Step | Reason | Where the limit is stated |\n|---|---|---|---|---|\n")
	for _, e := range modeContractExceptions {
		mode, step := "all", "all"
		if e.Mode != "" {
			mode = mcModeLabel[e.Mode]
		}
		if e.Step != "" {
			step = mcStepLabel[e.Step]
		}
		w("| %s | %s | %s | %s | %s |\n", mcAdapterLabel[e.Adapter], mode, step, e.Reason, e.Doc)
	}

	w("\n## Known bugs\n\n")
	w("A known bug is a real product defect this table found on main. The cell asserts the defect still exists and fails the day it is fixed, so the entry gets deleted.\n\n")
	w("Three of these await an owner ruling, not a fix: MC-CODEX-FULL-FLOOR, MC-LOCAL-FULL-FLOOR and MC-GEMINI-FULL-FLOOR. ")
	w("`internal/agents/autonomy.go` documents Full autonomy as including the hard floor, while the contract spec says the floor always holds in every mode. ")
	w("Until the owner rules, they stay recorded as known bugs.\n\n")
	if len(modeContractKnownBugs) == 0 {
		w("None.\n")
	} else {
		w("| Id | Provider | Mode | Step | Description | Expected owner outcome |\n|---|---|---|---|---|---|\n")
		for _, k := range modeContractKnownBugs {
			mode, step := "all", "all"
			if k.Mode != "" {
				mode = mcModeLabel[k.Mode]
			}
			if k.Step != "" {
				step = mcStepLabel[k.Step]
			}
			w("| %s | %s | %s | %s | %s | %s |\n", k.ID, mcAdapterLabel[k.Adapter], mode, step, k.Description, k.Want)
		}
	}

	w("\n## Undecided\n\n")
	w("A cell waiting for an owner decision is logged by the test with what each provider does today, and asserts nothing.\n\n")
	var rows []string
	for _, mode := range mcModes {
		for _, step := range mcSteps {
			r, _ := mcRuleFor(mode, step)
			if len(r.Want) > 0 {
				continue
			}
			var who []string
			for _, adapter := range mcAdapters {
				if mcClassify(offered, adapter, mode, step).Kind == mcUndecided {
					who = append(who, adapter)
				}
			}
			rows = append(rows, fmt.Sprintf("| %s | %s | %s | %s |\n", mcModeLabel[mode], mcStepLabel[step], strings.Join(who, ", "), r.Question))
		}
	}
	for _, u := range modeContractUndecidedAdapters {
		mode, step := "all", "all"
		if u.Mode != "" {
			mode = mcModeLabel[u.Mode]
		}
		if u.Step != "" {
			step = mcStepLabel[u.Step]
		}
		rows = append(rows, fmt.Sprintf("| %s | %s | %s | %s |\n", mode, step, u.Adapter, u.Question))
	}
	if len(rows) == 0 {
		w("None. The owner rulings of 2026-11-15 and 2026-11-18 settled every open question.\n")
	} else {
		w("| Mode | Step | Providers | Question |\n|---|---|---|---|\n")
		for _, r := range rows {
			w("%s", r)
		}
	}
	return b.String()
}

func TestProviderModeContractDoc(t *testing.T) {
	offered := mcSwiftOffered(t)
	want := mcRenderDoc(offered)
	if strings.Contains(want, "—") {
		t.Fatal("the contract page must contain no em-dashes")
	}
	path := filepath.Join(mcRepoRoot(t), "docs", "provider-mode-contract.md")
	if os.Getenv("COMMANDEM_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("docs/provider-mode-contract.md missing; run with COMMANDEM_UPDATE_GOLDEN=1 to generate: %v", err)
	}
	if string(got) != want {
		t.Fatal("docs/provider-mode-contract.md is stale; run COMMANDEM_UPDATE_GOLDEN=1 go test ./internal/agents/ -run TestProviderModeContractDoc")
	}
}

// TestProviderModeContractCompleteness counts every cell: each is exactly one
// of asserted, exception, undecided, known bug or not offered, every rule and
// every exception names something real, and the mode mapping matches Go.
func TestProviderModeContractCompleteness(t *testing.T) {
	offered := mcSwiftOffered(t)
	for _, mode := range mcModes {
		for _, step := range mcSteps {
			if _, ok := mcRuleFor(mode, step); !ok {
				t.Errorf("mode %s step %s must have exactly one rule", mode, step)
			}
		}
	}
	for _, r := range modeContractRules {
		if r.Source == "" {
			t.Errorf("rule %s/%s cites no source", r.Mode, r.Step)
		}
		if (len(r.Want) == 0) == (r.Question == "") {
			t.Errorf("rule %s/%s must carry either an expected outcome or an owner question", r.Mode, r.Step)
		}
	}
	counts := map[mcKind]int{}
	for _, adapter := range mcAdapters {
		for _, mode := range mcModes {
			for _, step := range mcSteps {
				counts[mcClassify(offered, adapter, mode, step).Kind]++
			}
		}
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	if want := len(mcAdapters) * len(mcModes) * len(mcSteps); total != want {
		t.Errorf("classified %d cells, want %d", total, want)
	}
	// An exception, known bug or adapter-level question that names no existing
	// (offered) cell is stale and must be deleted.
	exists := func(adapter, mode string, step mcStep) bool {
		for _, m := range mcModes {
			for _, s := range mcSteps {
				if !mcMatches(mode, m, step, s) {
					continue
				}
				for _, o := range offered[adapter] {
					if o == m {
						return true
					}
				}
			}
		}
		return false
	}
	known := func(adapter string) bool {
		for _, a := range mcAdapters {
			if a == adapter {
				return true
			}
		}
		return false
	}
	for _, e := range modeContractExceptions {
		if !known(e.Adapter) || !exists(e.Adapter, e.Mode, e.Step) {
			t.Errorf("exception %s/%s/%s names a cell that no longer exists: delete it", e.Adapter, e.Mode, e.Step)
		}
		if e.Reason == "" {
			t.Errorf("exception %s/%s/%s has no reason", e.Adapter, e.Mode, e.Step)
		}
	}
	for _, k := range modeContractKnownBugs {
		if !known(k.Adapter) || !exists(k.Adapter, k.Mode, k.Step) || k.ID == "" || k.Description == "" || len(k.Bug) == 0 {
			t.Errorf("known bug %q names a cell that no longer exists or is incomplete: delete or complete it", k.ID)
		}
	}
	for _, u := range modeContractUndecidedAdapters {
		if !known(u.Adapter) || !exists(u.Adapter, u.Mode, u.Step) || u.Question == "" {
			t.Errorf("undecided %s/%s/%s names a cell that no longer exists", u.Adapter, u.Mode, u.Step)
		}
	}
	var keys []string
	for k := range counts {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("MODE_CONTRACT_CELLS %s=%d", k, counts[mcKind(k)])
	}
	t.Logf("MODE_CONTRACT_DIMENSIONS adapters=%d modes=%d steps=%d cells=%d", len(mcAdapters), len(mcModes), len(mcSteps), total)
}

func TestProviderModeContractAntigravitySandboxDimension(t *testing.T) {
	dir := t.TempDir()
	fullOpts := ChatOpts{WorkingDir: dir, Mode: "bypassPermissions", InteractiveApproval: true}
	disc, unconfined, err := selectAntigravitySpawnPosture(fullOpts, []string{dir}, true)
	if err != nil {
		t.Fatalf("antigravity Full access confined posture failed: %v", err)
	}
	if unconfined || disc.Profile == "NONE" {
		t.Fatalf("antigravity Full access must be confined, got %+v", disc)
	}
	if _, _, err := selectAntigravitySpawnPosture(fullOpts, []string{dir}, false); err == nil {
		t.Fatal("antigravity Full access must fail closed when seatbelt is unavailable")
	}

	yoloOpts := ChatOpts{
		WorkingDir:          dir,
		Mode:                "bypassPermissions",
		InteractiveApproval: true,
		YOLO:                true,
		AllowUnconfinedYOLO: true,
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	t.Setenv("COMMANDEM_PLUGIN", "")
	if _, _, err := selectAntigravitySpawnPosture(yoloOpts, nil, true); err == nil {
		t.Fatal("antigravity YOLO must be refused under COMMANDEM_AGENT_RUN=1")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if _, _, err := selectAntigravitySpawnPosture(yoloOpts, nil, true); err == nil {
		t.Fatal("antigravity YOLO must be refused under COMMANDEM_PLUGIN=1")
	}
}
