package sandbox

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// SupportOperation names an approved application-state operation.
type SupportOperation string

const (
	SupportNamedMailbox          SupportOperation = "announce_named"
	SupportWorkbenchReservations SupportOperation = "workbench-reservations"
	SupportBuildSlots            SupportOperation = "slots"
	SupportSquadrons             SupportOperation = "squadrons"
)

// WritableRootInputs identifies explicit directories considered for write access.
// SupportDir verifies the scope of SupportOperations and is never granted.
type WritableRootInputs struct {
	Project, SupportDir, Worktrees, Temp string
	SupportOperations                    []SupportOperation
}

// ExtraRootPolicy contains owner-approved roots by lane role.
type ExtraRootPolicy struct {
	Enabled        bool
	ApprovedByRole map[string]WritableRootInputs
}

// ForRole returns only explicitly approved roots for a non-exempt lane role.
func (p ExtraRootPolicy) ForRole(role string) ([]string, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if !p.Enabled || role == "" || role == "admiral" || role == "coordinator" || role == "side" {
		return nil, nil
	}
	return p.ApprovedByRole[role].Canonical()
}

// Canonical validates each proposed root and returns its canonical path for
// the sandbox profile. Supply SupportDir whenever roots might overlap the
// support tree so only the explicitly selected operation scopes are enabled.
func (i WritableRootInputs) Canonical() ([]string, error) {
	var supportDir string
	if i.SupportDir != "" {
		var err error
		supportDir, err = canonicalWritableRoot(i.SupportDir)
		if err != nil {
			return nil, fmt.Errorf("sandbox support directory: %w", err)
		}
	} else if len(i.SupportOperations) != 0 {
		return nil, errors.New("sandbox support operations require a support directory")
	}

	var roots []string
	for _, input := range []struct{ label, path string }{
		{"project", i.Project}, {"worktrees", i.Worktrees}, {"scratch", i.Temp},
	} {
		if input.path == "" {
			continue
		}
		path, err := canonicalWritableRoot(input.path)
		if err != nil {
			return nil, fmt.Errorf("%s writable root: %w", input.label, err)
		}
		if supportDir != "" && (containsSandboxPath(path, supportDir) || containsSandboxPath(supportDir, path)) {
			return nil, fmt.Errorf("%s writable root overlaps the support directory", input.label)
		}
		if !slices.Contains(roots, path) {
			roots = append(roots, path)
		}
	}

	for _, operation := range i.SupportOperations {
		switch operation {
		case SupportNamedMailbox, SupportWorkbenchReservations, SupportBuildSlots, SupportSquadrons:
		default:
			return nil, fmt.Errorf("unrecognized sandbox support operation %q", operation)
		}
		path := filepath.Join(supportDir, string(operation))
		canonical, err := canonicalWritableRoot(path)
		if err != nil {
			return nil, fmt.Errorf("sandbox support operation %q: %w", operation, err)
		}
		if canonical != path {
			return nil, fmt.Errorf("sandbox support operation %q is redirected", operation)
		}
		if !slices.Contains(roots, path) {
			roots = append(roots, path)
		}
	}
	return roots, nil
}

func containsSandboxPath(root, path string) bool {
	if runtime.GOOS == "darwin" {
		root, path = strings.ToLower(root), strings.ToLower(path)
	}
	return pathWithin(root, path)
}
