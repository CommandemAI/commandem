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
	return portableImportModeRequested(args, portableImportPreviewFlag,
		portableImportPreviewFlag, portableImportApplyFlag, portableImportReviewFlag, "privacy", cursorImportPreviewFlag, cursorImportApplyFlag, archiveSetupFlag, archiveInspectFlag, archiveOperationFlag, archiveReadFlag, archiveItemIndexFlag, archiveSearchFlag, archiveQueryFlag)
}

// This scans only the supported standalone grammar. Unknown valued prefixes
// are not guessed; unrelated verbs and everything after a literal -- stay out.
func portableImportModeRequested(args []string, mode string, stringFlags ...string) bool {
	sawMode, command := false, ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if command == "" && i+1 < len(args) {
				command = args[i+1]
			}
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			if command == "" {
				command = arg
			}
			continue
		}
		if arg == "--"+mode || strings.HasPrefix(arg, "--"+mode+"=") {
			sawMode = true
		}
		for _, name := range stringFlags {
			if arg == "--"+name && i+1 < len(args) {
				// Required string operands consume even '-' or '--'.
				i++
				break
			}
		}
	}
	// A mode-only prefix is malformed, not permission to run normal startup.
	return sawMode && (command == "" || command == "import")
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
	prepared, failure := preparePortableImport(requestPath, input)
	if failure != nil {
		return portablePreviewRefusal(diagnostics, failure.cause, failure.code, failure.status)
	}
	response := portableImportPreviewResponse{Format: "commandem.portable-import-preview", SchemaVersion: 1,
		Mode: "read_only", ReviewDigest: prepared.digest,
		Preview: portableImportPreviewResult{Items: prepared.preview.Items(), Summary: prepared.preview.Summary()}}
	if err := json.NewEncoder(output).Encode(response); err != nil {
		fmt.Fprintln(diagnostics, "commandem: portable_preview output_failed")
		return 1
	}
	return 0
}

type preparedPortableImport struct {
	request  platformimport.PortablePreviewRequest
	selected platformimport.SelectedImport
	store    *platformimport.ArchiveStore
	input    platformimport.PreviewInput
	preview  platformimport.Preview
	digest   string
}

type portableImportReadError struct {
	cause  error
	code   string
	status int
}

// Both modes prepare the exact accepted read-only review, without constructing
// the ordinary command tree or resolving environment/preferences/accounts.
func preparePortableImport(requestPath string, input io.Reader) (preparedPortableImport, *portableImportReadError) {
	fail := func(err error, code string, status int) (preparedPortableImport, *portableImportReadError) {
		return preparedPortableImport{}, &portableImportReadError{err, code, status}
	}
	var data []byte
	var err error
	if requestPath == "-" {
		if input == nil {
			return fail(nil, "request_read", 2)
		}
		data, err = io.ReadAll(io.LimitReader(input, platformimport.PortablePreviewRequestLimit+1))
		if err != nil || len(data) > platformimport.PortablePreviewRequestLimit {
			return fail(nil, "request_read", 2)
		}
	} else {
		data, err = platformimport.ReadPortablePreviewRequestFile(requestPath)
		if err != nil {
			return fail(err, "request_read", 2)
		}
	}
	request, err := platformimport.DecodePortablePreviewRequest(data)
	if err != nil {
		return fail(err, "request_schema", 2)
	}
	// A missing store is not an authenticated absent-destination snapshot.
	// Provisioning changes the selected root and needs a separate new review.
	if _, err := os.Lstat(request.ArchiveRoot); errors.Is(err, os.ErrNotExist) {
		return fail(nil, "archive_setup_required", 1)
	}
	store, err := platformimport.NewArchiveStore(request.ArchiveRoot)
	if err != nil {
		return fail(err, "archive_unavailable", 1)
	}
	selected, err := platformimport.ReadSelectedImport(request.SourceRoot, request.ArtifactPath)
	if err != nil {
		return fail(err, "selected_source", 1)
	}
	selection := request.Selection()
	destinations, err := store.Observe(selected.Artifact, selection)
	if err != nil {
		return fail(err, "destination_state", 1)
	}
	inputState := platformimport.PreviewInput{
		Artifact: selected.Artifact, Selection: selection,
		Sources: selected.Sources, Destinations: destinations,
	}
	preview, err := platformimport.BuildPreview(inputState)
	if err != nil {
		return fail(err, "preview_admission", 1)
	}
	return preparedPortableImport{request, selected, store, inputState, preview,
		portableImportReviewDigest(request, selected.BindingDigest, preview.Digest())}, nil
}

func portableImportReviewDigest(request platformimport.PortablePreviewRequest, snapshot, core string) string {
	// This outer token binds physical selection as well as the accepted core
	// bytes/mappings/destinations. It is not a serialized Plan or human consent.
	binding, _ := json.Marshal(struct {
		Version  int                                   `json:"version"`
		Request  platformimport.PortablePreviewRequest `json:"request"`
		Snapshot string                                `json:"snapshot"`
		Core     string                                `json:"core"`
	}{1, request, snapshot, core})
	sum := sha256.Sum256(binding)
	return hex.EncodeToString(sum[:])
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
	fmt.Fprintln(output, "commandem: portable_preview", portableImportErrorCode(err, fallback))
	return exit
}

func portableImportErrorCode(err error, fallback string) string {
	var refusal *platformimport.ValidationError
	if errors.As(err, &refusal) {
		if len(refusal.Code) == 0 || len(refusal.Code) > 64 {
			return fallback
		}
		for _, char := range refusal.Code {
			if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '_' {
				return fallback
			}
		}
		return refusal.Code
	}
	return fallback
}
