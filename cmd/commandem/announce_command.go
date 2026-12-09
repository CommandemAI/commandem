package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// announceCommandAuthority decides who may send a provider command to a lane.
// It is the lane-control rule already used for Admiral lane control: the
// owner at a local terminal, or the current registered Admiral, and never an
// agent run, a plugin, or any other lane. A var so tests can pin the answer.
var announceCommandAuthority = preflightAdmiralLaneControl

// announceReloadAuthority is announceCommandAuthority for reload: the
// coordinator may reload a lane too (the owner and the Admiral always can). A
// var so tests can pin the answer.
var announceReloadAuthority = func() (admiralLaneControlOrigin, error) {
	return preflightLaneControl(admiralRegisteredName, coordinatorRegisteredName)
}

// announceNameLiveAddress maps a permanent @name to its one live provider@UUID,
// for the refusal hint only; it never authorizes or routes anything. A var so
// tests can pin it.
var announceNameLiveAddress = liveAddressForLaneName

func liveAddressForLaneName(name string) (string, error) {
	binding, err := announce.LookupName(strings.TrimPrefix(name, "@"))
	if err != nil || binding.PreferenceKey == "" {
		return "", errors.New("no such name")
	}
	snap, err := chatlanes.Read(filepath.Join(support.Dir(), "chat_processes.json"))
	if err != nil {
		return "", err
	}
	found := ""
	for _, lane := range snap.Lanes {
		if lane.PreferenceKey == nil || lane.Address == nil ||
			!announce.SameLaneKey(laneid.NormalizeKey(*lane.PreferenceKey), laneid.NormalizeKey(binding.PreferenceKey)) {
			continue
		}
		if found != "" && found != *lane.Address {
			return "", errors.New("more than one live lane")
		}
		found = *lane.Address
	}
	if found == "" {
		return "", errors.New("no live lane")
	}
	return found, nil
}

// resolveAnnounceCommandProject resolves the positional project with the shared
// rule every verb uses: exact name, then unique prefix, then unique substring
// (case-insensitive). An exact name wins over longer names that share it as a
// prefix, such as a project's workbench projects.
func resolveAnnounceCommandProject(pattern string) (registry.ProjectConfig, error) {
	configs, err := registry.Load()
	if err != nil {
		return registry.ProjectConfig{}, err
	}
	names := make([]string, len(configs))
	for i, c := range configs {
		names[i] = c.Name
	}
	idx, err := match.Match(pattern, names)
	if err != nil {
		var amb *match.AmbiguousError
		if errors.As(err, &amb) {
			return registry.ProjectConfig{}, fmt.Errorf("pattern %q matches several projects by %s (%s); name one exactly", pattern, amb.Kind, strings.Join(amb.Candidates, ", "))
		}
		return registry.ProjectConfig{}, fmt.Errorf("pattern %q matches no registered project", pattern)
	}
	return configs[idx], nil
}

// announceCommandRecord is the staged record for a command. The sender is
// recorded only for the Admiral; the owner's record carries none.
func announceCommandRecord(id, project, command, to, from string, origin admiralLaneControlOrigin, reason string, force bool) announce.Record {
	rec := announce.Record{
		ID:        id,
		Project:   project,
		Message:   "/" + command,
		Command:   command,
		CreatedAt: time.Now().UTC(),
		To:        to,
		Reason:    reason,
		Force:     force,
	}
	if origin == admiralLaneAdmiral || origin == admiralLaneCoordinator {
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
	reason, _ := cmd.Flags().GetString("reason")
	force, _ := cmd.Flags().GetBool("force")
	reason = strings.TrimSpace(reason)
	if command == announce.CommandReload {
		if reason == "" {
			return refuse("reload needs --reason (shown in the chat and logged)")
		}
		if strings.ContainsAny(reason, "\r\n") || len([]rune(reason)) > 200 {
			return refuse("--reason must be one line of at most 200 characters")
		}
	} else if cmd.Flags().Changed("reason") || cmd.Flags().Changed("force") {
		return refuse("--reason and --force do not apply to " + command)
	}
	namedTo := strings.HasPrefix(to, "@")
	if !namedTo && !announce.ValidLaneAddress(to) {
		return refuse("needs one exact live --to provider@UUID")
	}
	if len(args) != 1 {
		return refuse("pass the destination project, e.g. `announce --to claude@UUID --command compact <project>` (no message)")
	}
	authority := announceCommandAuthority
	if command == announce.CommandReload {
		authority = announceReloadAuthority
	}
	origin, err := authority()
	if err != nil {
		return refuse(err.Error())
	}
	if namedTo {
		// Deliberate: a command restarts or compacts one process, and a durable
		// @name can outlive it, so only an instance address is accepted. The
		// authority check ran first so an unauthorized caller learns no address.
		hint := "needs one exact live --to provider@UUID"
		if addr, aerr := announceNameLiveAddress(to); aerr == nil {
			hint = fmt.Sprintf("%s names one exact live lane; retry with --to %s", to, addr)
		} else {
			hint += fmt.Sprintf(" (%s has no single live address: %v)", to, aerr)
		}
		return refuse(hint)
	}
	if origin == admiralLaneAdmiral && to == from {
		return refuse("a lane cannot " + command + " itself this way")
	}
	project, err := resolveAnnounceCommandProject(args[0])
	if err != nil {
		return refuse(err.Error())
	}
	rec := announceCommandRecord(newAnnounceID(), project.Name, command, to, from, origin, reason, force)
	if err := announce.Write(rec); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: stage %s: %v\n", rec.Project, err)
		return 1
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"staged": 1, "ids": []string{rec.ID}, "command": command, "to": to, "project": rec.Project, "origin": string(origin), "reason": reason, "force": force})
	}
	fmt.Printf("Staged %s for %s (%s).\n  %s\n", command, to, rec.Project, rec.ID)
	if command == announce.CommandReload {
		fmt.Println("The menubar app restarts that chat and resumes its session (refused while a turn runs unless --force), says why in the chat and logs the reason. Inspect with `commandem announce --history`.")
	} else {
		fmt.Println("The menubar app sends it bare through the composer's own send; provider acceptance is not confirmed here. Inspect with `commandem announce --history`.")
	}
	return 0
}
