package journal

import (
	"github.com/CommandemAI/commandem/internal/support"
	"os"
	"path/filepath"
	"runtime"
)

var protectedRootsCapture = captureProtectedJournalRoots()

// Kept as a separate private slice so safe tests may install only synthetic
// roots. Native lookup status remains separate from whether startup HOME exists.
var protectedJournalRoots = protectedRootsCapture.Roots
var protectedNativeHomeKnown = protectedRootsCapture.NativeKnown

type protectedRootSet struct {
	Roots       []string
	NativeKnown bool
}

func captureProtectedJournalRoots() protectedRootSet {
	startupHome, _ := os.UserHomeDir()
	return collectProtectedJournalRoots(startupHome, trustedNativeHome, runtime.GOOS, os.Getenv("LOCALAPPDATA"), os.Getenv("XDG_DATA_HOME"))
}

// nativeHome is a trusted native account resolver, not another HOME accessor.
// Tests inject two owned directories here; no real owner pathname or write is
// needed to reproduce a temp-HOME child pointing its override at the real root.
func collectProtectedJournalRoots(startupHome string, nativeHome func() (string, error), goos, localData, xdg string) protectedRootSet {
	set := protectedRootSet{}
	native, err := nativeHome()
	set.NativeKnown = err == nil && native != "" && filepath.IsAbs(native)
	homes := []string{startupHome}
	if set.NativeKnown {
		homes = append(homes, native)
	}
	seen := map[string]bool{}
	add := func(base string) {
		if base == "" || !filepath.IsAbs(base) {
			return
		}
		for _, name := range []string{"commandem", "polaris"} {
			p := filepath.Clean(filepath.Join(base, name, "journal"))
			if !seen[p] {
				seen[p] = true
				set.Roots = append(set.Roots, p)
			}
		}
	}
	for _, home := range homes {
		if home == "" || !filepath.IsAbs(home) {
			continue
		}
		switch goos {
		case "darwin":
			add(filepath.Join(home, "Library", "Application Support"))
		case "windows":
			add(filepath.Join(home, "AppData", "Local"))
		default:
			add(filepath.Join(home, ".local", "share"))
		}
	}
	// These environment-selected locations are additional protected namespaces;
	// neither may replace the native/default home anchor.
	if goos == "windows" {
		add(localData)
	} else if goos != "darwin" {
		add(xdg)
	}
	return set
}

// Replace defaultDir's old override-exemption predicate with delegation here.
func protectedRootStatus(dir string) (protected, known bool) {
	key := canonicalProtectedPath(dir)
	// A changed HOME adds a default namespace; it never replaces the captured
	// native/startup anchors. InspectionPath cannot migrate the legacy tree.
	if os.Getenv("COMMANDEM_HOME") == "" && os.Getenv("POLARIS_HOME") == "" {
		current := support.InspectionPath("journal")
		base := filepath.Dir(filepath.Dir(current))
		for _, name := range []string{"commandem", "polaris"} {
			if key == canonicalProtectedPath(filepath.Join(base, name, "journal")) {
				return true, true
			}
		}
	}
	for _, root := range protectedJournalRoots {
		if key == canonicalProtectedPath(root) {
			return true, true
		}
	}
	return false, protectedNativeHomeKnown
}

// Unknown native identity is not positive evidence of the default namespace.
// Write admission handles unknown+harness explicitly; Verify uses only matches.
func protectedDefaultDir(dir string) bool { protected, _ := protectedRootStatus(dir); return protected }

func canonicalProtectedPath(path string) string {
	path = filepath.Clean(path)
	var suffix []string
	for {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				real = filepath.Join(real, suffix[i])
			}
			return filepath.Clean(real)
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		suffix = append(suffix, filepath.Base(path))
		path = parent
	}
	for i := len(suffix) - 1; i >= 0; i-- {
		path = filepath.Join(path, suffix[i])
	}
	return filepath.Clean(path)
}
