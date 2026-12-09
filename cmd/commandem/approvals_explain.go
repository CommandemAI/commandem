package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/approvalexplain"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const approvalExplainRefusal = "commandem: invalid approval explanation invocation."

// The ordinary command and early diagnostic share one pure flag definition.
func newApprovalsCobra() *cobra.Command {
	return leafCobra("approvals", "List pending tool approvals across all live chats (cross-project inbox).",
		func(flags *pflag.FlagSet) {
			flags.Bool("json", false, "Emit machine-readable JSON.")
			flags.String("explain", "", "Explain one exact recorded approval ID without payloads or state changes.")
			flags.Bool("history", false, "List recent approval events joined by approval ID, newest first (read-only).")
			flags.String("since", "24h", "With --history: only approvals newer than this age (e.g. 2h, 30m, 7d).")
			flags.Bool("presented", false, "With --history: only approvals that showed the owner a card.")
		}, cmdApprovals)
}

// A required selector operand stays literal; -- ends flag interpretation.
// Marker text belonging to a different actual verb never selects this path.
func approvalsExplainRequested(args []string) bool {
	verb, selected := "", false
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			break
		}
		if token == "--explain" {
			selected = true
			if i+1 < len(args) {
				i++
			}
			continue
		}
		if strings.HasPrefix(token, "--explain=") {
			selected = true
			continue
		}
		if !strings.HasPrefix(token, "-") && verb == "" {
			verb = token
		}
	}
	return selected && verb == "approvals"
}

func approvalExplainSelectorCount(args []string) int {
	count := 0
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			break
		}
		if args[i] == "--explain" {
			count++
			i++
		} else if strings.HasPrefix(args[i], "--explain=") {
			count++
		}
	}
	return count
}

func validApprovalExplainID(id string) bool {
	if id == "" || len(id) > 256 {
		return false
	}
	for _, r := range id {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func refuseApprovalExplanation() int {
	fmt.Fprintln(os.Stderr, approvalExplainRefusal)
	return 2
}

// Both production main and execute call this before any recovery, logger,
// dotenv, settings or mutable pending-registry initialization. Invalid selected
// invocations stay here rather than falling through to ordinary startup.
func tryApprovalsExplain(args []string) (bool, int) {
	if !approvalsExplainRequested(args) {
		return false, 0
	}
	cmd := newApprovalsCobra()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.InitDefaultHelpFlag()
	if err := cmd.ParseFlags(args); err != nil || approvalExplainSelectorCount(args) != 1 {
		return true, refuseApprovalExplanation()
	}
	pos := cmd.Flags().Args()
	if len(pos) != 1 || pos[0] != "approvals" {
		return true, refuseApprovalExplanation()
	}
	return dispatchApprovalsExplain(cmd, nil)
}

// In-process Cobra callers also branch before List, which reconciles pending
// entries. Public argv duplicate/arity checks occur in the early parser above.
func dispatchApprovalsExplain(cmd *cobra.Command, args []string) (bool, int) {
	if !cmd.Flags().Changed("explain") {
		return false, 0
	}
	invalid := len(args) != 0
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name != "explain" && flag.Name != "json" {
			invalid = true
		}
	})
	id, err := cmd.Flags().GetString("explain")
	if invalid || err != nil || !validApprovalExplainID(id) {
		return true, refuseApprovalExplanation()
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	return true, printApprovalExplanation(id, jsonOut)
}

func printApprovalExplanation(id string, jsonOut bool) int {
	// InspectionPath honors explicit/legacy roots without migration or creation.
	// Existing root ancestors are this caller's trust boundary, as documented by
	// ReadSource. No registry, grant or generic metrics reader is consulted.
	root := support.InspectionPath()
	if root == "" {
		fmt.Fprintln(os.Stderr, "commandem: local approval evidence location is unavailable.")
		return 1
	}
	options := approvalexplain.DefaultOptions(time.Now())
	inputs := make([]approvalexplain.ReadResult, 0, 3)
	for _, source := range []approvalexplain.Source{approvalexplain.GoJournal, approvalexplain.AppJournal, approvalexplain.IOSJournal} {
		inputs = append(inputs, approvalexplain.ReadSource(root, source, options))
	}
	explanation := approvalexplain.Project(id, inputs)
	if jsonOut {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(explanation); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: cannot write approval explanation.")
			return 1
		}
		return 0
	}
	fmt.Println(explanation.Summary)
	fmt.Printf("Provider: %s.\n", explanation.Provider)
	fmt.Printf("Action class: %s.\n", explanation.ActionClass)
	fmt.Printf("Recorded decision source: %s.\n", explanation.Source)
	fmt.Printf("Recorded scope: %s.\n", explanation.Scope)
	if explanation.Incomplete {
		fmt.Println("Retained evidence is incomplete.")
	}
	for _, coverage := range explanation.Sources {
		fmt.Printf("Evidence %s: %s; %d invalid, %d expired, %d omitted rows.\n", coverage.Source, coverage.Status, coverage.InvalidRows, coverage.ExpiredRows, coverage.OmittedRows)
	}
	for _, limit := range explanation.Limits {
		fmt.Println(limit)
	}
	return 0
}
