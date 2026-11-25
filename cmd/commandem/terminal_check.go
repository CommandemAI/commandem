package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/termreq"
	"github.com/spf13/cobra"
)

// cmdTerminalCheck is `terminal check <pattern> [--source S] [--tab ID |
// --request RID] -- CMD`. It only classifies and never writes, so it is
// allowed under an agent run: the app calls it before each click and before
// each auto-allow, and agents may ask what would happen.
func cmdTerminalCheck(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	tab, _ := cmd.Flags().GetString("tab")
	source, _ := cmd.Flags().GetString("source")
	rid, _ := cmd.Flags().GetString("request")
	if source == "" {
		source = "chat"
	}
	if source != "chat" && source != "repo" && source != "saved" {
		fmt.Fprintf(os.Stderr, "commandem: --source must be chat, repo or saved (got %q)\n", source)
		return 2
	}
	if rid != "" && tab != "" {
		fmt.Fprintln(os.Stderr, "commandem: --request and --tab do not combine; the request names its tab")
		return 2
	}
	pattern, text, code := terminalPatternAndText(cmd, args, rid == "")
	if code != 0 {
		return code
	}
	var p *project.Project
	if p, code = resolveProject(pattern); code != 0 {
		return code
	}
	d := termreq.DefaultDeps()
	var res termreq.CheckResult
	if rid != "" {
		if text != "" {
			fmt.Fprintln(os.Stderr, "commandem: --request judges the staged text; do not pass text after `--`")
			return 2
		}
		req, err := termreq.Load(rid)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: terminal check: %v\n", err)
			return 1
		}
		if req.Project != p.Name {
			fmt.Fprintf(os.Stderr, "commandem: terminal check: request %s belongs to another project\n", rid)
			return 1
		}
		res = termreq.CheckRequest(req, p.Name, p.WorkingDir, terminalProjectRestricted(p.Name, p.WorkingDir), d)
	} else {
		res = termreq.Check(termreq.CheckInput{Project: p.Name, Root: p.WorkingDir, Text: text, Source: source, Tab: tab}, d)
	}
	if jsonOut {
		return emitJSON(map[string]any{"terminal_check": res})
	}
	fmt.Printf("%s", res.Action)
	if len(res.Reasons) > 0 {
		fmt.Printf(" (%s)", strings.Join(res.Reasons, ", "))
	}
	fmt.Println()
	return 0
}
