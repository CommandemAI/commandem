package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/donereceipt"
)

// announceDoneReceipt checks a READY/done handoff against the slot-run test
// receipts of the sender's worktree (CLAUDE.md "Finishing work": do not report
// done without running the relevant tests). When coverage is missing it
// discloses that on the note, on stderr, and as one Lookout item through the
// ledger. It never blocks or fails a handoff: a JSON ready.v1 note is left
// byte-exact (the ledger and stderr carry the disclosure instead).
func announceDoneReceipt(kind announce.Kind, message, project string) string {
	if kind != announce.KindReady && !strings.HasPrefix(strings.TrimSpace(message), "READY") {
		return message
	}
	if os.Getenv("COMMANDEM_DONE_RECEIPT") == "off" {
		return message
	}
	dir, err := os.Getwd()
	if err != nil {
		return message
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res := donereceipt.Check(ctx, dir, project, time.Now())
	note := res.Note()
	if note == "" {
		return message
	}
	fmt.Fprintln(os.Stderr, "commandem: "+note)
	if strings.HasPrefix(strings.TrimSpace(message), "{") {
		return message
	}
	return message + "\n\n" + note
}
