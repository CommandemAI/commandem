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
	"github.com/CommandemAI/commandem/internal/platformimport/cursor"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const cursorImportPreviewFlag = "preview-cursor"

func cursorImportPreviewRequested(args []string) bool {
	return portableImportModeRequested(args, cursorImportPreviewFlag,
		cursorImportPreviewFlag, cursorImportApplyFlag, portableImportPreviewFlag, portableImportApplyFlag, portableImportReviewFlag, "privacy", archiveSetupFlag, archiveInspectFlag, archiveOperationFlag, archiveReadFlag, archiveItemIndexFlag, archiveSearchFlag, archiveQueryFlag)
}

func executeCursorImportPreview(args []string) int {
	return runCursorImportPreview(args, os.Stdin, os.Stdout, os.Stderr)
}

func cursorPreviewFlags() *pflag.FlagSet {
	flags := pflag.NewFlagSet("selected Cursor preview", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String(cursorImportPreviewFlag, "", "Read-only preview of explicitly selected Cursor sources.")
	flags.Bool("json", false, "Emit the versioned content-free preview JSON.")
	flags.BoolP("help", "h", false, "Show selected Cursor preview usage.")
	return flags
}

// Standalone dispatch deliberately never constructs the ordinary command tree
// or resolves native history, dotenv, preferences, credentials or providers.
func runCursorImportPreview(args []string, input io.Reader, output, diagnostics io.Writer) int {
	flags := cursorPreviewFlags()
	if flags.Parse(args) != nil || len(flags.Args()) != 1 || flags.Args()[0] != "import" {
		return cursorPreviewRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	return cursorPreviewFromFlags(flags, nil, input, output, diagnostics)
}

func cmdCursorImportPreview(cmd *cobra.Command, args []string) int {
	return cursorPreviewFromFlags(cmd.Flags(), args, os.Stdin, os.Stdout, os.Stderr)
}

func cursorPreviewFromFlags(flags *pflag.FlagSet, positionals []string, input io.Reader, output, diagnostics io.Writer) int {
	invalid := len(positionals) != 0 || !flags.Changed(cursorImportPreviewFlag)
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Name != cursorImportPreviewFlag && flag.Name != "json" && flag.Name != "help" {
			invalid = true
		}
	})
	help, _ := flags.GetBool("help")
	if help && !invalid {
		fmt.Fprintln(output, "commandem import --preview-cursor REQUEST.json|- --json (read-only; opaque Markdown, inactive rules; no apply)")
		return 0
	}
	requestPath, _ := flags.GetString(cursorImportPreviewFlag)
	jsonOutput, _ := flags.GetBool("json")
	if invalid || strings.TrimSpace(requestPath) == "" || !jsonOutput {
		return cursorPreviewRefusal(diagnostics, nil, "invalid_invocation", 2)
	}
	prepared, failure := prepareCursorImport(requestPath, input)
	if failure != nil {
		return cursorPreviewRefusal(diagnostics, failure.cause, failure.code, failure.status)
	}
	response := cursorImportPreviewResponse{
		Format: "commandem.cursor-import-preview", SchemaVersion: 1, Mode: "read_only",
		ReviewDigest:  prepared.digest,
		Qualification: cursorImportQualification{ChatSchema: "unqualified_opaque_markdown", RuleActivation: "inactive"},
		Preview:       portableImportPreviewResult{Items: prepared.preview.Items(), Summary: prepared.preview.Summary()},
	}
	if json.NewEncoder(output).Encode(response) != nil {
		return cursorPreviewRefusal(diagnostics, nil, "output_failed", 1)
	}
	return 0
}

type preparedCursorImport struct {
	request  platformimport.CursorPreviewRequest
	selected platformimport.SelectedFiles
	store    *platformimport.ArchiveStore
	input    platformimport.PreviewInput
	preview  platformimport.Preview
	digest   string
}

// Both modes prepare the same accepted preview with unchanged token semantics.
// This read-only join owns no environment, credential, provider or writer path.
func prepareCursorImport(requestPath string, input io.Reader) (preparedCursorImport, *portableImportReadError) {
	fail := func(err error, code string, status int) (preparedCursorImport, *portableImportReadError) {
		return preparedCursorImport{}, &portableImportReadError{err, code, status}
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
	request, err := platformimport.DecodeCursorPreviewRequest(data)
	if err != nil {
		return fail(err, "request_schema", 2)
	}
	if _, err := os.Lstat(request.ArchiveRoot); errors.Is(err, os.ErrNotExist) {
		return fail(nil, "archive_setup_required", 1)
	}
	store, err := platformimport.NewArchiveStore(request.ArchiveRoot)
	if err != nil {
		return fail(err, "archive_unavailable", 1)
	}
	files := cursorImportSelectedFiles(request)
	selected, err := platformimport.ReadSelectedFiles(request.SourceRoot, files)
	if err != nil {
		return fail(err, "selected_source", 1)
	}
	inputs := make([]cursor.SelectedInput, len(selected.Sources))
	for index, source := range selected.Sources {
		inputs[index] = cursor.SelectedInput{Kind: cursor.SourceKind(request.Sources[index].Kind), Path: source.Path, Data: source.Data}
	}
	artifact, err := cursor.BuildArtifact(cursor.ReviewedMapping{
		OwnerID: request.OwnerID, WorkspaceID: request.WorkspaceID, ProjectID: request.ProjectID, Reviewed: request.Reviewed,
	}, inputs)
	if err != nil {
		return fail(err, "source_admission", 1)
	}
	selection := platformimport.Selection{Origin: artifact.Origin, Mappings: make([]platformimport.ProjectMapping, 0, len(inputs))}
	for _, item := range artifact.Conversations {
		selection.Mappings = append(selection.Mappings, platformimport.ProjectMapping{ItemID: item.ID, ProjectID: request.ProjectID})
	}
	for _, item := range artifact.Rules {
		selection.Mappings = append(selection.Mappings, platformimport.ProjectMapping{ItemID: item.ID, ProjectID: request.ProjectID})
	}
	destinations, err := store.Observe(artifact, selection)
	if err != nil {
		return fail(err, "destination_state", 1)
	}
	inputState := platformimport.PreviewInput{
		Artifact: artifact, Selection: selection, Sources: selected.Sources, Destinations: destinations,
	}
	preview, err := platformimport.BuildPreview(inputState)
	if err != nil {
		return fail(err, "preview_admission", 1)
	}
	return preparedCursorImport{request, selected, store, inputState, preview,
		cursorImportReviewDigest(request, selected.BindingDigest, preview.Digest())}, nil
}

func cursorImportSelectedFiles(request platformimport.CursorPreviewRequest) []platformimport.SelectedFile {
	files := make([]platformimport.SelectedFile, len(request.Sources))
	for index, source := range request.Sources {
		limit := platformimport.MaxChatBytes
		if source.Kind == string(cursor.ProjectRuleSource) {
			limit = platformimport.MaxRuleBytes
		}
		files[index] = platformimport.SelectedFile{Path: source.Path, MaxBytes: limit}
	}
	return files
}

type cursorImportQualification struct {
	ChatSchema     string `json:"chat_schema"`
	RuleActivation string `json:"rule_activation"`
}

type cursorImportPreviewResponse struct {
	Format        string                      `json:"format"`
	SchemaVersion int                         `json:"schema_version"`
	Mode          string                      `json:"mode"`
	ReviewDigest  string                      `json:"review_digest"`
	Qualification cursorImportQualification   `json:"qualification"`
	Preview       portableImportPreviewResult `json:"preview"`
}

func cursorImportReviewDigest(request platformimport.CursorPreviewRequest, snapshot, core string) string {
	// Source-specific token: deliberately not accepted by portable CLI apply.
	encoded, _ := json.Marshal(struct {
		Version  int                                 `json:"version"`
		Request  platformimport.CursorPreviewRequest `json:"request"`
		Snapshot string                              `json:"snapshot"`
		Core     string                              `json:"core"`
	}{1, request, snapshot, core})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func cursorPreviewRefusal(output io.Writer, err error, fallback string, status int) int {
	fmt.Fprintln(output, "commandem: cursor_preview", cursorImportErrorCode(err, fallback))
	return status
}

func cursorImportErrorCode(err error, fallback string) string {
	code := portableImportErrorCode(err, fallback)
	var source cursor.Refusal
	if errors.As(err, &source) {
		// Only private fixed categorical mapper/parser errors are emitted.
		code = portableImportErrorCode(&platformimport.ValidationError{Code: string(source)}, fallback)
	}
	return code
}
