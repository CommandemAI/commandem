package postureguard

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/termshare"
)

// ownerEditsName is the append-only record of policy.toml writes made by the
// owner's own `commandem policy` verbs (a separate process). Each line names
// the file and the content hash the verb left. A guard that sees policy.toml
// change to exactly that content, in a line appended after its baseline,
// treats the change as the owner verb's: it is journaled with attribution
// "owner_verb" (never silently dropped) and not blamed on a gated call.
//
// Limits: the record is written by the verb process, so it is only as honest as
// that process. RecordOwnerEdit refuses to write it for a process that descends
// from a chat proxy or runs in an agent run, but an agent that detaches from the
// process tree, or a delayed write that lands after a check, can still be
// misattributed (a later change is "external" or blamed on the wrong call). The
// record is a tripwire input, not a boundary. Mission m-9f0d252a.
const ownerEditsName = "posture_owner_edits.jsonl"

// OwnerEditRefusal returns why this process must not record an owner edit, or
// "". It is a variable so a test can stand in for a process that descends from
// a chat proxy (a test process cannot be one).
var OwnerEditRefusal = defaultOwnerEditRefusal

func defaultOwnerEditRefusal() string {
	if os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
		return "an agent run or plugin is not the owner"
	}
	procs, err := termshare.ProcTable()
	if err != nil {
		return "the process table could not be read to prove the owner is editing"
	}
	if termshare.ChatProxyAncestor(procs, os.Getppid()) {
		return "this process descends from an agent chat session"
	}
	return ""
}

type ownerEdit struct {
	TS   string `json:"ts,omitempty"`
	File string `json:"file"`
	Hash string `json:"hash"`
}

// RecordOwnerEdit records that the owner's verb just wrote path (call it with
// the file lock still held, after the write). It records only policy.toml, and
// nothing when the process descends from a chat proxy or an agent run; the
// change is then attributed to the gated call like any other.
func RecordOwnerEdit(path string) {
	path = filepath.Clean(path)
	if filepath.Base(path) != "policy.toml" || OwnerEditRefusal() != "" {
		return
	}
	appendOwnerEdit(path)
}

// appendOwnerEdit writes the record line.
func appendOwnerEdit(path string) bool {
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	b, _ := json.Marshal(ownerEdit{File: filepath.Base(path), Hash: fileHash(path, st.Size())})
	return store.AppendLine(support.Path(ownerEditsName), b, 0o600) == nil
}

func ownerEditsPath(flagPath string) string {
	if flagPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(flagPath), ownerEditsName)
}

// ownerEditsSize is the record's current size (0 when absent): the guard keeps
// it as the baseline offset, so only lines appended later count.
func ownerEditsSize(flagPath string) int64 {
	if p := ownerEditsPath(flagPath); p != "" {
		if fi, err := os.Stat(p); err == nil {
			return fi.Size()
		}
	}
	return 0
}

// ownerEditHashes reads the policy.toml hashes recorded at or after off.
func ownerEditHashes(flagPath string, off int64) map[string]bool {
	p := ownerEditsPath(flagPath)
	if p == "" {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || fi.Size() < off {
		return nil // shrunk: honor nothing
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	out := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var e ownerEdit
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.File == "policy.toml" && e.Hash != "" {
			out[e.Hash] = true
		}
	}
	return out
}

// splitOwnerEdits separates the changes that exactly match an owner edit
// recorded after the baseline (policy.toml only) from the rest.
func splitOwnerEdits(flagPath string, off int64, changes []Change) (rest, owner []Change) {
	if len(changes) == 0 {
		return changes, nil
	}
	hs := ownerEditHashes(flagPath, off)
	for _, ch := range changes {
		if ch.Name == "policy.toml" && ch.After.Hash != "" && hs[ch.After.Hash] {
			owner = append(owner, ch)
			continue
		}
		rest = append(rest, ch)
	}
	return rest, owner
}
