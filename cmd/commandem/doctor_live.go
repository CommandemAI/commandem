package main

// `commandem doctor --live [<provider>] [--account <name>] [--yes] [--dry-run]`
// runs ONE tiny real turn per signed-in account and checks the model, one
// read-only tool call and the account home (internal/doctorlive). It spends
// real provider quota, so it is owner-only: refused inside an unattended agent
// run or a plugin, prompted unless --yes, and tripwired against tests and CI.

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/doctorlive"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/setupstate"
)

// Seams for tests: the runner, the terminal check and the confirmation input.
var (
	doctorLiveRunner  doctorlive.Runner = doctorlive.AgentsRunner{}
	doctorLiveIsTTY                     = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	doctorLiveConfirm io.Reader         = os.Stdin
	doctorLiveGoTest                    = testing.Testing
)

// doctorLiveEffect reports whether args invoke the spend-capable live mode.
func doctorLiveEffect(args []string) bool {
	return firstPositional(args) == "doctor" && argsHaveFlag(args, "live")
}

func doctorLiveUsage(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
	return 2
}

func cmdDoctorLive(cmd *cobra.Command, args []string) int {
	// Checked again here: the top-level gate runs on raw argv, an in-process
	// caller never passes through it.
	if err := doctorlive.RefuseUnattended(os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: "+err.Error())
		return 1
	}
	fl := cmd.Flags()
	for _, name := range []string{"deps", "missions", "owner-eye", "links", "apply", "attribution"} {
		if v, _ := fl.GetBool(name); v {
			return doctorLiveUsage("doctor --live cannot be combined with --%s", name)
		}
	}
	asJSON, _ := fl.GetBool("json")
	yes, _ := fl.GetBool("yes")
	dryRun, _ := fl.GetBool("dry-run")
	account, _ := fl.GetString("account")
	if len(args) > 1 {
		return doctorLiveUsage("doctor --live takes at most one provider, got %d arguments", len(args))
	}
	providers := doctorlive.Providers
	if len(args) == 1 {
		p, err := doctorlive.ValidateProvider(args[0])
		if err != nil {
			return doctorLiveUsage("%v", err)
		}
		providers = []string{p}
	} else if fl.Changed("account") {
		return doctorLiveUsage("--account needs a provider: commandem doctor --live <provider> --account <name>")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Tripwire first: the sign-in probes execute the provider binary too.
	exes := map[string]string{}
	for _, p := range providers {
		exes[p] = doctorLiveExe(p)
		if err := doctorlive.CheckExecutable(p, exes[p], os.Getenv, doctorLiveGoTest()); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: "+err.Error())
			return 2
		}
	}
	cands, err := doctorLiveCandidates(ctx, providers, account, fl.Changed("account"), exes)
	if err != nil {
		return doctorLiveUsage("%v", err)
	}
	plan := doctorlive.BuildPlan(cands)

	notice := doctorlive.SpendNotice(plan.Turns)
	if len(plan.Turns) > 0 {
		// Stderr in every mode: the notice is the confirmation context, and a
		// refusal or a --json run keeps stdout clean.
		fmt.Fprint(os.Stderr, notice)
	}
	var rows []doctorlive.Row
	if len(plan.Turns) > 0 {
		if !dryRun && !yes {
			if !doctorLiveIsTTY() {
				fmt.Fprintln(os.Stderr, "commandem: refusing to spend quota without --yes (no terminal to confirm on); pass --yes, or --dry-run to list the turns")
				return 2
			}
			fmt.Fprint(os.Stderr, "Run these turns? [y/N] ")
			line, _ := bufio.NewReader(doctorLiveConfirm).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				fmt.Fprintln(os.Stderr, "commandem: canceled; nothing was run.")
				return 1
			}
		}
		rows = doctorlive.Execute(ctx, plan.Turns, doctorLiveRunner, doctorlive.Options{DryRun: dryRun})
	}
	rows = append(rows, plan.NotRun...)
	if asJSON {
		if code := emitJSON(doctorlive.NewReport(rows, dryRun)); code != 0 {
			return code
		}
	} else if len(rows) > 0 {
		fmt.Print(doctorlive.RenderTable(rows))
		if dryRun {
			for _, r := range rows {
				if r.Result == doctorlive.ResultPlanned && len(r.Argv) > 0 {
					fmt.Printf("  %s/%s argv: %s\n", r.Provider, r.Account, strings.Join(r.Argv, " "))
				}
			}
			fmt.Println("dry run: nothing was started and no quota was spent.")
		}
	} else {
		fmt.Println("doctor --live: no accounts to check.")
	}
	return doctorlive.ExitCode(rows)
}

func doctorLiveExe(provider string) string {
	switch provider {
	case "claude":
		return claudebin.Path()
	case "codex":
		return codexbin.Path()
	case "gemini":
		return geminibin.Path()
	case "antigravity":
		return antigravitybin.Path()
	case "grok":
		return grokbin.Path()
	}
	return ""
}

// doctorLiveCandidates lists accounts per provider with their sign-in
// evidence, the same evidence `account status` / `setup` use: the native status
// probe for Claude and Codex, the profile settings for Gemini, the credential
// file's presence for Grok. Antigravity has no status command, so its sign-in
// stays unknown.
func doctorLiveCandidates(ctx context.Context, providers []string, account string, accountGiven bool, exes map[string]string) ([]doctorlive.Candidate, error) {
	var out []doctorlive.Candidate
	for _, p := range providers {
		profiles, err := agentaccount.List(p)
		if err != nil {
			if p == "grok" || len(providers) > 1 {
				out = append(out, doctorlive.Candidate{Provider: p, Account: agentaccount.DefaultName, SignedIn: doctorlive.No, SignedNote: "account registry unavailable", Exe: exes[p]})
				continue
			}
			return nil, fmt.Errorf("%s accounts: %v", p, err)
		}
		if len(profiles) == 0 && !accountGiven {
			// Grok has no inherited default root: still say so, with the reason.
			out = append(out, doctorlive.Candidate{Provider: p, Account: agentaccount.DefaultName, SignedIn: doctorlive.No, SignedNote: "no state root selected", Exe: exes[p]})
			continue
		}
		defaultHome := ""
		for _, pr := range profiles {
			if strings.EqualFold(pr.Name, agentaccount.DefaultName) {
				defaultHome = pr.Home
			}
		}
		matched := false
		for _, pr := range profiles {
			if accountGiven && !strings.EqualFold(pr.Name, account) {
				continue
			}
			matched = true
			signed, note := doctorLiveSignedIn(ctx, p, pr)
			out = append(out, doctorlive.Candidate{
				Provider: p, Account: pr.Name, Named: !strings.EqualFold(pr.Name, agentaccount.DefaultName),
				RuntimeHome: pr.RuntimeHome(p), DefaultHome: defaultHome, SignedIn: signed, SignedNote: note, Exe: exes[p],
			})
		}
		if accountGiven && !matched {
			return nil, fmt.Errorf("%s account %q not found", p, account)
		}
	}
	return out, nil
}

func doctorLiveSignedIn(ctx context.Context, provider string, pr agentaccount.Profile) (string, string) {
	switch provider {
	case "claude", "codex":
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		res := setupstate.ProbeRunner{Timeout: 10 * time.Second}.Probe(ctx, setupstate.AgentProfile{Agent: provider, Profile: pr})
		switch {
		case res.LoggedIn != nil && *res.LoggedIn:
			return doctorlive.Yes, ""
		case res.LoggedIn != nil:
			return doctorlive.No, "native status reports signed out"
		}
		return doctorlive.Unknown, "native status did not say"
	case "gemini":
		res := setupstate.ProbeRunner{}.Probe(ctx, setupstate.AgentProfile{Agent: provider, Profile: pr})
		if res.Configured != nil && *res.Configured {
			return doctorlive.Yes, ""
		}
		return doctorlive.No, "no sign-in method configured in this account's settings"
	case "grok":
		st := agentaccount.GrokStatus(pr.RuntimeHome("grok"))
		if st.LoggedIn != nil && *st.LoggedIn {
			return doctorlive.Yes, ""
		}
		return doctorlive.No, "no credential file"
	}
	return doctorlive.Unknown, "no status command"
}
