package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/launchd"
)

// A DAILY HEALTH CHECKUP FOR THE CLIs COMMANDEM DEPENDS ON.
//
// Commandem is the layer ABOVE the agents: it does not implement them, it drives
// them. That makes their CLIs load-bearing external contracts, and on 2026-09-06
// three separate drifts cost real debugging time in one session:
//
//   - claude 2.1.263 added a `tool_progress` stream event the proxy did not know,
//     so chat showed "unrecognized event ... some updates may be missing".
//   - codex was 18 minor versions behind (0.135.0 vs 0.153.4) and could no longer
//     DECODE the models response, leaving the account on a previous-generation
//     model without any visible error.
//   - the gemini AI Studio key was quota-exhausted and every call returned 429,
//     which a harness silently scored as a model refusal.
//
// Each was found by hand, late. `claude-check` already watched ONE of them; this
// generalizes it to the whole dependency set, adds a LIVE canary (a CLI that is
// installed and current can still be broken), and installs as a daily job.
type cliReport struct {
	Name      string `json:"name"`
	Installed string `json:"installed,omitempty"`
	Latest    string `json:"latest,omitempty"`
	Behind    bool   `json:"behind"`
	Status    string `json:"status"` // ok | behind | missing | degraded
	Note      string `json:"note,omitempty"`
	// Additive (2026-09-25): how the CLI was installed and the exact command
	// `clis --update` would run for it (empty when the method is unknown).
	InstallMethod string `json:"install_method,omitempty"`
	UpdateCommand string `json:"update_command,omitempty"`
}

// npmPkg maps each agent CLI to its published package, the authoritative source
// for "what is current" (same reasoning as claudeNPMLatestURL).
var cliNPMPkg = map[string]string{
	"claude": "@anthropic-ai/claude-code",
	"codex":  "@openai/codex",
	"gemini": "@google/gemini-cli",
}

var cliVersionRE = regexp.MustCompile(`(\d+\.\d+\.\d+)`)

// cliInstalledVersion runs `<bin> --version` and pulls the first x.y.z out of it.
// Each CLI formats differently ("codex-cli 0.135.0", "gh version 2.x.y (...)"),
// so a regex beats parsing four bespoke formats.
func cliInstalledVersion(bin string) string {
	ctxBin, err := exec.LookPath(bin)
	if err != nil {
		return ""
	}
	cmd := exec.Command(ctxBin, "--version")
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return ""
	}
	if m := cliVersionRE.FindStringSubmatch(string(out)); len(m) > 1 {
		return m[1]
	}
	return ""
}

// cliCanary is the CHEAP liveness probe -- the part a version check cannot do.
// codex was installed AND resolvable while silently failing to decode its own
// models response; only touching it surfaced that.
func cliCanary(name string) string {
	switch name {
	case "claude":
		return claudeCanary()
	case "codex":
		return codexAuthNote(context.Background())
	case "gemini":
		// Checked before quota exhaustion: this is a distinct, non-transient
		// account-tier rejection (consumer Google OAuth no longer eligible
		// for the CLI's free tier), not a rate limit -- retrying it does
		// nothing. See docs/known-limitations.md.
		if ineligible, at := agents.GeminiIneligibleObservation(); ineligible {
			return "observed IneligibleTierError at " + at.UTC().Format(time.RFC3339) + " (consumer Google OAuth rejected for this CLI's free tier; migrate to Antigravity or set GEMINI_API_KEY/GOOGLE_AI_STUDIO_API_KEY)"
		}
		if exhausted, at := agents.GeminiQuotaObservation(); exhausted {
			return "observed 429 exhaustion at " + at.UTC().Format(time.RFC3339) + " (may be transient; retry to refresh)"
		}
		if os.Getenv("GEMINI_API_KEY") == "" &&
			os.Getenv("GOOGLE_AI_STUDIO_API_KEY") == "" &&
			os.Getenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY") == "" {
			return "no API key in env (headless calls will fail)"
		}
	case "gh":
		if err := exec.Command("gh", "auth", "status").Run(); err != nil {
			return "not authenticated (gh auth login)"
		}
	}
	return ""
}

// codexAuthNote probes codex's REAL login state via `codex login status`
// instead of guessing from a hardcoded $HOME/.codex/auth.json path -- unit
// Q4 (docs/design-accounts-wizard.md): that path check silently lied
// whenever CODEX_HOME pointed elsewhere (an exported override, or a
// Commandem-managed `account --agent codex` profile), either reporting
// "not logged in" for an account that was actually logged in under its own
// home, or missing a real logout under the default home. It now checks
// EVERY registered Commandem codex Profile (agentaccount.List always
// includes "default"), each against its OWN resolved home -- so both an
// ambient CODEX_HOME and a named profile are honored -- via
// codexbin.CommandAt, the same env-isolation seam `account`/`model
// --check-account` already use. A short per-profile timeout keeps one
// hung CLI from stalling the whole daily checkup.
func codexAuthNote(ctx context.Context) string {
	if codexbin.Path() == "" {
		return "" // not installed at all; cliInstalledVersion already marks Status "missing"
	}
	profiles, err := agentaccount.List("codex")
	if err != nil || len(profiles) == 0 {
		profiles = []agentaccount.Profile{{Name: agentaccount.DefaultName}}
	}
	var notLoggedIn []string
	for _, p := range profiles {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		out, runErr := codexbin.CommandAt(probeCtx, p.RuntimeHome("codex"), "login", "status").CombinedOutput()
		cancel()
		if runErr != nil || !strings.Contains(strings.ToLower(string(out)), "logged in") {
			notLoggedIn = append(notLoggedIn, p.Name)
		}
	}
	switch {
	case len(notLoggedIn) == 0:
		return ""
	case len(notLoggedIn) == 1 && notLoggedIn[0] == agentaccount.DefaultName:
		return "not logged in (codex login)"
	default:
		return "not logged in for profile(s) " + strings.Join(notLoggedIn, ", ") +
			" (codex login, or account --agent codex login <name>)"
	}
}

// claudeCanary answers "can an unattended claude run authenticate right now?".
// `claude auth status` cannot: it kept reporting loggedIn while every run failed
// with "OAuth session expired and could not be refreshed" (2026-09-23). So it
// first reads the evidence runs already produced, then makes one tiny live call.
func claudeCanary() string {
	if note := recentClaudeAuthFailure(6 * time.Hour); note != "" {
		return note
	}
	bin := claudebin.Path()
	if bin == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	probe := exec.CommandContext(ctx, bin, "-p", "Reply with the single word ok.",
		"--model", "haiku", "--max-turns", "1", "--output-format", "json",
		"--no-session-persistence")
	probe.Env = claudebin.CleanEnv()
	out, err := probe.CombinedOutput()
	return classifyClaudeProbe(out, err, ctx.Err())
}

// classifyClaudeProbe is the pure half of claudeCanary. claude -p reports
// failures with is_error (and prose in result) even on subtype "success", so
// the exit code alone is not the verdict.
func classifyClaudeProbe(out []byte, runErr, ctxErr error) string {
	var res struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	parsed := json.Unmarshal(lastJSONLine(out), &res) == nil
	text := strings.TrimSpace(string(out))
	if parsed {
		text = res.Result
	}
	if agents.IsAuthFailure(string(out)) {
		return "sign-in expired: " + agents.SignInFix("claude")
	}
	if ctxErr != nil {
		return "live probe timed out (claude did not answer in 60s)"
	}
	if runErr != nil || !parsed || res.IsError {
		if len(text) > 160 {
			text = text[:160] + "..."
		}
		return "live probe failed: " + text
	}
	return ""
}

func lastJSONLine(out []byte) []byte {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "{") {
			return []byte(l)
		}
	}
	return nil
}

// recentClaudeAuthFailure reports a claude run that failed on sign-in within
// window, unless a later claude run succeeded (the sign-in was since fixed).
func recentClaudeAuthFailure(window time.Duration) string {
	store, err := agents.LoadStore()
	if err != nil {
		return ""
	}
	var lastFail, lastOK time.Time
	for _, r := range store.ListRuns() {
		if r.Agent != "" && r.Agent != "claude" {
			continue
		}
		switch {
		case r.Phase == agents.Failed && agents.IsAuthFailure(r.Err) && r.EndedAt.After(lastFail):
			lastFail = r.EndedAt
		case r.Phase == agents.Done && r.EndedAt.After(lastOK):
			lastOK = r.EndedAt
		}
	}
	if lastFail.IsZero() || time.Since(lastFail) > window || lastOK.After(lastFail) {
		return ""
	}
	return "runs failing on sign-in since " + lastFail.Local().Format("15:04") + ": " + agents.SignInFix("claude")
}

func cmdCLIs(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	notify, _ := cmd.Flags().GetBool("notify")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	intervalStr, _ := cmd.Flags().GetString("interval")
	update, _ := cmd.Flags().GetBool("update")
	yes, _ := cmd.Flags().GetBool("yes")
	dryRun, _ := cmd.Flags().GetBool("dry-run")

	if uninstall {
		if err := launchd.CLIsUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println("commandem: CLI health checkup removed.")
		return 0
	}
	if install {
		d, err := time.ParseDuration(intervalStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: bad --interval %q: %v\n", intervalStr, err)
			return 2
		}
		if d < time.Hour {
			d = time.Hour // floor: CLIs ship at most a few times a day
		}
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if err := launchd.CLIsInstall(bin, int(d.Seconds())); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		p, _ := launchd.CLIsPlistPath()
		fmt.Printf("commandem: installed CLI health checkup (every %s, notifies on drift).\n  %s\n", d, p)
		return 0
	}

	names := []string{"claude", "codex", "gemini", "gh"}
	reports := make([]cliReport, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func(i int, n string) {
			defer wg.Done()
			r := cliReport{Name: n}
			if n == "claude" {
				r.Installed = claudebin.InstalledVersion()
			} else {
				r.Installed = cliInstalledVersion(n)
			}
			if pkg, ok := cliNPMPkg[n]; ok && r.Installed != "" {
				if l, err := latestNPMVersion(pkg); err == nil {
					r.Latest = l
					r.Behind = compareSemver(l, r.Installed) > 0
				}
			}
			r.Note = cliCanary(n)
			if inst := resolveCLIInstall(n); inst.Method != "unknown" {
				r.InstallMethod, r.UpdateCommand = inst.Method, inst.display()
			}
			switch {
			case r.Installed == "":
				r.Status = "missing"
			case r.Note != "":
				r.Status = "degraded"
			case r.Behind:
				r.Status = "behind"
			default:
				r.Status = "ok"
			}
			reports[i] = r
		}(i, n)
	}
	wg.Wait()

	if jsonOut {
		out, _ := json.MarshalIndent(map[string]any{"clis": reports}, "", "  ")
		fmt.Println(string(out))
	} else {
		fmt.Println("CLI health checkup (commandem drives these; their contracts are external):")
		fmt.Println()
		for _, r := range reports {
			mark := map[string]string{"ok": "[ok]", "behind": "[ !]", "missing": "[--]", "degraded": "[ !]"}[r.Status]
			line := fmt.Sprintf("  %-4s %-8s %s", mark, r.Name, r.Installed)
			if r.Behind {
				line += fmt.Sprintf("  ->  %s available", r.Latest)
			} else if r.Status == "ok" {
				line += "  (current)"
			}
			fmt.Println(line)
			if r.Note != "" {
				fmt.Printf("            %s\n", r.Note)
			}
		}
		fmt.Println()
		fmt.Println("  A CLI several versions behind can silently lose capability: codex 0.135")
		fmt.Println("  could not decode its own models response and stayed on a previous-gen model.")
	}

	if update || dryRun || len(args) > 0 {
		if rc := runCLIUpdates(reports, args, yes, dryRun || !update); rc != 0 {
			return rc
		}
	}

	if notify {
		var drift []string
		for _, r := range reports {
			if r.Behind {
				drift = append(drift, fmt.Sprintf("%s %s->%s", r.Name, r.Installed, r.Latest))
			} else if r.Status == "degraded" {
				drift = append(drift, r.Name+": "+r.Note)
			}
		}
		if len(drift) > 0 {
			err := sendNotification("CLI health", strings.Join(drift, "; "))
			interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "cli-health", notificationSurface(), err)
		}
	}
	return 0
}
