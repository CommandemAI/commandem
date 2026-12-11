package clinstall

import (
	"os"
	"path/filepath"
)

// Drift values for Status.Drift. Additive to the frozen `setup cli --status`
// shape: older readers ignore the fields.
const (
	DriftNone       = ""            // the commandem on PATH is the bundled one at the same build
	DriftNotBundled = "not_bundled" // a different binary than the app's bundled one wins on PATH
	DriftOlder      = "older_build" // same or different file, but it reports another build than the bundle
	DriftMissing    = "missing"     // nothing named commandem is on PATH
)

// Assess fills the drift fields of st. The decision lives here so the app
// shell only renders it. active is the first commandem on PATH ("" when none),
// bundled is the running (bundled) binary, and versionOf reports a binary's
// build string ("" when it cannot be read). Pure apart from EvalSymlinks.
func Assess(st Status, active, bundled, bundledVersion string, versionOf func(path string) string) Status {
	st.Bundled = bundled
	st.BundledVersion = bundledVersion
	if active == "" {
		st.Drift = DriftMissing
		st.Advice = "No commandem is on PATH. Install the command-line tool."
		return st
	}
	real := active
	if r, err := filepath.EvalSymlinks(active); err == nil {
		real = r
	}
	st.Active = real
	st.ActiveVersion = versionOf(real)
	switch {
	case !sameFile(real, bundled):
		st.Drift = DriftNotBundled
		st.Advice = real + " is on PATH instead of the app's copy. Install the command-line tool to use the app's version."
		if st.ActiveVersion != "" && bundledVersion != "" && st.ActiveVersion != bundledVersion {
			st.Drift = DriftOlder
			st.Advice = real + " is build " + st.ActiveVersion + ", not this app's " + bundledVersion + ". Install the command-line tool to update it."
		}
	case st.ActiveVersion != "" && bundledVersion != "" && st.ActiveVersion != bundledVersion:
		st.Drift = DriftOlder
		st.Advice = "The commandem on PATH is build " + st.ActiveVersion + ", not " + bundledVersion + "."
	}
	return st
}

func sameFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ai, e1 := os.Stat(a)
	bi, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(ai, bi)
}

// FirstOnPath returns the first commandem file in pathDirs, or "".
func FirstOnPath(pathDirs []string) string {
	for _, d := range pathDirs {
		p := filepath.Join(d, LinkName)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}
