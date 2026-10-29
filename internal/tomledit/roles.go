package tomledit

import (
	"bytes"
	"fmt"
	"github.com/BurntSushi/toml"
)

// DecodeRoleTables keeps public binding maps flat while accepting
// [roles.tasks] and [roles.theater.<name>].
func DecodeRoleTables(value interface{}, target interface{}) (map[string]string, map[string]map[string]string, error) {
	raw, ok := value.(map[string]interface{})
	if !ok {
		return nil, nil, fmt.Errorf("expected TOML table")
	}
	copy := make(map[string]interface{}, len(raw))
	for k, v := range raw {
		copy[k] = v
	}
	var tasks map[string]string
	var theaters map[string]map[string]string
	if table, ok := raw["roles"].(map[string]interface{}); ok {
		bindings := make(map[string]interface{})
		for k, v := range table {
			switch k {
			case "super_floor", "enforce_edits", "read_cap_lines", "demotion_mode", "demotion_countdown_seconds":
				copy["roles_"+k] = v
			case "tasks":
				entries, ok := v.(map[string]interface{})
				if !ok {
					return nil, nil, fmt.Errorf("roles.tasks must be a table")
				}
				tasks = make(map[string]string)
				for kind, value := range entries {
					role, ok := value.(string)
					if !ok {
						return nil, nil, fmt.Errorf("roles.tasks.%s must be a role string", kind)
					}
					tasks[kind] = role
				}
			case "theater":
				entries, ok := v.(map[string]interface{})
				if !ok {
					return nil, nil, fmt.Errorf("roles.theater must be a table")
				}
				theaters = make(map[string]map[string]string, len(entries))
				for name, raw := range entries {
					roleTable, ok := raw.(map[string]interface{})
					if !ok {
						return nil, nil, fmt.Errorf("roles.theater.%s must be a table", name)
					}
					bindings := make(map[string]string, len(roleTable))
					for role, value := range roleTable {
						binding, ok := value.(string)
						if !ok {
							return nil, nil, fmt.Errorf("roles.theater.%s.%s must be a role binding string", name, role)
						}
						bindings[role] = binding
					}
					theaters[name] = bindings
				}
			default:
				bindings[k] = v
			}
		}
		copy["roles"] = bindings
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(copy); err != nil {
		return nil, nil, err
	}
	_, err := toml.Decode(buf.String(), target)
	return tasks, theaters, err
}
