package main

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	portableImportApplyFlag  = "apply-portable"
	portableImportReviewFlag = "review-digest"
)

func portableImportApplyRequested(args []string) bool {
	return portableImportModeRequested(args, portableImportApplyFlag,
		portableImportApplyFlag, portableImportReviewFlag, "privacy", portableImportPreviewFlag, cursorImportPreviewFlag, cursorImportApplyFlag, archiveSetupFlag, archiveInspectFlag, archiveOperationFlag, archiveReadFlag, archiveItemIndexFlag, archiveSearchFlag, archiveQueryFlag)
}

func portableApplyFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("reviewed portable import", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(portableImportApplyFlag, "", "Create-only application of a reviewed portable request.")
	flags.String(portableImportReviewFlag, "", "Exact digest from the fresh read-only preview.")
	flags.String("privacy", "", "Required explicit local-retention mode: standard or strict.")
	flags.Bool("json", false, "Emit the versioned apply receipt.")
	flags.BoolP("help", "h", false, "Show reviewed portable apply usage.")
	return flags
}

func executePortableImportApply(args []string) int {
	return runPortableImportApply(args, os.Stdin, os.Stdout, os.Stderr, os.LookupEnv)
}

func runPortableImportApply(args []string, input io.Reader, output, diagnostics io.Writer, lookup func(string) (string, bool)) int {
	flags := portableApplyFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "import" {
		return portableApplyRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	return portableImportApplyFromFlags(flags, nil, input, output, diagnostics, lookup)
}

func cmdPortableImportApply(cmd *cobra.Command, args []string) int {
	return portableImportApplyFromFlags(cmd.Flags(), args, os.Stdin, os.Stdout, os.Stderr, os.LookupEnv)
}

func portableImportApplyFromFlags(flags *pflag.FlagSet, positionals []string, input io.Reader, output, diagnostics io.Writer, lookup func(string) (string, bool)) int {
	invalid := len(positionals) != 0 || !flags.Changed(portableImportApplyFlag)
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != portableImportApplyFlag && flag.Name != portableImportReviewFlag && flag.Name != "privacy" && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem import --apply-portable REQUEST.json|- --review-digest SHA256 --privacy standard|strict --json (create-only; no recovery/rollback)")
		return 0
	}
	requestPath, _ := flags.GetString(portableImportApplyFlag)
	reviewed, _ := flags.GetString(portableImportReviewFlag)
	rawMode, _ := flags.GetString("privacy")
	jsonOutput, _ := flags.GetBool("json")
	if invalid || strings.TrimSpace(requestPath) == "" || !jsonOutput || !flags.Changed(portableImportReviewFlag) || !flags.Changed("privacy") || strings.TrimSpace(rawMode) == "" || !portableReviewDigestValid(reviewed) {
		return portableApplyRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	mode, err := portableImportApplyPrivacy(rawMode, lookup)
	if err != nil {
		return portableApplyRefusal(diagnostics, nil, "retention", 2)
	}
	prepared, failure := preparePortableImport(requestPath, input)
	if failure != nil {
		return portableApplyRefusal(diagnostics, failure.cause, failure.code, failure.status)
	}
	// The CLI token binds physical selection and the request; AdmitPlan below
	// separately consumes the existing core digest. Never confuse the two.
	if subtle.ConstantTimeCompare([]byte(reviewed), []byte(prepared.digest)) != 1 {
		return portableApplyRefusal(diagnostics, nil, "review_changed", 1)
	}
	plan, err := platformimport.AdmitPlan(prepared.preview, prepared.preview.Digest(), prepared.input)
	if err != nil {
		return portableApplyRefusal(diagnostics, err, "plan_admission", 1)
	}
	binding := platformimport.SelectedSourceBinding{
		Root: prepared.request.SourceRoot, ArtifactPath: prepared.request.ArtifactPath,
		Digest: prepared.selected.BindingDigest,
	}
	receipt, err := prepared.store.ApplySelected(context.Background(), plan, prepared.input, binding, mode)
	return writePortableImportApplyResult(output, diagnostics, reviewed, receipt, err)
}

func portableReviewDigestValid(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// Retention is explicit and environment-only admission performs no resolver or
// preference loading. Incognito/unknown inherited state cannot be overridden.
func portableImportApplyPrivacy(raw string, lookup func(string) (string, bool)) (privacy.Mode, error) {
	refusal := errors.New("retention")
	if strings.TrimSpace(raw) == "" {
		return "", refusal
	}
	mode, err := privacy.ParseMode(raw)
	if err != nil || mode == privacy.ModeIncognito {
		return "", refusal
	}
	if lookup == nil {
		return mode, nil
	}
	if value, ok := lookup("COMMANDEM_CHAT_INCOGNITO"); ok && value != "" && value != "0" {
		return "", refusal
	}
	if value, ok := lookup("COMMANDEM_PRIVACY_MODE"); ok && value != "" {
		if strings.TrimSpace(value) == "" {
			return "", refusal
		}
		ambient, err := privacy.ParseMode(value)
		if err != nil || ambient == privacy.ModeIncognito || ambient == privacy.ModeStrict && mode != privacy.ModeStrict {
			return "", refusal
		}
	}
	return mode, nil
}

type portableImportApplyResponse struct {
	Format        string                             `json:"format"`
	SchemaVersion int                                `json:"schema_version"`
	Mode          string                             `json:"mode"`
	ReviewDigest  string                             `json:"review_digest"`
	Receipt       platformimport.ArchiveApplyReceipt `json:"receipt"`
	Error         string                             `json:"error,omitempty"`
}

// Unlike pre-admission refusal, a called writer may have retained material.
// Preserve its actual outcomes even on failure; never infer atomic rollback.
func writePortableImportApplyResult(output, diagnostics io.Writer, reviewed string, receipt platformimport.ArchiveApplyReceipt, err error) int {
	response := portableImportApplyResponse{Format: "commandem.portable-import-apply", SchemaVersion: 1,
		Mode: "create_only", ReviewDigest: reviewed, Receipt: receipt}
	if err != nil {
		response.Error = portableImportErrorCode(err, "apply_failed")
	} else if !receipt.Complete {
		response.Error = "apply_incomplete"
	}
	if response.Error != "" {
		// Complete=true is not justified by an error, even if an earlier
		// outcome proves a particular retained item really was committed.
		response.Receipt.Complete = false
	}
	if encodeErr := json.NewEncoder(output).Encode(response); encodeErr != nil {
		return portableApplyRefusal(diagnostics, nil, "output_failed", 1)
	}
	if response.Error != "" {
		return portableApplyRefusal(diagnostics, nil, response.Error, 1)
	}
	return 0
}

func portableApplyRefusal(output io.Writer, err error, fallback string, exit int) int {
	fmt.Fprintln(output, "commandem: portable_apply", portableImportErrorCode(err, fallback))
	return exit
}
