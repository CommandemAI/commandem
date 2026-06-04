package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/example-org/private-repo/internal/approvals"
)

// cmdApprovals lists pending tool approvals across every live chat
// proxy (the cross-project inbox). Reconciles away any whose owning
// proxy has died before printing.
func cmdApprovals(args []string) int {
	fs := flag.NewFlagSet("approvals", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Emit machine-readable JSON.")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	list, err := approvals.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if *jsonOut {
		if list == nil {
			list = []approvals.Entry{} // emit [] not null
		}
		out, _ := json.MarshalIndent(list, "", "  ")
		fmt.Println(string(out))
		return 0
	}
	if len(list) == 0 {
		fmt.Println("No pending approvals.")
		return 0
	}
	fmt.Printf("Pending approvals (%d):\n\n", len(list))
	for _, e := range list {
		fmt.Printf("  %-14s %-14s %s\n", e.Project, e.Tool, truncate(e.Preview, 56))
		fmt.Printf("  %-14s id=%s\n", "", e.ID)
	}
	fmt.Println()
	fmt.Println("Answer: polaris approve-tool <id> --allow | --deny [--reason \"...\"]")
	return 0
}

// cmdApproveTool delivers an Allow/Deny decision to the owning chat
// proxy by dialing the approval's rendezvous socket. Works from any
// process, so the inbox (or a terminal) can answer a prompt the chat
// pane raised. resolve on the proxy side is idempotent, so racing the
// in-pane button is safe.
func cmdApproveTool(args []string) int {
	fs := flag.NewFlagSet("approve-tool", flag.ContinueOnError)
	allow := fs.Bool("allow", false, "Allow the tool call.")
	deny := fs.Bool("deny", false, "Deny the tool call.")
	reason := fs.String("reason", "", "Optional reason forwarded to the agent.")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rest := fs.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris approve-tool <id> --allow | --deny [--reason \"...\"]")
		return 2
	}
	if *allow == *deny { // both set or neither
		fmt.Fprintln(os.Stderr, "polaris: specify exactly one of --allow or --deny.")
		return 2
	}
	id := rest[0]
	e, ok, err := approvals.Get(id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if !ok {
		fmt.Fprintf(os.Stderr, "polaris: no pending approval %q (already answered or expired).\n", id)
		return 1
	}
	decision := "deny"
	if *allow {
		decision = "allow"
	}
	if err := deliverDecision(e.Socket, id, decision, *reason); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: deliver decision: %v\n", err)
		return 1
	}
	verb := "Denied"
	if decision == "allow" {
		verb = "Allowed"
	}
	fmt.Printf("%s %s in %s.\n", verb, e.Tool, e.Project)
	return 0
}

// deliverDecision dials the proxy's permission socket and writes one
// decision message. It reads (and discards) the proxy's ack so the
// write is flushed before the connection closes.
func deliverDecision(sock, id, decision, reason string) error {
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	msg := map[string]string{"type": "decision", "id": id, "decision": decision}
	if reason != "" {
		msg["reason"] = reason
	}
	b, _ := json.Marshal(msg)
	if _, err := c.Write(append(b, '\n')); err != nil {
		return err
	}
	_, _ = bufio.NewReader(c).ReadBytes('\n') // best-effort ack
	return nil
}
