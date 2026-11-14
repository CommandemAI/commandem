package runcapture

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// One immutable tuple per Capture. Config, argv, PATH and alternates files
// never add roots. Data roots are canonical; reviewed runtime spellings are
// validated and frozen, including intentional logical OS image names.
type captureReadInputs struct {
	tree, scratch, output, executable   string
	objectStores, runtimeData           []string
	runtimeFiles, deny                  []string
	runtimeMetadata, runtimeDirectories []string
}

func (in captureReadInputs) clone() captureReadInputs {
	in.objectStores = append([]string(nil), in.objectStores...)
	in.runtimeData = append([]string(nil), in.runtimeData...)
	in.runtimeFiles = append([]string(nil), in.runtimeFiles...)
	in.runtimeMetadata = append([]string(nil), in.runtimeMetadata...)
	in.runtimeDirectories = append([]string(nil), in.runtimeDirectories...)
	in.deny = append([]string(nil), in.deny...)
	return in
}

// Nil in production; serial tests observe copies, not mutable policy state.
var captureReadObserverForTest func(captureReadInputs, []string)

type captureReadScope struct {
	inputs   captureReadInputs
	override WrapFunc // explicit test-only FULL replacement; nil in production
	observe  func(captureReadInputs, []string)
}

func captureReadDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return "", fmt.Errorf("an absolute, non-root directory is required")
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("a directory is required")
	}
	return canonical, nil
}

func captureReadFrozenDirectory(path string) error {
	canonical, err := captureReadDirectory(path)
	if err != nil || canonical != path {
		return fmt.Errorf("directory changed or became a symlink/alias")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("directory changed or became a symlink/alias")
	}
	return nil
}

func newCaptureReadScope(in Input, executable, scratch, output string, runtimeData, deny []string) (captureReadScope, error) {
	refuse := func(reason string) (captureReadScope, error) {
		return captureReadScope{}, fmt.Errorf("%w: capture read inputs unavailable (%s); capture refused and worktree kept", ErrInvalidCapture, reason)
	}
	if err := in.Primary.Verify(); err != nil {
		return captureReadScope{}, err
	}
	// Never upgrade a replaced/noncanonical recorded R to its outside target.
	// S/O are independently parent-owned and may be canonicalized here.
	if err := captureReadFrozenDirectory(in.TreeDir); err != nil {
		return refuse("the recorded run directory changed or is a noncanonical symlink/alias")
	}
	inputs := captureReadInputs{tree: in.TreeDir}
	var err error
	if inputs.scratch, err = captureReadDirectory(scratch); err != nil {
		return refuse("the parent-created scratch directory cannot be resolved")
	}
	if inputs.output, err = captureReadDirectory(output); err != nil {
		return refuse("the parent-created protected directory cannot be resolved")
	}
	if !filepath.IsAbs(executable) {
		return refuse("an absolute native executable is required")
	}
	if inputs.executable, err = filepath.EvalSymlinks(executable); err != nil {
		return refuse("the selected native executable cannot be resolved")
	}
	common, err := captureReadDirectory(in.Primary.CommonDir)
	if err != nil {
		return refuse("the verified primary directory cannot be resolved")
	}
	objects := filepath.Join(common, "objects")
	if err := captureReadFrozenDirectory(objects); err != nil {
		return refuse("the anchored owner object store changed or is a symlink/alias")
	}
	inputs.objectStores = []string{objects}
	for _, root := range runtimeData {
		canonical, err := captureReadDirectory(root)
		if err != nil {
			return refuse("an explicitly supplied runtime-data directory cannot be resolved")
		}
		inputs.runtimeData = append(inputs.runtimeData, canonical)
	}
	for _, path := range deny {
		if path == "" {
			continue
		}
		if canonical, err := filepath.EvalSymlinks(path); err == nil {
			path = canonical
		}
		inputs.deny = append(inputs.deny, filepath.Clean(path))
	}
	runtimeInputs, err := captureReadRuntimeFiles(inputs.executable, inputs.tree, inputs.scratch, inputs.output, objects)
	if err != nil {
		return captureReadScope{}, err
	}
	inputs.runtimeFiles = runtimeInputs.files
	inputs.runtimeMetadata = runtimeInputs.metadata
	inputs.runtimeDirectories = runtimeInputs.directoryData
	return captureReadScope{inputs: inputs.clone(), override: captureWrapOverrideForTest, observe: captureReadObserverForTest}, nil
}

func (scope captureReadScope) wrapCommand(args []string) (string, []string, error) {
	inputs := scope.inputs.clone()
	args = append([]string(nil), args...)
	if scope.observe != nil {
		scope.observe(inputs.clone(), append([]string(nil), args...))
	}
	if scope.override != nil {
		name, wrapped, ok := scope.override(inputs.executable, args, inputs.scratch, inputs.deny)
		if !ok {
			return "", nil, ErrCannotConfine
		}
		return name, wrapped, nil
	}
	for role, path := range map[string]string{"recorded run directory": inputs.tree, "scratch directory": inputs.scratch, "protected directory": inputs.output} {
		if err := captureReadFrozenDirectory(path); err != nil {
			return "", nil, fmt.Errorf("%w: CAPTURE_READ_SCOPE_CHANGED_ROOT: %s changed or became a symlink/alias; capture refused and worktree kept", ErrInvalidCapture, role)
		}
	}
	roots := []string{inputs.tree, inputs.scratch, inputs.output}
	roots = append(roots, inputs.objectStores...)
	roots = append(roots, inputs.runtimeData...)
	for _, path := range roots[3:] {
		if err := captureReadFrozenDirectory(path); err != nil {
			return "", nil, fmt.Errorf("%w: CAPTURE_READ_SCOPE_CHANGED_ROOT: approved object/runtime directory changed or became a symlink/alias; capture refused and worktree kept", ErrInvalidCapture)
		}
	}
	// Do not resolve these strings again, even at saved-argv profile compile.
	name, wrapped, err := sandbox.WrapCaptureScopedNoChildren(sandbox.CaptureReadSpec{
		Executable: inputs.executable, Scratch: inputs.scratch, Output: inputs.output,
		Roots: roots, Files: inputs.runtimeFiles, Deny: inputs.deny,
		Metadata: inputs.runtimeMetadata, DirectoryData: inputs.runtimeDirectories,
	}, args)
	if err != nil {
		return "", nil, fmt.Errorf("%w: scoped capture could not start (%s); capture refused and worktree kept", ErrInvalidCapture, strings.TrimSpace(err.Error()))
	}
	return name, wrapped, nil
}
