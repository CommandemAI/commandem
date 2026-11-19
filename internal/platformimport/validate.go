package platformimport

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
)

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$`)
var hash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var timestampSyntax = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T(?:[01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](?:\.[0-9]+)?(?:Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])$`)

// Decode admits one strict bounded Commandem-format JSON artifact. No source
// path is opened, hash verified against a file, or provider process launched.
func Decode(data []byte) (Artifact, error) {
	if len(data) > MaxTotalBytes {
		return Artifact{}, invalid("total_bytes", "/")
	}
	if err := checkJSON(data); err != nil {
		return Artifact{}, err
	}
	if err := checkShape(data); err != nil {
		return Artifact{}, err
	}
	var artifact Artifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return Artifact{}, invalid("json", "/")
	}
	if err := Validate(artifact); err != nil {
		return Artifact{}, err
	}
	return artifact, nil
}

// Validate checks in-memory declarations. This is not source authenticity,
// filesystem ownership, descriptor safety or certification of parser fidelity.
func Validate(a Artifact) error {
	if a.Format != Format {
		return invalid("format", "/format")
	}
	if a.SchemaVersion != SchemaVersion {
		return invalid("schema_version", "/schema_version")
	}
	for _, field := range []struct{ value, pointer string }{
		{a.Origin.Platform, "/origin/platform"}, {a.Origin.OwnerID, "/origin/owner_id"},
		{a.Origin.WorkspaceID, "/origin/workspace_id"}, {a.Parser.ID, "/parser/id"}, {a.Parser.Version, "/parser/version"},
	} {
		if err := checkText(field.value, field.pointer, 256); err != nil {
			return err
		}
		if !identifier.MatchString(field.value) {
			return invalid("identity", field.pointer)
		}
	}
	if a.Conversations == nil || a.Rules == nil {
		return invalid("null_field", "/")
	}
	if n := len(a.Conversations) + len(a.Rules); n == 0 || n > MaxEntries {
		return invalid("entry_count", "/")
	}
	// Bound layout before walking arbitrary in-memory strings. Decode also has
	// an independent exact encoded-JSON cap. Metadata is not free budget.
	for i, c := range a.Conversations {
		if len(c.Turns) > MaxTurns {
			return invalid("turn_count", fmt.Sprintf("/conversations/%d/turns", i))
		}
		if len(c.Fidelity) > 7 {
			return invalid("fidelity", fmt.Sprintf("/conversations/%d/fidelity", i))
		}
		for j, turn := range c.Turns {
			if len(turn.Attachments) > MaxEntries {
				return invalid("attachment_count", fmt.Sprintf("/conversations/%d/turns/%d/attachments", i, j))
			}
		}
	}
	for i, r := range a.Rules {
		if len(r.Fidelity) > 3 {
			return invalid("fidelity", fmt.Sprintf("/rules/%d/fidelity", i))
		}
		if len(r.Scope.Globs) > MaxEntries {
			return invalid("scope", fmt.Sprintf("/rules/%d/scope", i))
		}
	}
	if _, ok := stringBudget(reflect.ValueOf(a), MaxTotalBytes); !ok {
		return invalid("total_bytes", "/")
	}
	ids := make(map[string]bool)
	sources := make(map[string]SourceRef)
	var sourceTotal, textTotal int64
	admit := func(id string, source SourceRef, cap int64, pointer string) error {
		if err := checkText(id, pointer+"/id", 256); err != nil {
			return err
		}
		if !identifier.MatchString(id) {
			return invalid("identity", pointer+"/id")
		}
		if ids[id] {
			return invalid("duplicate_id", pointer+"/id")
		}
		ids[id] = true
		if !relative(source.Path, false) {
			return invalid("source_path", pointer+"/source/path")
		}
		if !hash.MatchString(source.SHA256) {
			return invalid("source_hash", pointer+"/source/sha256")
		}
		if source.Bytes <= 0 || source.Bytes > cap {
			return invalid("source_bytes", pointer+"/source/bytes")
		}
		if source.OriginalID != "" && !identifier.MatchString(source.OriginalID) {
			return invalid("identity", pointer+"/source/original_id")
		}
		if err := checkText(source.OriginalID, pointer+"/source/original_id", 256); err != nil {
			return err
		}
		if previous, ok := sources[source.Path]; ok {
			// OriginalID belongs to an entry, not to the physical export file.
			if previous.SHA256 != source.SHA256 || previous.Bytes != source.Bytes {
				return invalid("source_conflict", pointer+"/source")
			}
		} else {
			sources[source.Path] = source
			sourceTotal += source.Bytes
		}
		if sourceTotal > MaxTotalBytes {
			return invalid("total_bytes", "/")
		}
		return checkText(source.Path, pointer+"/source/path", 4096)
	}
	for i, c := range a.Conversations {
		p := fmt.Sprintf("/conversations/%d", i)
		if err := admit(c.ID, c.Source, MaxChatBytes, p); err != nil {
			return err
		}
		if c.Kind != ArchiveKind {
			return invalid("archive_kind", p+"/kind")
		}
		if err := checkText(c.Title, p+"/title", 4096); err != nil {
			return err
		}
		fidelity, err := checkFidelity(c.Fidelity, []string{"role", "order", "text", "timestamps", "source_ids", "attachments", "tool_history"}, p+"/fidelity")
		if err != nil {
			return err
		}
		if fidelity["tool_history"] == "preserved" {
			return invalid("tool_fidelity", p+"/fidelity")
		}
		if c.Source.OriginalID != "" && fidelity["source_ids"] == "missing" {
			return invalid("fidelity_inconsistent", p+"/fidelity")
		}
		entryBytes := int64(len(c.Title))
		switch c.Representation {
		case "document":
			if c.Document == "" || len(c.Turns) != 0 {
				return invalid("representation", p)
			}
			if err := checkText(c.Document, p+"/document", MaxChatBytes); err != nil {
				return err
			}
			entryBytes += int64(len(c.Document))
			for _, field := range []string{"role", "order", "timestamps", "source_ids", "attachments", "tool_history"} {
				if fidelity[field] != "missing" && fidelity[field] != "unknown" {
					return invalid("fidelity_inconsistent", p+"/fidelity")
				}
			}
		case "turns":
			if c.Document != "" || len(c.Turns) == 0 {
				return invalid("representation", p)
			}
			if len(c.Turns) > MaxTurns {
				return invalid("turn_count", p+"/turns")
			}
			for _, field := range []string{"role", "order"} {
				if fidelity[field] != "preserved" && fidelity[field] != "partial" {
					return invalid("fidelity_inconsistent", p+"/fidelity")
				}
			}
			missingTimestamp, timestampCount, missingID, idCount, attachmentCount := false, 0, false, 0, 0
			for j, turn := range c.Turns {
				tp := fmt.Sprintf("%s/turns/%d", p, j)
				if !oneOf(turn.Role, "user", "assistant", "system", "tool") {
					return invalid("role", tp+"/role")
				}
				if turn.Text == "" {
					return invalid("text", tp+"/text")
				}
				if err := checkText(turn.Text, tp+"/text", MaxChatBytes); err != nil {
					return err
				}
				entryBytes += int64(len(turn.Text))
				if turn.Timestamp == "" {
					missingTimestamp = true
				} else {
					if len(turn.Timestamp) > 64 || !timestampSyntax.MatchString(turn.Timestamp) {
						return invalid("timestamp", tp+"/timestamp")
					}
					// Explicit UTC avoids Parse's lazy time.Local/TZ filesystem path.
					if _, err := time.ParseInLocation(time.RFC3339Nano, turn.Timestamp, time.UTC); err != nil {
						return invalid("timestamp", tp+"/timestamp")
					}
					timestampCount++
				}
				if turn.SourceID == "" {
					missingID = true
				} else {
					if !identifier.MatchString(turn.SourceID) {
						return invalid("identity", tp+"/source_id")
					}
					if err := checkText(turn.SourceID, tp+"/source_id", 256); err != nil {
						return err
					}
					idCount++
				}
				if len(turn.Attachments) > MaxEntries {
					return invalid("attachment_count", tp+"/attachments")
				}
				for k, attachment := range turn.Attachments {
					ap := fmt.Sprintf("%s/attachments/%d", tp, k)
					if err := checkText(attachment.Label, ap+"/label", 4096); err != nil {
						return err
					}
					if err := checkText(attachment.Reference, ap+"/reference", 4096); err != nil {
						return err
					}
					if attachment.Label == "" || !reference(attachment.Reference) {
						return invalid("attachment_reference", ap+"/reference")
					}
					entryBytes += int64(len(attachment.Label) + len(attachment.Reference))
					attachmentCount++
				}
				if entryBytes > MaxChatBytes {
					return invalid("entry_bytes", p)
				}
			}
			if fidelity["timestamps"] == "preserved" && missingTimestamp || fidelity["timestamps"] == "missing" && timestampCount > 0 {
				return invalid("fidelity_inconsistent", p+"/fidelity")
			}
			if fidelity["source_ids"] == "preserved" && (c.Source.OriginalID == "" || missingID) || fidelity["source_ids"] == "missing" && (c.Source.OriginalID != "" || idCount > 0) {
				return invalid("fidelity_inconsistent", p+"/fidelity")
			}
			if fidelity["attachments"] == "missing" && attachmentCount > 0 {
				return invalid("fidelity_inconsistent", p+"/fidelity")
			}
		default:
			return invalid("representation", p+"/representation")
		}
		if fidelity["text"] != "preserved" && fidelity["text"] != "partial" {
			return invalid("fidelity_inconsistent", p+"/fidelity")
		}
		if entryBytes > MaxChatBytes {
			return invalid("entry_bytes", p)
		}
		textTotal += entryBytes
		if textTotal > MaxTotalBytes {
			return invalid("total_bytes", "/")
		}
	}
	for i, r := range a.Rules {
		p := fmt.Sprintf("/rules/%d", i)
		if err := admit(r.ID, r.Source, MaxRuleBytes, p); err != nil {
			return err
		}
		if r.Active {
			return invalid("rule_active", p+"/active")
		}
		if r.Content == "" {
			return invalid("text", p+"/content")
		}
		if err := checkText(r.Content, p+"/content", MaxRuleBytes); err != nil {
			return err
		}
		fidelity, err := checkFidelity(r.Fidelity, []string{"text", "scope", "activation"}, p+"/fidelity")
		if err != nil {
			return err
		}
		if fidelity["text"] != "preserved" && fidelity["text"] != "partial" {
			return invalid("fidelity_inconsistent", p+"/fidelity")
		}
		if err := checkScope(r.Scope, p+"/scope"); err != nil {
			return err
		}
		if r.Scope.Kind == "unknown" && fidelity["scope"] == "preserved" {
			return invalid("fidelity_inconsistent", p+"/fidelity")
		}
		if !oneOf(r.SourceActivation, "always", "on_match", "manual", "unknown", "unsupported") {
			return invalid("activation", p+"/source_activation")
		}
		if oneOf(r.SourceActivation, "unknown", "unsupported") && fidelity["activation"] == "preserved" {
			return invalid("fidelity_inconsistent", p+"/fidelity")
		}
		textTotal += int64(len(r.Content))
		if textTotal > MaxTotalBytes {
			return invalid("total_bytes", "/")
		}
	}
	return nil
}

func checkFidelity(fields []FieldFidelity, required []string, pointer string) (map[string]string, error) {
	if len(fields) != len(required) {
		return nil, invalid("fidelity", pointer)
	}
	result := make(map[string]string, len(fields))
	for i, field := range fields {
		p := fmt.Sprintf("%s/%d", pointer, i)
		if !oneOf(field.Field, required...) || result[field.Field] != "" || !oneOf(field.Grade, "preserved", "partial", "missing", "unknown") {
			return nil, invalid("fidelity", p)
		}
		if field.Losses == nil || field.Grade == "preserved" && len(field.Losses) > 0 || field.Grade != "preserved" && len(field.Losses) == 0 {
			return nil, invalid("fidelity", p)
		}
		seen := map[string]bool{}
		for _, loss := range field.Losses {
			if !oneOf(loss, "not_exported", "unsupported", "truncated", "unmapped", "unverified") || seen[loss] {
				return nil, invalid("fidelity", p)
			}
			seen[loss] = true
		}
		result[field.Field] = field.Grade
	}
	return result, nil
}

func checkScope(scope Scope, pointer string) error {
	if len(scope.Globs) > MaxEntries {
		return invalid("scope", pointer)
	}
	if scope.Path != "" && !relative(scope.Path, false) {
		return invalid("scope", pointer)
	}
	if err := checkText(scope.Path, pointer+"/path", 4096); err != nil {
		return err
	}
	for _, glob := range scope.Globs {
		if !relative(glob, true) {
			return invalid("scope", pointer)
		}
		if err := checkText(glob, pointer+"/globs", 4096); err != nil {
			return err
		}
	}
	switch scope.Kind {
	case "global", "project", "unknown":
		if scope.Path != "" || len(scope.Globs) != 0 {
			return invalid("scope", pointer)
		}
	case "manual":
		if len(scope.Globs) != 0 {
			return invalid("scope", pointer)
		}
	case "nested":
		if scope.Path == "" || len(scope.Globs) != 0 {
			return invalid("scope", pointer)
		}
	case "glob":
		if len(scope.Globs) == 0 {
			return invalid("scope", pointer)
		}
	default:
		return invalid("scope", pointer)
	}
	return nil
}

func relative(value string, glob bool) bool {
	if value == "" || len(value) > 4096 || !utf8.ValidString(value) || strings.ContainsAny(value, "\\\x00\r\n:") || strings.HasPrefix(value, "/") || path.Clean(value) != value {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == "." || part == ".." || part == "" {
			return false
		}
	}
	if !glob && strings.ContainsAny(value, "*?[]{}") {
		return false
	}
	return true
}

func reference(value string) bool {
	if relative(value, false) {
		return true
	}
	u, err := url.Parse(value)
	return err == nil && oneOf(u.Scheme, "https", "http") && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func checkText(value, pointer string, cap int) error {
	if len(value) > cap {
		return invalid("entry_bytes", pointer)
	}
	if !utf8.ValidString(value) {
		return invalid("unicode", pointer)
	}
	if _, count := secrets.Redact(value); count > 0 {
		return invalid("secret", pointer)
	}
	return nil
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

// stringBudget bounds all represented text, including IDs, scopes, timestamps
// and categorical metadata. JSON syntax/escaping has its own Decode byte cap.
func stringBudget(value reflect.Value, remaining int) (int, bool) {
	if value.Kind() == reflect.String {
		remaining -= len(value.String())
		return remaining, remaining >= 0
	}
	if value.Kind() == reflect.Struct {
		for i := 0; i < value.NumField(); i++ {
			var ok bool
			remaining, ok = stringBudget(value.Field(i), remaining)
			if !ok {
				return remaining, false
			}
		}
	}
	if value.Kind() == reflect.Slice {
		// The semantic layout guards bound all arrays except loss lists, where
		// only five unique categorical values can ever be valid.
		if value.Type().Elem().Kind() == reflect.String && value.Len() > MaxEntries {
			return remaining, false
		}
		for i := 0; i < value.Len(); i++ {
			var ok bool
			remaining, ok = stringBudget(value.Index(i), remaining)
			if !ok {
				return remaining, false
			}
		}
	}
	return remaining, true
}
