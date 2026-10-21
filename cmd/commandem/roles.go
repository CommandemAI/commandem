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
	Effort  string     `json:"effort,omitempty"`
	Role    roles.Role `json:"role"`
	Agent   string     `json:"agent"`
	Model   string     `json:"model"`
	Account string     `json:"account,omitempty"`
	// AccountSource names HOW the Profile above was selected:
	// flag|role|stored|env|default. It exists because an env-selected
	// identity (a parent CODEX_HOME / CLAUDE_CONFIG_DIR / GEMINI_CLI_HOME
	// pointing at a managed Profile home) used to be recorded as the
	// inherited "default", which mis-attributes both spend and the
	// data-use posture that Profile carries.
	AccountSource   string `json:"account_source,omitempty"`
	FallbackAccount string `json:"fallback_account,omitempty"`
	Source          string `json:"source"`
	accountHome     string
	fallbackHome    string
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
	account, _ := cmd.Flags().GetString("account")
	fallbackAccount, _ := cmd.Flags().GetString("fallback-account")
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
		if task && (cmd.Flags().Changed("account") || cmd.Flags().Changed("fallback-account")) {
			fmt.Fprintln(os.Stderr, "commandem: --account and --fallback-account apply to roles set, not set-task")
			return 2
		}
		if !task {
			binding, parseErr := roles.Parse(value)
			if parseErr != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", parseErr)
				return 2
			}
			if cmd.Flags().Changed("account") {
				binding.Account = account
			}
			if cmd.Flags().Changed("fallback-account") {
				binding.FallbackAccount = fallbackAccount
			}
			if err := validateRoleAccounts(binding); err != nil {
				fmt.Fprintln(os.Stderr, "commandem:", err)
				return 2
			}
			value = binding.String()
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
			primary, _ := cmd.Flags().GetBool("primary")
			if code := guardWriteTarget(p.WorkingDir, p.Name, primary); code != 0 {
				return code
			}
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
		// Routed through MutatePreferences (load fresh, mutate, save, all
		// under one lock) rather than this command's own earlier `prefs`
		// snapshot -- see MutatePreferences's doc comment: a stale outer
		// snapshot would otherwise re-clobber a concurrent writer's
		// unrelated change the instant this command saves.
		if err := support.MutatePreferences(func(p *support.Preferences) error {
			return prefsSet(p, key, value)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		// Refresh the in-memory copy used below for role resolution/display --
		// the mutation above landed on a private, freshly-loaded copy inside
		// the lock, not on this outer `prefs`.
		if fresh, ferr := support.LoadPreferences(); ferr == nil {
			prefs = fresh
		}
	}
	rows := make([]roleRow, 0, len(roles.All()))
	for _, role := range roles.All() {
		binding, source := roles.Resolve(cfg, prefs, role)
		rows = append(rows, roleRow{Role: role, Agent: binding.Agent, Model: binding.Model, Effort: binding.Effort,
			Account: binding.Account, FallbackAccount: binding.FallbackAccount, Source: source})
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
		demotionMode, demotionSeconds := roles.DemotionPolicy(prefs)
		return emitJSON(struct {
			ByRole                []roleSpend   `json:"by_role"`
			DelegatedEdits        int           `json:"delegated_edits"`
			Demotions             int           `json:"demotions"`
			Escalations           int           `json:"escalations"`
			SuperFloor            string        `json:"super_floor"`
			EnforceEdits          string        `json:"enforce_edits"`
			ReadCapLines          int           `json:"read_cap_lines"`
			DemotionMode          string        `json:"demotion_mode"`
			DemotionCountdownSecs int           `json:"demotion_countdown_seconds"`
			Roles                 []roleRow     `json:"roles"`
			Tasks                 []taskRoleRow `json:"tasks"`
		}{foldRoleSpend(receipts, now), agents.ProjectDelegatedEdits(now, cfg.Name), demotions, escalations, roles.SuperFloor(cfg, prefs), mode, cap, demotionMode, demotionSeconds, rows, tasks})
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
		if row.Account != "" {
			binding += " profile=" + row.Account
		}
		if row.FallbackAccount != "" {
			binding += " fallback=" + row.FallbackAccount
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
