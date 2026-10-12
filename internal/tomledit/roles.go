package tomledit

import (
	"bytes"
	"fmt"
	"github.com/BurntSushi/toml"
)

// DecodeRoleTables keeps public binding maps flat while accepting [roles.tasks].
func DecodeRoleTables(value interface{}, target interface{}) (map[string]string, error) {
	raw, ok := value.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("expected TOML table")
	}
	copy := make(map[string]interface{}, len(raw))
	for k, v := range raw {
		copy[k] = v
	}
	var tasks map[string]string
	if table, ok := raw["roles"].(map[string]interface{}); ok {
		bindings := make(map[string]interface{})
		for k, v := range table {
			if k == "super_floor" || k == "enforce_edits" || k == "read_cap_lines" ||
				k == "demotion_mode" || k == "demotion_countdown_seconds" {
				copy["roles_"+k] = v
			} else if k == "tasks" {
				entries, ok := v.(map[string]interface{})
				if !ok {
					return nil, fmt.Errorf("roles.tasks must be a table")
				}
				tasks = make(map[string]string)
				for kind, value := range entries {
					role, ok := value.(string)
					if !ok {
						return nil, fmt.Errorf("roles.tasks.%s must be a role string", kind)
					}
					tasks[kind] = role
				}
			} else {
				bindings[k] = v
			}
		}
		copy["roles"] = bindings
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(copy); err != nil {
		return nil, err
	}
	_, err := toml.Decode(buf.String(), target)
	return tasks, err
}
