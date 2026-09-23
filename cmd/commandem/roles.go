package main

import (
	"fmt"
	"github.com/CommandemAI/commandem/internal/agents"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

type roleRow struct {
	Effort      string     `json:"effort,omitempty"`
	Role        roles.Role `json:"role"`
	Agent       string     `json:"agent"`
	Model       string     `json:"model"`
	Account     string     `json:"account,omitempty"`
	Source      string     `json:"source"`
	accountHome string
}

func cmdRoles(cmd *cobra.Command, args []string) int {
	if len(args) > 0 && args[0] == "record-routing" {
		if len(args) != 3 || (args[1] != "demote" && args[1] != "escalate") {
			return 2
		}
		cfg, code := resolveConfig(args[2])
		if cfg == nil {
			return code
		}
		agents.AuditRoleRouting(cfg.Name, args[1], "interactive turn routing")
		return 0
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	task := len(args) > 0 && args[0] == "set-task"
	set := len(args) > 0 && (args[0] == "set" || task)
	pattern := ""
	var role roles.Role
	value := ""
	if set {
		if len(args) < 3 || len(args) > 4 {
			fmt.Fprintln(os.Stderr, "commandem: usage: roles set <role> <agent/model> [<pattern>] | roles set-task <kind> <role> [<pattern>]")
			return 2
		}
		role, value = roles.Role(args[1]), args[2]
		if task {
			if !roles.ValidTask(args[1]) || !roles.Role(value).Valid() {
				fmt.Fprintln(os.Stderr, "commandem: invalid task kind or role")
				return 2
			}
		} else if !role.Valid() {
			fmt.Fprintf(os.Stderr, "commandem: unknown role %q (known: super, worker, research, trivial)\n", role)
			return 2
		}
		if _, err := roles.Parse(value); !task && err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if len(args) == 4 {
			pattern = args[3]
		}
	} else {
		if len(args) > 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: roles [<pattern>]")
			return 2
		}
		if len(args) == 1 {
			pattern = args[0]
		}
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	var cfg registry.ProjectConfig
	if pattern != "" {
		p, code := resolveProject(pattern)
		if p == nil {
			return code
		}
		cfg, err = registry.LoadManifest(p.WorkingDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if set {
			fields, err := registry.ReadManifestFields(p.WorkingDir)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
			if fields.Roles == nil {
				fields.Roles = make(map[string]string)
			}
			if task {
				if fields.RolesTasks == nil {
					fields.RolesTasks = make(map[string]string)
				}
				fields.RolesTasks[string(role)] = value
			} else {
				fields.Roles[string(role)] = value
			}
			if err := registry.WriteManifestFields(p.WorkingDir, fields); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
			cfg.Roles = fields.Roles
			cfg.RolesTasks = fields.RolesTasks
		}
	} else if set {
		key := "roles." + string(role)
		if task {
			key = "roles.tasks." + string(role)
		}
		if err := prefsSet(&prefs, key, value); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}
	rows := make([]roleRow, 0, len(roles.All()))
	for _, role := range roles.All() {
		binding, source := roles.Resolve(cfg, prefs, role)
		rows = append(rows, roleRow{Role: role, Agent: binding.Agent, Model: binding.Model, Effort: binding.Effort, Source: source})
	}
	tasks := []taskRoleRow{}
	for _, kind := range roles.TaskKinds() {
		r, source := roles.ResolveTaskSource(cfg, prefs, kind)
		tasks = append(tasks, taskRoleRow{kind, r, source})
	}
	mode, cap := roles.Enforcement(cfg, prefs)
	if jsonOut {
		now := time.Now()
		receipts, _ := agents.RecentReceipts(0)
		if cfg.Name != "" {
			filtered := receipts[:0]
			for _, r := range receipts {
				if r.Project == cfg.Name {
					filtered = append(filtered, r)
				}
			}
			receipts = filtered
		}
		demotions, escalations := agents.RoleRoutingCounts(now, cfg.Name)
		return emitJSON(struct {
			ByRole         []roleSpend   `json:"by_role"`
			DelegatedEdits int           `json:"delegated_edits"`
			Demotions      int           `json:"demotions"`
			Escalations    int           `json:"escalations"`
			SuperFloor     string        `json:"super_floor"`
			EnforceEdits   string        `json:"enforce_edits"`
			ReadCapLines   int           `json:"read_cap_lines"`
			Roles          []roleRow     `json:"roles"`
			Tasks          []taskRoleRow `json:"tasks"`
		}{foldRoleSpend(receipts, now), agents.ProjectDelegatedEdits(now, cfg.Name), demotions, escalations, roles.SuperFloor(cfg, prefs), mode, cap, rows, tasks})
	}
	fmt.Printf("%-10s %-30s %s\n", "ROLE", "AGENT/MODEL", "SOURCE")
	for _, row := range rows {
		binding := row.Agent
		if row.Model != "" {
			binding += "/" + row.Model
		}
		if row.Effort != "" {
			binding += "@" + row.Effort
		}
		fmt.Printf("%-10s %-30s %s\n", row.Role, binding, row.Source)
	}
	for _, row := range tasks {
		fmt.Printf("%-10s %-30s %s\n", row.Kind, row.Role, row.Source)
	}
	return 0
}

type taskRoleRow struct {
	Kind   string     `json:"kind"`
	Role   roles.Role `json:"role"`
	Source string     `json:"source"`
}
