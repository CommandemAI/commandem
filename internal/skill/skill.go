// Package skill is the source of truth for BUILTIN skills -- the .claude/skills
// capability packages commandem ships and can distribute across the fleet. Like
// internal/recipe/builtin for recipes, the packages live under builtin/ and are
// embedded so a released binary carries them with no repo checkout. The gallery
// build reads the same directory, so the storefront and the CLI never drift.
package skill

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed all:builtin
var builtinFS embed.FS

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Skill is a builtin capability package: its name plus the frontmatter summary
// the storefront and `skills ls` show. The package bytes stay in the embed FS
// until Materialize writes them out.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// LoadBuiltin returns every embedded builtin skill (a dir under builtin/ that
// has a SKILL.md), newest-name-sorted, with name + description parsed from the
// SKILL.md YAML frontmatter.
func LoadBuiltin() ([]Skill, error) {
	entries, err := builtinFS.ReadDir("builtin")
	if err != nil {
		return nil, err
	}
	var out []Skill
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := builtinFS.ReadFile(path("builtin", e.Name(), "SKILL.md"))
		if err != nil {
			continue // a dir without SKILL.md is not a skill
		}
		name, desc := parseFrontmatter(string(raw))
		if name == "" {
			name = e.Name()
		}
		out = append(out, Skill{Name: name, Description: desc})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// IsBuiltin reports whether name resolves to an embedded builtin skill.
func IsBuiltin(name string) bool {
	if !ValidName(name) {
		return false
	}
	_, err := builtinFS.ReadFile(path("builtin", name, "SKILL.md"))
	return err == nil
}

// ValidName reports whether s is a valid skill identifier: lowercase
// kebab-case, starting with a letter or digit (matching nameRe) -- the
// directory-name contract every installer (IsBuiltin above, `skills
// install`'s hashSkillDir) and the scaffold (`skills new`) share, so there is
// exactly one definition of "valid" across the whole skills surface.
func ValidName(s string) bool {
	return nameRe.MatchString(s)
}

// Materialize writes the builtin skill package (SKILL.md + any bundled
// resources) into destDir/<name>/, so the existing dir-based installer can copy
// it into target projects. Returns the written package dir. The caller owns
// destDir's lifetime (typically a temp dir removed after the install).
func Materialize(name, destDir string) (string, error) {
	if !IsBuiltin(name) {
		return "", fmt.Errorf("no builtin skill %q", name)
	}
	root := path("builtin", name)
	pkgDir := filepath.Join(destDir, name)
	err := fs.WalkDir(builtinFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, root)
		rel = strings.TrimPrefix(rel, "/")
		target := filepath.Join(pkgDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, rerr := builtinFS.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return "", err
	}
	return pkgDir, nil
}

// path joins with forward slashes (embed.FS always uses them, even on Windows).
func path(parts ...string) string { return strings.Join(parts, "/") }

// parseFrontmatter pulls name + description from a SKILL.md YAML frontmatter,
// handling a folded/literal block scalar for description (the same narrow parse
// the gallery build uses -- no YAML dependency, stdlib-first).
func parseFrontmatter(raw string) (name, desc string) {
	if !strings.HasPrefix(raw, "---") {
		return "", ""
	}
	end := strings.Index(raw[3:], "\n---")
	if end < 0 {
		return "", ""
	}
	lines := strings.Split(raw[3:3+end], "\n")
	for i, ln := range lines {
		if v, ok := cut(ln, "name:"); ok {
			name = strings.Trim(strings.TrimSpace(v), `"'`)
		}
		if v, ok := cut(ln, "description:"); ok {
			v = strings.TrimSpace(v)
			if v == ">" || v == ">-" || v == "|" || v == "|-" {
				var parts []string
				for _, cont := range lines[i+1:] {
					if cont != "" && !strings.HasPrefix(cont, " ") && !strings.HasPrefix(cont, "\t") {
						break
					}
					if t := strings.TrimSpace(cont); t != "" {
						parts = append(parts, t)
					}
				}
				desc = strings.Join(parts, " ")
			} else {
				desc = strings.Trim(v, `"'`)
			}
		}
	}
	return name, desc
}

func cut(line, key string) (string, bool) {
	if strings.HasPrefix(line, key) {
		return line[len(key):], true
	}
	return "", false
}
