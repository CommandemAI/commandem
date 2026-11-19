package roadmap

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
)

// MissionRef identifies work by durable ID, or by a legacy 1-based position.
// Positions can shift on insert/move/remove; IDs remain attached to the mission.
type MissionRef struct {
	Project string
	N       int // legacy 1-based mission index
	ID      string
}

func (r MissionRef) String() string {
	if r.ID != "" {
		return r.Project + "@" + r.ID
	}
	return fmt.Sprintf("%s#%d", r.Project, r.N)
}

// DeepLink emits the durable identity when known, retaining legacy links.
func (r MissionRef) DeepLink() string {
	if r.ID != "" {
		return fmt.Sprintf("commandem://roadmap/%s/%s", r.Project, r.ID)
	}
	return fmt.Sprintf("commandem://roadmap/%s/%d", r.Project, r.N)
}

// ParseRef accepts Project@m-xxxxxxxx and legacy Project#N references.
// The last delimiter separates the project from the identity.
func ParseRef(s string) (MissionRef, bool) {
	if i := strings.LastIndex(s, "@"); i > strings.LastIndex(s, "#") {
		if i <= 0 || !validMissionID(s[i+1:]) {
			return MissionRef{}, false
		}
		return MissionRef{Project: s[:i], ID: s[i+1:]}, true
	}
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

func validMissionID(id string) bool {
	if len(id) != 10 || !strings.HasPrefix(id, "m-") {
		return false
	}
	for _, c := range id[2:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Resolve returns a zero-based slice index. An unknown ID never falls back to N.
func (r MissionRef) Resolve(missions []registry.Mission) (index int, ok bool) {
	if r.ID != "" {
		for i, m := range missions {
			if m.Id == r.ID {
				return i, true
			}
		}
		return 0, false
	}
	if r.N < 1 || r.N > len(missions) {
		return 0, false
	}
	return r.N - 1, true
}

// CanonicalizeRef resolves either accepted reference form against the current
// manifest and returns the durable ID form.  Writers use this at their input
// boundary so a legacy Project#N supplied by a human never becomes new
// positional state on disk.
func CanonicalizeRef(project, raw string, missions []registry.Mission) (MissionRef, bool) {
	ref, ok := ParseRef(strings.TrimSpace(raw))
	if !ok || strings.TrimSpace(project) == "" || ref.Project != project {
		return MissionRef{}, false
	}
	index, ok := ref.Resolve(missions)
	if !ok || missions[index].Id == "" || !validMissionID(missions[index].Id) {
		return MissionRef{}, false
	}
	return MissionRef{Project: project, ID: missions[index].Id}, true
}
