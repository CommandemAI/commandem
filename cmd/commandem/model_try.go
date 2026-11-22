package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/spf13/cobra"
)

// Dispatch on flag presence, before any preference write or account action.
// An explicitly empty --try must not silently become ordinary model selection.
func cmdTryLocalModel(cmd *cobra.Command, args []string, jsonOut bool) int {
	for _, flag := range []string{"clear", "tier", "force", "grade", "conformance", "report", "agent", "account", "sign-in", "check-account", "embedded", "console", "refresh"} {
		if cmd.Flags().Changed(flag) {
			fmt.Fprintln(os.Stderr, "commandem: --try cannot be combined with --"+flag)
			return 2
		}
	}
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: --try accepts one model name")
		return 2
	}
	prompt, _ := cmd.Flags().GetString("try")
	if prompt == "-" {
		raw, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), (64<<10)+1))
		if err != nil || len(raw) > 64<<10 {
			fmt.Fprintln(os.Stderr, "commandem: --try stdin unavailable or exceeds 64 KiB")
			return 2
		}
		prompt = string(raw)
	}
	if strings.TrimSpace(prompt) == "" || len(prompt) > 64<<10 {
		fmt.Fprintln(os.Stderr, "commandem: --try needs a nonempty prompt up to 64 KiB")
		return 2
	}
	target := strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL"))
	if len(args) == 1 {
		target = strings.TrimSpace(args[0])
	}
	if target == "" {
		fmt.Fprintln(os.Stderr, "commandem: --try needs a selected model or a model name")
		return 2
	}
	server, _ := cmd.Flags().GetString("url")
	server = strings.TrimSpace(server)
	if server == "" {
		server = strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_URL"))
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
	defer cancel()
	if server == "" {
		server, _, _ = llm.DiscoverLocal(ctx)
	}
	if server == "" {
		fmt.Fprintln(os.Stderr, "commandem: --try needs a reachable configured model server")
		return 1
	}
	result, err := llm.TryModel(ctx, server, target, prompt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: try failed:", err)
		return 1
	}
	if jsonOut {
		return emitJSON(result)
	}
	fmt.Println(result.Reply)
	fmt.Printf("\n%.2fs", result.LatencySecs)
	if result.TokensPerSec > 0 {
		fmt.Printf(" · %.1f tok/s", result.TokensPerSec)
	}
	fmt.Println()
	return 0
}
