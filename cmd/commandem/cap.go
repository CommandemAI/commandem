package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/capbroker"
	"github.com/spf13/cobra"
)

// cmdCap is the CapBroker verb surface (phase 136). The floor never leaves
// --disallowedTools; `cap exec` is the mediated path an unattended run takes
// to a hard-floor capability, authorized by an in-memory grant a live human
// minted at spawn (autopilot --cap). See the cap broker design design note (internal).
//
//	cap exec -- <argv>        run a floor command through the run's broker
//	cap suggest -- <argv>     print the narrowest pattern that authorizes it
//	cap test <pat> -- <argv>  inspect the matcher (does this pattern allow this?)
//	cap audit [-n N]          the mint/use/deny ledger
//	cap passphrase [--check]  enroll (or verify) the offline passphrase factor
func cmdCap(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem cap <exec|suggest|test|audit|passphrase> ...")
		return 2
	}
	switch args[0] {
	case "exec":
		return capExec(splitDashDash(args[1:]))
	case "suggest":
		return capSuggest(splitDashDash(args[1:]))
	case "test":
		return capTest(cmd, args[1:])
	case "audit":
		return capAudit(cmd)
	case "passphrase":
		return capPassphrase(cmd)
	case "touchid":
		return capTouchID(cmd)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown cap subcommand %q (want exec|suggest|test|audit|passphrase|touchid).\n", args[0])
		return 2
	}
}

// splitDashDash returns the argv after a literal `--`, or the args as-is if
// there is no `--` (so `cap exec aws s3 ...` also works).
func splitDashDash(args []string) []string {
	for i, a := range args {
		if a == "--" {
			return args[i+1:]
		}
	}
	return args
}

func capExec(argv []string) int {
	if len(argv) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem cap exec -- <command> [args...]")
		return 2
	}
	exit, err := capbroker.Call(argv, os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: cap exec %v\n", err)
		if exit == 0 {
			exit = 1
		}
	}
	return exit
}

func capSuggest(argv []string) int {
	if len(argv) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem cap suggest -- <command> [args...]")
		return 2
	}
	fmt.Printf("commandem: narrowest grant for this exact command:\n")
	fmt.Printf("  --cap '%s'\n", strings.Join(argv, " "))
	fmt.Printf("commandem: (exact-argv; every token fixed. Widen only by typing a pinned pattern on the card.)\n")
	return 0
}

func capTest(cmd *cobra.Command, args []string) int {
	pat, _ := cmd.Flags().GetString("cap")
	argv := splitDashDash(args)
	if pat == "" || len(argv) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem cap test --cap '<pattern>' -- <command> [args...]")
		return 2
	}
	marshalled := strings.ReplaceAll(pat, " ", "\x00")
	if allow, reason := capbroker.Inspect(marshalled, argv); allow {
		fmt.Printf("ALLOW: %q is authorized by --cap %q (%s)\n", strings.Join(argv, " "), pat, reason)
		return 0
	} else {
		fmt.Printf("DENY: %q is NOT authorized by --cap %q -- %s\n", strings.Join(argv, " "), pat, reason)
		return 1
	}
}

func capAudit(cmd *cobra.Command) int {
	n, _ := cmd.Flags().GetInt("lines")
	jsonOut, _ := cmd.Flags().GetBool("json")
	entries := capbroker.Ledger(n)
	if jsonOut {
		return emitJSON(map[string]any{"cap_audit": entries})
	}
	if len(entries) == 0 {
		fmt.Println("commandem: no cap grants exercised yet (the ledger is empty).")
		return 0
	}
	for _, e := range entries {
		line := fmt.Sprintf("%s  %-8s run=%s", e.TS.Local().Format("01-02 15:04:05"), e.Event, e.RunID)
		if e.Argv != "" {
			line += "  " + e.Argv
		}
		if e.ExitPtr != nil {
			line += fmt.Sprintf("  (exit %d)", *e.ExitPtr)
		}
		if e.Detail != "" {
			line += "  -- " + e.Detail
		}
		fmt.Println(line)
	}
	return 0
}

func capPassphrase(cmd *cobra.Command) int {
	if check, _ := cmd.Flags().GetBool("check"); check {
		if capbroker.Enrolled() {
			fmt.Println("commandem: a cap passphrase is enrolled.")
			return 0
		}
		fmt.Println("commandem: no cap passphrase enrolled (run `commandem cap passphrase`).")
		return 1
	}
	// --stdin: the GUI path (the menubar app pipes the passphrase from a
	// SecureField). [new] to enroll, [current, new] to replace, newline-separated.
	if useStdin, _ := cmd.Flags().GetBool("stdin"); useStdin {
		if err := capbroker.EnrollPassphraseStdin(os.Stdin); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println("commandem: cap passphrase enrolled.")
		return 0
	}
	if err := capbroker.PromptEnroll(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Println("commandem: cap passphrase enrolled. It authorizes hard-floor grants at run spawn.")
	return 0
}

// capTouchID enrolls (or checks) the Touch ID / Secure Enclave factor -- the
// un-forgeable presence factor (phase 136 option 2). Once enrolled it is
// PREFERRED over the passphrase at every ceremony, so an agent cannot forge a
// terminal to authorize a hard-floor grant.
func capTouchID(cmd *cobra.Command) int {
	if check, _ := cmd.Flags().GetBool("check"); check {
		if capbroker.TouchIDEnrolled() {
			fmt.Println("commandem: a Touch ID cap factor is enrolled and usable.")
			return 0
		}
		fmt.Println("commandem: no usable Touch ID cap factor (run `commandem cap touchid`; needs the commandem-touchid helper + biometrics).")
		return 1
	}
	fmt.Println("commandem: enrolling a Touch ID factor -- confirm the biometric prompt to create the Secure Enclave key.")
	if err := capbroker.EnrollTouchID(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Println("commandem: Touch ID cap factor enrolled. It is now the preferred factor for hard-floor grants (an agent cannot forge it).")
	return 0
}
