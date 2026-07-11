// Package identity resolves a project's visual identity: the avatar
// (custom image > icon_emoji > generated monogram) plus a deterministic
// accent color, shown wherever many projects render side by side (the
// sidebar, Mission Control's multi-stream rows, the web/iOS fleet views).
//
// Resolution lives Go-side on purpose (the same doctrine as the attention
// `bucket`): every shell renders the identity the core resolved, so the
// CLI, menubar, web, and iOS never disagree about a project's color or
// monogram. The fields ride the status/stream snapshot additively.
package identity

import (
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"

	"github.com/example-org/private-repo/internal/support"
)

// palette is the curated accent set a project's color is hashed into.
// Chosen for legibility on both the dark and light app themes; the
// SHELL may still remap for the color-blind-safe toggle (display
// concern), but the assignment (which project gets which slot) is
// fixed here so it is identical on every surface.
var palette = []string{
	"#e05252", // red
	"#e08a3c", // orange
	"#d6b53c", // yellow
	"#7fbf5f", // green
	"#3fae9c", // teal
	"#4f9fd6", // blue
	"#6b7fd6", // indigo
	"#9a6fd6", // purple
	"#d66fb8", // pink
	"#8a9a5b", // moss
	"#c98a6b", // clay
	"#5bb0c9", // sky
}

// imageExts are the custom-image extensions FindImage probes, in
// preference order.
var imageExts = []string{".png", ".jpg", ".jpeg"}

// ImageDir is the support-dir home for custom project avatars
// (~/Library/Application Support/commandem/icons/). Images live here --
// NOT in the repo -- because an avatar is a personal cosmetic, not
// project content.
func ImageDir() string { return support.Path("icons") }

// Color returns the project's deterministic accent color (hex) hashed
// from its name. Pure: the same name yields the same color on every
// machine and every surface.
func Color(name string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return palette[h.Sum32()%uint32(len(palette))]
}

// Monogram returns the 1-2 rune initials fallback avatar: the first
// rune of the first two words ("Stellar Research" -> "SR",
// "course-b" -> "M2"), or the first rune alone for a single-word name
// ("Polaris" -> "P"). Uppercased; "" for an empty name.
func Monogram(name string) string {
	fields := strings.FieldsFunc(name, func(r rune) bool {
		return r == ' ' || r == '-' || r == '_' || r == '.'
	})
	var initials []rune
	for _, f := range fields {
		for _, r := range f { // first rune of each word
			initials = append(initials, r)
			break
		}
		if len(initials) == 2 {
			break
		}
	}
	return strings.ToUpper(string(initials))
}

// FindImage returns the absolute path of the project's custom avatar
// under dir ("<dir>/<name>.<ext>"), or "" when none exists. Path
// separators in the name are sanitized so a pathological project name
// can't escape dir. dir is injectable for tests; production callers
// pass ImageDir().
func FindImage(dir, name string) string {
	if dir == "" || name == "" {
		return ""
	}
	safe := strings.NewReplacer("/", "-", string(filepath.Separator), "-").Replace(name)
	for _, ext := range imageExts {
		p := filepath.Join(dir, safe+ext)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}
