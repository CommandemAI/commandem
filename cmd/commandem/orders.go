package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/teambrief"
)

// ordersHolder says which squadron member holds a stored Orders text.
type ordersHolder struct {
	Squadron string `json:"squadron"`
	Member   string `json:"member"`
	Role     string `json:"role,omitempty"`
}

// ordersView is one stored Orders as the verb prints it. Verified is true
// when the id equals the hash of the stored text, so the text is the exact
// bytes the id names.
type ordersView struct {
	ID        string         `json:"id"`
	CreatedAt string         `json:"created_at,omitempty"`
	Project   string         `json:"project,omitempty"`
	Verified  bool           `json:"verified"`
	Members   []ordersHolder `json:"members"`
	Text      string         `json:"text,omitempty"`
}

func ordersHolders() map[string][]ordersHolder {
	out := map[string][]ordersHolder{}
	sqs, _, _ := squadron.Open().ListReadOnly()
	for _, s := range sqs {
		for _, m := range s.Members {
			if m.BriefID != "" {
				out[m.BriefID] = append(out[m.BriefID], ordersHolder{Squadron: s.ID, Member: m.ID, Role: m.Role})
			}
		}
	}
	return out
}

func ordersFromStored(st teambrief.Stored, holders map[string][]ordersHolder, withText bool) ordersView {
	id, ok := teambrief.TextID(st.Text)
	v := ordersView{ID: st.ID, CreatedAt: st.CreatedAt, Project: st.Project, Verified: ok && id == st.ID, Members: holders[st.ID]}
	if v.Members == nil {
		v.Members = []ordersHolder{}
	}
	if withText {
		v.Text = st.Text
	}
	return v
}

// ordersResolveMember finds the Orders id held by a member: squadron may be
// "" to search every squadron.
func ordersResolveMember(squadronID, member string) (string, error) {
	sqs, _, err := squadron.Open().ListReadOnly()
	if err != nil {
		return "", err
	}
	var ids []string
	seen := map[string]bool{}
	found := false
	for _, s := range sqs {
		if squadronID != "" && s.ID != squadronID {
			continue
		}
		for _, m := range s.Members {
			if m.ID != member {
				continue
			}
			found = true
			if m.BriefID != "" && !seen[m.BriefID+"@"+s.ID] {
				seen[m.BriefID+"@"+s.ID] = true
				ids = append(ids, m.BriefID+"@"+s.ID)
			}
		}
	}
	switch {
	case !found:
		return "", fmt.Errorf("no member %q found; use `commandem squadron ls` or pass an Orders id (tb-...)", member)
	case len(ids) == 0:
		return "", fmt.Errorf("member %q has no stored Orders (none were sent to it)", member)
	case len(ids) > 1:
		return "", fmt.Errorf("member %q is in several squadrons (%s); pass the squadron id first", member, strings.Join(ids, ", "))
	}
	return strings.SplitN(ids[0], "@", 2)[0], nil
}

// cmdOrders is the thin verb: wiring over internal/teambrief's store.
func cmdOrders(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	bad := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 2
	}
	action := "ls"
	if len(args) > 0 {
		action = args[0]
		args = args[1:]
	}
	st := ordersStore()
	switch action {
	case "ls":
		if len(args) > 0 {
			return bad("orders ls takes no arguments")
		}
		all, skipped, err := st.List()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		holders := ordersHolders()
		views := make([]ordersView, 0, len(all))
		for _, s := range all {
			views = append(views, ordersFromStored(s, holders, false))
		}
		if jsonOut {
			return emitJSON(map[string]any{"orders_list": views})
		}
		if len(views) == 0 {
			fmt.Println("no Orders stored yet (template launches store each Orders text they send; see team_briefs)")
		}
		for _, v := range views {
			who := make([]string, 0, len(v.Members))
			for _, m := range v.Members {
				who = append(who, m.Squadron+"/"+m.Member)
			}
			fmt.Printf("%s  %s  %s  %s\n", v.ID, v.CreatedAt, v.Project, strings.Join(who, ","))
		}
		if skipped > 0 {
			fmt.Fprintf(os.Stderr, "commandem: %d unreadable Orders file(s) skipped\n", skipped)
		}
		return 0
	case "show":
		if len(args) < 1 || len(args) > 2 {
			return bad("usage: commandem orders show <id|member> or show <squadron> <member>")
		}
		var id string
		switch {
		case len(args) == 2:
			var err error
			if id, err = ordersResolveMember(args[0], args[1]); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
		case teambrief.IsID(args[0]):
			id = args[0]
		default:
			var err error
			if id, err = ordersResolveMember("", args[0]); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
		}
		got, err := st.Load(id)
		if errors.Is(err, teambrief.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "commandem: no stored Orders %s (never sent here, or the file was corrupt and is now quarantined)\n", id)
			return 1
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		v := ordersFromStored(*got, ordersHolders(), true)
		if jsonOut {
			return emitJSON(map[string]any{"orders": v})
		}
		fmt.Printf("orders %s  created %s  project %s  verified %v\n", v.ID, v.CreatedAt, v.Project, v.Verified)
		for _, m := range v.Members {
			fmt.Printf("held by %s/%s %s\n", m.Squadron, m.Member, m.Role)
		}
		fmt.Println()
		fmt.Print(strings.TrimRight(v.Text, "\n") + "\n")
		return 0
	}
	return bad("unknown orders action %q (ls, show)", action)
}
