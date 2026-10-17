package gemini

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Ownership is local attribution only. Missing and unknown preserve the
// vendor's existing resume behavior; neither proves that a resume is safe.
type Ownership string

const (
	OwnershipUnknown Ownership = "unknown"
	OwnershipAllowed Ownership = "allowed"
	OwnershipForeign Ownership = "foreign"
	OwnershipMissing Ownership = "missing"
)

// CheckOwnership checks exact transcript IDs under this account's documented
// history/tmp project mappings. It does not read another profile or credentials.
// Both mapping locations are used by the existing history reader. Empty,
// relative or conflicting mappings cannot positively attribute a foreign owner.
func CheckOwnership(profileHome string, candidateDirs []string, id string) (Ownership, string) {
	if strings.TrimSpace(id) == "" {
		return OwnershipUnknown, ""
	}
	root, ok := geminiHomeAt(profileHome)
	if !ok {
		return OwnershipMissing, ""
	}
	mappings := map[string]string{}
	conflicts := map[string]bool{}
	uncertain := false
	for _, base := range []string{"history", "tmp"} {
		entries, err := os.ReadDir(filepath.Join(root, base))
		if err != nil {
			if !os.IsNotExist(err) {
				uncertain = true
			}
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			f, err := os.Open(filepath.Join(root, base, entry.Name(), ".project_root"))
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, 64*1024+1))
			_ = f.Close()
			cwd := strings.TrimSpace(string(data))
			if err != nil || len(data) > 64*1024 || !filepath.IsAbs(cwd) {
				uncertain = true
				continue
			}
			if old := mappings[entry.Name()]; old != "" && !ownershipSameDir(old, cwd) {
				conflicts[entry.Name()] = true
			}
			mappings[entry.Name()] = cwd
		}
	}
	var foreign string
	for key, cwd := range mappings {
		if conflicts[key] {
			uncertain = true
			continue
		}
		entries, err := os.ReadDir(filepath.Join(root, "tmp", key, "chats"))
		if err != nil {
			if !os.IsNotExist(err) {
				uncertain = true
			}
			continue
		}
		for _, entry := range entries {
			if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), "session-") ||
				!(strings.HasSuffix(entry.Name(), ".jsonl") || strings.HasSuffix(entry.Name(), ".json")) {
				continue
			}
			transcript, err := readTranscript(filepath.Join(root, "tmp", key, "chats", entry.Name()))
			if err != nil || transcript.ID == "" {
				uncertain = true
				continue
			}
			if transcript.ID != id {
				continue
			}
			for _, candidate := range candidateDirs {
				if candidate != "" && ownershipSameDir(cwd, candidate) {
					return OwnershipAllowed, cwd
				}
			}
			foreign = cwd
		}
	}
	if foreign != "" {
		return OwnershipForeign, foreign
	}
	if uncertain {
		return OwnershipUnknown, ""
	}
	return OwnershipMissing, ""
}

func ownershipSameDir(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}
