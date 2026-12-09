package launcher

import "github.com/CommandemAI/commandem/internal/sandbox"

// AddCoordinatorRoots widens the floor for a coordinator lane with the roots
// from sandbox.CoordinatorLaneRoots (resolved; personal paths refused).
func (f *Floor) AddCoordinatorRoots(home, gitCommon string) error {
	roots, allows, err := sandbox.CoordinatorLaneRoots(home, gitCommon)
	if err != nil {
		return err
	}
	f.Roots = append(f.Roots, roots...)
	f.AllowPatterns = append(f.AllowPatterns, allows...)
	return nil
}
