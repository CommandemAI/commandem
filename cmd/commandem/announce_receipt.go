package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// A selector after -- or inside another flag's value does not select a mode.
func announceReceiptRequested(args []string, flags *pflag.FlagSet) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return false
		}
		if arg == "--receipt" || strings.HasPrefix(arg, "--receipt=") {
			return true
		}
		if announceLaneFlagConsumesNext(arg, flags) {
			i++
		}
	}
	return false
}

func cmdAnnounceReceipt(cmd *cobra.Command, args []string) int {
	flags := cmd.Flags()
	incompatible := len(args) != 0
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != "receipt" && flag.Name != "json" {
			incompatible = true
		}
	})
	if incompatible {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem announce --receipt <id> [--json]")
		return 2
	}
	id, _ := flags.GetString("receipt")
	receipt, err := announce.LookupReceipt(id, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		if errors.Is(err, announce.ErrInvalidReceiptID) {
			return 2
		}
		return 1
	}
	if jsonOut, _ := flags.GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"receipt": receipt})
	}
	status := string(receipt.Lifecycle)
	if status == "" {
		status = string(receipt.Outcome)
	}
	fmt.Printf("%s  %s  %s\n", receipt.ID, status, receipt.Project)
	fmt.Printf("  staged at %s\n", receipt.StagedAt.Format(time.RFC3339Nano))
	if receipt.MissionRef != "" {
		fmt.Printf("  Mission %s\n", receipt.MissionRef)
	}
	if receipt.ResolvedAt != nil {
		fmt.Printf("  resolved at %s\n", receipt.ResolvedAt.Format(time.RFC3339Nano))
	}
	if receipt.ReadAt != nil {
		fmt.Printf("  read at %s\n", receipt.ReadAt.Format(time.RFC3339Nano))
	} else if receipt.Lifecycle == announce.ReceiptDelivered {
		fmt.Println("  provider read unobserved")
	}
	if receipt.ProviderStatus != "" {
		fmt.Printf("  %s\n", announce.DeliveryStatusLabel(announce.DeliveryStatus{Status: receipt.ProviderStatus}))
	}
	return 0
}
