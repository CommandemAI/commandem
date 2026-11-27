package claude

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// SessionLocation is one transcript found under an account home.
type SessionLocation struct {
	Home       string // the account's CLAUDE_CONFIG_DIR
	Path       string // the transcript file
	WorkingDir string // the candidate working dir whose encoded folder holds it
}

// ErrCarryConflict means the target transcript exists with different content.
var ErrCarryConflict = errors.New("claude: target transcript exists with different content")

// FindInHomes lists every transcript for session id under the given account
// homes, looking only in the encoded folders of workingDirs. Each account has
// its own CLAUDE_CONFIG_DIR, so a session recorded under one account is
// invisible to --resume under another; this is how a caller learns which
// account still holds it. Callers pass SIBLING homes (not the active one).
func FindInHomes(homes, workingDirs []string, id string) []SessionLocation {
	var out []SessionLocation
	seen := map[string]bool{}
	for _, home := range homes {
		if home == "" {
			continue
		}
		for _, wd := range workingDirs {
			if wd == "" {
				continue
			}
			p, ok := SessionPathAt(home, wd, id)
			if !ok || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, SessionLocation{Home: home, Path: p, WorkingDir: wd})
		}
	}
	return out
}

// CarryOver copies the located transcript into dstHome's folder for
// workingDir and returns the new path. It never moves or alters the source,
// so the original account keeps its backup. An identical existing target is
// accepted; a different one yields ErrCarryConflict and is left untouched.
func CarryOver(src SessionLocation, dstHome, workingDir string) (string, error) {
	root, err := projectsRootAt(dstHome)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(src.Path)
	if err != nil {
		return "", fmt.Errorf("carry over: read source: %w", err)
	}
	dir := filepath.Join(root, EncodePath(workingDir))
	dst := filepath.Join(dir, filepath.Base(src.Path))
	if existing, rerr := os.ReadFile(dst); rerr == nil {
		if bytes.Equal(existing, data) {
			return dst, nil
		}
		return "", ErrCarryConflict
	} else if !os.IsNotExist(rerr) {
		return "", fmt.Errorf("carry over: read target: %w", rerr)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".carry-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return "", err
	}
	// Link fails if the target appeared meanwhile, so a racing writer is never overwritten.
	if err := os.Link(tmp.Name(), dst); err != nil {
		if os.IsExist(err) {
			return "", ErrCarryConflict
		}
		return "", err
	}
	return dst, nil
}
