package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/CommandemAI/commandem/internal/announce"
)

// announceNamedAllowedFlags are the only flags a named announce accepts.
var announceNamedAllowedFlags = map[string]bool{"to": true, "from": true, "options": true, "yes": true, "json": true, "dry-run": true, "when": true, "threshold": true, "idempotency-key": true, "role": true, "as-owner": true, "not-owner": true, "kind": true, "branch": true, "reason-class": true, "message-file": true}

// announceNamedRefusal names the exact cause a named announce is refused for,
// or returns an empty code when the arguments are acceptable.
func announceNamedRefusal(cmd *cobra.Command, to, from string) (code, cause string) {
	var bad []string
	seen := map[string]bool{}
	for current := cmd; current != nil; current = current.Parent() {
		for _, flags := range []*pflag.FlagSet{current.Flags(), current.InheritedFlags(), current.PersistentFlags()} {
			flags.Visit(func(flag *pflag.Flag) {
				if !announceNamedAllowedFlags[flag.Name] && !seen[flag.Name] {
					seen[flag.Name] = true
					bad = append(bad, "--"+flag.Name)
				}
			})
		}
	}
	if len(bad) > 0 {
		return "flag_not_allowed", fmt.Sprintf("%s cannot be used with a named destination (broadcast and draft flags are incompatible with @name)", strings.Join(bad, ", "))
	}
	if name := strings.TrimPrefix(to, "@"); !announce.ValidName(name) {
		return "invalid_name", fmt.Sprintf("%q is not a valid @name (letters, digits and dashes; see announce name ls)", to)
	}
	if strings.Contains(from, "@") && !announce.ValidLaneAddress(from) {
		return "invalid_sender", fmt.Sprintf("--from %q is not a valid chat address; use a provider name such as claude, or provider@UUID", from)
	}
	return "", ""
}

// announceRefuse prints the cause to stderr, records it content-free so
// announce --history can show the attempt, and returns exit code 2. A dry
// run prints the same refusal but records nothing.
func announceRefuse(cmd *cobra.Command, code, cause, to, from string) int {
	fmt.Fprintf(os.Stderr, "commandem: %s. No note was stored.\n", cause)
	if dry, _ := cmd.Flags().GetBool("dry-run"); !dry {
		_ = announce.RecordRefusal(announce.Refusal{Code: code, Cause: cause, To: to, From: from})
	}
	return 2
}

// announceConfirm gates the interactive [y/N] prompt. Without --yes and with
// no terminal it fails fast (the caller never blocks on an open stdin).
// Returns (proceed, exitCode).
func announceConfirm(cmd *cobra.Command, prompt, to, from string) (bool, int) {
	if !announceStdinIsTerminal() {
		return false, announceRefuse(cmd, "confirmation_required", "no terminal to confirm on; pass --yes to send without a prompt", to, from)
	}
	fmt.Print(prompt)
	if !confirmYes() {
		fmt.Fprintln(os.Stderr, "commandem: aborted; no note was stored.")
		return false, 1
	}
	return true, 0
}
