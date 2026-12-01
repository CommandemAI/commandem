package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/refusals"
)

// Bounces (Mission m-e1c2f028): a coordinator sending a READY branch back was
// chat text only, so it could not be counted. `announce --kind bounce
// --branch B --reason-class C` makes it structural: the announce JSON gains a
// `bounce` object (additive; existing shapes are untouched) and one
// content-free row lands in the refusal log (internal/refusals). The receiving
// lane is the --to address.

var bounceReasonClasses = []string{"tests_failed", "gate_failed", "merge_conflict", "stale_base", "scope_violation", "missing_evidence", "other"}

type announceBounce struct {
	Branch      string
	ReasonClass string
}

// announceBounceFlags validates --branch and --reason-class against the kind.
// It returns a nil bounce for a note that is not a bounce.
func announceBounceFlags(cmd *cobra.Command, kind announce.Kind) (*announceBounce, int) {
	branch, _ := cmd.Flags().GetString("branch")
	class, _ := cmd.Flags().GetString("reason-class")
	branch, class = strings.TrimSpace(branch), strings.TrimSpace(class)
	if kind != announce.KindBounce {
		if branch != "" || class != "" {
			fmt.Fprintln(os.Stderr, "commandem: --branch and --reason-class are only for --kind bounce. No note was staged.")
			return nil, 2
		}
		return nil, 0
	}
	if branch == "" || len(branch) > 120 || strings.ContainsAny(branch, " \t\r\n") {
		fmt.Fprintln(os.Stderr, "commandem: --kind bounce needs --branch <ref> (no spaces, at most 120 characters). No note was staged.")
		return nil, 2
	}
	for _, c := range bounceReasonClasses {
		if class == c {
			return &announceBounce{Branch: branch, ReasonClass: class}, 0
		}
	}
	fmt.Fprintf(os.Stderr, "commandem: --kind bounce needs --reason-class, one of %s. No note was staged.\n", strings.Join(bounceReasonClasses, ", "))
	return nil, 2
}

// attach adds the additive `bounce` key to announce JSON. A nil bounce leaves
// the map byte-identical to before.
func (b *announceBounce) attach(m map[string]any) map[string]any {
	if b == nil {
		return m
	}
	to, _ := m["to"].(string)
	m["bounce"] = map[string]any{"branch": b.Branch, "reason_class": b.ReasonClass, "to": to}
	return m
}

// record writes the bounce row after the note was staged. Best-effort: it
// never changes the announce outcome. The receiver is the --to address, else
// the project the note went to.
func (b *announceBounce) record(to, project string) {
	if b == nil {
		return
	}
	lane := strings.TrimSpace(to)
	if lane == "" {
		lane = project
	}
	_ = refusals.RecordBounce(b.Branch, b.ReasonClass, lane)
}
