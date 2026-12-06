package sandbox

import (
	"errors"
	"fmt"
	"strings"
)

// ValidateApprovedRoots verifies that every approved root still names the
// same canonical path. It never substitutes a new symlink destination.
func ValidateApprovedRoots(roots []string) error {
	for index, root := range roots {
		canonical, err := canonicalWritableRoot(root)
		if err != nil {
			return fmt.Errorf("approved writable root %d: %w", index+1, err)
		}
		if canonical != root {
			return fmt.Errorf("approved writable root %d must use its canonical spelling", index+1)
		}
	}
	return nil
}

// WrapWithApprovedRoots combines an existing provider baseline with separately
// approved roots. It leaves protected files, private-read denials and the
// caller's existing network choice in force. Approved paths are rendered as
// supplied after validation. This is a pathname check, not a filesystem lease.
func WrapWithApprovedRoots(name string, args, baseline, approved, protected []string, loopbackOnly bool, privateReads ...string) (string, []string, error) {
	if !Available() {
		return "", nil, errors.New("requested sandbox is unavailable; refusing to start without confinement")
	}
	if err := ValidateApprovedRoots(approved); err != nil {
		return "", nil, err
	}
	var profile strings.Builder
	if loopbackOnly {
		profile.WriteString(ConfinedProfile(baseline))
	} else {
		profile.WriteString(WriteConfinedProfile(baseline))
	}
	for _, root := range approved {
		fmt.Fprintf(&profile, `(allow file-write* (subpath %q))`, root)
	}
	confined := augmentProfileWithProtectedPaths(profile.String(), protected)
	return sandboxExecPath, append([]string{"-p", denyAgentReads(confined, privateReads), name}, args...), nil
}
