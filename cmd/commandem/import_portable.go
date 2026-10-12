package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const portableImportPreviewFlag = "preview-portable"

// Only the import command selects this startup-free boundary. Message text in
// another verb must not hijack dispatch. Known prefix flag order is supported;
// malformed selected-mode operands still reach the standalone refusal path.
func portableImportPreviewRequested(args []string) bool {
	sawMode := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--"+portableImportPreviewFlag || strings.HasPrefix(arg, "--"+portableImportPreviewFlag+"=") {
			sawMode = true
		}
	}
	if !sawMode || len(args) == 0 {
		return false
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return arg == "import"
		}
		if arg == "--" {
			return i+1 < len(args) && args[i+1] == "import"
		}
		if arg == "--"+portableImportPreviewFlag {
			// pflag consumes the next required string value verbatim, even
			// stdin '-' or a filename '--'; neither is a command delimiter.
			if i+1 < len(args) {
				i++
			}
		}
	}
	// A mode-only prefix is malformed, not permission to run normal startup.
	return true
}

func portablePreviewFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("portable import preview", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(portableImportPreviewFlag, "", "Read-only preview of explicitly selected portable artifacts.")
	flags.Bool("json", false, "Emit the versioned portable preview JSON.")
	flags.BoolP("help", "h", false, "Show portable preview usage.")
	return flags
}

func executePortableImportPreview(args []string) int {
	return runPortableImportPreview(args, os.Stdin, os.Stdout, os.Stderr)
}

// No ordinary root command is constructed: that path owns workspace/env/prefs,
// plugins, native history and other unrelated startup behavior.
func runPortableImportPreview(args []string, input io.Reader, output, diagnostics io.Writer) int {
	flags := portablePreviewFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "import" {
		fmt.Fprintln(diagnostics, "commandem: portable_preview invalid_invocation")
		return 2
	}
	return portableImportPreviewFromFlags(flags, nil, input, output, diagnostics)
}

func cmdPortableImportPreview(cmd *cobra.Command, args []string) int {
	return portableImportPreviewFromFlags(cmd.Flags(), args, os.Stdin, os.Stdout, os.Stderr)
}

func portableImportPreviewFromFlags(flags *pflag.FlagSet, positionals []string, input io.Reader, output, diagnostics io.Writer) int {
	invalid := len(positionals) != 0 || !flags.Changed(portableImportPreviewFlag)
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != portableImportPreviewFlag && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	requestPath, _ := flags.GetString(portableImportPreviewFlag)
	jsonOutput, _ := flags.GetBool("json")
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem import --preview-portable REQUEST.json|- --json (read-only; no apply)")
		return 0
	}
	if invalid || strings.TrimSpace(requestPath) == "" || !jsonOutput {
		fmt.Fprintln(diagnostics, "commandem: portable_preview invalid_invocation")
		return 2
	}
	var data []byte
	var err error
	if requestPath == "-" {
		if input == nil {
			fmt.Fprintln(diagnostics, "commandem: portable_preview request_read")
			return 2
		}
		data, err = io.ReadAll(io.LimitReader(input, platformimport.PortablePreviewRequestLimit+1))
		if err != nil || len(data) > platformimport.PortablePreviewRequestLimit {
			fmt.Fprintln(diagnostics, "commandem: portable_preview request_read")
			return 2
		}
	} else {
		data, err = platformimport.ReadPortablePreviewRequestFile(requestPath)
		if err != nil {
			return portablePreviewRefusal(diagnostics, err, "request_read", 2)
		}
	}
	request, err := platformimport.DecodePortablePreviewRequest(data)
	if err != nil {
		return portablePreviewRefusal(diagnostics, err, "request_schema", 2)
	}
	// A missing store is not an authenticated absent-destination snapshot.
	// Provisioning changes the selected root and needs a separate new review.
	if _, err := os.Lstat(request.ArchiveRoot); errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(diagnostics, "commandem: portable_preview archive_setup_required")
		return 1
	}
	store, err := platformimport.NewArchiveStore(request.ArchiveRoot)
	if err != nil {
		return portablePreviewRefusal(diagnostics, err, "archive_unavailable", 1)
	}
	selected, err := platformimport.ReadSelectedImport(request.SourceRoot, request.ArtifactPath)
	if err != nil {
		return portablePreviewRefusal(diagnostics, err, "selected_source", 1)
	}
	selection := request.Selection()
	destinations, err := store.Observe(selected.Artifact, selection)
	if err != nil {
		return portablePreviewRefusal(diagnostics, err, "destination_state", 1)
	}
	preview, err := platformimport.BuildPreview(platformimport.PreviewInput{
		Artifact: selected.Artifact, Selection: selection,
		Sources: selected.Sources, Destinations: destinations,
	})
	if err != nil {
		return portablePreviewRefusal(diagnostics, err, "preview_admission", 1)
	}
	// This outer token binds physical selection as well as the accepted core
	// bytes/mappings/destinations. It is not a serialized Plan or human consent.
	binding, _ := json.Marshal(struct {
		Version  int                                   `json:"version"`
		Request  platformimport.PortablePreviewRequest `json:"request"`
		Snapshot string                                `json:"snapshot"`
		Core     string                                `json:"core"`
	}{1, request, selected.BindingDigest, preview.Digest()})
	sum := sha256.Sum256(binding)
	response := portableImportPreviewResponse{Format: "commandem.portable-import-preview", SchemaVersion: 1,
		Mode: "read_only", ReviewDigest: hex.EncodeToString(sum[:]),
		Preview: portableImportPreviewResult{Items: preview.Items(), Summary: preview.Summary()}}
	if err := json.NewEncoder(output).Encode(response); err != nil {
		fmt.Fprintln(diagnostics, "commandem: portable_preview output_failed")
		return 1
	}
	return 0
}

type portableImportPreviewResult struct {
	Items   []platformimport.PreviewItem  `json:"items"`
	Summary platformimport.PreviewSummary `json:"summary"`
}

type portableImportPreviewResponse struct {
	Format        string                      `json:"format"`
	SchemaVersion int                         `json:"schema_version"`
	Mode          string                      `json:"mode"`
	ReviewDigest  string                      `json:"review_digest"`
	Preview       portableImportPreviewResult `json:"preview"`
}

func portablePreviewRefusal(output io.Writer, err error, fallback string, exit int) int {
	var refusal *platformimport.ValidationError
	code := fallback
	if errors.As(err, &refusal) {
		code = refusal.Code
	}
	fmt.Fprintln(output, "commandem: portable_preview", code)
	return exit
}
