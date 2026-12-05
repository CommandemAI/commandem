package postureguard

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// ownerEditsName is the append-only record of posture files the OWNER's own
// verbs wrote (commandem policy add|rm|floor, run in their own process). Each
// line names the file and the content hash the verb left. A guard that sees a
// file change to exactly that content treats it as the owner's edit and rebases
// the baseline instead of blaming the previous gated call. A later change to
// different content is still attributed normally. Mission m-9f0d252a.
const ownerEditsName = "posture_owner_edits.jsonl"

type ownerEdit struct {
	TS   string `json:"ts,omitempty"`
	File string `json:"file"`
	Hash string `json:"hash"`
}

// RecordOwnerEdit records that the owner's verb just wrote path (call it with
// the file lock still held, after the write) and rebases every open guard in
// this process. It never records a file an agent run is writing: the owner
// verbs that call it refuse to run inside an agent run.
func RecordOwnerEdit(path string) {
	path = filepath.Clean(path)
	if appendOwnerEdit(path) {
		RebaseFile(path) // guards in this process; other processes match the hash
	}
}

// appendOwnerEdit writes the record line (the part a guard in ANOTHER process
// uses, by content hash).
func appendOwnerEdit(path string) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	b, _ := json.Marshal(ownerEdit{File: filepath.Base(path), Hash: fileHash(path, st.Size())})
	return store.AppendLine(support.Path(ownerEditsName), b, 0o600) == nil
}

// ownerEditHashes reads the owner-edit record next to flagPath (the same
// support directory) as file name -> set of hashes.
func ownerEditHashes(flagPath string) map[string]map[string]bool {
	if flagPath == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(filepath.Dir(flagPath), ownerEditsName))
	if err != nil {
		return nil
	}
	defer f.Close()
	out := map[string]map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var e ownerEdit
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.File == "" || e.Hash == "" {
			continue
		}
		if out[e.File] == nil {
			out[e.File] = map[string]bool{}
		}
		out[e.File][e.Hash] = true
	}
	return out
}

// dropOwnerEdits removes the changes whose new content is exactly what an owner
// verb recorded for that file.
func dropOwnerEdits(flagPath string, changes []Change) []Change {
	if len(changes) == 0 {
		return changes
	}
	hs := ownerEditHashes(flagPath)
	if len(hs) == 0 {
		return changes
	}
	out := changes[:0:0]
	for _, ch := range changes {
		if ch.Name != ownerEditsName && hs[ch.Name][ch.After.Hash] && ch.After.Hash != "" {
			continue
		}
		out = append(out, ch)
	}
	return out
}
