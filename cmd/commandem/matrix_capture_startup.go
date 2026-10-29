package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
)

// Kept finite and inventory-tested: classifying argv must not construct the
// ordinary command tree, migrate preferences or load credentials.
var matrixCaptureSessionOperands = map[string]bool{
	"agent": true, "account": true, "session": true, "before": true, "limit": true, "model": true,
	"label": true, "from": true, "to": true, "score": true, "label-batch": true, "export-links": true,
}

func matrixCaptureStatusRequested(args []string) bool {
	if len(args) < 2 || args[0] != "sessions" {
		return false
	}
	selected := false
	for i := 1; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			break
		}
		if token == "--capture-status" {
			selected = true
			continue
		}
		if strings.HasPrefix(token, "--capture-status=") {
			value, err := strconv.ParseBool(strings.TrimPrefix(token, "--capture-status="))
			if err != nil {
				return false
			}
			selected = value
			continue
		}
		if strings.HasPrefix(token, "--") {
			name, _, hasValue := strings.Cut(strings.TrimPrefix(token, "--"), "=")
			if !hasValue && matrixCaptureSessionOperands[name] && i+1 < len(args) {
				i++
			}
		} else if token == "-n" && i+1 < len(args) {
			i++
		}
	}
	return selected
}

// Only this explicit inspection bypasses ordinary startup. Invalid selected
// requests are refused by a pure two-flag parser before the inspector runs.
func tryMatrixCaptureStatus(args []string) (bool, int) {
	// Ordinary startup strips this global switch. A selected inspection with
	// that prefix must be refused before startup, not normalized into a read.
	normalized := args
	for len(normalized) > 0 && normalized[0] == "--all-workspaces" {
		normalized = normalized[1:]
	}
	if len(normalized) != len(args) && matrixCaptureStatusRequested(normalized) {
		fmt.Fprintln(os.Stderr, "commandem: capture inspection does not accept --all-workspaces")
		return true, 2
	}
	if !matrixCaptureStatusRequested(args) {
		return false, 0
	}
	flags := pflag.NewFlagSet("capture-status", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	capture := flags.Bool("capture-status", false, "")
	jsonOut := flags.Bool("json", false, "")
	flags.ParseErrorsWhitelist.UnknownFlags = false
	if err := flags.Parse(args[1:]); err != nil || !*capture || len(flags.Args()) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: invalid capture inspection; use sessions --capture-status [Project] --json")
		return true, 2
	}
	return true, cmdMatrixCaptureStatus(flags.Args(), *jsonOut)
}
