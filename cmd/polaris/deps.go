package main

// `polaris deps` shows which registered projects import/depend on
// each other. Scans manifest files (go.mod, package.json,
// requirements.txt, Package.swift) in each project's working_dir
// and matches dependency strings against other registered projects'
// names and module paths. Heuristic (won't catch every case) but
// covers the common patterns.

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/example-org/private-repo/internal/registry"
)

type depsEntry struct {
	Name      string   `json:"name"`
	DependsOn []string `json:"depends_on"`
	UsedBy    []string `json:"used_by"`
}

func cmdDeps(args []string) int {
	flagSet := flag.NewFlagSet("deps", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris deps [flags] [<pattern>]")
		fmt.Fprintln(flagSet.Output(),
			"  Show which registered projects depend on each other.")
		fmt.Fprintln(flagSet.Output(),
			"  Without a pattern, shows the full dependency graph.")
		fmt.Fprintln(flagSet.Output(),
			"  With a pattern, shows one project's deps and reverse deps.")
		flagSet.PrintDefaults()
	}
	asJSON := flagSet.Bool("json", false, "Emit machine-readable JSON.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := flagSet.Args()

	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}
	if len(projects) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: no projects registered.")
		return 1
	}

	graph := buildDepsGraph(projects)

	// Single-project mode: filter to one project.
	if len(positional) > 0 {
		pattern := positional[0]
		var found *depsEntry
		for i := range graph {
			if strings.EqualFold(graph[i].Name, pattern) {
				found = &graph[i]
				break
			}
		}
		if found == nil {
			// Try substring match.
			lower := strings.ToLower(pattern)
			var candidates []*depsEntry
			for i := range graph {
				if strings.Contains(strings.ToLower(graph[i].Name), lower) {
					candidates = append(candidates, &graph[i])
				}
			}
			if len(candidates) == 1 {
				found = candidates[0]
			} else if len(candidates) > 1 {
				fmt.Fprintf(os.Stderr, "polaris: '%s' matches multiple projects:", pattern)
				for _, c := range candidates {
					fmt.Fprintf(os.Stderr, " %s", c.Name)
				}
				fmt.Fprintln(os.Stderr)
				return 1
			}
		}
		if found == nil {
			fmt.Fprintf(os.Stderr, "polaris: no project matches '%s'\n", pattern)
			return 1
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(found)
			return 0
		}
		fmt.Printf("%s\n", found.Name)
		fmt.Printf("  depends on: %s\n", listOrNone(found.DependsOn))
		fmt.Printf("  used by:    %s\n", listOrNone(found.UsedBy))
		return 0
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"graph": graph})
		return 0
	}

	// Human-readable output.
	hasEdge := 0
	for _, e := range graph {
		if len(e.DependsOn) > 0 || len(e.UsedBy) > 0 {
			hasEdge++
		}
	}
	if hasEdge == 0 {
		fmt.Printf("No cross-project dependencies detected across %d project(s).\n",
			len(projects))
		return 0
	}

	fmt.Println("Dependency Graph")
	fmt.Println()
	for _, e := range graph {
		if len(e.DependsOn) == 0 && len(e.UsedBy) == 0 {
			continue
		}
		fmt.Printf("  %s\n", e.Name)
		fmt.Printf("    depends on: %s\n", listOrNone(e.DependsOn))
		fmt.Printf("    used by:    %s\n", listOrNone(e.UsedBy))
		fmt.Println()
	}
	noEdge := len(projects) - hasEdge
	if noEdge > 0 {
		fmt.Printf("  %d project(s) with no cross-project dependencies\n", noEdge)
	}
	return 0
}

func listOrNone(items []string) string {
	if len(items) == 0 {
		return "(none)"
	}
	return strings.Join(items, ", ")
}

// buildDepsGraph scans each project's manifest files and builds
// the forward (depends_on) and reverse (used_by) edges.
func buildDepsGraph(projects []registry.ProjectConfig) []depsEntry {
	// Collect identifiers for each project: name, module path, etc.
	type projectID struct {
		name    string
		modules []string // go module path, npm package name, etc.
	}
	ids := make([]projectID, len(projects))
	for i, p := range projects {
		ids[i] = projectID{name: p.Name, modules: detectModules(p.WorkingDir)}
	}

	// For each project, scan its manifest deps and match against others.
	dependsOn := make(map[string][]string) // project name -> list of dep names
	for _, p := range projects {
		raw := scanDeps(p.WorkingDir)
		for _, dep := range raw {
			for _, other := range ids {
				if other.name == p.Name {
					continue
				}
				if matchesDep(dep, other) {
					dependsOn[p.Name] = appendUnique(dependsOn[p.Name], other.name)
				}
			}
		}
	}

	// Build the full graph with reverse edges.
	entries := make([]depsEntry, len(projects))
	for i, p := range projects {
		entries[i] = depsEntry{
			Name:      p.Name,
			DependsOn: dependsOn[p.Name],
		}
	}
	// Compute used_by from the forward edges.
	for _, e := range entries {
		for _, dep := range e.DependsOn {
			for i := range entries {
				if entries[i].Name == dep {
					entries[i].UsedBy = appendUnique(entries[i].UsedBy, e.Name)
				}
			}
		}
	}
	// Sort each list for stable output.
	for i := range entries {
		sort.Strings(entries[i].DependsOn)
		sort.Strings(entries[i].UsedBy)
	}
	return entries
}

// detectModules returns identifiers for a project (module path, package
// name) derived from its manifest files.
func detectModules(dir string) []string {
	var mods []string
	// Go: module path from go.mod.
	if m := goModulePath(dir); m != "" {
		mods = append(mods, m)
	}
	// Node: package name from package.json.
	if n := nodePackageName(dir); n != "" {
		mods = append(mods, n)
	}
	return mods
}

// scanDeps returns raw dependency strings from a project's manifests.
func scanDeps(dir string) []string {
	var deps []string
	deps = append(deps, parseGoModDeps(dir)...)
	deps = append(deps, parseNodeDeps(dir)...)
	deps = append(deps, parsePythonDeps(dir)...)
	deps = append(deps, parseSwiftDeps(dir)...)
	return deps
}

// matchesDep checks whether a raw dependency string matches a project.
func matchesDep(dep string, pid struct {
	name    string
	modules []string
}) bool {
	lower := strings.ToLower(dep)
	for _, m := range pid.modules {
		if strings.Contains(lower, strings.ToLower(m)) {
			return true
		}
	}
	// Also match by project name (case-insensitive substring of the dep).
	if strings.Contains(lower, strings.ToLower(pid.name)) {
		return true
	}
	return false
}

// --- Go manifest parsing ---

func goModulePath(dir string) string {
	f, err := os.Open(filepath.Join(dir, "go.mod"))
	if err != nil {
		return ""
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module"))
		}
	}
	return ""
}

func parseGoModDeps(dir string) []string {
	f, err := os.Open(filepath.Join(dir, "go.mod"))
	if err != nil {
		return nil
	}
	defer f.Close()

	var deps []string
	inRequire := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == ")" {
			inRequire = false
			continue
		}
		if strings.HasPrefix(line, "require (") || line == "require (" {
			inRequire = true
			continue
		}
		if inRequire {
			// Lines like: github.com/foo/bar v1.2.3
			parts := strings.Fields(line)
			if len(parts) >= 1 && !strings.HasPrefix(parts[0], "//") {
				deps = append(deps, parts[0])
			}
			continue
		}
		// Single-line require: require github.com/foo/bar v1.2.3
		if strings.HasPrefix(line, "require ") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				deps = append(deps, parts[1])
			}
		}
	}
	return deps
}

// --- Node manifest parsing ---

func nodePackageName(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return ""
	}
	return pkg.Name
}

func parseNodeDeps(dir string) []string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil
	}
	var pkg struct {
		Deps    map[string]string `json:"dependencies"`
		DevDeps map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil
	}
	var deps []string
	for name := range pkg.Deps {
		deps = append(deps, name)
	}
	for name := range pkg.DevDeps {
		deps = append(deps, name)
	}
	return deps
}

// --- Python manifest parsing ---

func parsePythonDeps(dir string) []string {
	// Try requirements.txt first, then pyproject.toml [project.dependencies].
	var deps []string
	deps = append(deps, parseRequirementsTxt(filepath.Join(dir, "requirements.txt"))...)
	deps = append(deps, parsePyprojectDeps(filepath.Join(dir, "pyproject.toml"))...)
	return deps
}

func parseRequirementsTxt(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var deps []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		// Strip version specifiers: package==1.0, package>=1.0, package[extra]>=1.0
		name := line
		for _, sep := range []string{">=", "<=", "==", "!=", "~=", ">"} {
			if idx := strings.Index(name, sep); idx > 0 {
				name = name[:idx]
				break
			}
		}
		// Strip extras: package[extra]
		if idx := strings.Index(name, "["); idx > 0 {
			name = name[:idx]
		}
		name = strings.TrimSpace(name)
		if name != "" {
			deps = append(deps, name)
		}
	}
	return deps
}

func parsePyprojectDeps(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var deps []string
	inDeps := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "dependencies = [" {
			inDeps = true
			continue
		}
		if inDeps {
			if trimmed == "]" {
				inDeps = false
				continue
			}
			// Lines like: "requests>=2.0",
			name := strings.Trim(trimmed, `",' `)
			for _, sep := range []string{">=", "<=", "==", "!=", "~=", ">"} {
				if idx := strings.Index(name, sep); idx > 0 {
					name = name[:idx]
					break
				}
			}
			if idx := strings.Index(name, "["); idx > 0 {
				name = name[:idx]
			}
			name = strings.TrimSpace(name)
			if name != "" {
				deps = append(deps, name)
			}
		}
	}
	return deps
}

// --- Swift manifest parsing ---

func parseSwiftDeps(dir string) []string {
	data, err := os.ReadFile(filepath.Join(dir, "Package.swift"))
	if err != nil {
		return nil
	}
	// Look for .package(url: "..." patterns.
	var deps []string
	content := string(data)
	for {
		idx := strings.Index(content, ".package(url:")
		if idx < 0 {
			idx = strings.Index(content, ".package(url :")
		}
		if idx < 0 {
			break
		}
		content = content[idx:]
		// Find the URL string.
		qStart := strings.Index(content, `"`)
		if qStart < 0 {
			break
		}
		content = content[qStart+1:]
		qEnd := strings.Index(content, `"`)
		if qEnd < 0 {
			break
		}
		url := content[:qEnd]
		content = content[qEnd+1:]
		deps = append(deps, url)
	}
	return deps
}

// appendUnique appends s to slice if not already present.
func appendUnique(slice []string, s string) []string {
	for _, v := range slice {
		if v == s {
			return slice
		}
	}
	return append(slice, s)
}
