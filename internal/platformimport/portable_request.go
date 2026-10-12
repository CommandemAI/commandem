package platformimport

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"unicode/utf8"
)

const (
	PortablePreviewRequestFormat = "commandem.portable-import-preview-request"
	PortablePreviewRequestLimit  = 512 << 10
)

type PortablePreviewMapping struct {
	ItemID    string `json:"item_id"`
	ProjectID string `json:"project_id"`
}

type PortablePreviewRequest struct {
	Format        string                   `json:"format"`
	SchemaVersion int                      `json:"schema_version"`
	SourceRoot    string                   `json:"source_root"`
	ArtifactPath  string                   `json:"artifact_path"`
	ArchiveRoot   string                   `json:"archive_root"`
	Origin        Origin                   `json:"origin"`
	Mappings      []PortablePreviewMapping `json:"mappings"`
}

func portableRequestError(category string) error { return invalid("request_"+category, "/request") }

func portableRequestCause(err error) error {
	var validation *ValidationError
	if errors.As(err, &validation) {
		return portableRequestError(validation.Code)
	}
	return portableRequestError("json")
}

func selectedRootLexical(value string) bool {
	return len(value) > 0 && len(value) <= 4096 && utf8.ValidString(value) &&
		!strings.ContainsAny(value, "\\\x00\r\n") && filepath.IsAbs(value) && filepath.Clean(value) == value
}

// DecodePortablePreviewRequest is pure admission. Root canonicality is lexical
// here; the selected reader and archive store independently admit actual disk.
func DecodePortablePreviewRequest(data []byte) (PortablePreviewRequest, error) {
	var request PortablePreviewRequest
	if len(data) > PortablePreviewRequestLimit {
		return request, portableRequestError("bytes")
	}
	if err := checkJSON(data); err != nil {
		return request, portableRequestCause(err)
	}
	if err := shape(data, reflect.TypeOf(request), "/"); err != nil {
		return request, portableRequestCause(err)
	}
	if json.Unmarshal(data, &request) != nil {
		return PortablePreviewRequest{}, portableRequestError("type")
	}
	fail := func(category string) (PortablePreviewRequest, error) {
		return PortablePreviewRequest{}, portableRequestError(category)
	}
	if request.Format != PortablePreviewRequestFormat || request.SchemaVersion != 1 {
		return fail("format")
	}
	if !selectedRootLexical(request.SourceRoot) || !selectedRootLexical(request.ArchiveRoot) || !relative(request.ArtifactPath, false) || len(strings.Split(request.ArtifactPath, "/")) > MaxDepth {
		return fail("path")
	}
	for _, value := range []string{request.SourceRoot, request.ArchiveRoot, request.ArtifactPath} {
		if checkText(value, "/request", 4096) != nil {
			return fail("path")
		}
	}
	for _, value := range []string{request.Origin.Platform, request.Origin.OwnerID, request.Origin.WorkspaceID} {
		if checkText(value, "/request", 256) != nil || !identifier.MatchString(value) {
			return fail("identity")
		}
	}
	if len(request.Mappings) == 0 || len(request.Mappings) > MaxEntries {
		return fail("count")
	}
	seen := make(map[string]bool, len(request.Mappings))
	for _, mapping := range request.Mappings {
		for _, value := range []string{mapping.ItemID, mapping.ProjectID} {
			if checkText(value, "/request", 256) != nil || !identifier.MatchString(value) {
				return fail("identity")
			}
		}
		if seen[mapping.ItemID] {
			return fail("mapping")
		}
		seen[mapping.ItemID] = true
	}
	return request, nil
}

func (request PortablePreviewRequest) Selection() Selection {
	selection := Selection{Origin: request.Origin, Mappings: make([]ProjectMapping, len(request.Mappings))}
	for index, mapping := range request.Mappings {
		selection.Mappings[index] = ProjectMapping{ItemID: mapping.ItemID, ProjectID: mapping.ProjectID}
	}
	return selection
}
