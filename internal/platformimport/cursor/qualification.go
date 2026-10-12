// Package cursor inspects explicitly selected Cursor source bytes. It neither
// discovers vendor state nor activates imported instructions. These types are
// source-specific inspection results, not a portable archive wire format.
package cursor

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	ParserVersion    = "cursor-source-inspection-v1"
	MaxRuleBytes     = 64 << 10
	MaxChatBytes     = 2 << 20
	MaxMetadataLines = 128
	MaxGlobPatterns  = 64
)

// Refusal is content-free. Neither an input path nor source text is included.
type Refusal string

func (r Refusal) Error() string { return "cursor source inspection: " + string(r) }

const (
	ErrEmpty       Refusal = "empty_input"
	ErrBytes       Refusal = "byte_limit"
	ErrText        Refusal = "invalid_text"
	ErrPath        Refusal = "invalid_relative_path"
	ErrFormat      Refusal = "unsupported_file_type"
	ErrFrontmatter Refusal = "invalid_frontmatter"
	ErrMetadata    Refusal = "invalid_metadata"
	ErrDuplicate   Refusal = "duplicate_metadata"
	ErrGlobCount   Refusal = "glob_count_limit"
)

// Loss reports a categorical qualification limit, never a raw source value.
type Loss struct {
	Field string
	Code  string
}

// MarkdownInspection preserves an opaque document. It deliberately contains no
// turns: headings in unqualified Markdown are not trusted role delimiters.
type MarkdownInspection struct {
	SourcePath string
	SHA256     string
	Bytes      int
	Document   string
	Parser     string
	// StructuredAdmission remains blocked until an actual versioned export
	// grammar is qualified with a selected real sample.
	StructuredAdmission string
	Losses              []Loss
}

// InspectChatMarkdown accepts a bounded opaque Markdown document, not a native
// conversation. It does not parse links, attachments, tool prose or metadata.
func InspectChatMarkdown(sourcePath string, data []byte) (MarkdownInspection, error) {
	if err := selectedPath(sourcePath); err != nil {
		return MarkdownInspection{}, err
	}
	if path.Ext(sourcePath) != ".md" {
		return MarkdownInspection{}, ErrFormat
	}
	if err := selectedText(data, MaxChatBytes); err != nil {
		return MarkdownInspection{}, err
	}
	return MarkdownInspection{
		SourcePath: sourcePath, SHA256: digest(data), Bytes: len(data),
		Document: string(data), Parser: ParserVersion,
		StructuredAdmission: "blocked_unqualified_schema",
		Losses: []Loss{
			{Field: "role", Code: "unverified"},
			{Field: "order", Code: "unverified"},
			{Field: "timestamps", Code: "unverified"},
			{Field: "source_ids", Code: "unverified"},
			{Field: "tool_history", Code: "unverified"},
			{Field: "attachments", Code: "unverified"},
		},
	}, nil
}

func selectedText(data []byte, maxBytes int) error {
	if len(data) == 0 {
		return ErrEmpty
	}
	if len(data) > maxBytes {
		return ErrBytes
	}
	if !utf8.Valid(data) || strings.ContainsRune(string(data), '\x00') {
		return ErrText
	}
	return nil
}

func selectedPath(value string) error {
	if value == "" || len(value) > 1024 || !utf8.ValidString(value) ||
		strings.ContainsAny(value, "\\:") || path.IsAbs(value) || path.Clean(value) != value {
		return ErrPath
	}
	for _, c := range value {
		if unicode.IsControl(c) {
			return ErrPath
		}
	}
	for _, part := range strings.Split(value, "/") {
		if part == "." || part == ".." || part == "" {
			return ErrPath
		}
	}
	return nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
