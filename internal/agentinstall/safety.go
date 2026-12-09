package agentinstall

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CheckWritableDestination proves, without creating anything, that the
// current user can create files where dir is (or would be). It walks up to the
// nearest existing ancestor and creates and removes one probe file there. A
// destination that needs another user's rights fails here, so a script is
// never started just to ask for sudo halfway through.
func CheckWritableDestination(dir string) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return errors.New("install destination is not an absolute path")
	}
	cur := filepath.Clean(dir)
	for {
		info, err := os.Stat(cur)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("%s is not a folder", cur)
			}
			break
		}
		if !os.IsNotExist(err) {
			return fmt.Errorf("cannot check %s: %w", cur, err)
		}
		next := filepath.Dir(cur)
		if next == cur {
			return fmt.Errorf("no existing folder above %s", dir)
		}
		cur = next
	}
	probe, err := os.CreateTemp(cur, ".commandem-write-check-")
	if err != nil {
		return fmt.Errorf("%s is not writable by you (the installer would need elevated rights): %w", cur, err)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

// NoSudoShims writes refusing sudo and doas stand-ins into a new folder under
// parent and returns it, to be put first on the installer's PATH. Best effort:
// a script calling an absolute path still reaches the real tool, but with no
// terminal and no stdin it cannot get a password. The route's actual proof is
// CheckWritableDestination plus the reviewed script hash.
func NoSudoShims(parent string) (string, error) {
	dir := filepath.Join(parent, "nosudo")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	body := "#!/bin/sh\necho 'commandem: sudo is not allowed during agent setup' >&2\nexit 1\n"
	for _, name := range []string{"sudo", "doas"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil {
			return "", err
		}
	}
	return dir, nil
}
