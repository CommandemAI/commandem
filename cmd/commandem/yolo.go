package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/timedgrant"
)

// yoloOnWhere says where the owner turns YOLO on. The CLI never turns YOLO
// on itself: the owner confirms in the app, which sends the chat its line.
const yoloOnWhere = "the YOLO row in a Claude Custom auto chat's Access menu"

// cmdYOLO is `commandem yolo status|off|on` (Mission m-9f0d252a). The record
// is never authority: status reads it, off ends every grant in it (a live
// gate turns off when its record ends), on only points at the app.
func cmdYOLO(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	action := "status"
	if len(args) > 0 {
		action = args[0]
	}
	st := timedgrant.NewStore(support.Path("yolo_grants.json"), nil)
	switch action {
	case "status":
		doc, err := st.Load()
		if err != nil && err != timedgrant.ErrNewerSchema {
			fmt.Fprintf(os.Stderr, "commandem: yolo status: %v\n", err)
			return 1
		}
		live := []timedgrant.Grant{}
		for _, g := range doc.Grants {
			if g.EndedAt == nil {
				live = append(live, g)
			}
		}
		if jsonOut {
			return emitJSON(map[string]any{"yolo": map[string]any{"grants": live}})
		}
		if len(live) == 0 {
			fmt.Println("YOLO is off everywhere.")
			return 0
		}
		for _, g := range live {
			until := "you turn it off"
			switch {
			case g.UntilILeave:
				until = "you leave"
			case g.ExpiresAt != nil:
				until = g.ExpiresAt.Local().Format("3:04 PM")
			}
			fmt.Printf("YOLO on: %s %s, until %s\n", g.Project, g.Scope, until)
		}
		return 0
	case "off":
		doc, _ := st.Load()
		n := 0
		for _, g := range doc.Grants {
			if g.EndedAt == nil {
				n++
			}
		}
		if err := st.EndAll(timedgrant.EndOwnerOff); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: yolo off: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"yolo": map[string]any{"ended": n}})
		}
		fmt.Printf("YOLO turned off (%d grant(s) ended).\n", n)
		return 0
	case "on":
		if os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
			fmt.Fprintln(os.Stderr, "commandem: yolo on is refused inside an agent run or a plugin; only the owner turns YOLO on, in the app")
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"yolo": map[string]any{"on": "confirm_in_app", "where": yoloOnWhere}})
		}
		fmt.Printf("Turn YOLO on from %s in Commandem.\n", yoloOnWhere)
		return 0
	}
	fmt.Fprintf(os.Stderr, "commandem: unknown yolo action %q (status, off, on)\n", action)
	return 2
}
