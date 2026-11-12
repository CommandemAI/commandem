package main

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// Signal IDs are opaque references, not an authorization or a live lookup.
// Retain their exact bytes across retries even if the source has aged out.
func originSignalFlag(cmd *cobra.Command) (string, error) {
	value, _ := cmd.Flags().GetString("origin-signal")
	if value == "" && !cmd.Flags().Changed("origin-signal") {
		return "", nil
	}
	if value == "" || len(value) > 512 || !utf8.ValidString(value) || strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl) {
		return "", fmt.Errorf("--origin-signal requires a nonempty signal id of at most 512 bytes, without control characters or outer whitespace")
	}
	return value, nil
}
