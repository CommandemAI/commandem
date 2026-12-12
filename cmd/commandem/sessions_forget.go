package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/chatcopy"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// cmdSessionsForget implements `sessions --forget-copy`: delete the
// Commandem-kept copy of chat history (internal/chatcopy) for one saved session
// or for every session of one agent. Copies are keyed by agent and session id,
// not by project, so no <pattern> is taken. The agent's own session files are
// never touched. See the chat fallback copy design note (internal).
func cmdSessionsForget(cmd *cobra.Command, args []string) int {
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return code
	}
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return fail(1, "`sessions --forget-copy` is refused inside an unattended agent run; it deletes saved chat history. Run it yourself.")
	}
	if len(args) > 0 {
		return fail(2, "--forget-copy takes no project pattern: kept copies are keyed by agent and session id, not by project")
	}
	if !cmd.Flags().Changed("agent") {
		return fail(2, "--forget-copy needs --agent (grok, copilot, muse, or an acp:<name> agent)")
	}
	agent, _ := cmd.Flags().GetString("agent")
	session, _ := cmd.Flags().GetString("session")
	all, _ := cmd.Flags().GetBool("all")
	yes, _ := cmd.Flags().GetBool("yes")
	jsonOut, _ := cmd.Flags().GetBool("json")
	agent = strings.ToLower(strings.TrimSpace(agent))
	if agent == "copilot" {
		agent = "acp:copilot" // the chat engine's name for the Copilot preset
	}
	if !chatcopy.Eligible(agent) {
		return fail(2, "no copy is kept for %s: it reads its own session files", agent)
	}
	if all == (session != "") {
		return fail(2, "--forget-copy needs exactly one of --session ID or --all")
	}
	sup := support.Dir()
	if _, err := chatcopy.SessionPath(sup, agent, orDefault(session, "x")); err != nil {
		return fail(2, "invalid agent %q or session id %q: use a plain agent name (grok, copilot, muse, acp:<name>) and the session id as listed", agent, session)
	}
	if !all {
		path, _ := chatcopy.SessionPath(sup, agent, session)
		if _, err := os.Stat(path); err != nil {
			if _, cerr := os.Stat(path + ".corrupt"); cerr != nil {
				return fail(1, "no kept copy for %s session %s", agent, session)
			}
		}
	}
	if !yes {
		target := fmt.Sprintf("the kept copy of %s session %s", agent, session)
		if all {
			target = fmt.Sprintf("every kept copy for %s", agent)
		}
		fmt.Fprintf(os.Stderr, "Forget %s? The agent's own history is not touched. [y/N] ", target)
		if !confirmYes() {
			fmt.Fprintln(os.Stderr, "Aborted.")
			return 1
		}
	}
	removed := 0
	if all {
		n, err := chatcopy.DeleteAgent(sup, agent)
		if err != nil {
			return fail(1, "%v", err)
		}
		removed = n
	} else {
		ok, err := chatcopy.Delete(sup, agent, session)
		if err != nil {
			return fail(1, "%v", err)
		}
		if ok {
			removed = 1
		}
	}
	if jsonOut {
		forgot := map[string]any{"agent": agent, "all": all, "sessions_removed": removed}
		if !all {
			forgot["session"] = session
		}
		return emitJSON(map[string]any{"forgot": forgot})
	}
	if all {
		fmt.Printf("Forgot %d kept %s for %s.\n", removed, forgetPlural(removed, "copy", "copies"), agent)
	} else {
		fmt.Printf("Forgot the kept copy of %s session %s.\n", agent, session)
	}
	return 0
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func forgetPlural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
