package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/launchd"
)

// claudeNPMLatestURL is the authoritative, unauthenticated source for
// the published claude CLI version (more reliable than scraping the
// website). The `latest` dist-tag document carries {"version": "..."}.
const claudeNPMLatestURL = "https://registry.npmjs.org/@anthropic-ai/claude-code/latest"

// cmdClaudeCheck compares the installed claude CLI against the latest
// published version and (optionally) notifies / installs a periodic
// launchd timer. commandem pins which claude it runs (claudebin), and the
// PreToolUse hook + stream-json contract are version-sensitive, so
// knowing when claude moves is genuinely useful.
func cmdClaudeCheck(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	notify, _ := cmd.Flags().GetBool("notify")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	intervalStr, _ := cmd.Flags().GetString("interval")

	if uninstall {
		if err := launchd.ClaudeCheckUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println("commandem: claude-version watcher removed.")
		return 0
	}
	if install {
		d, err := time.ParseDuration(intervalStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: bad --interval %q: %v\n", intervalStr, err)
			return 2
		}
		if d < 15*time.Minute {
			d = 15 * time.Minute // floor: new CLI versions ship a few times/day at most
		}
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if err := launchd.ClaudeCheckInstall(bin, int(d.Seconds())); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		p, _ := launchd.ClaudeCheckPlistPath()
		fmt.Printf("commandem: installed claude-version watcher (checks every %s, notifies on update).\n  %s\n", d, p)
		return 0
	}

	installed := claudebin.InstalledVersion()
	latest, err := latestClaudeVersion()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: check latest claude version: %v\n", err)
		return 1
	}
	newer := installed != "" && compareSemver(latest, installed) > 0

	if jsonOut {
		out, _ := json.MarshalIndent(map[string]any{
			"installed": installed, "latest": latest, "update_available": newer,
		}, "", "  ")
		fmt.Println(string(out))
	} else if installed == "" {
		fmt.Printf("claude: not found (latest published is %s).\n", latest)
	} else if newer {
		fmt.Printf("claude: %s installed, %s available.  Update with: claude update\n", installed, latest)
	} else {
		fmt.Printf("claude: %s (up to date).\n", installed)
	}

	if notify && newer {
		err := sendNotification("Claude CLI",
			fmt.Sprintf("v%s available (you have %s). Run: claude update", latest, installed))
		interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "claude-version", notificationSurface(), err)
	}
	return 0
}

// latestClaudeVersion fetches the latest published CLI version from npm.
func latestClaudeVersion() (string, error) {
	return latestNPMVersion("@anthropic-ai/claude-code")
}

// latestNPMVersion reads a package's `latest` dist-tag. Shared by claude-check
// and the all-CLI health checkup (`commandem clis`).
func latestNPMVersion(pkg string) (string, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get("https://registry.npmjs.org/" + pkg + "/latest")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("npm registry returned %d", resp.StatusCode)
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return "", err
	}
	if v.Version == "" {
		return "", fmt.Errorf("no version in npm response")
	}
	return v.Version, nil
}

// compareSemver compares dotted numeric versions: -1 if a<b, 0 if equal,
// 1 if a>b. Non-numeric or missing segments count as 0 — enough for the
// x.y.z CLI scheme.
func compareSemver(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		var ai, bi int
		if i < len(as) {
			ai, _ = strconv.Atoi(strings.TrimSpace(as[i]))
		}
		if i < len(bs) {
			bi, _ = strconv.Atoi(strings.TrimSpace(bs[i]))
		}
		if ai != bi {
			if ai < bi {
				return -1
			}
			return 1
		}
	}
	return 0
}
