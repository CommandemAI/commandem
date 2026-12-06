package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/lanepark"
)

// cmdLanePark sets or clears a parked lane. The coordinator and the Admiral
// call it. The idle trigger skips a lane that is still parked.
func cmdLanePark(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: lane-park needs set, clear, or ls")
		return 2
	}
	if (args[0] == "set" || args[0] == "clear") && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintln(os.Stderr, "commandem: lane-park set and clear change who gets woken and are refused inside an unattended run or a plugin; nothing was changed.")
		return 2
	}
	path := lanepark.Path()
	if path == "" {
		fmt.Fprintln(os.Stderr, "commandem: lane park store has no support directory")
		return 1
	}
	now := time.Now()
	switch args[0] {
	case "ls":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: lane-park ls takes no key")
			return 2
		}
		parks, err := lanepark.Read(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s\n", err)
			return 1
		}
		return printLaneParks(parks, now, jsonOut)
	case "clear":
		if len(args) != 2 || strings.TrimSpace(args[1]) == "" {
			fmt.Fprintln(os.Stderr, "commandem: lane-park clear needs the lane key")
			return 2
		}
		ok, err := lanepark.Clear(path, args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s\n", err)
			return 1
		}
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: lane %s is not parked\n", args[1])
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"lane_park": map[string]any{"key": strings.TrimSpace(args[1]), "cleared": true}})
		}
		fmt.Printf("cleared park for %s\n", strings.TrimSpace(args[1]))
		return 0
	case "set":
		if len(args) != 2 || strings.TrimSpace(args[1]) == "" {
			fmt.Fprintln(os.Stderr, "commandem: lane-park set needs the lane key")
			return 2
		}
		until, _ := cmd.Flags().GetString("until")
		condition, _ := cmd.Flags().GetString("condition")
		reason, _ := cmd.Flags().GetString("reason")
		by, _ := cmd.Flags().GetString("by")
		park, err := lanepark.Set(path, lanepark.Park{
			Key: args[1], Until: until, Condition: condition, Reason: reason, By: by,
		}, now)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s\n", err)
			return 2
		}
		if jsonOut {
			return emitJSON(map[string]any{"lane_park": viewOfPark(park, now)})
		}
		fmt.Printf("parked %s until %s condition %s\n", park.Key, blank(park.Until), blank(park.Condition))
		fmt.Printf("reason: %s\n", park.Reason)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "commandem: lane-park %s is not set, clear, or ls\n", args[0])
		return 2
	}
}

func printLaneParks(parks []lanepark.Park, now time.Time, jsonOut bool) int {
	views := make([]laneParkView, 0, len(parks))
	for _, p := range parks {
		views = append(views, viewOfPark(p, now))
	}
	if jsonOut {
		return emitJSON(map[string]any{"lane_parks": views})
	}
	if len(views) == 0 {
		fmt.Println("No lanes are parked.")
		return 0
	}
	for _, v := range views {
		state := "expired"
		if v.Active {
			state = "parked"
		}
		fmt.Printf("%s %s until %s condition %s (%s)\n", state, v.Key, blank(v.Until), blank(v.Condition), v.Reason)
	}
	return 0
}

type laneParkView struct {
	Key       string `json:"key"`
	Until     string `json:"until,omitempty"`
	Condition string `json:"condition,omitempty"`
	Reason    string `json:"reason"`
	By        string `json:"by,omitempty"`
	ParkedAt  string `json:"parked_at,omitempty"`
	Active    bool   `json:"active"`
}

func viewOfPark(p lanepark.Park, now time.Time) laneParkView {
	return laneParkView{
		Key: p.Key, Until: p.Until, Condition: p.Condition, Reason: p.Reason,
		By: p.By, ParkedAt: p.ParkedAt, Active: p.Active(now),
	}
}

func blank(s string) string {
	if strings.TrimSpace(s) == "" {
		return "none"
	}
	return s
}
