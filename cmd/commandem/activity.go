package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdActivity prints the cross-project activity feed -- git commits, finished
// agent runs, check transitions, and deploys, newest first. It backs the
// menubar home feed (--json) and is useful standalone as a "what happened
// across my projects" glance. An optional <pattern> scopes it to one project.
func cmdActivity(cmd *cobra.Command, args []string) int {
	limit, _ := cmd.Flags().GetInt("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(args) > 0 {
		cfg, code := resolveConfig(args[0])
		if cfg == nil {
			return code
		}
		configs = []registry.ProjectConfig{*cfg}
	}

	events := activity.Gather(configs, limit)

	if jsonOut {
		return emitJSON(map[string]any{"events": events, "count": len(events)})
	}

	if len(events) == 0 {
		fmt.Println("No recent activity.")
		return 0
	}
	for _, e := range events {
		ok := "  "
		if e.OK != nil {
			if *e.OK {
				ok = "ok "
			} else {
				ok = "x  "
			}
		}
		title := e.Title
		// When the event has a web view (a GitHub commit page), wrap the title
		// in an OSC-8 hyperlink so a modern terminal makes it clickable -- the
		// "link to view the commit" without widening the line. Terminals that
		// don't support OSC-8 just show the title (the escape is invisible).
		if e.URL != "" {
			title = osc8(e.URL, e.Title)
		}
		fmt.Printf("%-4s  %-14s  %-7s %s%s\n",
			relTime(e.TS), clip(e.Project, 14), e.Kind, ok, title)
	}
	return 0
}

// osc8 wraps text in an OSC-8 terminal hyperlink escape. Supported by iTerm2,
// modern Terminal.app, VS Code's terminal, WezTerm, etc.; ignored elsewhere.
func osc8(url, text string) string {
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// relTime renders an age like "2m" / "3h" / "5d" for the feed.
func relTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "."
}
