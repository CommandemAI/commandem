package termreq

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/terminals"
)

// Prompt states for a tab.
const (
	PromptAt      = "at_prompt"
	PromptRunning = "running"
	PromptUnknown = "unknown"
)

var tabIDPattern = regexp.MustCompile(`^[a-f0-9]{24}$`)

// IsPermission reports a denial (EACCES or EPERM) on protected terminal state.
func IsPermission(err error) bool { return errors.Is(err, fs.ErrPermission) }

// ValidTabID reports whether id can be a terminal session id. It guards every
// path built from a tab argument.
func ValidTabID(id string) bool { return tabIDPattern.MatchString(id) }

// TabState is what a request or check needs to know about one tab.
type TabState struct {
	Found bool
	// Sandboxed means the terminal state could not be read because the
	// caller is sandboxed (EACCES or EPERM), which is not the same as a tab
	// that does not exist.
	Sandboxed      bool
	Running        bool
	Origin         string // owner | agent
	Shared         bool
	Prompt         string
	BracketedPaste bool
}

// TabLookup resolves a tab of project (rooted at root). It must fail closed:
// anything it cannot establish is Found=false or Prompt=unknown.
type TabLookup func(project, root, tab string) TabState

// DefaultLookup reads the session record, the share file and the marks file.
// The share and marks formats are owned by the share and shell-integration
// slices; this reader is deliberately tolerant and read-only.
func DefaultLookup(project, root, tab string) TabState {
	if !ValidTabID(tab) {
		return TabState{}
	}
	if _, err := os.Stat(support.Path("terminal-sessions", tab+".json")); IsPermission(err) {
		return TabState{Sandboxed: true}
	}
	list, err := terminals.Default().List(project, root)
	if err != nil {
		return TabState{Sandboxed: IsPermission(err)}
	}
	var st TabState
	for _, s := range list {
		if s.ID == tab {
			st.Found = true
			st.Running = s.State == "running"
		}
	}
	if !st.Found {
		return TabState{}
	}
	st.Origin = "owner"
	if raw, err := os.ReadFile(support.Path("terminal-sessions", tab+".json")); err == nil {
		var rec struct {
			Origin         string `json:"origin"`
			BracketedPaste bool   `json:"bracketed_paste"`
		}
		if json.Unmarshal(raw, &rec) == nil {
			if rec.Origin == "agent" {
				st.Origin = "agent"
			}
			st.BracketedPaste = rec.BracketedPaste
		}
	}
	st.Shared = st.Origin == "agent"
	raw, shareErr := os.ReadFile(support.Path("terminal-share.json"))
	if IsPermission(shareErr) {
		return TabState{Sandboxed: true}
	}
	if shareErr == nil {
		var f struct {
			Tabs map[string]struct {
				Shared bool `json:"shared"`
			} `json:"tabs"`
		}
		if json.Unmarshal(raw, &f) == nil {
			if e, ok := f.Tabs[tab]; ok {
				st.Shared = e.Shared
			}
		}
	}
	st.Prompt = promptFromMarks(support.Path("terminal-sessions", tab+".marks"))
	return st
}

// promptFromMarks reads the tail of the marks file: a prompt (A) or input
// start (B) as the last row means a prompt is showing; a command start (C)
// means a command is running; anything else, or no file, is unknown.
func promptFromMarks(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return PromptUnknown
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return PromptUnknown
	} else if st.Size() > 65536 {
		if _, err := f.Seek(-65536, io.SeekEnd); err != nil {
			return PromptUnknown
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		return PromptUnknown
	}
	rows := bytes.Split(bytes.TrimRight(data, "\n"), []byte("\n"))
	if len(rows) == 0 {
		return PromptUnknown
	}
	last := string(rows[len(rows)-1])
	switch strings.SplitN(last, "\t", 2)[0] {
	case "A", "B":
		return PromptAt
	case "C":
		return PromptRunning
	}
	return PromptUnknown
}
