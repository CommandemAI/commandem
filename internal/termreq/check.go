package termreq

import "strings"

// Check actions (terminal_check_actions in contract/vocab.json).
const (
	ActionRun     = "run"
	ActionPaste   = "paste"
	ActionBlocked = "blocked"

	// Extra reason codes beyond the refusal vocabulary. They explain a paste
	// or a card to the owner; none of them is a refusal.
	ReasonPolicyAsk     = "policy_ask"
	ReasonSourceRepo    = "source_repo"
	ReasonPromptUnknown = "prompt_unknown"
	ReasonAlreadyDone   = "already_decided"
)

// autoAllowBound gates AutoAllowEligible. A request file is written by its
// requester, so its proxy pid and start time are public values any same-user
// process can copy (security review H1). Until the app can bind a request to
// a live, descendant requester process (slice F), Go never reports a request
// as eligible. The field stays so the wire shape does not change.
var autoAllowBound = false

// CheckResult is the body of {"terminal_check": ...}.
type CheckResult struct {
	Action     string   `json:"action"`
	Reasons    []string `json:"reasons"`
	Policy     Verdict  `json:"policy"`
	Normalized string   `json:"normalized"`
	Prompt     string   `json:"prompt,omitempty"`
	TabOrigin  string   `json:"tab_origin,omitempty"`
	// AutoAllowEligible is always false for now (see autoAllowBound). When
	// the binding exists it will be true only for a simple command that
	// policy allows, outside a restricted project (and for a type request,
	// the agent's own tab at a known prompt), and still only necessary: the
	// app must also verify the requester itself.
	AutoAllowEligible bool `json:"auto_allow_eligible"`
}

// CheckInput is a chip or menu action's text.
type CheckInput struct {
	Project string
	Root    string
	Text    string
	Source  string // chat | repo | saved
	Tab     string
}

func blocked(norm string, v Verdict, reasons ...string) CheckResult {
	return CheckResult{Action: ActionBlocked, Reasons: reasons, Policy: v, Normalized: norm}
}

// Check classifies owner-clicked text (a chat fence, a repo or saved command).
// It is pure: no file is written. run needs a single visible line, policy
// allow, a source other than repo, and a tab known to be at a prompt.
// Anything else the owner may still paste, except text that must never reach
// a shell (hidden or control characters, a deny rule, multi-line text the tab
// cannot bracket-paste, a tab that is gone). This is stricter than the design
// table for hidden characters: an embedded escape can end a bracketed paste
// early, so such text is blocked, not pasted.
func Check(in CheckInput, d Deps) CheckResult {
	norm := Normalize(in.Text)
	if len(norm) > MaxRunBytes {
		return blocked(norm, Verdict{Verdict: "allow"}, ReasonTooLong)
	}
	if HasHiddenOrControl(norm) {
		return blocked(norm, Verdict{Verdict: "allow"}, ReasonControlChars)
	}
	v := d.Judge(in.Root, norm)
	if v.Verdict == "deny" {
		return blocked(norm, v, ReasonPolicyDeny)
	}
	res := CheckResult{Reasons: []string{}, Policy: v, Normalized: norm}
	var st TabState
	if in.Tab != "" {
		if !ValidTabID(in.Tab) {
			return blocked(norm, v, ReasonTabGone)
		}
		st = d.Tab(in.Project, in.Root, in.Tab)
		if st.Sandboxed {
			return blocked(norm, v, ReasonSandboxed)
		}
		if !st.Found || !st.Running {
			return blocked(norm, v, ReasonTabGone)
		}
		res.Prompt, res.TabOrigin = st.Prompt, st.Origin
	}
	if strings.Contains(norm, "\n") {
		if in.Tab == "" || !st.BracketedPaste {
			return blocked(norm, v, ReasonMultiline)
		}
		res.Action, res.Reasons = ActionPaste, append(res.Reasons, ReasonMultiline)
		return res
	}
	if v.Verdict == "ask" {
		res.Reasons = append(res.Reasons, ReasonPolicyAsk)
	}
	if in.Source == "repo" {
		res.Reasons = append(res.Reasons, ReasonSourceRepo)
	}
	if in.Tab == "" || st.Prompt != PromptAt {
		res.Reasons = append(res.Reasons, ReasonNotAtPrompt)
	}
	if !IsSimple(norm) {
		res.Reasons = append(res.Reasons, ReasonNotSimple)
	}
	if len(res.Reasons) == 0 {
		res.Action = ActionRun
	} else {
		res.Action = ActionPaste
	}
	return res
}

// CheckRequest re-judges a staged request from scratch. The file is not
// trusted: a hand-written request is held to the same content, policy,
// restricted-project and tab rules as one staged by `terminal run`. project and
// root come from the registry for the pattern, never from the file.
func CheckRequest(req *Request, project, root string, restricted bool, d Deps) CheckResult {
	norm := req.Text
	v := Verdict{Verdict: "allow"}
	if !ValidID(req.ID) || (req.Kind != kindRun && req.Kind != kindType) || req.Project != project {
		return blocked(norm, v, ReasonControlChars)
	}
	if r := ValidateText(req.Kind, req.Text); r != "" || strings.TrimSpace(req.Text) == "" {
		if r == "" {
			r = ReasonControlChars
		}
		return blocked(norm, v, r)
	}
	if req.Kind == kindRun {
		if r := ValidateLabel(req.Label); r != "" || strings.TrimSpace(req.Label) == "" {
			if r == "" {
				r = ReasonControlChars
			}
			return blocked(norm, v, r)
		}
	}
	if st := Status(req, d.Now()); st.Outcome != "pending" {
		if st.Outcome == "expired" {
			return blocked(norm, v, ReasonExpired)
		}
		return blocked(norm, v, ReasonAlreadyDone)
	}
	v = d.Judge(root, req.Text)
	if v.Verdict == "deny" {
		return blocked(norm, v, ReasonPolicyDeny)
	}
	res := CheckResult{Action: ActionRun, Reasons: []string{}, Policy: v, Normalized: norm}
	if v.Verdict == "ask" {
		res.Reasons = append(res.Reasons, ReasonPolicyAsk)
	}
	switch req.Kind {
	case kindRun:
		if restricted {
			res.Reasons = append(res.Reasons, ReasonRestrictedProj)
		}
		res.AutoAllowEligible = autoAllowBound && v.Verdict == "allow" && !restricted && IsSimple(req.Text)
	case kindType:
		if restricted {
			return blocked(norm, v, ReasonRestrictedProj)
		}
		if !ValidTabID(req.Tab) {
			return blocked(norm, v, ReasonTabGone)
		}
		st := d.Tab(project, root, req.Tab)
		switch {
		case st.Sandboxed:
			return blocked(norm, v, ReasonSandboxed)
		case !st.Found || !st.Running:
			return blocked(norm, v, ReasonTabGone)
		case !st.Shared:
			return blocked(norm, v, ReasonNotShared)
		case st.Prompt == PromptRunning:
			return blocked(norm, v, ReasonNotAtPrompt)
		}
		res.Prompt, res.TabOrigin = st.Prompt, st.Origin
		if st.Prompt != PromptAt {
			res.Reasons = append(res.Reasons, ReasonPromptUnknown)
		}
		res.AutoAllowEligible = autoAllowBound && v.Verdict == "allow" && st.Origin == "agent" && st.Prompt == PromptAt && IsSimple(req.Text)
	}
	return res
}
