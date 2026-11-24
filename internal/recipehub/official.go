package recipehub

import "strings"

// OfficialPlugin is a pinned upstream catalog entry that ships with the
// binary, so the storefront works offline and on an empty registry. Unlike a
// registry script plugin it wraps an external bundle that is pinned by the
// SHA-256 of the exact release archive. Installing it only fetches and
// verifies files; arming the hook stays the owner-confirmed per-project path.
//
// This is the single source of truth: the CLI, the registry server and the
// website build (via `commandem plugins official --json`) all read it.
type OfficialPlugin struct {
	Slug        string
	Title       string
	Version     string
	Author      string
	Description string
	Commit      string // upstream commit the archive is pinned to
	ArchiveURL  string
	ArchiveSHA  string // sha256 of the archive bytes
}

// OfficialPlugins is the builtin catalog. The watermark remover pins upstream
// v0.7.0 by commit; the archive digest is what is actually verified.
var OfficialPlugins = []OfficialPlugin{{
	Slug:    "watermark-remover",
	Title:   "Watermark Remover",
	Version: "0.7.0",
	Author:  "guillaumemeyer",
	Description: "Checks for or cleans hidden characters in files you own or have permission to modify. " +
		"Off until you turn it on per project.",
	Commit:     "321d93d2efd6a8b26915c5eb5193d9d1701e2c4b",
	ArchiveURL: "https://codeload.github.com/guillaumemeyer/watermarks-remover/tar.gz/321d93d2efd6a8b26915c5eb5193d9d1701e2c4b",
	ArchiveSHA: "feb26ddd246ac4cf9f46054bf23ae7406d79fae9e7359db2dadfeb35c508f890",
}}

// OfficialBySlug returns the builtin entry for a slug.
func OfficialBySlug(slug string) (OfficialPlugin, bool) {
	for _, o := range OfficialPlugins {
		if o.Slug == slug {
			return o, true
		}
	}
	return OfficialPlugin{}, false
}

// Matches reports whether the entry matches a catalog search query.
func (o OfficialPlugin) Matches(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	return q == "" || strings.Contains(strings.ToLower(o.Slug+" "+o.Title+" "+o.Description), q)
}

// Manifest renders the entry as a plugin manifest. Capabilities are
// disclosure only: Check reads project files; Clean (owner opt-in) rewrites.
func (o OfficialPlugin) Manifest() PluginManifest {
	return PluginManifest{
		Schema: 1, Name: o.Slug, Version: o.Version, Description: o.Description,
		Caps: PluginCapabilities{Network: false, ReadProject: true, WriteProject: true},
	}
}
