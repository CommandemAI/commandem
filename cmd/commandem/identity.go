package main

// `commandem identity [<pattern>]`: the owner's Commit identity setting.
//
// Audit-shaped: with no --apply it shows the setting and the per-repository
// plan and writes nothing (neither the setting nor any git config). --apply
// saves the setting, writes repo-local user.name / user.email in every
// registered project and workbench, and installs or removes the managed
// pre-commit hook. Global git config is written only with --global.
// --scan counts commits whose author email differs from the chosen identity.
//
// Logic lives in internal/commitidentity; this file only parses flags and
// renders. See docs/verb-index.md.

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/commitidentity"
	"github.com/CommandemAI/commandem/internal/registry"
)

type identityDetected struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

type identityDirective struct {
	Owned     bool   `json:"owned"`
	HideEmail bool   `json:"hide_email"`
	Pseudonym string `json:"pseudonym"`
}

type identityResult struct {
	SchemaVersion int                   `json:"schema_version"`
	Path          string                `json:"path"`
	Settings      commitidentity.Config `json:"settings"`
	// FleetEmail is the address the fleet default resolves to.
	FleetEmail string `json:"fleet_email"`
	// NoreplyEmail is the GitHub noreply address for the stored (or just
	// detected) account, whatever the mode, so a client can show it
	// before the owner picks github-noreply.
	NoreplyEmail string                    `json:"noreply_email"`
	Detected     *identityDetected         `json:"detected,omitempty"`
	DetectError  string                    `json:"detect_error,omitempty"`
	Project      string                    `json:"project,omitempty"`
	Effective    *commitidentity.Effective `json:"effective,omitempty"`
	Directive    identityDirective         `json:"directive"`
	// Changed is true when the flags alter the stored setting. Saved is
	// true once that change is on disk (only with --apply).
	Changed bool                      `json:"changed"`
	Saved   bool                      `json:"saved"`
	DryRun  bool                      `json:"dry_run"`
	Plan    []commitidentity.Row      `json:"plan,omitempty"`
	Global  *commitidentity.GlobalRow `json:"global,omitempty"`
	Scan    []commitidentity.ScanRow  `json:"scan,omitempty"`
}

func identityFail(code int, format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
	return code
}

func cmdIdentity(cmd *cobra.Command, args []string) int {
	fs := cmd.Flags()
	mode, _ := fs.GetString("mode")
	email, _ := fs.GetString("email")
	name, _ := fs.GetString("name")
	login, _ := fs.GetString("login")
	id, _ := fs.GetInt64("id")
	enforce, _ := fs.GetString("enforce")
	clear, _ := fs.GetBool("clear")
	detect, _ := fs.GetBool("detect")
	apply, _ := fs.GetBool("apply")
	settingsOnly, _ := fs.GetBool("settings-only")
	noPlan, _ := fs.GetBool("no-plan")
	global, _ := fs.GetBool("global")
	scan, _ := fs.GetBool("scan")
	showEmails, _ := fs.GetBool("show-emails")
	jsonOut, _ := fs.GetBool("json")

	// --check is the managed hook's test for a repository whose own
	// pre-commit hook chains it. Read-only, silent on success, and allowed
	// in agent runs: agents commit too.
	if check, _ := fs.GetBool("check"); check {
		if len(args) != 0 || fs.NFlag() != 1 {
			return identityFail(2, "--check takes no other flags or arguments; it checks the repository in the current folder")
		}
		cwd, _ := os.Getwd()
		if ok, want, have := commitidentity.CheckCommit(cwd); !ok {
			if have == "" {
				have = "not set"
			}
			fmt.Fprintf(os.Stderr, "commandem: commit refused. The author email is %s,\ncommandem: but the commit identity for this repository is %s.\ncommandem: To fix it, run:  git config user.email \"%s\"\ncommandem: To change or stop this check, run:  commandem identity\n", have, want, want)
			return 1
		}
		return 0
	}

	// Refused before anything is read: --apply changes owner settings and
	// every repository's git config; --show-emails discloses author
	// addresses to whoever is running.
	if (apply || showEmails) && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		return identityFail(2, "`identity --apply` and `identity --show-emails` are refused inside an unattended agent run or a plugin: they change the owner's commit identity or disclose author emails. Run it yourself.")
	}
	if len(args) > 1 {
		return identityFail(2, "identity takes at most one project pattern")
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "" && !commitidentity.ValidMode(mode) && !(mode == "inherit" && len(args) == 1) {
		return identityFail(2, "--mode must be one of %s", strings.Join(commitidentity.Modes, ", "))
	}
	enforce = strings.ToLower(strings.TrimSpace(enforce))
	switch enforce {
	case "", "on", "off":
	case "inherit":
		if len(args) == 0 {
			return identityFail(2, "--enforce inherit only applies to a project override; name a project")
		}
	default:
		return identityFail(2, "--enforce must be on, off or (for a project) inherit")
	}
	if scan && apply {
		return identityFail(2, "--scan only reads history; it cannot be combined with --apply")
	}
	if noPlan && (apply || scan) {
		return identityFail(2, "--no-plan only shows the setting; it cannot be combined with --apply or --scan")
	}
	if settingsOnly && !apply {
		return identityFail(2, "--settings-only goes with --apply")
	}
	if clear && len(args) == 0 {
		return identityFail(2, "--clear removes one project's override; name a project")
	}

	cfg, err := commitidentity.Load()
	if err != nil {
		return identityFail(1, "read commit identity: %v", err)
	}
	before := fmt.Sprintf("%+v", identityComparable(cfg))
	res := identityResult{SchemaVersion: 1, Path: commitidentity.Path(), DryRun: !apply}

	// Project scope.
	var targets []commitidentity.Target
	project := ""
	if len(args) == 1 {
		p, code := resolveProject(args[0])
		if code != 0 {
			return code
		}
		project = p.Name
		targets = []commitidentity.Target{{Project: p.Name, Dir: p.WorkingDir}}
	} else {
		configs, _ := registry.Load()
		for _, c := range configs {
			targets = append(targets, commitidentity.Target{Project: c.Name, Dir: c.WorkingDir})
		}
		sort.SliceStable(targets, func(i, j int) bool {
			return strings.ToLower(targets[i].Project) < strings.ToLower(targets[j].Project)
		})
	}
	res.Project = project

	// GitHub account: explicit flags win; otherwise ask gh when the owner
	// asked (--detect) or chose github-noreply with no account on file.
	if fs.Changed("login") {
		cfg.GitHubLogin = strings.TrimSpace(login)
	}
	if fs.Changed("id") {
		cfg.GitHubID = id
	}
	needAccount := mode == commitidentity.ModeGitHubNoreply && (cfg.GitHubLogin == "" || cfg.GitHubID <= 0)
	if detect || needAccount {
		l, n, derr := commitidentity.DetectGitHub(context.Background())
		switch {
		case derr == nil:
			res.Detected = &identityDetected{Login: l, ID: n, Email: commitidentity.NoreplyEmail(n, l)}
			if !fs.Changed("login") && !fs.Changed("id") {
				cfg.GitHubLogin, cfg.GitHubID = l, n
			}
		case needAccount:
			return identityFail(1, "%v. Pass your GitHub login and numeric id instead: --login <login> --id <id>", derr)
		default:
			res.DetectError = derr.Error()
		}
	}

	// Setting edits.
	if project == "" {
		wasLeave := cfg.Mode == commitidentity.ModeLeave
		if mode != "" {
			cfg.Mode = mode
		}
		if fs.Changed("email") {
			cfg.Email = strings.TrimSpace(email)
		}
		if fs.Changed("name") {
			cfg.Name = strings.TrimSpace(name)
		} else if wasLeave && cfg.Mode != commitidentity.ModeLeave && cfg.Name == "" {
			// First time a mode is chosen: carry the directive's
			// pseudonym over, so taking ownership drops nothing.
			cfg.Name = strings.TrimSpace(brief.LoadModuleConfig().Privacy.Pseudonym)
		}
		switch enforce {
		case "on":
			cfg.Enforce = true
		case "off":
			cfg.Enforce = false
		}
	} else {
		o := cfg.Projects[project]
		if clear {
			o = commitidentity.Override{}
		}
		switch {
		case mode == "inherit":
			o.Mode = ""
		case mode != "":
			o.Mode = mode
		}
		if fs.Changed("email") {
			o.Email = strings.TrimSpace(email)
		}
		if fs.Changed("name") {
			o.Name = strings.TrimSpace(name)
		}
		switch enforce {
		case "on", "off":
			v := enforce == "on"
			o.Enforce = &v
		case "inherit":
			o.Enforce = nil
		}
		if cfg.Projects == nil {
			cfg.Projects = map[string]commitidentity.Override{}
		}
		if o == (commitidentity.Override{}) {
			delete(cfg.Projects, project)
		} else {
			cfg.Projects[project] = o
		}
	}
	res.Changed = fmt.Sprintf("%+v", identityComparable(cfg)) != before
	if res.Changed || apply {
		if err := cfg.Validate(); err != nil {
			return identityFail(2, "%v", err)
		}
	}
	if apply && res.Changed {
		if err := commitidentity.Save(cfg); err != nil {
			return identityFail(1, "save commit identity: %v", err)
		}
		res.Saved = true
	}

	res.Settings = cfg
	res.FleetEmail = cfg.FleetEmail()
	res.NoreplyEmail = commitidentity.NoreplyEmail(cfg.GitHubID, cfg.GitHubLogin)
	if project != "" {
		eff := cfg.Resolve(project)
		res.Effective = &eff
	}
	owned, hide, pseudonym := cfg.DirectiveOverlay()
	res.Directive = identityDirective{Owned: owned, HideEmail: hide, Pseudonym: pseudonym}

	failed := false
	switch {
	case scan:
		res.Scan = commitidentity.Scan(cfg, targets, showEmails)
		if res.Scan == nil {
			res.Scan = []commitidentity.ScanRow{}
		}
	case apply && !settingsOnly:
		res.Plan = commitidentity.Apply(cfg, targets, showEmails)
	case noPlan:
		// Setting only: no repository is inspected (the app's first paint).
	default:
		res.Plan = commitidentity.Plan(cfg, targets, showEmails)
	}
	if global && !scan {
		g := commitidentity.ApplyGlobal(cfg, apply && !settingsOnly)
		res.Global = &g
		failed = failed || g.Error != ""
	}
	for _, r := range res.Plan {
		failed = failed || r.Error != ""
	}

	if jsonOut {
		if rc := emitJSON(map[string]any{"identity": res}); rc != 0 {
			return rc
		}
	} else {
		identityPrint(res, cfg, apply, settingsOnly, showEmails)
	}
	if failed {
		fmt.Fprintln(os.Stderr, "commandem: some repositories could not be updated; see the rows marked with an error.")
		return 1
	}
	return 0
}

// identityComparable flattens a Config for change detection (the map of
// overrides holds pointers, which %+v would print as addresses).
func identityComparable(c commitidentity.Config) []string {
	out := []string{c.Mode, c.Name, c.Email, c.GitHubLogin, fmt.Sprint(c.GitHubID), fmt.Sprint(c.Enforce)}
	names := make([]string, 0, len(c.Projects))
	for n := range c.Projects {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		o := c.Projects[n]
		enf := "inherit"
		if o.Enforce != nil {
			enf = fmt.Sprint(*o.Enforce)
		}
		out = append(out, n, o.Mode, o.Name, o.Email, enf)
	}
	return out
}

func identityModeLabel(mode string) string {
	switch mode {
	case commitidentity.ModeGitHubNoreply:
		return "GitHub noreply address"
	case commitidentity.ModeCustom:
		return "custom email"
	}
	return "leave as is"
}

func identityPrint(res identityResult, cfg commitidentity.Config, apply, settingsOnly, showEmails bool) {
	fmt.Println("Commit identity")
	fmt.Printf("  mode:     %s (%s)\n", cfg.Mode, identityModeLabel(cfg.Mode))
	if e := res.FleetEmail; e != "" {
		fmt.Printf("  email:    %s\n", e)
	}
	if res.NoreplyEmail != "" && cfg.Mode != commitidentity.ModeGitHubNoreply {
		fmt.Printf("  GitHub noreply address on file: %s\n", res.NoreplyEmail)
	}
	if cfg.Name != "" {
		fmt.Printf("  name:     %s\n", cfg.Name)
	}
	onOff := map[bool]string{true: "on", false: "off"}
	fmt.Printf("  enforce:  %s\n", onOff[cfg.Enforce])
	if res.DetectError != "" {
		fmt.Printf("  note: %s\n", res.DetectError)
	}
	if res.Effective != nil {
		e := res.Effective
		fmt.Printf("\n%s (%s setting): mode %s", res.Project, e.Source, e.Mode)
		if e.Email != "" {
			fmt.Printf(", email %s", e.Email)
		}
		if e.Name != "" {
			fmt.Printf(", name %s", e.Name)
		}
		fmt.Printf(", enforce %s\n", onOff[e.Enforce])
	}
	switch {
	case res.Saved:
		fmt.Println("\nSaved the setting.")
	case res.Changed:
		fmt.Println("\nThe setting above is a preview. Nothing is saved until you add --apply.")
	}

	if res.Scan != nil {
		fmt.Println("\nHistory check (current branch, counts only):")
		if len(res.Scan) == 0 {
			fmt.Println("  no registered projects")
		}
		for _, s := range res.Scan {
			switch {
			case s.Skipped != "":
				fmt.Printf("  %-28s skipped: %s\n", s.Project, s.Skipped)
			case s.OtherCommits == nil:
				fmt.Printf("  %-28s %d commits by %d author emails (no identity chosen to compare with)\n", s.Project, s.Commits, s.Authors)
			default:
				fmt.Printf("  %-28s %d of %d commits carry another author email (%d other addresses)\n",
					s.Project, *s.OtherCommits, s.Commits, *s.OtherAuthors)
			}
			for _, e := range s.SortedEmails() {
				fmt.Printf("      %6d  %s\n", s.Emails[e], e)
			}
		}
		fmt.Println("Nothing is rewritten.")
		return
	}

	if res.Plan == nil && res.Global == nil {
		return
	}
	wrote := apply && !settingsOnly
	if wrote {
		fmt.Println("\nRepositories:")
	} else {
		fmt.Println("\nPlan (repo-local git config; nothing written):")
	}
	if len(res.Plan) == 0 {
		fmt.Println("  no registered projects")
	}
	pending := 0
	for _, r := range res.Plan {
		fmt.Printf("  %-28s %s\n", r.Project, identityRowText(r, wrote, showEmails))
		if r.Changes && !r.Applied {
			pending++
		}
	}
	if g := res.Global; g != nil {
		fmt.Printf("  %-28s %s\n", "(global git config)", identityGlobalText(*g, wrote))
	}
	if !wrote && (pending > 0 || res.Changed) {
		fmt.Println("\nRun again with --apply to write this.")
	}
}

func identityRowText(r commitidentity.Row, wrote, showEmails bool) string {
	if r.Skipped != "" {
		return "skipped: " + r.Skipped
	}
	if r.SharedWith != "" {
		return "shares git config and hooks with " + r.SharedWith
	}
	verb := "set"
	if wrote && r.Applied {
		verb = "wrote"
	}
	var parts []string
	switch r.EmailAction {
	case "set":
		s := fmt.Sprintf("%s user.email %s", verb, r.WantEmail)
		if showEmails && r.CurrentEmail != "" {
			s += " (was " + r.CurrentEmail + ")"
		}
		parts = append(parts, s)
	case "ok":
		parts = append(parts, "user.email already "+r.WantEmail)
	}
	switch r.NameAction {
	case "set":
		parts = append(parts, fmt.Sprintf("%s user.name %q", verb, r.WantName))
	case "ok":
		parts = append(parts, fmt.Sprintf("user.name already %q", r.WantName))
	}
	switch r.Hook {
	case "install":
		parts = append(parts, map[bool]string{true: "installed", false: "install"}[wrote && r.Applied]+" the pre-commit check")
	case "update":
		parts = append(parts, map[bool]string{true: "updated", false: "update"}[wrote && r.Applied]+" the pre-commit check")
	case "current":
		parts = append(parts, "pre-commit check installed")
	case "remove":
		parts = append(parts, map[bool]string{true: "removed", false: "remove"}[wrote && r.Applied]+" the pre-commit check")
	case "foreign", "unsupported":
		parts = append(parts, "pre-commit check not installed: "+r.HookNote)
	}
	if len(parts) == 0 {
		parts = append(parts, "nothing to do (mode "+r.Mode+")")
	}
	if r.Error != "" {
		parts = append(parts, "ERROR: "+r.Error)
	}
	return strings.Join(parts, "; ")
}

func identityGlobalText(g commitidentity.GlobalRow, wrote bool) string {
	if g.EmailAction == "none" && g.NameAction == "none" {
		return "nothing to do"
	}
	verb := "set"
	if wrote && g.Applied {
		verb = "wrote"
	}
	var parts []string
	switch g.EmailAction {
	case "set":
		parts = append(parts, verb+" user.email "+g.WantEmail)
	case "ok":
		parts = append(parts, "user.email already "+g.WantEmail)
	}
	switch g.NameAction {
	case "set":
		parts = append(parts, fmt.Sprintf("%s user.name %q", verb, g.WantName))
	case "ok":
		parts = append(parts, fmt.Sprintf("user.name already %q", g.WantName))
	}
	if g.Error != "" {
		parts = append(parts, "ERROR: "+g.Error)
	}
	return strings.Join(parts, "; ")
}
