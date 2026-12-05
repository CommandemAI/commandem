package main

// `commandem remember --correction [--fleet] <project> "<text>"`: an explicit,
// owner-initiated correction. Deterministic: the registry and the flags decide
// who hears it (internal/correction); no model output is consulted. It stores
// a kind=correction memory entry with provenance, then stages one announce
// note per recipient project, which the app hands to that project's live chats.
//
// Follow-up (out of scope here): detecting a correction from chat text.

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/correction"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
)

func cmdRememberCorrection(cmd *cobra.Command, args []string) int {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: remember --correction dispatches to live chats and is refused inside an unattended agent run or a plugin.")
		return 2
	}
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem remember --correction [--fleet] <project> \"<text>\"")
		return 2
	}
	fleet, _ := cmd.Flags().GetBool("fleet")
	agent, _ := cmd.Flags().GetString("agent")
	account, _ := cmd.Flags().GetString("account")
	if agent == "" {
		agent = os.Getenv("COMMANDEM_CHAT_AGENT")
	}
	if account == "" {
		account = os.Getenv("COMMANDEM_CHAT_ACCOUNT")
	}
	match, code := resolveProject(args[0])
	if match == nil {
		return code
	}
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v; correction not routed.\n", err)
		return 1
	}
	plan, err := correction.Resolve(configs, match.Name, fleet)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	text := strings.TrimSpace(strings.Join(args[1:], " "))
	e, err := memory.Add(memory.Entry{
		Project: plan.Base, Kind: memory.KindCorrection, Text: text,
		Source: "owner-correction", Agent: agent, Account: account,
		BaseProject: plan.Base, Scope: plan.Scope,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	note := fmt.Sprintf("[correction] %s (owner correction %s from %s)", e.Text, e.ID, plan.Base)
	staged := 0
	for _, name := range plan.Recipients {
		rec := announce.Record{
			ID: newAnnounceID(), Project: name, Message: note,
			Kind: announce.KindStatus, CreatedAt: time.Now().UTC(),
			FromProject: plan.Base,
		}
		if err := announce.Write(rec); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: stage %s: %v\n", name, err)
			return 1
		}
		staged++
	}
	fmt.Printf("commandem: correction %s saved for %s (%s scope); staged for %d project(s). Delivery to live chats is asynchronous; see `commandem announce --history`.\n",
		e.ID, plan.Base, plan.Scope, staged)
	return 0
}
