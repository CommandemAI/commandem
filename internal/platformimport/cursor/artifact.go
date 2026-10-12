package cursor

import (
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/secrets"
)

const ArtifactMapperVersion = "cursor-portable-mapping-v1"

// ReviewedMapping records the caller's explicit source association. IDs are
// opaque import-local labels, not login names, credentials or native accounts.
// Reviewed is a caller declaration, not authentication of a human review.
// ProjectID is required but is not a field of the accepted portable envelope.
// The caller retains the project association for later preview and storage.
type ReviewedMapping struct {
	OwnerID     string
	WorkspaceID string
	ProjectID   string
	Reviewed    bool
}

type SourceKind string

const (
	ProjectRuleSource  SourceKind = "project_rule"
	ChatMarkdownSource SourceKind = "chat_markdown"
	GlobalRuleSource   SourceKind = "global_rule"
	AccountRuleSource  SourceKind = "account_rule"
	TeamRuleSource     SourceKind = "team_rule"
	CloudRuleSource    SourceKind = "cloud_rule"
)

// SelectedInput contains bytes already explicitly supplied by the caller.
// Path is a relative source label, not a path this API opens or resolves.
// These Go-only input types do not introduce another archive wire format.
type SelectedInput struct {
	Kind SourceKind
	Path string
	Data []byte
}

const (
	ErrMapping         Refusal = "invalid_reviewed_mapping"
	ErrSourceKind      Refusal = "unqualified_source_kind"
	ErrSelectionCount  Refusal = "selection_count_limit"
	ErrSelectionBytes  Refusal = "selection_byte_limit"
	ErrDuplicateSource Refusal = "duplicate_selected_source"
)

// Bound mapping labels before generating identities. ProjectID additionally has
// no field in Artifact for the parent to check. Use the opaque parent ID grammar;
// final accepted-artifact admission still belongs to platformimport.Validate.
var projectMappingID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$`)

// BuildArtifact maps actual accepted inspection results, then runs the accepted
// parent validator. On any refusal it returns a zero artifact, never partial
// content. It performs no I/O, discovery, process launch or credential lookup.
// Rules remain inactive and Markdown remains an unqualified opaque document.
func BuildArtifact(mapping ReviewedMapping, inputs []SelectedInput) (platformimport.Artifact, error) {
	if !mapping.Reviewed || !projectMappingID.MatchString(mapping.OwnerID) ||
		!projectMappingID.MatchString(mapping.WorkspaceID) ||
		!projectMappingID.MatchString(mapping.ProjectID) {
		return platformimport.Artifact{}, ErrMapping
	}
	// A project label would otherwise disappear into the generated digest and
	// evade the accepted artifact's known-credential check.
	if _, count := secrets.Redact(mapping.ProjectID); count > 0 {
		return platformimport.Artifact{}, ErrMapping
	}
	if len(inputs) == 0 || len(inputs) > platformimport.MaxEntries {
		return platformimport.Artifact{}, ErrSelectionCount
	}
	seen := make(map[string]bool, len(inputs))
	var selectedBytes int64
	for _, input := range inputs {
		switch input.Kind {
		case ProjectRuleSource, ChatMarkdownSource:
		default:
			// Account/team/global/cloud extraction is not qualified. No label,
			// source prose or reviewed mapping promotes it to project MDC.
			return platformimport.Artifact{}, ErrSourceKind
		}
		if err := selectedPath(input.Path); err != nil {
			return platformimport.Artifact{}, err
		}
		if seen[input.Path] {
			return platformimport.Artifact{}, ErrDuplicateSource
		}
		seen[input.Path] = true
		selectedBytes += int64(len(input.Data))
		if selectedBytes > platformimport.MaxTotalBytes {
			return platformimport.Artifact{}, ErrSelectionBytes
		}
	}

	artifact := platformimport.Artifact{
		Format: platformimport.Format, SchemaVersion: platformimport.SchemaVersion,
		Origin: platformimport.Origin{
			Platform: "cursor", OwnerID: mapping.OwnerID, WorkspaceID: mapping.WorkspaceID,
		},
		Parser: platformimport.Parser{
			ID: "cursor-portable-mapping", Version: ArtifactMapperVersion + "." + ParserVersion,
		},
		Conversations: []platformimport.Conversation{}, Rules: []platformimport.Rule{},
	}
	for _, input := range inputs {
		switch input.Kind {
		case ProjectRuleSource:
			inspection, err := ParseProjectRule(input.Path, input.Data)
			if err != nil {
				return platformimport.Artifact{}, err
			}
			artifact.Rules = append(artifact.Rules, portableRule(mapping, input.Kind, inspection))
		case ChatMarkdownSource:
			inspection, err := InspectChatMarkdown(input.Path, input.Data)
			if err != nil {
				return platformimport.Artifact{}, err
			}
			artifact.Conversations = append(artifact.Conversations, portableDocument(mapping, input.Kind, inspection))
		}
	}
	if err := platformimport.Validate(artifact); err != nil {
		return platformimport.Artifact{}, err
	}
	return artifact, nil
}

func portableDocument(mapping ReviewedMapping, kind SourceKind, inspection MarkdownInspection) platformimport.Conversation {
	fidelity := []platformimport.FieldFidelity{preservedField("text")}
	for _, loss := range inspection.Losses {
		fidelity = append(fidelity, platformimport.FieldFidelity{
			Field: loss.Field, Grade: "unknown", Losses: []string{loss.Code},
		})
	}
	return platformimport.Conversation{
		ID: sourceIdentity(mapping, kind, inspection.SourcePath), Kind: platformimport.ArchiveKind,
		Source: platformimport.SourceRef{
			Path: inspection.SourcePath, SHA256: inspection.SHA256, Bytes: int64(inspection.Bytes),
		},
		// No qualified grammar supplies a title, original session ID or turns.
		Title: "", Representation: "document", Document: inspection.Document, Fidelity: fidelity,
	}
}

func portableRule(mapping ReviewedMapping, kind SourceKind, inspection RuleInspection) platformimport.Rule {
	scope := platformimport.Scope{Kind: "unknown"}
	scopeFidelity := platformimport.FieldFidelity{Field: "scope", Grade: "unknown", Losses: []string{"unsupported"}}
	activation := inspection.Activation
	activationFidelity := platformimport.FieldFidelity{Field: "activation", Grade: "partial", Losses: []string{"unsupported"}}
	switch inspection.Activation {
	case "always":
		scope = platformimport.Scope{Kind: "project"}
		scopeFidelity = preservedField("scope")
	case "on_match":
		scope = platformimport.Scope{Kind: "glob", Globs: append([]string{}, inspection.Globs...)}
		scopeFidelity = preservedField("scope")
	case "manual":
		scope = platformimport.Scope{Kind: "manual"}
		scopeFidelity = preservedField("scope")
	case "relevance":
		// The accepted portable activation vocabulary has no relevance mode.
		// The complete original declaration remains in Content.
		activation = "unsupported"
		activationFidelity.Grade = "unknown"
	default:
		activation = "unknown"
		activationFidelity.Grade = "unknown"
	}
	if inspection.RootPrefix != "" {
		// Prefix locality is source evidence, not qualified nested activation.
		// Unknown portable scopes cannot carry Path/Globs. Exact prefix and
		// metadata remain in Source.Path and complete original Content.
		scope = platformimport.Scope{Kind: "unknown"}
		scopeFidelity = platformimport.FieldFidelity{Field: "scope", Grade: "unknown", Losses: []string{"unverified"}}
		activation = "unknown"
		activationFidelity.Grade = "unknown"
		activationFidelity.Losses = append(activationFidelity.Losses, "unverified")
	}
	for _, loss := range inspection.Losses {
		if loss.Field == "metadata" && loss.Code == "unsupported" {
			// The accepted rule fidelity has text/scope/activation only. Raw
			// metadata is preserved; its interpretation loss belongs to scope
			// and activation, rather than inventing a fourth fidelity field.
			scope = platformimport.Scope{Kind: "unknown"}
			scopeFidelity.Grade = "unknown"
			if !containsLoss(scopeFidelity.Losses, "unsupported") {
				scopeFidelity.Losses = append(scopeFidelity.Losses, "unsupported")
			}
		}
	}
	return platformimport.Rule{
		ID: sourceIdentity(mapping, kind, inspection.SourcePath),
		Source: platformimport.SourceRef{
			Path: inspection.SourcePath, SHA256: inspection.SHA256, Bytes: int64(inspection.Bytes),
		},
		Content: inspection.Raw, Scope: scope, SourceActivation: activation, Active: false,
		Fidelity: []platformimport.FieldFidelity{preservedField("text"), scopeFidelity, activationFidelity},
	}
}

func preservedField(field string) platformimport.FieldFidelity {
	return platformimport.FieldFidelity{Field: field, Grade: "preserved", Losses: []string{}}
}

func containsLoss(losses []string, code string) bool {
	for _, loss := range losses {
		if loss == code {
			return true
		}
	}
	return false
}

// sourceIdentity is import-local and deliberately excludes source content,
// content hash and parser version. A later preview/store can distinguish the
// same selected source with changed bytes instead of silently creating a new
// identity. NUL separators are unambiguous after identity/path admission.
func sourceIdentity(mapping ReviewedMapping, kind SourceKind, sourcePath string) string {
	return "cursor-" + digest([]byte(strings.Join([]string{
		"cursor-selected-source-v1", "cursor", mapping.OwnerID, mapping.WorkspaceID,
		mapping.ProjectID, string(kind), sourcePath,
	}, "\x00")))
}
