package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// cmdAnnounceAck is the receiver's explicit "acted" statement for one note.
// "Delivered" and "read" are observations about the receiver's process; only
// this verb, run by the receiver with evidence, moves a note to "acted". The
// final line is machine-checkable: `acted <id> <rfc3339>`.
func cmdAnnounceAck(cmd *cobra.Command, args []string) int {
	flags := cmd.Flags()
	incompatible := len(args) != 0
	flags.Visit(func(f *pflag.Flag) {
		switch f.Name {
		case "ack", "evidence", "json", "from":
		default:
			incompatible = true
		}
	})
	if incompatible {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem announce --ack <id> --evidence \"<verifying output>\" [--json]")
		return 2
	}
	id, _ := flags.GetString("ack")
	evidence, _ := flags.GetString("evidence")
	claimed, _ := flags.GetString("from")
	if strings.TrimSpace(id) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --ack needs a note ID.")
		return 2
	}
	caller, _ := laneid.AuthenticatedCaller()
	from := caller.Address
	if claimed != "" && claimed != from {
		from = ""
	}
	ack, created, err := announce.RecordActed(id, evidence, from, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		switch {
		case errors.Is(err, announce.ErrAckNeedsEvidence), errors.Is(err, announce.ErrAckEvidenceSize), errors.Is(err, announce.ErrInvalidReceiptID):
			return 2
		}
		return 1
	}
	if jsonOut, _ := flags.GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"ack": ack, "created": created})
	}
	if !created {
		fmt.Printf("already acted at %s; first ack kept\n", ack.ActedAt.Format(time.RFC3339))
	}
	fmt.Printf("acted %s %s\n", ack.ID, ack.ActedAt.Format(time.RFC3339))
	return 0
}
