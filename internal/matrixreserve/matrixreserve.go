// Package matrixreserve names the one project an owner keeps out of Matrix
// training so it stays untouched for a later transfer evaluation.
//
// The name is local configuration, never source: the tree ships no project
// name. It is read from the COMMANDEM_MATRIX_RESERVED_PROJECT environment
// variable, or else from the first line of the "matrix-reserved-project" file
// in the support directory. With neither set, no project is reserved and the
// hard exclusion floor is inert.
package matrixreserve

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/support"
)

const (
	// EnvVar overrides the support-directory file when it is non-blank.
	EnvVar = "COMMANDEM_MATRIX_RESERVED_PROJECT"
	// FileName is the one-line file in the support directory.
	FileName = "matrix-reserved-project"
	// Reason is the participation decision reason recorded for the floor.
	Reason = "reserved_hard_exclusion"
	// RefusalText is the training-corpus refusal for a reserved project.
	RefusalText = "the reserved project is held for external transfer evaluation and cannot enter training"

	maxNameBytes = 256
)

// Name returns the configured reserved project name, or "" when none is set.
// Call it once per operation and pass the result to Match.
func Name() string {
	if name := clean(os.Getenv(EnvVar)); name != "" {
		return name
	}
	dir := support.CurrentDir()
	if dir == "" {
		return ""
	}
	f, err := os.Open(filepath.Join(dir, FileName))
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxNameBytes+1))
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	return clean(line)
}

func clean(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxNameBytes || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return ""
	}
	return s
}

// Match reports whether project is the reserved one. A path-like identity is
// compared by its final component, case-insensitively. An empty reserved name
// matches nothing.
func Match(reserved, project string) bool {
	if reserved == "" {
		return false
	}
	return strings.EqualFold(Base(project), reserved)
}

// Base returns the final component of a path-like project identity.
func Base(project string) string {
	project = strings.TrimRight(strings.ReplaceAll(project, "\\", "/"), "/")
	if at := strings.LastIndex(project, "/"); at >= 0 {
		project = project[at+1:]
	}
	return project
}
