package sandbox

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ReadReallowPrefix marks an entry in a private-read list as a subpath to
// re-allow inside a denied folder (another account's transcripts inside its
// denied home). Seatbelt applies the last matching rule, so every re-allow is
// written after every denial.
const ReadReallowPrefix = "reallow:"

// SplitReadReallows separates the re-allowed subpaths from the denials.
func SplitReadReallows(paths []string) (denials, reallows []string) {
	for _, path := range paths {
		if rest, ok := strings.CutPrefix(path, ReadReallowPrefix); ok {
			reallows = append(reallows, rest)
		} else {
			denials = append(denials, path)
		}
	}
	return denials, reallows
}

// Keep the configured path as well as its resolved spelling. Resolve an
// existing ancestor if the owner has not created the protected store yet.
func denyAgentReads(base string, paths []string) string {
	if len(paths) == 0 {
		return base
	}
	denials, reallows := SplitReadReallows(paths)
	var profile strings.Builder
	profile.WriteString(base)
	writeReadRules(&profile, "deny", denials)
	writeReadRules(&profile, "allow", reallows)
	return profile.String()
}

func writeReadRules(profile *strings.Builder, verb string, paths []string) {
	for _, path := range paths {
		absolute, err := filepath.Abs(path)
		if path == "" || err != nil {
			continue
		}
		fmt.Fprintf(profile, `(%s file-read* (subpath %q))`, verb, absolute)
		for ancestor := absolute; ; ancestor = filepath.Dir(ancestor) {
			resolved, err := filepath.EvalSymlinks(ancestor)
			if err == nil {
				suffix, _ := filepath.Rel(ancestor, absolute)
				if canonical := filepath.Join(resolved, suffix); canonical != absolute {
					fmt.Fprintf(profile, `(%s file-read* (subpath %q))`, verb, canonical)
				}
				break
			}
			if filepath.Dir(ancestor) == ancestor {
				break
			}
		}
	}
}
