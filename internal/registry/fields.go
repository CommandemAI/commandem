package registry

// Comment-preserving edits to a project's in-repo commandem.toml, so a
// structured "project conventions" editor (the Commandem app form, and the
// `commandem manifest` verb) can change the common fields WITHOUT reformatting
// the file or dropping the user's comments and unmodeled keys. Same doctrine
// as WriteMissions: a targeted line rewrite, not a marshal-and-overwrite.
//
// Top-level scalar fields, tags, and the [roles] bindings are handled here.
// name/working_dir are intentionally NOT rewritten -- changing a
// project's name is a rename that needs a registry re-sync, out of scope for
// an in-place field edit. The [[check]] array and [attention] table are left
// to the raw-TOML escape hatch for now.

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tomledit"
)

// ManifestFields is the JSON-friendly view of the editable convention fields.
// It round-trips through `commandem manifest <pattern> --json` (read) and
// `--write` (apply a patch from stdin), and backs the app's structured editor.
type ManifestFields struct {
	RolesSuperFloor   string            `json:"roles_super_floor,omitempty"`
	RolesEnforceEdits string            `json:"roles_enforce_edits,omitempty"`
	RolesReadCapLines *int              `json:"roles_read_cap_lines,omitempty"`
	RolesTasks        map[string]string `json:"roles_tasks,omitempty" toml:"roles_tasks,omitempty"`
	Roles             map[string]string `json:"roles,omitempty"` // nil leaves existing bindings untouched

	Name                 string `json:"name"`        // read-only (rename is separate)
	WorkingDir           string `json:"working_dir"` // read-only
	IconEmoji            string `json:"icon_emoji"`
	CheckCommand         string `json:"check_command"`
	CheckIntervalMinutes int    `json:"check_interval_minutes"`
	ProcessPattern       string `json:"process_pattern"`
	LogGlob              string `json:"log_glob"`
	CompletionMarker     string `json:"completion_marker"`
	RunCommand           string `json:"run_command"`
	DeployCommand        string `json:"deploy_command"`
	LinksCheckCommand    string `json:"links_check_command"`
	HealthURL            string `json:"health_url"`
	Agent                string `json:"agent"`
	// SquadronTemplate is the project's default squadron template name
	// (additive; the launch sheet opens prefilled with it).
	SquadronTemplate string                    `json:"squadron_template,omitempty"`
	Tags             []string                  `json:"tags"`
	PinnedLinks      []string                  `json:"pinned_links"`
	MemLimitMB       int                       `json:"mem_limit_mb"`
	BudgetTokensWeek int64                     `json:"budget_tokens_week"`
	Privacy          privacydata.ProjectPolicy `json:"privacy"`
	Memory           MemoryConfig              `json:"memory"`
	Limits           support.LimitsConfig      `json:"limits"`
}

// ReadManifestFields decodes the editable fields from a project's in-repo
// commandem.toml (raw values as written -- working_dir is NOT resolved here, so
// the form shows what's actually on disk).
func ReadManifestFields(repoPath string) (ManifestFields, error) {
	mp := ManifestPath(repoPath)
	var tp tomlProject
	if _, err := toml.DecodeFile(mp, &tp); err != nil {
		return ManifestFields{}, fmt.Errorf("read %s: %w", mp, err)
	}
	return ManifestFields{
		Roles:                tp.Roles,
		RolesSuperFloor:      tp.RolesSuperFloor,
		RolesEnforceEdits:    tp.RolesEnforceEdits,
		RolesReadCapLines:    tp.RolesReadCapLines,
		RolesTasks:           tp.RolesTasks,
		Name:                 tp.Name,
		WorkingDir:           tp.WorkingDir,
		IconEmoji:            tp.IconEmoji,
		CheckCommand:         tp.CheckCommand,
		CheckIntervalMinutes: tp.CheckIntervalMinutes,
		ProcessPattern:       tp.ProcessPattern,
		LogGlob:              tp.LogGlob,
		CompletionMarker:     tp.CompletionMarker,
		RunCommand:           tp.RunCommand,
		DeployCommand:        tp.DeployCommand,
		LinksCheckCommand:    tp.LinksCheckCommand,
		HealthURL:            tp.HealthURL,
		Agent:                tp.Agent,
		SquadronTemplate:     tp.SquadronTemplate,
		Tags:                 tp.Tags,
		PinnedLinks:          tp.PinnedLinks,
		MemLimitMB:           tp.MemLimitMB,
		BudgetTokensWeek:     tp.BudgetTokensWeek,
		Privacy:              tp.Privacy,
		Memory:               tp.Memory,
		Limits:               tp.Limits,
	}, nil
}

// WriteManifestFields applies the desired field values to the in-repo
// commandem.toml, touching ONLY the keys that actually changed (diffed against
// the current on-disk values), so comments, blank lines, unmodeled keys, and
// the managed roadmap block are preserved. A field cleared to its zero value
// removes its active line (reverting to any commented template guidance).
// The result is decoded before writing; if it would be invalid TOML or would
// declare both a check_command and a process_pattern (two modes), the write
// is refused and the file is left untouched.
func WriteManifestFields(repoPath string, f ManifestFields) error {
	release, err := LockRoadmap(repoPath)
	if err != nil {
		return err
	}
	defer release()
	return writeManifestFields(repoPath, f)
}

// UpdateManifestFields serializes the complete read/edit/write transaction
// with roadmap, policy and other manifest writers. edit sees fresh fields;
// callers must not bring a previously captured replacement snapshot here.
func UpdateManifestFields(repoPath string, edit func(*ManifestFields) error) error {
	release, err := LockRoadmap(repoPath)
	if err != nil {
		return err
	}
	defer release()
	fields, err := ReadManifestFields(repoPath)
	if err != nil {
		return err
	}
	if err := edit(&fields); err != nil {
		return err
	}
	return writeManifestFields(repoPath, fields)
}

func writeManifestFields(repoPath string, f ManifestFields) error {
	mp := ManifestPath(repoPath)
	raw, err := os.ReadFile(mp)
	if err != nil {
		return fmt.Errorf("read %s: %w", mp, err)
	}
	if err := checkManifestWritable(mp, raw); err != nil {
		return err
	}
	cur, err := ReadManifestFields(repoPath)
	if err != nil {
		return err
	}

	lines := strings.Split(string(raw), "\n")
	str := func(key, want, have string) {
		if want == have {
			return
		}
		if strings.TrimSpace(want) == "" {
			lines = removeTopLevelKey(lines, key)
			return
		}
		lines = setTopLevelKey(lines, key, encTOMLString(want))
	}
	intf := func(key string, want, have int) {
		if want == have {
			return
		}
		if want == 0 {
			lines = removeTopLevelKey(lines, key)
			return
		}
		lines = setTopLevelKey(lines, key, strconv.Itoa(want))
	}
	int64f := func(key string, want, have int64) {
		if want == have {
			return
		}
		if want == 0 {
			lines = removeTopLevelKey(lines, key)
			return
		}
		lines = setTopLevelKey(lines, key, strconv.FormatInt(want, 10))
	}

	str("icon_emoji", f.IconEmoji, cur.IconEmoji)
	str("check_command", f.CheckCommand, cur.CheckCommand)
	intf("check_interval_minutes", f.CheckIntervalMinutes, cur.CheckIntervalMinutes)
	str("process_pattern", f.ProcessPattern, cur.ProcessPattern)
	str("log_glob", f.LogGlob, cur.LogGlob)
	str("completion_marker", f.CompletionMarker, cur.CompletionMarker)
	str("run_command", f.RunCommand, cur.RunCommand)
	str("deploy_command", f.DeployCommand, cur.DeployCommand)
	str("links_check_command", f.LinksCheckCommand, cur.LinksCheckCommand)
	str("health_url", f.HealthURL, cur.HealthURL)
	str("agent", f.Agent, cur.Agent)
	str("squadron_template", f.SquadronTemplate, cur.SquadronTemplate)
	intf("mem_limit_mb", f.MemLimitMB, cur.MemLimitMB)
	int64f("budget_tokens_week", f.BudgetTokensWeek, cur.BudgetTokensWeek)
	if !equalStrings(f.Tags, cur.Tags) {
		if len(f.Tags) == 0 {
			lines = removeTopLevelKey(lines, "tags")
		} else {
			lines = setTopLevelKey(lines, "tags", encTOMLStringArray(f.Tags))
		}
	}
	if !equalStrings(f.PinnedLinks, cur.PinnedLinks) {
		if len(f.PinnedLinks) == 0 {
			lines = removeTopLevelKey(lines, "pinned_links")
		} else {
			lines = setTopLevelKey(lines, "pinned_links", encTOMLStringArray(f.PinnedLinks))
		}
	}

	if f.RolesSuperFloor != "" {
		lines = tomledit.SetKeyInSection(lines, "roles", "super_floor", encTOMLString(f.RolesSuperFloor), missionBlockStartPrefix)
	}
	if f.RolesEnforceEdits != "" {
		lines = tomledit.SetKeyInSection(lines, "roles", "enforce_edits", encTOMLString(f.RolesEnforceEdits), missionBlockStartPrefix)
	}
	if f.RolesReadCapLines != nil {
		lines = tomledit.SetKeyInSection(lines, "roles", "read_cap_lines", fmt.Sprint(*f.RolesReadCapLines), missionBlockStartPrefix)
	}
	if f.RolesTasks != nil {
		lines = tomledit.SetStringMapInSection(lines, "roles.tasks", f.RolesTasks, cur.RolesTasks, missionBlockStartPrefix)
	}
	if f.Roles != nil {
		lines = tomledit.SetStringMapInSection(lines, "roles", f.Roles, cur.Roles, missionBlockStartPrefix)
	}
	privacyString := func(key, want, have string) {
		if want == have {
			return
		}
		if strings.TrimSpace(want) == "" {
			lines = tomledit.RemoveKeyInSection(lines, "privacy", key, missionBlockStartPrefix)
			return
		}
		lines = tomledit.SetKeyInSection(lines, "privacy", key, encTOMLString(want), missionBlockStartPrefix)
	}
	privacyStrings := func(key string, want, have []string) {
		if equalStrings(want, have) {
			return
		}
		if len(want) == 0 {
			lines = tomledit.RemoveKeyInSection(lines, "privacy", key, missionBlockStartPrefix)
			return
		}
		lines = tomledit.SetKeyInSection(lines, "privacy", key, encTOMLStringArray(want), missionBlockStartPrefix)
	}
	privacyString("classification", string(f.Privacy.Classification), string(cur.Privacy.Classification))
	privacyString("minimum_posture", string(f.Privacy.MinimumPosture), string(cur.Privacy.MinimumPosture))
	privacyStrings("restricted_paths", f.Privacy.RestrictedPaths, cur.Privacy.RestrictedPaths)
	privacyStrings("categories", f.Privacy.Categories, cur.Privacy.Categories)
	privacyStrings("sensitive_patterns", f.Privacy.SensitivePatterns, cur.Privacy.SensitivePatterns)
	if !equalBoolPtr(f.Memory.Share, cur.Memory.Share) {
		if f.Memory.Share == nil {
			lines = tomledit.RemoveKeyInSection(lines, "memory", "share", missionBlockStartPrefix)
		} else {
			lines = tomledit.SetKeyInSection(lines, "memory", "share", strconv.FormatBool(*f.Memory.Share), missionBlockStartPrefix)
		}
	}
	limitString := func(key, want, have string) {
		if want == have {
			return
		}
		if strings.TrimSpace(want) == "" {
			lines = tomledit.RemoveKeyInSection(lines, "limits", key, missionBlockStartPrefix)
		} else {
			lines = tomledit.SetKeyInSection(lines, "limits", key, encTOMLString(want), missionBlockStartPrefix)
		}
	}
	limitString("on_exhausted", f.Limits.OnExhausted, cur.Limits.OnExhausted)
	limitString("wait_max", f.Limits.WaitMax, cur.Limits.WaitMax)
	limitString("then", f.Limits.Then, cur.Limits.Then)
	if !equalStrings(f.Limits.Failover, cur.Limits.Failover) {
		if len(f.Limits.Failover) == 0 {
			lines = tomledit.RemoveKeyInSection(lines, "limits", "failover", missionBlockStartPrefix)
		} else {
			lines = tomledit.SetKeyInSection(lines, "limits", "failover", encTOMLStringArray(f.Limits.Failover), missionBlockStartPrefix)
		}
	}
	if !equalBoolPtr(f.Limits.Notify, cur.Limits.Notify) {
		if f.Limits.Notify == nil {
			lines = tomledit.RemoveKeyInSection(lines, "limits", "notify", missionBlockStartPrefix)
		} else {
			lines = tomledit.SetKeyInSection(lines, "limits", "notify", strconv.FormatBool(*f.Limits.Notify), missionBlockStartPrefix)
		}
	}
	lines = tomledit.SetStringMapInSection(lines, "limits.windows", f.Limits.Windows, cur.Limits.Windows, missionBlockStartPrefix)
	limitSectionString := func(section, key, want, have string) {
		if want == have {
			return
		}
		if strings.TrimSpace(want) == "" {
			lines = tomledit.RemoveKeyInSection(lines, section, key, missionBlockStartPrefix)
		} else {
			lines = tomledit.SetKeyInSection(lines, section, key, encTOMLString(want), missionBlockStartPrefix)
		}
	}
	limitSectionString("limits.near", "action", f.Limits.Near.Action, cur.Limits.Near.Action)
	limitSectionString("limits.near", "max_signal_age", f.Limits.Near.MaxSignalAge, cur.Limits.Near.MaxSignalAge)
	if f.Limits.Near.DestinationMaxUsedPct != cur.Limits.Near.DestinationMaxUsedPct {
		if f.Limits.Near.DestinationMaxUsedPct == 0 {
			lines = tomledit.RemoveKeyInSection(lines, "limits.near", "destination_max_used_pct", missionBlockStartPrefix)
		} else {
			lines = tomledit.SetKeyInSection(lines, "limits.near", "destination_max_used_pct", strconv.Itoa(f.Limits.Near.DestinationMaxUsedPct), missionBlockStartPrefix)
		}
	}
	lines = tomledit.SetIntMapInSection(lines, "limits.near.thresholds", f.Limits.Near.Thresholds, cur.Limits.Near.Thresholds, missionBlockStartPrefix)
	limitSectionString("limits.handback", "mode", f.Limits.Handback.Mode, cur.Limits.Handback.Mode)
	limitSectionString("limits.handback", "max_signal_age", f.Limits.Handback.MaxSignalAge, cur.Limits.Handback.MaxSignalAge)

	out := strings.Join(lines, "\n")

	// Guardrails: the result must decode, and must not declare two modes.
	var check tomlProject
	if _, derr := toml.Decode(out, &check); derr != nil {
		return fmt.Errorf("refusing to write: result would be invalid TOML: %w", derr)
	}
	if strings.TrimSpace(check.CheckCommand) != "" && strings.TrimSpace(check.ProcessPattern) != "" {
		return fmt.Errorf("refusing to write: a project is periodic (check_command) OR long-running (process_pattern), not both")
	}
	if check.BudgetTokensWeek < 0 {
		return fmt.Errorf("refusing to write: budget_tokens_week must be zero or positive")
	}
	if err := privacydata.ValidateProjectPolicy(check.Privacy); err != nil {
		return fmt.Errorf("refusing to write: %w", err)
	}
	return store.WriteAtomic(mp, []byte(out), 0o644)
}

// topLevelBound returns the index of the first line that ends the top-level
// key region -- a table/array header ("[...") or the managed roadmap block.
// Top-level keys must live before any of those, so edits and inserts stay
// within [0, bound).
func topLevelBound(lines []string) int {
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "[") {
			return i
		}
		if strings.HasPrefix(t, missionBlockStartPrefix) {
			return i
		}
	}
	return len(lines)
}

// isKeyLine reports whether a line assigns key (whether active or commented).
func isKeyLine(line, key string) bool {
	t := strings.TrimSpace(line)
	t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
	if !strings.HasPrefix(t, key) {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(t[len(key):]), "=")
}

func isActiveKeyLine(line, key string) bool {
	if strings.HasPrefix(strings.TrimSpace(line), "#") {
		return false
	}
	return isKeyLine(line, key)
}

// setTopLevelKey sets key = encoded within the top-level region: it replaces
// the first existing (active or commented) assignment, else inserts a new
// line at the end of the region.
func setTopLevelKey(lines []string, key, encoded string) []string {
	bound := topLevelBound(lines)
	for i := 0; i < bound; i++ {
		if isKeyLine(lines[i], key) {
			lines[i] = key + " = " + encoded
			return lines
		}
	}
	newLine := key + " = " + encoded
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:bound]...)
	out = append(out, newLine)
	out = append(out, lines[bound:]...)
	return out
}

// removeTopLevelKey deletes the first ACTIVE assignment of key in the
// top-level region (commented template lines are left as guidance).
func removeTopLevelKey(lines []string, key string) []string {
	bound := topLevelBound(lines)
	for i := 0; i < bound; i++ {
		if isActiveKeyLine(lines[i], key) {
			return append(lines[:i:i], lines[i+1:]...)
		}
	}
	return lines
}

// encTOMLString renders a TOML basic string.
func encTOMLString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", `\r`)
	return `"` + r.Replace(s) + `"`
}

func encTOMLStringArray(xs []string) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = encTOMLString(x)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalBoolPtr(a, b *bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (p *tomlProject) UnmarshalTOML(value interface{}) error {
	type plain tomlProject
	// A project manifest has no theater-roles table of its own (theater
	// bindings are a GLOBAL-only layer, internal/support.Preferences.
	// RolesByTheater -- see roles.ResolveForTheater's doc comment); an
	// errant [roles.theater.*] in a commandem.toml is parsed out here same
	// as [roles.tasks] and simply discarded rather than erroring or
	// leaking into the flat Roles map.
	tasks, _, err := tomledit.DecodeRoleTables(value, (*plain)(p))
	if tasks != nil {
		p.RolesTasks = tasks
	}
	return err
}
