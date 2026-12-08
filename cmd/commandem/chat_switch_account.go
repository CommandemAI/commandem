package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/support"
)

// switchAccountSelf reports whether the calling process belongs to the lane at
// address (a lane switching its own account). A var so tests can pin it.
var switchAccountSelf = func(address string) bool {
	caller, err := laneid.ObserveControlCaller(filepath.Join(support.Dir(), "chat_processes.json"), os.Getpid())
	return err == nil && caller.Lane != nil && caller.Lane.Address != nil && *caller.Lane.Address == address
}

func chatSwitchAccountCommand() *cobra.Command {
	return leafCobra("switch-account [flags] <lane> <account>",
		"Move one live chat lane to another account: the app restarts its proxy on that account and resumes the session, without relaunching.",
		func(fs *pflag.FlagSet) {
			fs.String("reason", "", "Why (one line, shown in the chat).")
			fs.Bool("force", false, "Interrupt a running turn instead of refusing.")
			fs.Bool("json", false, "Emit machine-readable JSON.")
		}, cmdChatSwitchAccount)
}

// cmdChatSwitchAccount stages a switch-account command for one live lane
// (Mission m-1b9e9163). The lane may ask for itself; the owner at a terminal,
// the Admiral and the Coordinator may ask for any lane. An unattended agent
// run needs the owner's agent_account_switch setting; a plugin never can.
func cmdChatSwitchAccount(cmd *cobra.Command, args []string) int {
	refuse := func(msg string) int {
		fmt.Fprintf(os.Stderr, "commandem: chat switch-account: %s. Nothing was staged.\n", msg)
		return 2
	}
	if len(args) != 2 {
		return refuse("usage: commandem chat switch-account <provider@UUID|@name> <account>")
	}
	if os.Getenv("COMMANDEM_PLUGIN") != "" || os.Getenv("POLARIS_PLUGIN") != "" {
		return refuse("refused inside a plugin")
	}
	agentRun := os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("POLARIS_AGENT_RUN") != ""
	if agentRun {
		prefs, err := support.LoadPreferences()
		if err != nil || !prefs.AgentAccountSwitch {
			return refuse("refused inside an unattended agent run unless the owner sets `commandem prefs agent_account_switch true`")
		}
	}
	reason, _ := cmd.Flags().GetString("reason")
	reason = strings.TrimSpace(reason)
	if strings.ContainsAny(reason, "\r\n") || len([]rune(reason)) > 200 {
		return refuse("--reason must be one line of at most 200 characters")
	}
	force, _ := cmd.Flags().GetBool("force")

	address := args[0]
	if strings.HasPrefix(address, "@") {
		live, err := liveAddressForLaneName(address)
		if err != nil {
			return refuse(fmt.Sprintf("%s has no single live lane: %v", address, err))
		}
		address = live
	}
	if !announce.ValidLaneAddress(address) {
		return refuse("needs one live lane: provider@UUID or @name")
	}
	lane, err := switchAccountLane(address)
	if err != nil {
		return refuse(err.Error())
	}
	agent, project := deref(lane.Agent), deref(lane.Project)
	if agent == "" || project == "" {
		return refuse("the lane's ledger row names no agent or project")
	}
	if !agentaccount.Supports(agent) {
		return refuse(fmt.Sprintf("%s has no named accounts", agent))
	}
	target, err := agentaccount.Resolve(agent, args[1])
	if err != nil {
		return refuse(err.Error())
	}
	current := deref(lane.Account)
	if current == "" {
		current = agentaccount.DefaultName
	}
	if strings.EqualFold(current, target.Name) {
		return refuse(fmt.Sprintf("the lane is already on account %s", target.Name))
	}

	origin := "agent-run"
	if !agentRun {
		if switchAccountSelf(address) {
			origin = "lane"
		} else {
			o, aerr := announceReloadAuthority()
			if aerr != nil {
				return refuse(aerr.Error() + " (or the lane itself)")
			}
			origin = string(o)
		}
	}
	rec := announce.Record{
		ID: newAnnounceID(), Project: project, Message: "/switch-account " + target.Name,
		Command: announce.CommandSwitchAccount, Account: target.Name, To: address,
		Reason: reason, Force: force,
	}
	if err := announce.Write(rec); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: stage %s: %v\n", project, err)
		return 1
	}
	if j, _ := cmd.Flags().GetBool("json"); j {
		return emitJSON(map[string]any{"switch_account": map[string]any{
			"id": rec.ID, "lane": address, "project": project, "agent": agent,
			"account": target.Name, "from": current, "origin": origin, "reason": reason, "force": force,
		}})
	}
	fmt.Printf("Staged a switch of %s (%s) from account %s to %s.\n  %s\n", address, project, current, target.Name, rec.ID)
	fmt.Println("The menubar app restarts that chat on the new account and resumes its session (refused while a turn runs unless --force) and says so in the chat. Inspect with `commandem announce --history`.")
	return 0
}

func switchAccountLane(address string) (chatlanes.Entry, error) {
	snap, err := chatlanes.Read(filepath.Join(support.Dir(), "chat_processes.json"))
	if err != nil {
		return chatlanes.Entry{}, err
	}
	var found *chatlanes.Entry
	for i := range snap.Lanes {
		if snap.Lanes[i].Address != nil && *snap.Lanes[i].Address == address {
			if found != nil {
				return chatlanes.Entry{}, errors.New("more than one ledger row for that lane")
			}
			found = &snap.Lanes[i]
		}
	}
	if found == nil {
		return chatlanes.Entry{}, fmt.Errorf("no live lane %s", address)
	}
	return *found, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}
