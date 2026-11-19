package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/recipehub"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// officialPlugin is a first-party marketplace entry that ships with the
// binary, so the storefront works offline and on an empty registry. Unlike a
// registry script plugin it wraps an external bundle that is pinned by the
// SHA-256 of the exact release archive. Installing it only fetches and
// verifies files; arming the hook stays the existing owner-confirmed
// `plugins hook bind/mode` path.
type officialPlugin struct {
	Slug        string
	Title       string
	Version     string
	Description string
	Commit      string // upstream commit the archive is pinned to
	ArchiveURL  string
	ArchiveSHA  string // sha256 of the archive bytes
}

// officialPlugins is the builtin catalog. The watermark remover pins upstream
// v0.7.0 by commit; the archive digest is what is actually verified.
var officialPlugins = []officialPlugin{{
	Slug:    "watermark-remover",
	Title:   "Watermark Remover",
	Version: "0.7.0",
	Description: "Checks (or cleans) invisible AI watermarks and hidden characters in files an agent writes. " +
		"Official, pinned upstream bundle; off until you turn it on per project.",
	Commit:     "321d93d2efd6a8b26915c5eb5193d9d1701e2c4b",
	ArchiveURL: "https://codeload.github.com/guillaumemeyer/watermarks-remover/tar.gz/321d93d2efd6a8b26915c5eb5193d9d1701e2c4b",
	ArchiveSHA: "feb26ddd246ac4cf9f46054bf23ae7406d79fae9e7359db2dadfeb35c508f890",
}}

// builtinFeatured is the curated, deterministic featured list that ships with
// the binary. A registry's own `featured` slugs are appended after it.
var builtinFeatured = []string{"watermark-remover"}

func officialByName(slug string) (officialPlugin, bool) {
	for _, o := range officialPlugins {
		if o.Slug == slug {
			return o, true
		}
	}
	return officialPlugin{}, false
}

// mergeFeatured returns builtin featured slugs first, then the registry's,
// de-duplicated, order preserved.
func mergeFeatured(fromRegistry []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, list := range [][]string{builtinFeatured, fromRegistry} {
		for _, s := range list {
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

func officialBundleDir(o officialPlugin) string {
	return filepath.Join(support.Path("plugins"), "official", o.Slug, o.Commit, "bundle")
}

func officialInstalled(o officialPlugin) bool {
	b, err := os.ReadFile(filepath.Join(filepath.Dir(officialBundleDir(o)), "archive.sha256"))
	return err == nil && strings.TrimSpace(string(b)) == o.ArchiveSHA
}

// officialRow renders a builtin entry as a catalog row. Capabilities are
// disclosure only: Check reads project files; Clean (owner opt-in) rewrites.
func officialRow(o officialPlugin, featured bool) pluginCatalogRow {
	return pluginCatalogRow{
		Slug: o.Slug, Version: o.Version, Official: true, Featured: featured,
		Installed: officialInstalled(o),
		Manifest: recipehub.PluginManifest{
			Schema: 1, Name: o.Slug, Version: o.Version, Description: o.Description,
			Caps: recipehub.PluginCapabilities{Network: false, ReadProject: true, WriteProject: true},
		},
		Submitter: "commandem",
	}
}

func officialRows(query string, featured []string) []pluginCatalogRow {
	q := strings.ToLower(strings.TrimSpace(query))
	isFeat := map[string]bool{}
	for _, s := range featured {
		isFeat[s] = true
	}
	var rows []pluginCatalogRow
	for _, o := range officialPlugins {
		if q != "" && !strings.Contains(strings.ToLower(o.Slug+" "+o.Title+" "+o.Description), q) {
			continue
		}
		rows = append(rows, officialRow(o, isFeat[o.Slug]))
	}
	return rows
}

// composeCatalog merges official rows with registry rows (official wins a
// slug clash), marks featured, and puts featured first in curated order.
func composeCatalog(reg []pluginCatalogRow, query string, featured []string, onlyFeatured bool) []pluginCatalogRow {
	isFeat := map[string]bool{}
	for _, s := range featured {
		isFeat[s] = true
	}
	byslug := map[string]pluginCatalogRow{}
	var rest []pluginCatalogRow
	for _, r := range officialRows(query, featured) {
		byslug[r.Slug] = r
	}
	for _, r := range reg {
		if _, dup := byslug[r.Slug]; dup {
			continue
		}
		r.Featured = isFeat[r.Slug]
		byslug[r.Slug] = r
		rest = append(rest, r)
	}
	var out []pluginCatalogRow
	for _, s := range featured {
		if r, ok := byslug[s]; ok {
			out = append(out, r)
			delete(byslug, s)
		}
	}
	if !onlyFeatured {
		for _, o := range officialPlugins {
			if r, ok := byslug[o.Slug]; ok {
				out = append(out, r)
				delete(byslug, o.Slug)
			}
		}
		for _, r := range rest {
			if _, ok := byslug[r.Slug]; ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// registryUnreachableError is a transport failure (DNS, refused, timeout):
// no HTTP response at all. Distinct from a registry that answered with an
// error, so callers can fall back to the builtin catalog.
type registryUnreachableError struct {
	Base  string
	Cause error
}

func (e *registryUnreachableError) Error() string {
	reason := e.Cause.Error()
	var ue *url.Error
	if errors.As(e.Cause, &ue) && ue.Err != nil {
		reason = ue.Err.Error()
	}
	return fmt.Sprintf("plugin registry %s is unreachable (%s); check your network or set another with --registry or COMMANDEM_RECIPE_REGISTRY", e.Base, reason)
}
func (e *registryUnreachableError) Unwrap() error { return e.Cause }

func isRegistryUnreachable(err error) bool {
	var u *registryUnreachableError
	return errors.As(err, &u)
}

// --- official install ---------------------------------------------------

// Test seams: the archive fetch and the interpreter lookup.
var (
	officialFetch = func(u string) ([]byte, error) {
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Get(u)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("download returned %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, maxOfficialArchive+1))
	}
	officialLookPython = func() (string, error) { return exec.LookPath("python3") }
)

const (
	maxOfficialArchive = 32 << 20
	maxOfficialFiles   = 512
)

// extractOfficialArchive unpacks only service/scripts/** and the license into
// dst, stripping the archive's top directory. Anything unsafe refuses.
func extractOfficialArchive(data []byte, dst string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	files := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader || h.Typeflag == tar.TypeXHeader {
			continue
		}
		parts := strings.SplitN(h.Name, "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		rel := path.Clean(parts[1])
		if rel == "." || path.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") || strings.ContainsRune(rel, 0) {
			return fmt.Errorf("unsafe path %q in archive", h.Name)
		}
		keep := rel == "service/scripts" || strings.HasPrefix(rel, "service/scripts/") || rel == "LICENSE" || rel == "LICENSE.md"
		if !keep {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if files++; files > maxOfficialFiles {
				return errors.New("archive has too many files")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			b, err := io.ReadAll(io.LimitReader(tr, 8<<20))
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, b, 0o644); err != nil {
				return err
			}
		default:
			return fmt.Errorf("archive entry %q has an unsupported type", h.Name)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "service", "scripts")); err != nil {
		return errors.New("archive has no service/scripts")
	}
	return nil
}

// pluginsInstallOfficial installs a builtin entry: download the pinned
// archive, verify its SHA-256, unpack the scripts, and (when a project is
// named) bind the project in Check mode through the owner-confirmed hook path.
func pluginsInstallOfficial(cmd *cobra.Command, o officialPlugin, args []string) int {
	if os.Getenv("COMMANDEM_PLUGIN") == "1" || os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: installing an official plugin is owner-only; plugins and unattended agents cannot do it")
		return 1
	}
	if len(args) > 2 {
		fmt.Fprintf(os.Stderr, "commandem: plugins install %s [<project>]\n", o.Slug)
		return 2
	}
	yes, _ := cmd.Flags().GetBool("yes")
	fmt.Printf("Official plugin %q v%s (upstream commit %s)\n%s\nArchive SHA-256 pinned: %s\n", o.Slug, o.Version, o.Commit[:12], o.Description, o.ArchiveSHA)
	if !officialInstalled(o) {
		if !yes {
			fmt.Print("Download and verify this bundle? [y/N] ")
			if !confirmYes() {
				fmt.Println("Aborted.")
				return 1
			}
		}
		if code := fetchOfficialBundle(o); code != 0 {
			return code
		}
	} else {
		fmt.Println("Bundle already installed and verified.")
	}
	bundle := officialBundleDir(o)
	fmt.Printf("commandem: %s v%s bundle ready at %s\n", o.Slug, o.Version, bundle)
	if len(args) < 2 {
		fmt.Printf("Turn it on for a project: commandem plugins install %s <project>   (or: plugins hook bind <project> %s <python>)\n", o.Slug, bundle)
		return 0
	}
	py, err := officialLookPython()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: python3 was not found on PATH; install Python 3, then rerun to bind")
		return 1
	}
	if py, err = filepath.EvalSymlinks(py); err != nil || !filepath.IsAbs(py) {
		fmt.Fprintln(os.Stderr, "commandem: could not resolve the python3 interpreter to an absolute path")
		return 1
	}
	if code := pluginsWatermarkHook(cmd, []string{"bind", args[1], bundle, py}); code != 0 {
		fmt.Fprintln(os.Stderr, "commandem: the bundle is installed but not bound; the project's hook stays off")
		return code
	}
	return pluginsWatermarkHook(cmd, []string{"mode", args[1], "check"})
}

func fetchOfficialBundle(o officialPlugin) int {
	data, err := officialFetch(o.ArchiveURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: could not download %s: %v\n", o.Slug, err)
		return 1
	}
	if len(data) > maxOfficialArchive {
		fmt.Fprintln(os.Stderr, "commandem: official plugin archive is larger than the allowed size; refusing")
		return 1
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != o.ArchiveSHA {
		fmt.Fprintln(os.Stderr, "commandem: downloaded archive does not match the pinned SHA-256; refusing (nothing was installed).")
		return 1
	}
	root := filepath.Dir(officialBundleDir(o))
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	tmp, err := os.MkdirTemp(filepath.Dir(root), ".install-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmp)
	if err := extractOfficialArchive(data, filepath.Join(tmp, "bundle")); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: archive refused: %v\n", err)
		return 1
	}
	_ = os.RemoveAll(root)
	if err := os.Rename(tmp, root); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := store.WriteAtomic(filepath.Join(root, "archive.sha256"), []byte(o.ArchiveSHA+"\n"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}
