package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const cursorImportApplyFlag = "apply-cursor"

func cursorImportApplyRequested(args []string) bool {
	return portableImportModeRequested(args, cursorImportApplyFlag,
		cursorImportApplyFlag, cursorImportPreviewFlag, portableImportPreviewFlag, portableImportApplyFlag, portableImportReviewFlag, "privacy", archiveSetupFlag, archiveInspectFlag, archiveOperationFlag, archiveReadFlag, archiveItemIndexFlag, archiveSearchFlag, archiveQueryFlag)
}

func executeCursorImportApply(args []string) int {
	return runCursorImportApply(args, os.Stdin, os.Stdout, os.Stderr, os.LookupEnv)
}

func cursorApplyFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("reviewed Cursor import", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(cursorImportApplyFlag, "", "Create-only application of explicitly reviewed Cursor files.")
	flags.String(portableImportReviewFlag, "", "Exact digest from the fresh Cursor preview.")
	flags.String("privacy", "", "Required explicit local retention: standard or strict.")
	flags.Bool("json", false, "Emit the versioned content-free apply receipt.")
	flags.BoolP("help", "h", false, "Show reviewed Cursor apply usage.")
	return flags
}

func runCursorImportApply(args []string, input io.Reader, output, diagnostics io.Writer, lookup func(string) (string, bool)) int {
	flags := cursorApplyFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "import" {
		return cursorApplyRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	return cursorApplyFromFlags(flags, nil, input, output, diagnostics, lookup)
}

func cmdCursorImportApply(cmd *cobra.Command, args []string) int {
	return cursorApplyFromFlags(cmd.Flags(), args, os.Stdin, os.Stdout, os.Stderr, os.LookupEnv)
}

func cursorApplyFromFlags(flags *pflag.FlagSet, positionals []string, input io.Reader, output, diagnostics io.Writer, lookup func(string) (string, bool)) int {
	invalid := len(positionals) != 0 || !flags.Changed(cursorImportApplyFlag)
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != cursorImportApplyFlag && flag.Name != portableImportReviewFlag && flag.Name != "privacy" && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem import --apply-cursor REQUEST.json|- --review-digest SHA256 --privacy standard|strict --json (create-only; opaque Markdown/inactive rules; no recovery)")
		return 0
	}
	requestPath, _ := flags.GetString(cursorImportApplyFlag)
	reviewed, _ := flags.GetString(portableImportReviewFlag)
	rawMode, _ := flags.GetString("privacy")
	jsonOutput, _ := flags.GetBool("json")
	if invalid || strings.TrimSpace(requestPath) == "" || !jsonOutput || !flags.Changed(portableImportReviewFlag) || !flags.Changed("privacy") || !portableReviewDigestValid(reviewed) || strings.TrimSpace(rawMode) == "" {
		return cursorApplyRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	mode, err := portableImportApplyPrivacy(rawMode, lookup)
	if err != nil {
		return cursorApplyRefusal(diagnostics, nil, "retention", 2)
	}
	prepared, failure := prepareCursorImport(requestPath, input)
	if failure != nil {
		return cursorApplyRefusal(diagnostics, failure.cause, failure.code, failure.status)
	}
	if subtle.ConstantTimeCompare([]byte(reviewed), []byte(prepared.digest)) != 1 {
		return cursorApplyRefusal(diagnostics, nil, "review_changed", 1)
	}
	// Outer Cursor token and core Plan token are intentionally different.
	plan, err := platformimport.AdmitPlan(prepared.preview, prepared.preview.Digest(), prepared.input)
	if err != nil {
		return cursorApplyRefusal(diagnostics, err, "plan_admission", 1)
	}
	binding := platformimport.SelectedFilesBinding{Root: prepared.request.SourceRoot,
		Files: cursorImportSelectedFiles(prepared.request), Digest: prepared.selected.BindingDigest}
	receipt, err := prepared.store.ApplySelectedFiles(context.Background(), plan, prepared.input, binding, mode)
	return writeCursorImportApplyResult(output, diagnostics, reviewed, receipt, err)
}

type cursorImportApplyResponse struct {
	Format        string                             `json:"format"`
	SchemaVersion int                                `json:"schema_version"`
	Mode          string                             `json:"mode"`
	ReviewDigest  string                             `json:"review_digest"`
	Qualification cursorImportQualification          `json:"qualification"`
	Receipt       platformimport.ArchiveApplyReceipt `json:"receipt"`
	Error         string                             `json:"error,omitempty"`
}

func writeCursorImportApplyResult(output, diagnostics io.Writer, reviewed string, receipt platformimport.ArchiveApplyReceipt, err error) int {
	response := cursorImportApplyResponse{Format: "commandem.cursor-import-apply", SchemaVersion: 1,
		Mode: "create_only", ReviewDigest: reviewed, Receipt: receipt,
		Qualification: cursorImportQualification{ChatSchema: "unqualified_opaque_markdown", RuleActivation: "inactive"}}
	if err != nil {
		response.Error = cursorImportErrorCode(err, "apply_failed")
	} else if !receipt.Complete {
		response.Error = "apply_incomplete"
	}
	if response.Error != "" {
		response.Receipt.Complete = false
	}
	if json.NewEncoder(output).Encode(response) != nil {
		return cursorApplyRefusal(diagnostics, nil, "output_failed", 1)
	}
	if response.Error != "" {
		return cursorApplyRefusal(diagnostics, nil, response.Error, 1)
	}
	return 0
}

func cursorApplyRefusal(output io.Writer, err error, fallback string, status int) int {
	fmt.Fprintln(output, "commandem: cursor_apply", cursorImportErrorCode(err, fallback))
	return status
}
