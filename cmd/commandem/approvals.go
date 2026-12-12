package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/approvals"
)

// cmdApprovals lists pending tool approvals across every live chat
// proxy (the cross-project inbox). Reconciles away any whose owning
// proxy has died before printing.
func cmdApprovals(cmd *cobra.Command, args []string) int {
	if handled, code := dispatchApprovalsExplain(cmd, args); handled {
		return code
	}
	if cmd.Flags().Changed("history") || cmd.Flags().Changed("since") || cmd.Flags().Changed("presented") {
		return cmdApprovalsHistory(cmd)
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	list, err := approvals.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		if list == nil {
			list = []approvals.Entry{} // emit [] not null
		}
		out, err := json.MarshalIndent(list, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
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
	fmt.Println("Answer: commandem approve-tool <id> --allow | --deny [--reason \"...\"]")
	return 0
}

// cmdApproveTool delivers an Allow/Deny decision to the owning chat
// proxy by dialing the approval's rendezvous socket. Works from any
// process, so the inbox (or a terminal) can answer a prompt the chat
// pane raised. resolve on the proxy side is idempotent, so racing the
// in-pane button is safe.
func cmdApproveTool(cmd *cobra.Command, args []string) int {
	allow, _ := cmd.Flags().GetBool("allow")
	deny, _ := cmd.Flags().GetBool("deny")
	reason, _ := cmd.Flags().GetString("reason")
	// Standing always-allow from the inbox (no dead ends): scope session|
	// project|global. The pattern defaults to the approval entry's own
	// (the same one the gate would write), so the caller usually just picks
	// a scope. Empty scope = a plain one-off allow, unchanged.
	scope, _ := cmd.Flags().GetString("scope")
	pattern, _ := cmd.Flags().GetString("pattern")
	source, _ := cmd.Flags().GetString("source")
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem approve-tool <id> --allow | --deny [--scope session|project|global] [--reason \"...\"]")
		return 2
	}
	if allow == deny { // both set or neither
		fmt.Fprintln(os.Stderr, "commandem: specify exactly one of --allow or --deny.")
		return 2
	}
	if scope != "" && scope != "session" && scope != "project" && scope != "global" {
		fmt.Fprintln(os.Stderr, "commandem: --scope takes session, project, or global.")
		return 2
	}
	if source == "" {
		source = "cli"
	}
	if !validApprovalSource(source) {
		fmt.Fprintln(os.Stderr, "commandem: --source is an internal categorical surface label.")
		return 2
	}
	id := args[0]
	e, ok, err := approvals.Get(id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !ok {
		fmt.Fprintf(os.Stderr, "commandem: no pending approval %q (already answered or expired).\n", id)
		return 1
	}
	// Only the owner answers an approval. An answer from inside an agent run,
	// or from any process descended from the proxy that raised the card (the
	// agent and everything it spawns), is the gated party answering itself.
	if reason := approvalSelfAnswerRefusal(e.OwnerPID); reason != "" {
		fmt.Fprintf(os.Stderr, "commandem: refused: %s Answer from the app or a terminal you opened yourself.\n", reason)
		return 1
	}
	decision := "deny"
	if allow {
		decision = "allow"
	}
	if scope != "" && pattern == "" {
		pattern = e.Pattern // the gate-authored pattern rides on the entry
	}
	timeout := 3 * time.Second
	if e.Kind == "cap" {
		if scope != "" {
			fmt.Fprintln(os.Stderr, "commandem: CapBroker requests are exact-command, one-use approvals; a standing scope is not allowed.")
			return 2
		}
		timeout = 90 * time.Second
	}
	if err := deliverDecision(e.Socket, id, decision, reason, e.Nonce, scope, pattern, source, timeout); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: deliver decision: %v\n", err)
		return 1
	}
	verb := "Denied"
	if decision == "allow" {
		verb = "Allowed"
	}
	fmt.Printf("%s %s in %s.\n", verb, e.Tool, e.Project)
	return 0
}

func validApprovalSource(source string) bool {
	switch source {
	case "cli", "macos_app", "notification", "home", "inbox", "approval_inbox", "app_menu", "command_palette":
		return true
	default:
		return false
	}
}

// deliverDecision dials the proxy's permission socket and writes one
// decision message. It reads (and discards) the proxy's ack so the
// write is flushed before the connection closes.
func deliverDecision(sock, id, decision, reason, nonce, scope, pattern, source string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	c, err := net.DialTimeout("unix", sock, timeout)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	// The nonce (audit H1) proves this decision came from a surface that
	// could read the 0600 approvals entry.
	msg := map[string]string{"type": "decision", "id": id, "decision": decision, "nonce": nonce}
	if reason != "" {
		msg["reason"] = reason
	}
	if source != "" {
		msg["source"] = source
	}
	// A standing always-allow (scope + pattern) rides the same authenticated
	// message; the proxy records it via alwaysAllow before resolving.
	if scope != "" && pattern != "" {
		msg["scope"] = scope
		msg["pattern"] = pattern
	}
	b, _ := json.Marshal(msg)
	if _, err := c.Write(append(b, '\n')); err != nil {
		return err
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return err
	}
	var ack struct {
		OK       *bool  `json:"ok"`
		Error    string `json:"error"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if json.Unmarshal(line, &ack) != nil {
		return errors.New("unreadable acknowledgement from the owning process")
	}
	// The Claude gate acknowledges only after its owned decision/save finishes.
	// Other bridges use ok=true for delivery. A refusal wins over either positive
	// field; missing or unfamiliar fields cannot be interpreted as success.
	if ack.Decision == "deny" {
		if ack.Reason != "" {
			return errors.New(ack.Reason)
		}
		if ack.Error == "" {
			ack.Error = "decision was refused by the owning process"
		}
	}
	if ack.Error != "" {
		return errors.New(ack.Error)
	}
	if ack.OK != nil && !*ack.OK {
		return errors.New("decision was refused by the owning process")
	}
	if ack.Decision != "" && ack.Decision != "ok" {
		return errors.New("unrecognized acknowledgement from the owning process")
	}
	if ack.Decision == "ok" || (ack.OK != nil && *ack.OK) {
		return nil
	}
	return errors.New("owning process did not acknowledge the decision")
}

// approvalSelfAnswerRefusal returns a non-empty reason when this process must
// not answer an approval raised by ownerPID: it runs inside an unattended
// agent run or plugin, or its parent chain reaches the owning proxy (the
// requesting agent's own descendants). The ancestry read is one process-table
// snapshot and fails closed. Limit: a process that detaches from the proxy's
// tree (double fork, reparent to init) is not caught here; the socket owner
// must authenticate its peer for that (see the security regression suite note (internal)).
func approvalSelfAnswerRefusal(ownerPID int) string {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return "an agent run or plugin cannot answer an approval."
	}
	if ownerPID <= 1 || ownerPID == os.Getpid() {
		return ""
	}
	tbl, err := approvalProcessTable()
	if err != nil {
		return "the process table could not be read to prove the owner is answering."
	}
	pid := os.Getppid()
	for hops := 0; hops < 64 && pid > 1; hops++ {
		if pid == ownerPID {
			return "this process descends from the agent session that raised the approval."
		}
		pp, ok := tbl[pid]
		if !ok {
			break
		}
		pid = pp
	}
	return ""
}

// approvalProcessTable snapshots pid -> ppid from one `ps` call.
func approvalProcessTable() (map[int]int, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return nil, err
	}
	tbl := map[int]int{}
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) != 2 {
			continue
		}
		a, e1 := strconv.Atoi(f[0])
		b, e2 := strconv.Atoi(f[1])
		if e1 == nil && e2 == nil {
			tbl[a] = b
		}
	}
	if len(tbl) == 0 {
		return nil, errors.New("empty process table")
	}
	return tbl, nil
}
