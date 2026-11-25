package sandbox

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Keep the configured path as well as its resolved spelling. Resolve an
// existing ancestor if the owner has not created the protected store yet.
func denyAgentReads(base string, paths []string) string {
	if len(paths) == 0 {
		return base
	}
	var profile strings.Builder
	profile.WriteString(base)
	for _, path := range paths {
		absolute, err := filepath.Abs(path)
		if path == "" || err != nil {
			continue
		}
		fmt.Fprintf(&profile, `(deny file-read* (subpath %q))`, absolute)
		for ancestor := absolute; ; ancestor = filepath.Dir(ancestor) {
			resolved, err := filepath.EvalSymlinks(ancestor)
			if err == nil {
				suffix, _ := filepath.Rel(ancestor, absolute)
				if canonical := filepath.Join(resolved, suffix); canonical != absolute {
					fmt.Fprintf(&profile, `(deny file-read* (subpath %q))`, canonical)
				}
				break
			}
			if filepath.Dir(ancestor) == ancestor {
				break
			}
		}
	}
	return profile.String()
}
