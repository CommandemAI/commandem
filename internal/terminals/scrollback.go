package terminals

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func (m Manager) scrollbackExclusionPath(id string) string {
	return filepath.Join(m.Root, id+".no-scrollback")
}

func (m Manager) markScrollbackExcluded(id string) error {
	err := writePrivate(m.scrollbackExclusionPath(id), nil)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}

// ScrollbackExcluded reports whether a holder has contained private output.
func (m Manager) ScrollbackExcluded(id string) bool {
	_, err := os.Lstat(m.scrollbackExclusionPath(id))
	return !errors.Is(err, os.ErrNotExist)
}

// ExcludeScrollback remembers private intervals for existing holders, even
// if their shells are kept running across app relaunches.
func (m Manager) ExcludeScrollback(project string) error {
	if err := privateDir(m.Root); err != nil {
		return err
	}
	entries, err := os.ReadDir(m.Root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		s, loadErr := m.load(id)
		if loadErr == nil && (project == "" || project == s.Project) {
			err = errors.Join(err, m.markScrollbackExcluded(s.ID))
		}
	}
	return err
}
