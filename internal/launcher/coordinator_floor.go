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

// AddPrimaryCheckoutRoots widens the floor for a chat in a registered
// project's primary checkout (Mission m-f3cedb8a): the git common dir, the
// repository's own linked worktrees, and the shared caches. It does not
// depend on the lane role; workbench chats never call it.
func (f *Floor) AddPrimaryCheckoutRoots(home, gitCommon string, worktrees []string) error {
	roots, allows, err := sandbox.PrimaryCheckoutRoots(home, gitCommon, worktrees)
	if err != nil {
		return err
	}
	f.Roots = append(f.Roots, roots...)
	f.AllowPatterns = append(f.AllowPatterns, allows...)
	return nil
}
