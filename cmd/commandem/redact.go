package main

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// cmdRedact is a stdin->stdout filter that masks likely credentials
// (internal/secrets). It's the shared masking primitive any surface can pipe
// through -- notably the app's Diff tab, which reads `git diff` directly rather
// than a commandem verb, so it can't inherit the log/diff/search masking. It
// honors the same COMMANDEM_NO_REDACT gate as the rest of the surface so the
// opt-out is uniform; `--count` reports how many were masked to stderr.
func cmdRedact(cmd *cobra.Command, _ []string) int {
	showCount, _ := cmd.Flags().GetBool("count")
	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read stdin: %v\n", err)
		return 1
	}
	// Honor the same COMMANDEM_NO_REDACT gate as every other surface, so the
	// opt-out is uniform (the app's Diff tab pipes through this verb).
	n := 0
	text := string(in)
	if secrets.Enabled() {
		text, n = secrets.Redact(text)
	}
	fmt.Print(text)
	if showCount {
		fmt.Fprintf(os.Stderr, "commandem: redacted %d secret(s)\n", n)
	}
	return 0
}
