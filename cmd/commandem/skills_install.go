package main

// `commandem skills install` -- the DISTRIBUTE rung of the skills pillar.
// Copies one skill package (the whole dir: SKILL.md + bundled resources)
// into target projects' .claude/skills/, brief-style: per-target
// create/update/in-sync statuses, one confirm for a multi-project write
// (unless --yes). The source of truth stays a real skill dir -- a path, or
// `<project>:<name>` naming an already-installed skill -- so "sync the
// fleet from the canonical copy" is the core gesture. Content identity is
// a sha256 over the package's sorted file names + bytes; the same hash
// backs the listing's drift marking.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/recipehub"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/skill"
)

func cmdSkillsInstall(cmd *cobra.Command, args []string) int {
	all, _ := cmd.Flags().GetBool("all")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	yes, _ := cmd.Flags().GetBool("yes")

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem skills install <dir|project:name> [<pattern>|--all|--group G|--tag T]")
		return 2
	}
	// --registry reaches the published-skill fallback in resolveSkillSource,
	// which reads the env (shared with `measure --skill`); the flag wins for
	// this invocation -- how the app's Discover tab targets its configured
	// registry without touching the user's environment.
	if reg, _ := cmd.Flags().GetString("registry"); strings.TrimSpace(reg) != "" {
		os.Setenv("COMMANDEM_RECIPE_REGISTRY", strings.TrimRight(reg, "/"))
	}
	srcDir, skillName, cleanup, err := resolveSkillSource(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	defer cleanup()
	if !safeSkillInstallName(skillName) {
		fmt.Fprintf(os.Stderr, "commandem: invalid skill name %q\n", skillName)
		return 1
	}

	pattern := ""
	if len(args) > 1 {
		pattern = args[1]
	}
	// No project target -> install to the USER level (~/.claude/skills), which
	// applies to every session on this machine. This is the storefront's bare
	// `commandem skills install <name>` gesture: grab a skill for yourself.
	if !all && group == "" && tag == "" && pattern == "" {
		return installSkillUserLevel(srcDir, skillName)
	}
	targets, err := selectExecProjects(all, tag, group, pattern)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Never install a skill into the repo it already canonically lives in.
	srcStd, _ := filepath.Abs(srcDir)
	var filtered []registry.ProjectConfig
	for _, t := range targets {
		wd := (t.WorkingDir)
		if strings.HasPrefix(srcStd, filepath.Join(wd, ".claude", "skills")+string(os.PathSeparator)) {
			continue
		}
		filtered = append(filtered, t)
	}
	targets = filtered
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no target projects matched.")
		return 1
	}

	srcHash, err := hashSkillDir(srcDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: hash source: %v\n", err)
		return 1
	}

	// Classify each target first so the confirm shows real work, not a guess.
	type plan struct {
		proj   registry.ProjectConfig
		status string // create | update | in-sync
	}
	plans := make([]plan, 0, len(targets))
	work := 0
	for _, t := range targets {
		dest := filepath.Join(t.WorkingDir, ".claude", "skills", skillName)
		st := "create"
		if h, err := hashSkillDir(dest); err == nil {
			if h == srcHash {
				st = "in-sync"
			} else {
				st = "update"
			}
		}
		if st != "in-sync" {
			work++
		}
		plans = append(plans, plan{t, st})
	}

	fmt.Printf("Installing skill %q (%s) to %d project(s):\n",
		skillName, srcHash[:12], len(plans))
	for _, p := range plans {
		fmt.Printf("  %-9s %s\n", p.status, p.proj.Name)
	}
	if work == 0 {
		fmt.Println("Everything already in sync.")
		return 0
	}
	if len(plans) > 1 && !yes {
		fmt.Printf("Write to %d project(s)? [y/N] ", work)
		var resp string
		fmt.Scanln(&resp)
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(resp)), "y") {
			fmt.Println("Aborted.")
			return 1
		}
	}

	fails := 0
	for _, p := range plans {
		if p.status == "in-sync" {
			continue
		}
		dest := filepath.Join(p.proj.WorkingDir, ".claude", "skills", skillName)
		if err := copySkillDir(srcDir, dest); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s: %v\n", p.proj.Name, err)
			fails++
			continue
		}
		fmt.Printf("  wrote     %s\n", p.proj.Name)
	}
	if fails > 0 {
		return 1
	}
	return 0
}

// installSkillUserLevel copies a skill package into ~/.claude/skills/<name>,
// where it applies to every Claude session on this machine. Drift-aware: an
// identical package is a no-op, a differing one is overwritten (the user asked
// for this exact skill).
func installSkillUserLevel(srcDir, name string) int {
	if !safeSkillInstallName(name) {
		fmt.Fprintf(os.Stderr, "commandem: invalid skill name %q\n", name)
		return 1
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	dest := filepath.Join(home, ".claude", "skills", name)
	if h, err := hashSkillDir(dest); err == nil {
		if src, _ := hashSkillDir(srcDir); src == h {
			fmt.Printf("Skill %q already installed (user level, in sync).\n", name)
			return 0
		}
	}
	if err := copySkillDir(srcDir, dest); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("Installed skill %q to ~/.claude/skills (applies to every session).\n", name)
	return 0
}

// resolveSkillSource accepts, in precedence order: a skill directory PATH, a
// bare BUILTIN skill name (the storefront's `skills install <name>`), or
// `<project>:<name>` naming an already-installed skill. It returns the source
// package dir, the skill's name, and a cleanup func the caller must defer (a
// no-op except for a builtin, which is materialized into a temp dir).
func resolveSkillSource(src string) (dir, name string, cleanup func(), err error) {
	noop := func() {}
	if fi, statErr := os.Stat(src); statErr == nil && fi.IsDir() {
		if _, e := os.Stat(filepath.Join(src, "SKILL.md")); e != nil {
			return "", "", noop, fmt.Errorf("%s has no SKILL.md (not a skill package)", src)
		}
		abs, _ := filepath.Abs(src)
		return abs, filepath.Base(abs), noop, nil
	}
	// A bare builtin name: materialize the embedded package to a temp dir so the
	// dir-based installer can copy it. The temp dir is removed by cleanup().
	if skill.IsBuiltin(src) {
		tmp, terr := os.MkdirTemp("", "commandem-skill-")
		if terr != nil {
			return "", "", noop, terr
		}
		pkg, merr := skill.Materialize(src, tmp)
		if merr != nil {
			os.RemoveAll(tmp)
			return "", "", noop, merr
		}
		return pkg, src, func() { os.RemoveAll(tmp) }, nil
	}
	// Registry fallback: a bare name that isn't a builtin may be a PUBLISHED
	// skill. Fetch it from the env-configured marketplace and materialize the
	// package to a temp dir. (A <project>:<name> carries a ':' and skips this.)
	if base := skillRegistryBase(); base != "" && !strings.ContainsAny(src, ":/") {
		var res struct {
			Slug    string `json:"slug"`
			SkillMD string `json:"skill_md"`
			Eval    string `json:"eval"`
		}
		e := registryRequest("GET", base+"/v1/skills/"+src+"/install", "", nil, &res)
		if isRegistryUnreachable(e) {
			return "", "", noop, e
		}
		if e == nil && res.SkillMD != "" {
			if res.Slug != src || !safeSkillInstallName(res.Slug) || recipehub.SanitizeSlug(res.Slug) != res.Slug {
				return "", "", noop, fmt.Errorf("registry returned invalid or mismatched skill slug %q for %q", res.Slug, src)
			}
			tmp, terr := os.MkdirTemp("", "commandem-skill-")
			if terr != nil {
				return "", "", noop, terr
			}
			pkg := filepath.Join(tmp, res.Slug)
			if err := os.MkdirAll(pkg, 0o755); err != nil {
				os.RemoveAll(tmp)
				return "", "", noop, err
			}
			_ = os.WriteFile(filepath.Join(pkg, "SKILL.md"), []byte(res.SkillMD), 0o644)
			if strings.TrimSpace(res.Eval) != "" {
				_ = os.WriteFile(filepath.Join(pkg, "eval.toml"), []byte(res.Eval), 0o644)
			}
			return pkg, res.Slug, func() { os.RemoveAll(tmp) }, nil
		}
	}
	proj, sk, ok := strings.Cut(src, ":")
	if !ok {
		return "", "", noop, fmt.Errorf("source %q is not a directory, a builtin skill, a published skill, or <project>:<name>", src)
	}
	if !safeSkillInstallName(sk) {
		return "", "", noop, fmt.Errorf("invalid skill name %q", sk)
	}
	configs, err := registry.Load()
	if err != nil {
		return "", "", noop, err
	}
	ps := registry.ToProjects(configs)
	hit := matchProject(proj, ps)
	if hit == nil {
		return "", "", noop, fmt.Errorf("no project matched %q", proj)
	}
	d := filepath.Join(hit.WorkingDir, ".claude", "skills", sk)
	if _, e := os.Stat(filepath.Join(d, "SKILL.md")); e != nil {
		return "", "", noop, fmt.Errorf("project %s has no skill %q", hit.Name, sk)
	}
	return d, sk, noop, nil
}

// hashSkillDir is the package content identity: sha256 over each regular
// file's relative path + bytes, in sorted order. Any content or file-set
// change changes the hash; the listing's drift marking uses the same fn.
func hashSkillDir(dir string) (string, error) {
	var files []string
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("empty skill dir %s", dir)
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		rel, _ := filepath.Rel(dir, f)
		io.WriteString(h, rel)
		h.Write([]byte{0})
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// copySkillDir replaces dest with an exact copy of src (a skill package is
// small; whole-replace keeps update semantics obvious -- removed resources
// don't linger).
func copySkillDir(src, dest string) error {
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dest, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil // no symlinks/devices in a skill package
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

// A skill name is one path component, never a path relative to the install root.
func safeSkillInstallName(name string) bool {
	return strings.TrimSpace(name) != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00") && filepath.Base(name) == name
}

// skillRegistryBase is the marketplace the published-skill fallback reads:
// the env/--registry value when set, else the official default registry, so
// the skills path and the plugins path agree on one default.
func skillRegistryBase() string {
	if env := strings.TrimRight(strings.TrimSpace(os.Getenv("COMMANDEM_RECIPE_REGISTRY")), "/"); env != "" {
		return env
	}
	return defaultRegistryURL
}
