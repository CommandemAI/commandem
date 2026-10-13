package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	archiveSearchFlag = "search-archive"
	archiveQueryFlag  = "query"
)

// Query-only import is an invalid standalone search, not startup permission.
// All known valued operands are consumed before choosing the import boundary.
func archiveSearchRequested(args []string) bool {
	stringFlags := []string{archiveSearchFlag, archiveQueryFlag, archiveReadFlag, archiveItemIndexFlag,
		archiveInspectFlag, archiveOperationFlag, archiveSetupFlag, portableImportPreviewFlag,
		portableImportApplyFlag, portableImportReviewFlag, cursorImportPreviewFlag, cursorImportApplyFlag, "privacy"}
	return portableImportModeRequested(args, archiveSearchFlag, stringFlags...) ||
		portableImportModeRequested(args, archiveQueryFlag, stringFlags...)
}

func archiveSearchFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("exact external archive operation search", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(archiveSearchFlag, "", "Search one explicitly selected existing private archive operation.")
	flags.String(archiveOperationFlag, "", "Exact operation_id from an apply receipt, not a review or setup token.")
	flags.String(archiveQueryFlag, "", "Nonempty literal case-sensitive UTF-8 text, at most 512 bytes; no query echo.")
	flags.Bool("json", false, "Emit private item locators and declared source labels without snippets.")
	flags.BoolP("help", "h", false, "Show exact external archive search usage.")
	return flags
}

func executeArchiveSearch(args []string) int {
	return runArchiveSearch(args, os.Stdout, os.Stderr)
}

func runArchiveSearch(args []string, output, diagnostics io.Writer) int {
	flags := archiveSearchFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "import" {
		return archiveSearchRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	return archiveSearchFromFlags(flags, nil, output, diagnostics)
}

func cmdArchiveSearch(cmd *cobra.Command, args []string) int {
	return archiveSearchFromFlags(cmd.Flags(), args, os.Stdout, os.Stderr)
}

func archiveSearchFromFlags(flags *pflag.FlagSet, positionals []string, output, diagnostics io.Writer) int {
	invalid := len(positionals) != 0 || !flags.Changed(archiveSearchFlag)
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != archiveSearchFlag && flag.Name != archiveOperationFlag && flag.Name != archiveQueryFlag && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem import --search-archive ROOT --operation-id HEX64 --query TEXT --json (literal case-sensitive search; private external item locators; no snippets or native resume)")
		return 0
	}
	root, _ := flags.GetString(archiveSearchFlag)
	operationID, _ := flags.GetString(archiveOperationFlag)
	query, _ := flags.GetString(archiveQueryFlag)
	jsonOutput, _ := flags.GetBool("json")
	if invalid || !flags.Changed(archiveOperationFlag) || !flags.Changed(archiveQueryFlag) ||
		!archiveInspectionRootValid(root) || !archiveInspectionOperationValid(operationID) ||
		!platformimport.ValidArchiveSearchQuery(query) || !jsonOutput {
		return archiveSearchRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	// Pure query/root/operation admission precedes unchanged root observation.
	// No stdin, privacy, dotenv, registry, sources or providers are resolved here.
	store, err := platformimport.NewArchiveStore(root)
	if err != nil {
		return archiveSearchRefusal(diagnostics, err, "search_failed", 1)
	}
	search, err := store.SearchOperation(context.Background(), operationID, query)
	return writeArchiveSearchResult(output, diagnostics, search, err)
}

type archiveSearchResponse struct {
	Format        string                                `json:"format"`
	SchemaVersion int                                   `json:"schema_version"`
	Mode          string                                `json:"mode"`
	Search        platformimport.ArchiveOperationSearch `json:"search"`
}

// Observation errors discard every caller field before any output byte. Writer
// errors may inherently occur after bytes, but do not expose raw diagnostics.
func writeArchiveSearchResult(output, diagnostics io.Writer, search platformimport.ArchiveOperationSearch, err error) int {
	if err != nil {
		return archiveSearchRefusal(diagnostics, err, "search_failed", 1)
	}
	response := archiveSearchResponse{Format: "commandem.external-archive-search", SchemaVersion: 1,
		Mode: "read_only", Search: search}
	if json.NewEncoder(output).Encode(response) != nil {
		return archiveSearchRefusal(diagnostics, nil, "output_failed", 1)
	}
	return 0
}

func archiveSearchRefusal(output io.Writer, err error, fallback string, status int) int {
	fmt.Fprintln(output, "commandem: archive_search", portableImportErrorCode(err, fallback))
	return status
}
