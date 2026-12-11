package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/decisions"
	"github.com/spf13/cobra"
)

// cmdDecision is `commandem decision [record|forget]`: the thin shell over
// internal/decisions. `record` is the one writer every shell calls (a row as
// JSON on stdin); `forget` deletes rows after a prompt. An unattended agent run
// or plugin may do neither: the log is the owner's own decisions.
func cmdDecision(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	path := decisions.Path()
	if path == "" {
		fmt.Fprintln(os.Stderr, "commandem: cannot resolve the support directory.")
		return 1
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem decision [record|forget]")
		return 2
	}
	if decisions.InAgentContext() || os.Getenv("COMMANDEM_PLUGIN") != "" {
		fmt.Fprintf(os.Stderr, "commandem: decision %s is refused inside an agent run, a chat tab's agent or a plugin; only the owner's own actions are recorded.\n", args[0])
		return 2
	}
	switch args[0] {
	case "record":
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading the decision: %v\n", err)
			return 1
		}
		var d decisions.Decision
		if err := json.Unmarshal(b, &d); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: the decision is not valid JSON: %v\n", err)
			return 2
		}
		if p, _ := cmd.Flags().GetString("privacy"); p != "" {
			d.Privacy = p
		}
		got, wrote, err := decisions.Record(d, cliDecisionOrigin())
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if !wrote {
			why := decisions.Suppressed(d.Privacy)
			if jsonOut {
				return printJSON(map[string]any{"skipped": why})
			}
			fmt.Printf("not recorded (%s)\n", why)
			return 0
		}
		if jsonOut {
			return printJSON(map[string]any{"recorded": got})
		}
		fmt.Printf("recorded %s\n", got.ID)
		return 0
	case "forget":
		id, _ := cmd.Flags().GetString("id")
		sinceRaw, _ := cmd.Flags().GetString("since")
		all, _ := cmd.Flags().GetBool("all")
		yes, _ := cmd.Flags().GetBool("yes")
		spec := decisions.ForgetSpec{ID: id, All: all}
		if sinceRaw != "" {
			ts, err := parseDecisionSince(sinceRaw)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 2
			}
			spec.Since = ts
		}
		if id == "" && sinceRaw == "" && !all {
			fmt.Fprintln(os.Stderr, "commandem: name what to forget: --id, --since or --all.")
			return 2
		}
		if !yes {
			fmt.Fprint(os.Stderr, "Delete the selected decisions from the local log? This cannot be undone. [y/N] ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				fmt.Fprintln(os.Stderr, "commandem: nothing deleted.")
				return 1
			}
		}
		n, err := decisions.Forget(path, spec)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if jsonOut {
			return printJSON(map[string]any{"forgotten": n})
		}
		fmt.Printf("forgot %d decisions\n", n)
		return 0
	}
	fmt.Fprintln(os.Stderr, "commandem: usage: commandem decision [record|forget]")
	return 2
}

// parseDecisionSince accepts an RFC 3339 time, a date (YYYY-MM-DD, UTC) or a
// Go duration back from now ("72h").
func parseDecisionSince(s string) (time.Time, error) {
	if ts, err := time.Parse(time.RFC3339, s); err == nil {
		return ts, nil
	}
	if ts, err := time.Parse("2006-01-02", s); err == nil {
		return ts, nil
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return time.Now().Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("--since %q: use a date (2026-12-10), an RFC 3339 time or a duration (72h)", s)
}

// cliDecisionOrigin: a terminal is "tty"; a piped caller (the macOS app) cannot
// prove who it is, so its rows say so.
func cliDecisionOrigin() string {
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		return decisions.OriginTTY
	}
	return decisions.OriginApp
}
