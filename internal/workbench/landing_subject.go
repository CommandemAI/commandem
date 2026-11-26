package workbench

import (
	"fmt"
	"strings"
)

// LandingRefs pins the checked-out workbench head and its actual common
// ancestor with trunk. A rebase therefore produces a different observation.
type LandingRefs struct {
	Branch    string
	Head      string
	MergeBase string
}

func ObserveLandingRefs(state State) (LandingRefs, error) {
	if state.Trunk == "HEAD" {
		return LandingRefs{}, fmt.Errorf("named trunk required to pin landing evidence")
	}
	head, err := keepHead(state)
	if err != nil {
		return LandingRefs{}, err
	}
	trunk, err := gitRO(state.Dir, "rev-parse", "--verify", "refs/heads/"+state.Trunk+"^{commit}")
	if err != nil {
		return LandingRefs{}, err
	}
	base, err := gitRO(state.Dir, "merge-base", head, trunk)
	if err != nil {
		return LandingRefs{}, err
	}
	return LandingRefs{Branch: state.Branch, Head: head, MergeBase: base}, nil
}

// MissionTrailers gets explicit Mission references from a pinned commit.
func MissionTrailers(dir, head string) ([]string, error) {
	values, err := gitRO(dir, "show", "-s", "--format=%(trailers:key=Mission,valueonly,unfold)", head)
	return strings.Split(values, "\n"), err
}
