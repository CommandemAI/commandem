package platformimport

import (
	"encoding/json"
	"errors"
	"path"
	"reflect"
	"strings"
)

const (
	CursorPreviewRequestFormat = "commandem.cursor-import-preview-request"
	CursorPreviewRequestLimit  = PortablePreviewRequestLimit
)

type CursorPreviewSource struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// CursorPreviewRequest selects one caller-reviewed source project. Its labels
// are declarations, not native accounts or independently authenticated consent.
// Admission is pure; the selected reader and archive store admit actual disk.
type CursorPreviewRequest struct {
	Format        string                `json:"format"`
	SchemaVersion int                   `json:"schema_version"`
	SourceRoot    string                `json:"source_root"`
	ArchiveRoot   string                `json:"archive_root"`
	OwnerID       string                `json:"owner_id"`
	WorkspaceID   string                `json:"workspace_id"`
	ProjectID     string                `json:"project_id"`
	Reviewed      bool                  `json:"reviewed"`
	Sources       []CursorPreviewSource `json:"sources"`
}

func cursorRequestError(category string) error {
	return invalid("cursor_request_"+category, "/request")
}

func cursorRequestCause(err error) error {
	var validation *ValidationError
	if errors.As(err, &validation) {
		return cursorRequestError(validation.Code)
	}
	return cursorRequestError("json")
}

// DecodeCursorPreviewRequest rejects ambiguous wire input and unqualified
// categories before any selected-source I/O. Refusals return no partial labels.
func DecodeCursorPreviewRequest(data []byte) (CursorPreviewRequest, error) {
	var request CursorPreviewRequest
	if len(data) > CursorPreviewRequestLimit {
		return request, cursorRequestError("bytes")
	}
	if err := checkJSON(data); err != nil {
		return request, cursorRequestCause(err)
	}
	if err := shape(data, reflect.TypeOf(request), "/"); err != nil {
		return request, cursorRequestCause(err)
	}
	if json.Unmarshal(data, &request) != nil {
		return CursorPreviewRequest{}, cursorRequestError("type")
	}
	fail := func(category string) (CursorPreviewRequest, error) {
		return CursorPreviewRequest{}, cursorRequestError(category)
	}
	if request.Format != CursorPreviewRequestFormat || request.SchemaVersion != 1 {
		return fail("format")
	}
	for _, root := range []string{request.SourceRoot, request.ArchiveRoot} {
		if !selectedRootLexical(root) || checkText(root, "/request", 4096) != nil {
			return fail("path")
		}
	}
	for _, label := range []string{request.OwnerID, request.WorkspaceID, request.ProjectID} {
		if checkText(label, "/request", 256) != nil || !identifier.MatchString(label) {
			return fail("identity")
		}
	}
	if !request.Reviewed {
		return fail("review")
	}
	if len(request.Sources) == 0 || len(request.Sources) > MaxEntries {
		return fail("count")
	}
	seen := make(map[string]bool, len(request.Sources))
	for _, source := range request.Sources {
		if source.Kind != "project_rule" && source.Kind != "chat_markdown" {
			return fail("kind")
		}
		if !selectedFilePath(source.Path) {
			return fail("path")
		}
		if !cursorPreviewSourceType(source) {
			return fail("source_type")
		}
		if seen[source.Path] {
			return fail("duplicate_source")
		}
		seen[source.Path] = true
	}
	return request, nil
}

func cursorPreviewSourceType(source CursorPreviewSource) bool {
	if source.Kind == "chat_markdown" {
		return path.Ext(source.Path) == ".md"
	}
	parts := strings.Split(source.Path, "/")
	rulesRoots := 0
	for index := 0; index+1 < len(parts); index++ {
		if parts[index] == ".cursor" && parts[index+1] == "rules" {
			if index+2 >= len(parts) {
				return false
			}
			rulesRoots++
		}
	}
	return rulesRoots == 1 && path.Ext(source.Path) == ".mdc"
}
