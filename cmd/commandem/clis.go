package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/claudebin"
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
	case "codex":
		if _, err := os.Stat(os.ExpandEnv("$HOME/.codex/auth.json")); err != nil {
			return "not logged in (codex login)"
		}
	case "gemini":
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

func cmdCLIs(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	notify, _ := cmd.Flags().GetBool("notify")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	intervalStr, _ := cmd.Flags().GetString("interval")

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
			_ = sendNotification("CLI health", strings.Join(drift, "; "))
		}
	}
	return 0
}
