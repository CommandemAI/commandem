package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/announce"
)

// announceCommandAuthority decides who may send a provider command to a lane.
// It is the lane-control rule already used for Admiral lane control: the
// owner at a local terminal, or the current registered Admiral, and never an
// agent run, a plugin, or any other lane. A var so tests can pin the answer.
var announceCommandAuthority = preflightAdmiralLaneControl

// announceCommandRecord is the staged record for a command. The sender is
// recorded only for the Admiral; the owner's record carries none.
func announceCommandRecord(id, project, command, to, from string, origin admiralLaneControlOrigin) announce.Record {
	rec := announce.Record{
		ID:        id,
		Project:   project,
		Message:   "/" + command,
		Command:   command,
		CreatedAt: time.Now().UTC(),
		To:        to,
	}
	if origin == admiralLaneAdmiral {
		rec.From = from
	}
	return rec
}

// cmdAnnounceCommand stages a provider command (today only "compact") for one
// exact live lane. The app delivers it bare through the same send the composer
// Compact button uses, so the provider sees a plain "/compact" and not an
// operator-note header (which never matched a slash command).
func cmdAnnounceCommand(cmd *cobra.Command, args []string, to, from string) int {
	refuse := func(msg string) int {
		fmt.Fprintf(os.Stderr, "commandem: announce --command: %s. Nothing was staged.\n", msg)
		return 2
	}
	command, _ := cmd.Flags().GetString("command")
	if !announce.ValidCommand(command) {
		return refuse(fmt.Sprintf("%q is not a command (allowed: %s)", command, strings.Join(announce.Commands, ", ")))
	}
	if os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("POLARIS_AGENT_RUN") != "" ||
		os.Getenv("COMMANDEM_PLUGIN") != "" || os.Getenv("POLARIS_PLUGIN") != "" {
		return refuse("refused inside an unattended agent run or a plugin")
	}
	for _, f := range []string{"draft", "all", "group", "tag", "theater", "projects", "when", "mission", "kind", "options", "message-file"} {
		if cmd.Flags().Changed(f) {
			return refuse("--" + f + " does not apply to a command")
		}
	}
	if !announce.ValidLaneAddress(to) {
		return refuse("needs one exact live --to provider@UUID")
	}
	if len(args) != 1 {
		return refuse("pass the destination project, e.g. `announce --to claude@UUID --command compact <project>` (no message)")
	}
	origin, err := announceCommandAuthority()
	if err != nil {
		return refuse(err.Error())
	}
	if origin == admiralLaneAdmiral && to == from {
		return refuse("a lane cannot compact itself this way")
	}
	projects, err := selectExecProjectsList(false, "", "", "", args[0], nil)
	if err != nil || len(projects) != 1 {
		if err == nil {
			err = fmt.Errorf("pattern %q must match exactly one project", args[0])
		}
		return refuse(err.Error())
	}
	rec := announceCommandRecord(newAnnounceID(), projects[0].Name, command, to, from, origin)
	if err := announce.Write(rec); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: stage %s: %v\n", rec.Project, err)
		return 1
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"staged": 1, "ids": []string{rec.ID}, "command": command, "to": to, "project": rec.Project, "origin": string(origin)})
	}
	fmt.Printf("Staged /%s for %s (%s).\n  %s\n", command, to, rec.Project, rec.ID)
	fmt.Println("The menubar app sends it bare through the composer's own send; provider acceptance is not confirmed here. Inspect with `commandem announce --history`.")
	return 0
}
