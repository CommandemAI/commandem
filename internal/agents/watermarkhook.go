package agents

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// watermarkHookArgs adds a post-write observer AFTER the permission argv has
// been built. An observer is never evidence that a live approval gate exists.
// RawMessage preserves foreign values, including integers beyond float64 range.
func watermarkHookArgs(args []string, command string) ([]string, error) {
	if command == "" {
		return args, nil
	}
	if len(command) > 8192 || strings.ContainsAny(command, "\r\n\x00") {
		return nil, fmt.Errorf("watermark hook command is invalid")
	}
	out := append([]string(nil), args...)
	at := -1
	for i, arg := range args {
		if strings.HasPrefix(arg, "--settings=") {
			return nil, fmt.Errorf("watermark hook cannot compose inline settings flags")
		}
		if arg != "--settings" {
			continue
		}
		if at >= 0 || i+1 >= len(args) {
			return nil, fmt.Errorf("watermark hook requires one unambiguous settings value")
		}
		at = i + 1
	}
	raw := `{}`
	if at >= 0 {
		raw = args[at]
	}
	if len(raw) > 128*1024 {
		return nil, fmt.Errorf("watermark hook settings exceed the composition limit")
	}
	if err := watermarkUniqueJSON(raw); err != nil {
		return nil, err
	}
	cfg, err := watermarkObject([]byte(raw))
	if err != nil {
		return nil, err
	}
	hooks := map[string]json.RawMessage{}
	if previous, ok := cfg["hooks"]; ok {
		hooks, err = watermarkObject(previous)
		if err != nil {
			return nil, err
		}
	}
	entries := []json.RawMessage{}
	if previous, ok := hooks["PostToolUse"]; ok {
		if len(previous) == 0 || previous[0] != '[' {
			return nil, fmt.Errorf("watermark hook requires PostToolUse to be an array")
		}
		if err := json.Unmarshal(previous, &entries); err != nil {
			return nil, err
		}
	}
	entry, err := json.Marshal(map[string]any{"matcher": "Write|Edit|MultiEdit|NotebookEdit", "hooks": []any{map[string]any{"type": "command", "command": command, "timeout": 30}}})
	if err != nil {
		return nil, err
	}
	entries = append(entries, entry)
	hooks["PostToolUse"], err = json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	cfg["hooks"], err = json.Marshal(hooks)
	if err != nil {
		return nil, err
	}
	joined, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	if at < 0 {
		return append(out, "--settings", string(joined)), nil
	}
	out[at] = string(joined)
	return out, nil
}

func watermarkObject(raw []byte) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("watermark hook requires settings and hooks to be JSON objects")
	}
	return obj, nil
}

// A repeated JSON key is ambiguous even if encoding/json would choose its last
// value. Refuse instead of deleting a foreign hook through normalization.
func watermarkUniqueJSON(raw string) error {
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 32 {
			return fmt.Errorf("watermark settings nesting exceeds limit")
		}
		token, err := d.Token()
		if err != nil {
			return fmt.Errorf("watermark settings are not valid JSON")
		}
		delim, isDelim := token.(json.Delim)
		if !isDelim {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return fmt.Errorf("watermark settings are not valid JSON")
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return fmt.Errorf("watermark settings contain an ambiguous object key")
				}
				seen[name] = true
				if err := walk(depth + 1); err != nil {
					return err
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim('}') {
				return fmt.Errorf("watermark settings are not valid JSON")
			}
		case '[':
			for d.More() {
				if err := walk(depth + 1); err != nil {
					return err
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim(']') {
				return fmt.Errorf("watermark settings are not valid JSON")
			}
		default:
			return fmt.Errorf("watermark settings are not valid JSON")
		}
		return nil
	}
	if err := walk(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("watermark settings contain trailing JSON")
	}
	return nil
}
