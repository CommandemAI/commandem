package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

// Install links (commandem://install?kind=...&slug=...[&project=...]) let a
// storefront page or a README point at one marketplace item. Opening a link
// never installs: the app opens Discover's review screen and only the owner's
// click installs. These helpers only PRINT the link; the app validates the
// same grammar (InstallLink.swift) and the two must stay in step.

var (
	installLinkKinds     = []string{"plugin", "recipe", "skill", "mcp"}
	installLinkSlugRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	installLinkProjectRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// installLinkURL builds the link for one item, refusing an unknown kind, a
// slug with anything beyond [a-z0-9_-], or a project with path characters.
func installLinkURL(kind, slug, project string) (string, error) {
	known := false
	for _, k := range installLinkKinds {
		if k == kind {
			known = true
		}
	}
	if !known {
		return "", fmt.Errorf("unknown kind %q (want plugin, recipe, skill or mcp)", kind)
	}
	if !installLinkSlugRe.MatchString(slug) {
		return "", fmt.Errorf("invalid slug %q: use lowercase letters, digits, - and _ only (max 64)", slug)
	}
	u := "commandem://install?kind=" + kind + "&slug=" + slug
	if project != "" {
		if !installLinkProjectRe.MatchString(project) || strings.Contains(project, "..") {
			return "", fmt.Errorf("invalid project %q: letters, digits, . - and _ only", project)
		}
		u += "&project=" + project
	}
	return u, nil
}

// cmdInstallLink handles `<plugins|recipe|skills|mcp> link <slug> [project]`.
func cmdInstallLink(cmd *cobra.Command, kind string, args []string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintf(os.Stderr, "commandem: `%s link <slug> [project]` prints the install link for one item.\n", kind)
		return 2
	}
	slug := args[0]
	project := ""
	if len(args) == 2 {
		project = args[1]
	}
	if kind == "mcp" && mcpCatalogLookup(slug) == nil {
		fmt.Fprintf(os.Stderr, "commandem: no MCP preset named %q (see `commandem mcp catalog`).\n", slug)
		return 1
	}
	link, err := installLinkURL(kind, slug, project)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"link": map[string]string{"kind": kind, "slug": slug, "project": project, "url": link}})
	}
	fmt.Println(link)
	return 0
}
