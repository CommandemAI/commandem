package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	archiveInspectFlag   = "inspect-archive"
	archiveOperationFlag = "operation-id"
)

// Either selector requests this standalone boundary. An operation ID without
// its explicit root must refuse before ordinary startup, not discover history.
func archiveInspectionRequested(args []string) bool {
	stringFlags := []string{archiveInspectFlag, archiveOperationFlag, archiveSetupFlag,
		portableImportPreviewFlag, portableImportApplyFlag, portableImportReviewFlag,
		cursorImportPreviewFlag, cursorImportApplyFlag, "privacy", archiveReadFlag, archiveItemIndexFlag, archiveSearchFlag, archiveQueryFlag}
	return portableImportModeRequested(args, archiveInspectFlag, stringFlags...) ||
		portableImportModeRequested(args, archiveOperationFlag, stringFlags...)
}

func archiveInspectionFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("exact archive operation inspection", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(archiveInspectFlag, "", "Read-only inspection in an explicit existing private archive root.")
	flags.String(archiveOperationFlag, "", "Exact operation_id from the apply receipt, not a review or setup token.")
	flags.Bool("json", false, "Emit the versioned content-free operation inspection.")
	flags.BoolP("help", "h", false, "Show exact-operation inspection usage.")
	return flags
}

func executeArchiveInspection(args []string) int {
	return runArchiveInspection(args, os.Stdout, os.Stderr)
}

func runArchiveInspection(args []string, output, diagnostics io.Writer) int {
	flags := archiveInspectionFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "import" {
		return archiveInspectionRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	return archiveInspectionFromFlags(flags, nil, output, diagnostics)
}

func cmdArchiveInspection(cmd *cobra.Command, args []string) int {
	return archiveInspectionFromFlags(cmd.Flags(), args, os.Stdout, os.Stderr)
}

func archiveInspectionFromFlags(flags *pflag.FlagSet, positionals []string, output, diagnostics io.Writer) int {
	invalid := len(positionals) != 0 || !flags.Changed(archiveInspectFlag)
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != archiveInspectFlag && flag.Name != archiveOperationFlag && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem import --inspect-archive ROOT --operation-id HEX64 --json (read-only; apply operation_id; no recovery or rollback)")
		return 0
	}
	root, _ := flags.GetString(archiveInspectFlag)
	operationID, _ := flags.GetString(archiveOperationFlag)
	jsonOutput, _ := flags.GetBool("json")
	if invalid || !flags.Changed(archiveOperationFlag) || !archiveInspectionOperationValid(operationID) || !archiveInspectionRootValid(root) || !jsonOutput {
		return archiveInspectionRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	// This read-only diagnostic has no retention or environment resolver. Pure
	// selectors are admitted before even the unchanged root constructor reads.
	store, err := platformimport.NewArchiveStore(root)
	if err != nil {
		return archiveInspectionRefusal(diagnostics, err, "inspection_failed", 1)
	}
	inspection, err := store.InspectOperation(context.Background(), operationID)
	return writeArchiveInspectionResult(output, diagnostics, inspection, err)
}

func archiveInspectionOperationValid(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func archiveInspectionRootValid(value string) bool {
	if value == "" || len(value) > 4096 || !utf8.ValidString(value) || !filepath.IsAbs(value) || filepath.Clean(value) != value || strings.Contains(value, "\\") {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	_, count := secrets.Redact(value)
	return count == 0
}

type archiveInspectionResponse struct {
	Format        string                                    `json:"format"`
	SchemaVersion int                                       `json:"schema_version"`
	Mode          string                                    `json:"mode"`
	Inspection    platformimport.ArchiveOperationInspection `json:"inspection"`
}

// Observation is all-or-error. A partial caller object must never escape when
// the core reports error, and historical completion is not current ownership.
func writeArchiveInspectionResult(output, diagnostics io.Writer, inspection platformimport.ArchiveOperationInspection, err error) int {
	if err != nil {
		return archiveInspectionRefusal(diagnostics, err, "inspection_failed", 1)
	}
	response := archiveInspectionResponse{Format: "commandem.archive-operation-inspection", SchemaVersion: 1,
		Mode: "read_only", Inspection: inspection}
	if json.NewEncoder(output).Encode(response) != nil {
		return archiveInspectionRefusal(diagnostics, nil, "output_failed", 1)
	}
	return 0
}

func archiveInspectionRefusal(output io.Writer, err error, fallback string, status int) int {
	fmt.Fprintln(output, "commandem: archive_inspect", portableImportErrorCode(err, fallback))
	return status
}
