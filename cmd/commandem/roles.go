package main

import (
	"fmt"
	"github.com/CommandemAI/commandem/internal/agents"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// rolesEffectiveTheater resolves which theater (if any) a `roles` read
// should apply, for both the display columns below AND the JSON "theater"
// field. An EXPLICIT --theater flag always wins (and may name a theater no
// project has declared yet -- a pure preview input, never validated against
// the registry, mirroring ResolveForTheater's own "unknown theater falls
// through to global" contract rather than erroring).
//
// With no explicit flag and a project pattern, the theater is DERIVED from
// the project's own Campaigns (registry.TheaterOfProject) -- but only when
// that is unambiguous. A project can genuinely belong to more than one
// theater (its Campaigns can each declare a different one); TheaterOfProject's
// own doc comment is explicit that this must never be silently collapsed to
// one. So 0 theaters behaves exactly as before theaters existed (no layer
// applied), exactly 1 auto-applies (disclosing itself via the "theater:<name>"
// source on each resolved row), and 2+ REFUSES clearly rather than guessing --
// the same fail-closed-on-ambiguity posture
// orchestration/evidence/theater-synergies-20261029/DESIGN.md's workspace
// synergy already cites (MemberNamesReadOnly) for a different name-based
// resolution. Returns (theater, refusalMessage, exitCode); exitCode != 0
// means refuse with the message.
func rolesEffectiveTheater(cfg registry.ProjectConfig, explicit string, explicitGiven bool, pattern string) (string, string, int) {
	if explicitGiven {
		return explicit, "", 0
	}
	if pattern == "" {
		return "", "", 0
	}
	switch theaters := registry.TheaterOfProject(cfg); len(theaters) {
	case 0:
		return "", "", 0
	case 1:
		return theaters[0], "", 0
	default:
		return "", fmt.Sprintf("project %q belongs to multiple theaters (%s); pass --theater <name> to pick one for role-binding resolution",
			cfg.Name, strings.Join(theaters, ", ")), 2
	}
}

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
	theaterRaw, _ := cmd.Flags().GetString("theater")
	theaterFlag := strings.TrimSpace(theaterRaw)
	theaterChanged := cmd.Flags().Changed("theater")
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
		// Theater bindings have no task-kind-routing counterpart in the
		// design (Preferences.RolesByTheater maps role -> binding, never
		// task kind -> role) -- refuse rather than silently ignore.
		if task && theaterChanged {
			fmt.Fprintln(os.Stderr, "commandem: --theater applies to roles set, not set-task")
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
		// Theater bindings are a GLOBAL table (there is no single place
		// "theater" can live in a per-project manifest -- a project's own
		// Campaigns can span more than one), so --theater and a project
		// pattern are mutually exclusive write paths. Refusing rather than
		// picking one keeps this consistent with the guard below, which a
		// second write path must never bypass.
		if theaterChanged && pattern != "" {
			fmt.Fprintln(os.Stderr, "commandem: --theater writes a global theater binding; drop the project pattern (theater bindings are not per-project)")
			return 2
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
			var fields registry.ManifestFields
			if err := registry.UpdateManifestFields(p.WorkingDir, func(current *registry.ManifestFields) error {
				fields = *current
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
				*current = fields
				return nil
			}); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}

			cfg.Roles = fields.Roles
			cfg.RolesTasks = fields.RolesTasks
		}
	} else if set {
		if theaterChanged {
			// Global-only write: prefsSet has no "roles.theater.*" case
			// (that key shape is deliberately reserved for a project-scoped
			// future, which this verb explicitly refuses above), so the
			// mutation is written directly rather than routed through it.
			if err := support.MutatePreferences(func(p *support.Preferences) error {
				if p.RolesByTheater == nil {
					p.RolesByTheater = make(map[string]map[string]string)
				}
				if p.RolesByTheater[theaterFlag] == nil {
					p.RolesByTheater[theaterFlag] = make(map[string]string)
				}
				p.RolesByTheater[theaterFlag][string(role)] = value
				return nil
			}); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
		} else {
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
		}
		// Refresh the in-memory copy used below for role resolution/display --
		// the mutation above landed on a private, freshly-loaded copy inside
		// the lock, not on this outer `prefs`.
		if fresh, ferr := support.LoadPreferences(); ferr == nil {
			prefs = fresh
		}
	}
	effectiveTheater, theaterNote, code := rolesEffectiveTheater(cfg, theaterFlag, theaterChanged, pattern)
	if code != 0 {
		fmt.Fprintln(os.Stderr, "commandem:", theaterNote)
		return code
	}
	rows := make([]roleRow, 0, len(roles.All()))
	for _, role := range roles.All() {
		binding, source := roles.ResolveForTheater(cfg, prefs, effectiveTheater, role)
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
			ByRole                []roleSpend `json:"by_role"`
			DelegatedEdits        int         `json:"delegated_edits"`
			Demotions             int         `json:"demotions"`
			Escalations           int         `json:"escalations"`
			SuperFloor            string      `json:"super_floor"`
			EnforceEdits          string      `json:"enforce_edits"`
			ReadCapLines          int         `json:"read_cap_lines"`
			DemotionMode          string      `json:"demotion_mode"`
			DemotionCountdownSecs int         `json:"demotion_countdown_seconds"`
			// Theater is the theater layer actually applied to Roles below
			// (explicit --theater, or auto-derived from an unambiguous
			// single-theater project); empty when no theater layer applies.
			Theater string        `json:"theater,omitempty"`
			Roles   []roleRow     `json:"roles"`
			Tasks   []taskRoleRow `json:"tasks"`
		}{foldRoleSpend(receipts, now), agents.ProjectDelegatedEdits(now, cfg.Name), demotions, escalations, roles.SuperFloor(cfg, prefs), mode, cap, demotionMode, demotionSeconds, effectiveTheater, rows, tasks})
	}
	if effectiveTheater != "" {
		fmt.Printf("Theater: %s\n", effectiveTheater)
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
