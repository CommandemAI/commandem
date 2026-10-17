package codex

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Ownership describes local attribution, not vendor resumability. Only a
// positive foreign attribution authorizes refusing an existing resume pick.
type Ownership string

const (
	OwnershipUnknown Ownership = "unknown"
	OwnershipAllowed Ownership = "allowed"
	OwnershipForeign Ownership = "foreign"
	OwnershipMissing Ownership = "missing"
)

// CheckOwnership reads only rollout metadata in the selected account root.
// Filename matches alone, malformed metadata and absent stores cannot convict
// another project. An own copy wins over a stale foreign copy after a rename.
func CheckOwnership(home string, candidateDirs []string, id string) (Ownership, string) {
	if strings.TrimSpace(id) == "" {
		return OwnershipUnknown, ""
	}
	root, ok := sessionsRootAt(home)
	if !ok {
		return OwnershipMissing, ""
	}
	var own, foreign string
	uncertain := false
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "-"+id+".jsonl") {
			return nil
		}
		if !entry.Type().IsRegular() {
			uncertain = true
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			uncertain = true
			return nil
		}
		scanner := bufio.NewScanner(io.LimitReader(f, 1024*1024))
		scanner.Buffer(make([]byte, 4096), 1024*1024)
		var meta struct {
			Type    string
			Payload struct{ ID, Cwd string }
		}
		valid := scanner.Scan() && json.Unmarshal(scanner.Bytes(), &meta) == nil &&
			meta.Type == "session_meta" && meta.Payload.ID == id && filepath.IsAbs(meta.Payload.Cwd)
		_ = f.Close()
		if !valid {
			uncertain = true
			return nil
		}
		for _, candidate := range candidateDirs {
			if candidate != "" && sameWorkingDir(meta.Payload.Cwd, candidate) {
				own = meta.Payload.Cwd
				return fs.SkipAll
			}
		}
		foreign = meta.Payload.Cwd
		return nil
	})
	if own != "" {
		return OwnershipAllowed, own
	}
	if foreign != "" {
		return OwnershipForeign, foreign
	}
	if err != nil || uncertain {
		return OwnershipUnknown, ""
	}
	return OwnershipMissing, ""
}
