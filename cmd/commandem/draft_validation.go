package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Draft validation deliberately precedes ordinary startup: loading preferences
// can migrate legacy state, and a draft must never be replaced by on-disk input.
const maxDraftValidationBytes = 16 << 20

func draftValidationRequested(args []string) bool {
	if len(args) < 2 || (args[0] != "prefs" && args[0] != "manifest") {
		return false
	}
	selected := false
	for _, token := range args[1:] {
		if token == "--" {
			break
		}
		if token == "--validate-stdin" {
			selected = true
			continue
		}
		if strings.HasPrefix(token, "--validate-stdin=") {
			value, err := strconv.ParseBool(strings.TrimPrefix(token, "--validate-stdin="))
			if err != nil {
				return true
			} // Refuse malformed selected intent before startup.
			selected = value
		}
	}
	return selected
}

// Parse failures can precede --json. Read its bool intent without consuming
// stdin or exposing the offending argument, while retaining -- semantics.
func draftValidationJSONRequested(args []string) bool {
	selected := false
	for _, token := range args {
		if token == "--" {
			break
		}
		if token == "--json" {
			selected = true
			continue
		}
		if strings.HasPrefix(token, "--json=") {
			selected, _ = strconv.ParseBool(strings.TrimPrefix(token, "--json="))
		}
	}
	return selected
}

// Only the exact two selected verbs bypass startup. pflag retains its normal
// bool and -- operand semantics; write flags and unknown flags are refused.
func tryDraftValidation(args []string) (bool, int) {
	if !draftValidationRequested(args) {
		return false, 0
	}
	flags := pflag.NewFlagSet("validate-stdin", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	selected := flags.Bool("validate-stdin", false, "")
	jsonOut := flags.Bool("json", false, "")
	err := flags.Parse(args[1:])
	operands := flags.Args()
	if err != nil || !*selected || (args[0] == "prefs" && len(operands) != 0) || len(operands) > 1 {
		return true, emitDraftValidation(draftValidationJSONRequested(args[1:]), false, "invalid_arguments", 2)
	}
	base := "."
	if len(operands) == 1 {
		base = operands[0]
	}
	return true, validateStdinDraft(args[0], base, *jsonOut)
}

// Leaf handlers share the same validation so direct Cobra users cannot mix a
// draft read with write/clear/edit/primary actions or trigger a disk lookup.
func draftValidationFromCommand(cmd *cobra.Command, args []string, verb string) (bool, int) {
	selected, _ := cmd.Flags().GetBool("validate-stdin")
	if !selected {
		return false, 0
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	invalid := (verb == "prefs" && len(args) != 0) || len(args) > 1
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name != "validate-stdin" && flag.Name != "json" {
			invalid = true
		}
	})
	if invalid {
		return true, emitDraftValidation(jsonOut, false, "invalid_arguments", 2)
	}
	base := "."
	if len(args) == 1 {
		base = args[0]
	}
	return true, validateStdinDraft(verb, base, jsonOut)
}

func validateStdinDraft(verb, base string, jsonOut bool) int {
	data, err := io.ReadAll(io.LimitReader(os.Stdin, maxDraftValidationBytes+1))
	if err != nil {
		return emitDraftValidation(jsonOut, false, "read_failed", 1)
	}
	if len(data) > maxDraftValidationBytes {
		return emitDraftValidation(jsonOut, false, "draft_too_large", 1)
	}
	if verb == "prefs" {
		err = support.ValidatePreferencesTOML(data)
	} else {
		// Resolve the caller's optional lexical base without reading a project
		// or consulting its registry. The pure validator requires it absolute.
		absolute, baseErr := filepath.Abs(base)
		if baseErr != nil {
			return emitDraftValidation(jsonOut, false, "invalid_values", 1)
		}
		err = registry.ValidateManifestTOML(data, absolute)
	}
	if err == nil {
		return emitDraftValidation(jsonOut, true, "valid", 0)
	}
	code := "invalid_values"
	if errors.Is(err, support.ErrPreferencesTOMLSyntax) || errors.Is(err, registry.ErrManifestTOMLSyntax) {
		code = "invalid_toml"
	}
	return emitDraftValidation(jsonOut, false, code, 1)
}

func emitDraftValidation(jsonOut, valid bool, code string, status int) int {
	if jsonOut {
		output := struct {
			SchemaVersion int `json:"schema_version"`
			Validation    struct {
				Valid bool   `json:"valid"`
				Code  string `json:"code"`
			} `json:"validation"`
		}{SchemaVersion: 1}
		output.Validation.Valid, output.Validation.Code = valid, code
		if err := json.NewEncoder(os.Stdout).Encode(output); err != nil {
			return 1
		}
		return status
	}
	message := map[string]string{
		"valid": "draft is valid", "invalid_toml": "draft has invalid TOML or field types",
		"invalid_values":    "draft has invalid preference or manifest values",
		"invalid_arguments": "use prefs --validate-stdin [--json] or manifest --validate-stdin [base-directory] [--json] without write flags",
		"read_failed":       "could not read draft", "draft_too_large": "draft exceeds the 16 MiB validation limit",
	}[code]
	writer := io.Writer(os.Stderr)
	if valid {
		writer = os.Stdout
	}
	if _, err := fmt.Fprintln(writer, "commandem: "+message); err != nil {
		return 1
	}
	return status
}
