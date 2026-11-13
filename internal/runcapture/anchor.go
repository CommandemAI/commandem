package runcapture

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Anchor identifies the owner's repository by path AND device AND inode, taken
// from the run record, so a swapped or symlinked path is refused. The trusted
// side only ever runs git with this directory as cwd and GIT_DIR.
type Anchor struct {
	CommonDir string
	Dev, Ino  uint64
}

// AnchorOf records the anchor of a common git dir.
func AnchorOf(commonDir string) (Anchor, error) {
	commonDir = filepath.Clean(commonDir)
	st, err := os.Stat(commonDir)
	if err != nil {
		return Anchor{}, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return Anchor{}, fmt.Errorf("cannot read the inode of %s on this platform", commonDir)
	}
	return Anchor{CommonDir: commonDir, Dev: uint64(sys.Dev), Ino: uint64(sys.Ino)}, nil
}

// Verify checks the path still names the recorded directory.
func (a Anchor) Verify() error {
	cur, err := AnchorOf(a.CommonDir)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCapture, err)
	}
	if cur.Dev != a.Dev || cur.Ino != a.Ino {
		return fmt.Errorf("%w: %s is no longer the repository recorded for this run (device/inode changed)", ErrInvalidCapture, a.CommonDir)
	}
	return nil
}
