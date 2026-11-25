package termshare

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// ShareEntry is one tab's sharing record. An absent entry means the tab keeps
// its origin default: owner tabs are not shared, agent tabs are.
type ShareEntry struct {
	Shared      bool   `json:"shared"`
	ChangedAt   string `json:"changed_at"`
	ChangedBy   string `json:"changed_by"` // "macos_app" or "cli"
	TakenOverAt string `json:"taken_over_at,omitempty"`
}

// ShareFile is terminal-share.json. State files evolve additively; a writer
// refuses to rewrite a file stamped with a newer schema than this binary knows.
type ShareFile struct {
	SchemaVersion int                   `json:"schema_version"`
	Tabs          map[string]ShareEntry `json:"tabs"`
}

// ErrNewerShareSchema is returned by a writer that meets a newer file.
var ErrNewerShareSchema = errors.New("terminal-share.json was written by a newer commandem; update before changing sharing")

// SharePath is terminal-share.json under the support directory.
func SharePath() string { return support.Path("terminal-share.json") }

// LoadShare reads the share file. A missing file is empty. A corrupt file is
// quarantined to terminal-share.json.corrupt and read as empty, which fails
// closed: nothing owner-side stays shared.
func LoadShare() (ShareFile, error) {
	empty := ShareFile{SchemaVersion: SchemaVersion, Tabs: map[string]ShareEntry{}}
	path := SharePath()
	if path == "" {
		return empty, errors.New("terminal share: no support directory")
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	var f ShareFile
	if err := json.Unmarshal(b, &f); err != nil {
		_, _ = store.QuarantineCorrupt(path)
		return empty, nil
	}
	if f.Tabs == nil {
		f.Tabs = map[string]ShareEntry{}
	}
	return f, nil
}

func (f ShareFile) newer() bool { return f.SchemaVersion > SchemaVersion }

// EffectiveShared reports whether agents may read the tab. origin is the tab's
// recorded origin ((owner request) or (owner request)). A tab the owner took over is an owner
// tab from then on, whatever its record says.
func EffectiveShared(f ShareFile, tab, origin string) bool {
	if e, ok := f.Tabs[tab]; ok {
		return e.Shared
	}
	return origin == "agent"
}

// EffectiveOrigin is the origin that governs access: a taken-over agent tab is
// an owner tab.
func EffectiveOrigin(f ShareFile, tab, origin string) string {
	if e, ok := f.Tabs[tab]; ok && e.TakenOverAt != "" {
		return "owner"
	}
	if origin == "agent" {
		return "agent"
	}
	return "owner"
}

func updateShare(tab string, fn func(*ShareEntry)) error {
	path := SharePath()
	if path == "" {
		return errors.New("terminal share: no support directory")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	release, err := store.Lock(path)
	if err != nil {
		return err
	}
	defer release()
	f, err := LoadShare()
	if err != nil {
		return err
	}
	if f.newer() {
		return ErrNewerShareSchema
	}
	e := f.Tabs[tab]
	fn(&e)
	e.ChangedAt = time.Now().UTC().Format(time.RFC3339)
	f.Tabs[tab] = e
	f.SchemaVersion = SchemaVersion
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, b, 0o600)
}

// SetShared turns sharing on or off for a tab. by is "cli" or "macos_app".
func SetShared(tab string, on bool, by string) error {
	if by != "cli" && by != "macos_app" {
		return fmt.Errorf("terminal share: unknown changer %q", by)
	}
	return updateShare(tab, func(e *ShareEntry) {
		e.Shared = on
		e.ChangedBy = by
	})
}

// TakeOver is the owner claiming an agent tab: sharing turns off and the tab
// counts as the owner's from then on.
func TakeOver(tab string) error {
	return updateShare(tab, func(e *ShareEntry) {
		e.Shared = false
		e.ChangedBy = "macos_app"
		e.TakenOverAt = time.Now().UTC().Format(time.RFC3339)
	})
}

// Proc is one row of the process table.
type Proc struct {
	PID, PPID int
	Command   string
}

// ProcTable snapshots the process table. Tests replace it.
var ProcTable = func() ([]Proc, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,command=").Output()
	if err != nil {
		return nil, err
	}
	var procs []Proc
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil {
			continue
		}
		procs = append(procs, Proc{PID: pid, PPID: ppid, Command: strings.Join(f[2:], " ")})
	}
	if len(procs) == 0 {
		return nil, errors.New("empty process table")
	}
	return procs, nil
}

// isChatProxy reports whether a command line is a `commandem chat` proxy.
func isChatProxy(command string) bool {
	f := strings.Fields(command)
	return len(f) > 1 && filepath.Base(f[0]) == "commandem" && f[1] == "chat"
}

// ChatProxyAncestor walks the parent chain from start and reports whether a
// `commandem chat` proxy is an ancestor, that is, whether the caller descends
// from an agent session. Best-effort: a process that detaches from the tree
// escapes it.
func ChatProxyAncestor(procs []Proc, start int) bool {
	byPID := make(map[int]Proc, len(procs))
	for _, p := range procs {
		byPID[p.PID] = p
	}
	pid := start
	for hops := 0; hops < 64 && pid > 1; hops++ {
		p, ok := byPID[pid]
		if !ok {
			return false
		}
		if isChatProxy(p.Command) {
			return true
		}
		pid = p.PPID
	}
	return false
}

// ShareRefusal returns why this process must not change sharing, or "". Only
// the owner turns sharing on: an unattended run, a plugin, or a descendant of
// a chat proxy is refused. An unreadable process table fails closed.
func ShareRefusal(getenv func(string) string, ppid int) string {
	if getenv("COMMANDEM_AGENT_RUN") == "1" || getenv("COMMANDEM_PLUGIN") == "1" {
		return "sharing a terminal is an owner action; an agent run or plugin cannot change it"
	}
	procs, err := ProcTable()
	if err != nil {
		return "the process table could not be read to prove the owner is asking"
	}
	if ChatProxyAncestor(procs, ppid) {
		return "this process descends from an agent chat session; share a terminal from the app or your own shell"
	}
	return ""
}
