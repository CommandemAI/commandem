package cursor

import (
	"path"
	"strings"
)

// RuleInspection retains complete original bytes (as valid UTF-8 text), the
// exact metadata block and body. Declared activation is never activated here.
// This parser intentionally implements only the documented scalar subset, not
// general YAML. Unsupported syntax retains the source and unknown activation.
type RuleInspection struct {
	SourcePath    string
	SHA256        string
	Bytes         int
	Raw           string
	Frontmatter   string
	Body          string
	Parser        string
	RootPrefix    string
	Description   string
	GlobsOriginal string
	Globs         []string
	Activation    string
	Active        bool
	Losses        []Loss
}

// ParseProjectRule inspects one explicitly selected .cursor/rules/*.mdc label
// and byte slice. A nested folder inside .cursor/rules does not alter locality.
// A prefix before .cursor/rules is retained without certifying its vendor scope.
func ParseProjectRule(sourcePath string, data []byte) (RuleInspection, error) {
	if err := selectedPath(sourcePath); err != nil {
		return RuleInspection{}, err
	}
	parts := strings.Split(sourcePath, "/")
	rootAt := -1
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == ".cursor" && parts[i+1] == "rules" {
			if rootAt >= 0 {
				return RuleInspection{}, ErrPath
			}
			rootAt = i
		}
	}
	if rootAt < 0 || rootAt+2 >= len(parts) || path.Ext(sourcePath) != ".mdc" {
		return RuleInspection{}, ErrFormat
	}
	if err := selectedText(data, MaxRuleBytes); err != nil {
		return RuleInspection{}, err
	}
	raw := string(data)
	first, at := nextLine(raw, 0)
	if first != "---" {
		return RuleInspection{}, ErrFrontmatter
	}
	metadataStart := at
	metadataEnd, bodyAt := -1, -1
	values := make(map[string]string)
	unsupported := false
	lines := 0
	for at < len(raw) {
		start := at
		line, after := nextLine(raw, at)
		at = after
		if line == "---" {
			metadataEnd, bodyAt = start, after
			break
		}
		lines++
		if lines > MaxMetadataLines {
			return RuleInspection{}, ErrMetadata
		}
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || !metadataKey(key) {
			unsupported = true
			continue
		}
		if _, exists := values[key]; exists {
			return RuleInspection{}, ErrDuplicate
		}
		values[key] = strings.TrimSpace(value)
		if key != "description" && key != "globs" && key != "alwaysApply" {
			unsupported = true
		}
	}
	if metadataEnd < 0 {
		return RuleInspection{}, ErrFrontmatter
	}
	result := RuleInspection{
		SourcePath: sourcePath, SHA256: digest(data), Bytes: len(data),
		Raw: raw, Frontmatter: raw[metadataStart:metadataEnd], Body: raw[bodyAt:],
		Parser: ParserVersion, RootPrefix: strings.Join(parts[:rootAt], "/"),
		Activation: "unknown", Active: false,
		// Even a recognized Cursor declaration cannot activate instructions
		// in Commandem. This loss describes import activation, not MDC parsing.
		Losses: []Loss{{Field: "activation", Code: "unsupported"}},
	}
	if rootAt > 0 {
		result.Losses = append(result.Losses, Loss{Field: "scope", Code: "unverified"})
	}
	for _, key := range []string{"description", "globs"} {
		value, exists := values[key]
		if !exists {
			continue
		}
		decoded, ok := scalar(value)
		if !ok {
			unsupported = true
			continue
		}
		if key == "description" {
			result.Description = decoded
		} else {
			result.GlobsOriginal = decoded
			if decoded != "" {
				for _, glob := range strings.Split(decoded, ",") {
					if strings.TrimSpace(glob) == "" {
						return RuleInspection{}, ErrMetadata
					}
					result.Globs = append(result.Globs, strings.TrimSpace(glob))
				}
				if len(result.Globs) > MaxGlobPatterns {
					return RuleInspection{}, ErrGlobCount
				}
			}
		}
	}
	always, exists := values["alwaysApply"]
	if exists && always != "true" && always != "false" {
		return RuleInspection{}, ErrMetadata
	}
	if !exists || unsupported {
		result.Losses = append(result.Losses, Loss{Field: "metadata", Code: "unsupported"})
		return result, nil
	}
	switch {
	case always == "true":
		result.Activation = "always"
	case len(result.Globs) > 0:
		result.Activation = "on_match"
	case result.Description != "":
		result.Activation = "relevance"
	default:
		result.Activation = "manual"
	}
	return result, nil
}

func nextLine(raw string, at int) (string, int) {
	end := strings.IndexByte(raw[at:], '\n')
	if end < 0 {
		return strings.TrimSuffix(raw[at:], "\r"), len(raw)
	}
	end += at
	return strings.TrimSuffix(raw[at:end], "\r"), end + 1
}

func metadataKey(key string) bool {
	if key == "" {
		return false
	}
	for i, c := range key {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (i > 0 && (c == '_' || c == '-' || (c >= '0' && c <= '9')))) {
			return false
		}
	}
	return true
}

// scalar admits plain and simple quoted scalars only. Anchors, aliases,
// comments, escaping, multiline and flow syntax are retained but not decoded.
func scalar(value string) (string, bool) {
	if value == "" {
		return "", true
	}
	if value[0] == '\'' || value[0] == '"' {
		quote := value[0]
		if len(value) < 2 || value[len(value)-1] != quote {
			return "", false
		}
		inside := value[1 : len(value)-1]
		if strings.ContainsAny(inside, "\\\"'") {
			return "", false
		}
		return inside, true
	}
	if strings.ContainsAny(value, "[]{}#&!>|\"'\\") || strings.HasPrefix(value, "*") {
		return "", false
	}
	return value, true
}
