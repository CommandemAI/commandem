package roadmap

import (
	"fmt"
	"strconv"
	"strings"
)

// MissionRef is commandem's canonical work identifier: <project>#<n>, a registry
// project name plus a 1-based mission index. Project names are unique fleet-wide,
// so the ref resolves from anywhere -- distinct from GitHub's owner/repo#N,
// which is the ISSUE id (ours is the MISSION id). The app-first doctrine applied
// to identifiers: GitHub canonical for sharing, the app canonical for working.
type MissionRef struct {
	Project string
	N       int // 1-based mission index
}

func (r MissionRef) String() string { return fmt.Sprintf("%s#%d", r.Project, r.N) }

// DeepLink is the commandem:// URL that navigates the running app to this
// mission (project -> Roadmap tab -> the mission). The app's onOpenURL handles it.
func (r MissionRef) DeepLink() string {
	return fmt.Sprintf("commandem://roadmap/%s/%d", r.Project, r.N)
}

// ParseRef parses "<project>#<n>". ok=false for anything not of that exact
// shape: no '#', an empty project, or a non-numeric / non-positive index. The
// split is on the LAST '#' so a project name may itself contain one (rare, but
// unambiguous -- the index is always the trailing number).
func ParseRef(s string) (MissionRef, bool) {
	i := strings.LastIndex(s, "#")
	if i <= 0 || i == len(s)-1 {
		return MissionRef{}, false
	}
	n, err := strconv.Atoi(s[i+1:])
	if err != nil || n < 1 {
		return MissionRef{}, false
	}
	return MissionRef{Project: s[:i], N: n}, true
}
