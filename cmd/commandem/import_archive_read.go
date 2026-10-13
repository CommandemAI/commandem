package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	archiveReadFlag      = "read-archive"
	archiveItemIndexFlag = "item-index"
)

// A read root or item selector chooses this boundary. An operation selector
// alone retains the existing operation-inspection refusal, not a content read.
func archiveReadRequested(args []string) bool {
	stringFlags := []string{archiveReadFlag, archiveItemIndexFlag, archiveInspectFlag, archiveOperationFlag,
		archiveSetupFlag, portableImportPreviewFlag, portableImportApplyFlag, portableImportReviewFlag,
		cursorImportPreviewFlag, cursorImportApplyFlag, "privacy", archiveSearchFlag, archiveQueryFlag}
	return portableImportModeRequested(args, archiveReadFlag, stringFlags...) ||
		portableImportModeRequested(args, archiveItemIndexFlag, stringFlags...)
}

func archiveReadFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("exact external archive item reading", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(archiveReadFlag, "", "Read one private inert record in an explicit existing archive root.")
	flags.String(archiveOperationFlag, "", "Exact operation_id from an apply receipt, not a review or setup token.")
	flags.String(archiveItemIndexFlag, "", "Exact item index from the selected operation, canonical decimal 0..255.")
	flags.Bool("json", false, "Emit the selected private external archive record.")
	flags.BoolP("help", "h", false, "Show exact external archive item reading usage.")
	return flags
}

func executeArchiveRead(args []string) int {
	return runArchiveRead(args, os.Stdout, os.Stderr)
}

func runArchiveRead(args []string, output, diagnostics io.Writer) int {
	flags := archiveReadFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "import" {
		return archiveReadRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	return archiveReadFromFlags(flags, nil, output, diagnostics)
}

func cmdArchiveRead(cmd *cobra.Command, args []string) int {
	return archiveReadFromFlags(cmd.Flags(), args, os.Stdout, os.Stderr)
}

func archiveReadFromFlags(flags *pflag.FlagSet, positionals []string, output, diagnostics io.Writer) int {
	invalid := len(positionals) != 0 || !flags.Changed(archiveReadFlag)
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != archiveReadFlag && flag.Name != archiveOperationFlag && flag.Name != archiveItemIndexFlag && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem import --read-archive ROOT --operation-id HEX64 --item-index N --json (read-only private external content; no native resume, rule activation or rollback)")
		return 0
	}
	root, _ := flags.GetString(archiveReadFlag)
	operationID, _ := flags.GetString(archiveOperationFlag)
	rawIndex, _ := flags.GetString(archiveItemIndexFlag)
	index, validIndex := archiveReadItemIndex(rawIndex)
	jsonOutput, _ := flags.GetBool("json")
	if invalid || !flags.Changed(archiveOperationFlag) || !flags.Changed(archiveItemIndexFlag) || !archiveInspectionOperationValid(operationID) || !archiveInspectionRootValid(root) || !validIndex || !jsonOutput {
		return archiveReadRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	// Pure selectors precede root admission. This path neither resolves privacy
	// nor reads stdin, original sources, credentials, preferences or providers.
	store, err := platformimport.NewArchiveStore(root)
	if err != nil {
		return archiveReadRefusal(diagnostics, err, "read_failed", 1)
	}
	item, err := store.ReadOperationItem(context.Background(), operationID, index)
	return writeArchiveReadResult(output, diagnostics, item, err)
}

func archiveReadItemIndex(value string) (int, bool) {
	if value == "" || len(value) > 3 || len(value) > 1 && value[0] == '0' {
		return 0, false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return 0, false
		}
	}
	index, err := strconv.Atoi(value)
	return index, err == nil && index <= 255
}

type archiveReadResponse struct {
	Format        string                         `json:"format"`
	SchemaVersion int                            `json:"schema_version"`
	Mode          string                         `json:"mode"`
	Item          platformimport.ArchiveItemRead `json:"item"`
}

// The success object contains private content by explicit request. On any core
// refusal, discard even a populated caller object before the first output byte.
func writeArchiveReadResult(output, diagnostics io.Writer, item platformimport.ArchiveItemRead, err error) int {
	if err != nil {
		return archiveReadRefusal(diagnostics, err, "read_failed", 1)
	}
	response := archiveReadResponse{Format: "commandem.external-archive-read", SchemaVersion: 1,
		Mode: "read_only", Item: item}
	if json.NewEncoder(output).Encode(response) != nil {
		return archiveReadRefusal(diagnostics, nil, "output_failed", 1)
	}
	return 0
}

func archiveReadRefusal(output io.Writer, err error, fallback string, status int) int {
	fmt.Fprintln(output, "commandem: archive_read", portableImportErrorCode(err, fallback))
	return status
}
