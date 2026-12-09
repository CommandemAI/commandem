package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Mission m-7d8da19f task 2: claude's result event carries
// permission_denials, [{tool_name, tool_use_id, tool_input}], its
// authoritative per-turn list of blocked tool calls. One system line per turn
// names them; without it a blocked call was visible only as a tool error.
const (
	permissionDenialMaxListed = 5
	permissionDenialArgRunes  = 40
)

// permissionDenialsNote renders the one-line note, or "" when nothing was
// denied. Arguments are secret-masked BEFORE the cut (so a cut cannot split a
// token), the home directory is shown as ~, and newlines are flattened.
func permissionDenialsNote(denials []struct {
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
}) string {
	if len(denials) == 0 {
		return ""
	}
	home, _ := os.UserHomeDir()
	var parts []string
	for i, d := range denials {
		if i == permissionDenialMaxListed {
			parts = append(parts, fmt.Sprintf("+%d more", len(denials)-permissionDenialMaxListed))
			break
		}
		name := strings.TrimSpace(d.ToolName)
		if name == "" {
			name = "(unknown tool)"
		}
		arg := denialPrimaryArg(d.ToolInput)
		if arg == "" {
			parts = append(parts, name)
			continue
		}
		arg = secrets.Apply(arg)
		if home != "" && home != "/" {
			arg = strings.ReplaceAll(arg, home, "~")
		}
		arg = strings.Join(strings.Fields(arg), " ")
		if r := []rune(arg); len(r) > permissionDenialArgRunes {
			arg = string(r[:permissionDenialArgRunes]) + "..."
		}
		parts = append(parts, name+"("+arg+")")
	}
	return "Blocked this turn: " + strings.Join(parts, ", ")
}

// denialPrimaryArg picks the one input field worth showing: the command, a
// path or a URL. Other tools show only their name.
func denialPrimaryArg(input json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	for _, key := range []string{"command", "file_path", "path", "notebook_path", "url", "pattern"} {
		if s, ok := m[key].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
