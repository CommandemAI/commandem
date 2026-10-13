package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const archiveSetupFlag = "setup-archive"

func archiveSetupRequested(args []string) bool {
	return portableImportModeRequested(args, archiveSetupFlag, archiveSetupFlag,
		portableImportPreviewFlag, portableImportApplyFlag, portableImportReviewFlag, "privacy", cursorImportPreviewFlag, cursorImportApplyFlag, archiveInspectFlag, archiveOperationFlag, archiveReadFlag, archiveItemIndexFlag, archiveSearchFlag, archiveQueryFlag)
}

func archiveSetupFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("explicit archive directory setup", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(archiveSetupFlag, "", "Explicit private archive root; existing safe parent required.")
	flags.String("privacy", "", "Required explicit local retention: standard or strict.")
	flags.Bool("json", false, "Emit the versioned content-free setup receipt.")
	flags.BoolP("help", "h", false, "Show explicit archive setup usage.")
	return flags
}

func executeArchiveSetup(args []string) int {
	return runArchiveSetup(args, os.Stdout, os.Stderr, os.LookupEnv)
}

func runArchiveSetup(args []string, output, diagnostics io.Writer, lookup func(string) (string, bool)) int {
	flags := archiveSetupFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "import" {
		return archiveSetupRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	return archiveSetupFromFlags(flags, nil, output, diagnostics, lookup)
}

func cmdArchiveSetup(cmd *cobra.Command, args []string) int {
	return archiveSetupFromFlags(cmd.Flags(), args, os.Stdout, os.Stderr, os.LookupEnv)
}

func archiveSetupFromFlags(flags *pflag.FlagSet, positionals []string, output, diagnostics io.Writer, lookup func(string) (string, bool)) int {
	invalid := len(positionals) != 0 || !flags.Changed(archiveSetupFlag)
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != archiveSetupFlag && flag.Name != "privacy" && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem import --setup-archive ROOT --privacy standard|strict --json (one private leaf; existing safe parent; no import/repair/recursive setup)")
		return 0
	}
	root, _ := flags.GetString(archiveSetupFlag)
	rawMode, _ := flags.GetString("privacy")
	jsonOutput, _ := flags.GetBool("json")
	if invalid || strings.TrimSpace(root) == "" || !flags.Changed("privacy") || strings.TrimSpace(rawMode) == "" || !jsonOutput {
		return archiveSetupRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	mode, err := portableImportApplyPrivacy(rawMode, lookup)
	if err != nil {
		return archiveSetupRefusal(diagnostics, nil, "retention", 2)
	}
	receipt, err := platformimport.SetupArchiveRoot(context.Background(), root, mode)
	return writeArchiveSetupResult(output, diagnostics, receipt, err)
}

type archiveSetupResponse struct {
	Format        string                             `json:"format"`
	SchemaVersion int                                `json:"schema_version"`
	Mode          string                             `json:"mode"`
	Receipt       platformimport.ArchiveSetupReceipt `json:"receipt"`
	Error         string                             `json:"error,omitempty"`
}

func writeArchiveSetupResult(output, diagnostics io.Writer, receipt platformimport.ArchiveSetupReceipt, err error) int {
	response := archiveSetupResponse{Format: "commandem.archive-root-setup", SchemaVersion: 1,
		Mode: "explicit_setup", Receipt: receipt}
	if err != nil {
		response.Error = portableImportErrorCode(err, "setup_failed")
	} else if !receipt.Ready {
		response.Error = "setup_incomplete"
	}
	if response.Error != "" {
		response.Receipt.Ready = false
		response.Receipt.BindingDigest = ""
	}
	if json.NewEncoder(output).Encode(response) != nil {
		return archiveSetupRefusal(diagnostics, nil, "output_failed", 1)
	}
	if response.Error != "" {
		return archiveSetupRefusal(diagnostics, nil, response.Error, 1)
	}
	return 0
}

func archiveSetupRefusal(output io.Writer, err error, fallback string, status int) int {
	fmt.Fprintln(output, "commandem: archive_setup", portableImportErrorCode(err, fallback))
	return status
}
