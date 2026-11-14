package sandbox

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// CaptureReadSpec contains authorized, frozen paths: canonical data roots and
// validated exact runtime spellings, including logical OS names. This
// formatter NEVER resolves a supplied root again: a changed R symlink must not
// become authority for the new target while sandbox-exec compiles the profile.
type CaptureReadSpec struct {
	Executable, Scratch, Output string
	Roots, Files, Deny          []string
	Metadata, DirectoryData     []string
}

func CaptureScopedNoChildrenProfile(spec CaptureReadSpec) (string, error) {
	valid := func(path string, root bool) bool {
		return filepath.IsAbs(path) && filepath.Clean(path) == path && (!root || path != "/")
	}
	for _, path := range append([]string{spec.Scratch, spec.Output}, spec.Roots...) {
		if !valid(path, true) {
			return "", fmt.Errorf("capture read scope contains an invalid or broad directory")
		}
	}
	for _, path := range append([]string{spec.Executable}, spec.Files...) {
		if !valid(path, false) {
			return "", fmt.Errorf("capture read scope contains an invalid file")
		}
	}
	var b strings.Builder
	b.WriteString(`(version 1)(deny default)(deny process-fork)`)
	fmt.Fprintf(&b, `(allow process-exec (literal %q))`, spec.Executable)
	b.WriteString(`(allow signal (target same-sandbox))(allow sysctl-read)`)
	// Owned native-reader and Git R1 startup both hit kernel file-read-data
	// denial on "/" in dyld CacheFinder/ignition bootstrap. Permit that exact
	// directory operation, never a root subtree or descendant-content grant.
	b.WriteString(`(allow file-read-data (literal "/"))`)
	metadata := map[string]bool{"/": true}
	ancestors := func(path string) {
		for path = filepath.Dir(path); path != "." && path != ""; path = filepath.Dir(path) {
			metadata[path] = true
			if path == "/" {
				break
			}
		}
	}
	for _, path := range spec.Roots {
		fmt.Fprintf(&b, `(allow file-read* (subpath %q))`, path)
		ancestors(path)
	}
	for _, path := range append([]string{spec.Executable}, spec.Files...) {
		fmt.Fprintf(&b, `(allow file-read* (literal %q))`, path)
		ancestors(path)
	}
	for _, path := range spec.Metadata {
		if !valid(path, false) {
			return "", fmt.Errorf("capture runtime metadata path is invalid")
		}
		metadata[path] = true
		ancestors(path)
	}
	for _, path := range spec.DirectoryData {
		if !valid(path, true) {
			return "", fmt.Errorf("capture runtime directory-data path is invalid")
		}
		fmt.Fprintf(&b, `(allow file-read-data (literal %q))`, path)
		metadata[path] = true
		ancestors(path)
	}
	var ordered []string
	for path := range metadata {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)
	for _, path := range ordered {
		fmt.Fprintf(&b, `(allow file-read-metadata (literal %q))`, path)
	}
	fmt.Fprintf(&b, `(allow file-write* (subpath %q))`, spec.Scratch)
	b.WriteString(`(allow file-write-data (literal "/dev/null") (literal "/dev/dtracehelper"))`)
	b.WriteString(`(allow file-ioctl (literal "/dev/null") (literal "/dev/dtracehelper"))`)
	for _, path := range spec.Deny {
		if path == "" {
			continue
		}
		if !valid(path, false) {
			return "", fmt.Errorf("capture read scope contains an invalid defense deny")
		}
		fmt.Fprintf(&b, `(deny file-read* (subpath %q))`, path)
	}
	// These are parent-owned exceptions under the denied support directory.
	// No R or owner-object grant is restored after credential defenses.
	fmt.Fprintf(&b, `(allow file-read* (subpath %q))(allow file-read* (subpath %q))`, spec.Scratch, spec.Output)
	for _, path := range ordered {
		fmt.Fprintf(&b, `(allow file-read-metadata (literal %q))`, path)
	}
	return b.String(), nil
}

func WrapCaptureScopedNoChildren(spec CaptureReadSpec, args []string) (string, []string, error) {
	if !Available() {
		return "", nil, fmt.Errorf("kernel sandbox unavailable")
	}
	profile, err := CaptureScopedNoChildrenProfile(spec)
	if err != nil {
		return "", nil, err
	}
	return sandboxExecPath, append([]string{"-p", profile, spec.Executable}, args...), nil
}
