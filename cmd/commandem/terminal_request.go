package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/termreq"
	"github.com/CommandemAI/commandem/internal/termshare"
	"github.com/spf13/cobra"
)

// terminalRequestAction routes the actions this file and terminal_check.go
// own. ok is false for every other action, so the router keeps its stubs.
func terminalRequestAction(cmd *cobra.Command, action string, args []string) (code int, ok bool) {
	switch action {
	case "check":
		return cmdTerminalCheck(cmd, args), true
	case "run", "type":
		return cmdTerminalRequest(cmd, action, args), true
	}
	return 0, false
}

// terminalPatternAndText splits `<pattern> [flags] -- TEXT...`. The pattern is
// the one positional before `--`; the text is everything after it.
func terminalPatternAndText(cmd *cobra.Command, args []string, needText bool) (pattern, text string, code int) {
	dash := cmd.ArgsLenAtDash() // index into the positionals cobra passed (action included)
	pos := args
	var rest []string
	if dash >= 0 {
		// args here exclude the action, so shift the dash index by one.
		d := dash - 1
		if d < 0 || d > len(args) {
			d = len(args)
		}
		pos, rest = args[:d], args[d:]
	}
	if len(pos) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: terminal needs exactly one project pattern before `--`")
		return "", "", 2
	}
	if needText && len(rest) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: terminal needs the text after `--`")
		return "", "", 2
	}
	return pos[0], strings.Join(rest, " "), 0
}

// terminalProjectRestricted reports whether a project is classified
// restricted, in the registry copy or the committed manifest. An unreadable
// manifest fails closed.
func terminalProjectRestricted(name, root string) bool {
	if cfgs, err := registry.Load(); err == nil {
		for _, c := range cfgs {
			if c.Name == name && c.Privacy.EffectiveClassification() == privacydata.ClassificationRestricted {
				return true
			}
		}
	}
	if _, err := os.Stat(registry.ManifestPath(root)); err == nil || !os.IsNotExist(err) {
		m, err := registry.LoadManifest(root)
		if err != nil {
			return true
		}
		return m.Privacy.EffectiveClassification() == privacydata.ClassificationRestricted
	}
	return false
}

// terminalRefuse records a content-free receipt (best effort: under a kernel
// sandbox the write itself is denied) and prints the refusal. stdout stays
// clean.
func terminalRefuse(kind, project string, d termreq.Deps, tab string, r *termreq.Refusal) int {
	_ = termshare.AppendAccess(termshare.Access{
		Kind: kind, Project: project, Tab: tab, Result: termshare.ResultRefused, Reason: r.Reason,
		Requester:  termshare.Requester{Agent: d.Agent, Lane: d.Lane, Via: "cli"},
		Unattended: d.AgentRun,
	})
	fmt.Fprintf(os.Stderr, "commandem: terminal request refused (%s): %s\n", r.Reason, r.Detail)
	return 1
}

type terminalRequestJSON struct {
	ID      string `json:"id"`
	Outcome string `json:"outcome"`
	Tab     string `json:"tab"`
	Reason  string `json:"reason"`
	DryRun  bool   `json:"dry_run,omitempty"`
}

func printTerminalRequest(jsonOut bool, o terminalRequestJSON) {
	if jsonOut {
		emitJSON(map[string]any{"terminal_request": o})
		return
	}
	line := "Request " + o.ID + ": " + o.Outcome
	if o.DryRun {
		line = "Dry run: would stage a request (nothing was written)"
	}
	if o.Tab != "" {
		line += " in tab " + o.Tab
	}
	if o.Reason != "" {
		line += " (" + o.Reason + ")"
	}
	fmt.Println(line)
}

func cmdTerminalRequest(cmd *cobra.Command, kind string, args []string) int {
	accessKind := termshare.AccessRunRequest
	if kind == "type" {
		accessKind = termshare.AccessTypeRequest
	}
	d := termreq.DefaultDeps()
	// Step 1 runs before anything is read, so a refused run touches nothing.
	if d.Plugin || d.AgentRun {
		reason, why := termreq.ReasonUnattended, "an unattended agent run cannot stage terminal requests"
		if d.Plugin {
			reason, why = termreq.ReasonPlugin, "a plugin cannot stage terminal requests"
		}
		return terminalRefuse(accessKind, "", d, "", &termreq.Refusal{Reason: reason, Detail: why})
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	noWait, _ := cmd.Flags().GetBool("no-wait")
	waitRaw, _ := cmd.Flags().GetString("wait")
	tab, _ := cmd.Flags().GetString("tab")
	label, _ := cmd.Flags().GetString("label")
	enter, _ := cmd.Flags().GetBool("enter")
	wait, err := time.ParseDuration(waitRaw)
	if err != nil || wait < 0 {
		fmt.Fprintf(os.Stderr, "commandem: --wait %q is not a duration like 120s\n", waitRaw)
		return 2
	}
	if kind == "type" && tab == "" {
		fmt.Fprintln(os.Stderr, "commandem: terminal type needs --tab")
		return 2
	}
	if kind == "run" && (tab != "" || enter) {
		fmt.Fprintln(os.Stderr, "commandem: terminal run opens a new tab; --tab and --enter apply to type")
		return 2
	}
	pattern, text, code := terminalPatternAndText(cmd, args, true)
	if code != 0 {
		return code
	}
	var p *project.Project
	if p, code = resolveProject(pattern); code != 0 {
		return code
	}
	in := termreq.Input{Kind: kind, Project: p.Name, Root: p.WorkingDir, Tab: tab, Label: label, Text: text,
		Enter: enter, Restricted: terminalProjectRestricted(p.Name, p.WorkingDir)}
	req, refusal := termreq.Prepare(in, d)
	if refusal != nil {
		return terminalRefuse(accessKind, p.Name, d, tab, refusal)
	}
	now := d.Now()
	if refusal := termreq.Stage(req, now, dryRun); refusal != nil {
		return terminalRefuse(accessKind, p.Name, d, tab, refusal)
	}
	if dryRun {
		printTerminalRequest(jsonOut, terminalRequestJSON{Outcome: "pending", Tab: req.Tab, DryRun: true})
		return 0
	}
	origin := ""
	if kind == "type" {
		origin = d.Tab(p.Name, p.WorkingDir, tab).Origin
	}
	receipt := termshare.Access{
		Kind: accessKind, Project: p.Name, Tab: req.Tab, TabOrigin: origin, Result: termshare.ResultServed,
		Requester: termshare.Requester{Agent: req.Requester.Agent, Lane: req.Requester.Lane, Via: "cli", Verified: req.Requester.Verified},
	}
	_ = termshare.AppendAccess(receipt)
	out := terminalRequestJSON{ID: req.ID, Outcome: "pending", Tab: req.Tab}
	if noWait || wait == 0 {
		printTerminalRequest(jsonOut, out)
		return 0
	}
	fmt.Fprintf(os.Stderr, "commandem: request %s staged; waiting up to %s for the owner to decide\n", req.ID, wait)
	res := termreq.Wait(req, d, wait)
	out.Outcome, out.Reason = res.Outcome, res.Reason
	if res.Tab != "" {
		out.Tab = res.Tab
	}
	if res.Outcome == "allowed" {
		if why := termreq.AllowReason(req); why != "" {
			receipt.Reason = why
			_ = termshare.AppendAccess(receipt)
		}
	}
	printTerminalRequest(jsonOut, out)
	if res.Outcome != "allowed" {
		return 1
	}
	return 0
}
