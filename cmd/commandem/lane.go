package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/lanectl"
	"github.com/CommandemAI/commandem/internal/support"
)

// laneControlAuthority decides who may control lanes: the owner at a local
// terminal or the current registered Admiral; never another lane, an agent run
// or a plugin. A var so tests can pin the answer.
var laneControlAuthority = preflightAdmiralLaneControl

// cmdLane is `commandem lane ls|start|resume|fresh|stop <project> [<tab>]`.
// Go asks, the app acts: the verb stages a request file and a receipt; the
// app executes it in the background (internal/lanectl documents the shape).
func cmdLane(cmd *cobra.Command, args []string) int {
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: lane: "+format+"\n", a...)
		return code
	}
	if len(args) < 2 {
		return fail(2, "usage: commandem lane ls|start|resume|fresh|stop <project> [<tab>]")
	}
	action, pattern := args[0], args[1]
	switch action {
	case "ls", lanectl.Start, lanectl.Resume, lanectl.Fresh, lanectl.Stop:
	default:
		return fail(2, "unknown action %q (ls, start, resume, fresh, stop)", action)
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	dir := support.Dir()
	origin, err := laneControlAuthority()
	if err != nil {
		if action != "ls" {
			_, _ = lanectl.Refuse(dir, action, pattern, err.Error())
		}
		return fail(2, "refused: %v. Nothing was staged.", err)
	}
	project, err := resolveAnnounceCommandProject(pattern)
	if err != nil {
		return fail(2, "%v", err)
	}
	snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		return fail(1, "read chat lane ledger: %v", err)
	}
	rows := lanectl.Rows(snap.Lanes, project.Name, laneAliveInt)
	if action == "ls" {
		if jsonOut {
			return emitJSON(map[string]any{"lane": map[string]any{"project": project.Name, "tabs": rows}})
		}
		if len(rows) == 0 {
			fmt.Println("No tabs recorded for " + project.Name + ".")
		}
		for _, r := range rows {
			fmt.Printf("%s agent=%s account=%s state=%s live=%v session=%s\n", r.Tab, r.Agent, r.Account, r.State, r.Live, r.SessionID)
		}
		return 0
	}
	get := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
	selector := ""
	if len(args) > 2 {
		selector = args[2]
	}
	req, err := lanectl.Plan(lanectl.Input{Action: action, Project: project.Name, Selector: selector,
		Agent: get("agent"), Account: get("account"), Model: get("model"), Note: get("note"),
		Origin: string(origin), Rows: rows, Lanes: snap.Lanes, Alive: laneAliveInt, Now: time.Now()})
	if err != nil {
		_, _ = lanectl.Refuse(dir, action, project.Name, err.Error())
		return fail(2, "refused: %v. Nothing was staged.", err)
	}
	if dry, _ := cmd.Flags().GetBool("dry-run"); dry {
		return laneEmit(jsonOut, req, lanectl.Receipt{Action: action, Project: project.Name, Tab: req.Tab, Status: "dry-run"}, dir)
	}
	rc, err := lanectl.Submit(dir, req)
	if err != nil {
		return fail(1, "stage request: %v", err)
	}
	return laneEmit(jsonOut, req, rc, dir)
}

func laneEmit(jsonOut bool, req lanectl.Request, rc lanectl.Receipt, dir string) int {
	if jsonOut {
		return emitJSON(map[string]any{"lane": map[string]any{"request": req, "receipt": rc}})
	}
	fmt.Printf("%s %s %s (request %s)\n", rc.Status, req.Action, req.Project+tabSuffix(req.Tab), req.ID)
	fmt.Println("The app runs this in the background; its result is appended to " + filepath.Join(dir, "lane_receipts.jsonl"))
	return 0
}

func tabSuffix(tab string) string {
	if tab == "" {
		return ""
	}
	return " " + strings.TrimSpace(tab)
}

// laneAliveInt adapts the ledger liveness check (pid plus start time) to the
// lanectl signature, and honors the same test seam as announce --lanes.
func laneAliveInt(pid int, lstart string) bool { return announceLaneAlive(int64(pid), lstart) }
