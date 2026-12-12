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
//
// --check flips it from masking to ENFORCEMENT: scan the given files (or
// stdin) with the high-precision secrets.Scan subset and exit 1 naming each
// file:line finding plus the fix. This is the pre-commit secret-scan gate the
// hooks audit recommended (the hooks audit note (internal) G5): the secrets DIRECTIVE
// could not be measured to change behavior, a deterministic gate needs no
// measuring. It deliberately ignores COMMANDEM_NO_REDACT (that gates display
// masking); the scan's own escape hatch lives in the hook entry
// (COMMANDEM_SKIP_SECRET_SCAN=1, disclosed on stderr).
func cmdRedact(cmd *cobra.Command, args []string) int {
	if chk, _ := cmd.Flags().GetBool("check"); chk {
		return runRedactCheck(args)
	}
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

// runRedactCheck scans each named file (or stdin when no args) and reports
// likely secrets as file:line findings. Exit 1 on any finding, with the fix
// spelled out (no dead ends); 0 clean. An unreadable file is an error (exit
// 2) rather than a silent pass -- a scanner that skips what it cannot read
// would report clean on the exact file it failed to check.
func runRedactCheck(args []string) int {
	type located struct {
		file string
		f    secrets.ScanFinding
	}
	var found []located
	if len(args) == 0 {
		in, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: read stdin: %v\n", err)
			return 2
		}
		for _, f := range secrets.Scan(string(in)) {
			found = append(found, located{"<stdin>", f})
		}
	} else {
		for _, path := range args {
			data, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: redact --check: %v\n", err)
				return 2
			}
			for _, f := range secrets.Scan(string(data)) {
				found = append(found, located{path, f})
			}
		}
	}
	if len(found) == 0 {
		return 0
	}
	for _, l := range found {
		fmt.Printf("%s:%d: likely %s\n", l.file, l.f.Line, l.f.Kind)
	}
	fmt.Printf("\ncommandem: %d likely secret(s). Fix: move the value to a gitignored .env (0600)\n", len(found))
	fmt.Println("and reference it via the environment; if it is a REAL credential, treat it as")
	fmt.Println("exposed and rotate it. A test fixture belongs in the hook's exclude list")
	fmt.Println("(.pre-commit-config.yaml). Escape hatch: COMMANDEM_SKIP_SECRET_SCAN=1 git commit ...")
	return 1
}
