package main

// Plugin marketplace client verbs: search/show/install/remove/publish/init/
// verify against a recipe-registry's /v1/plugins routes, plus the local
// LOCKFILE that pins what was installed (version, sha256, capabilities) so the
// runtime can verify before every exec and updates can diff capabilities.
//
// Security posture (see docs/plugin-security.md for the full honest-claims
// table): install shows the ENTIRE source + a capability box that labels each
// row enforced vs declared; sha256 is verified against the registry's pinned
// value before anything is written; an UPDATE that expands capabilities
// refuses a plain --yes and demands --accept-capabilities.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/pluginrun"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/recipehub"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// --- lockfile --------------------------------------------------------------

type pluginLockEntry struct {
	Version     string                       `json:"version"`
	SHA256      string                       `json:"sha256"`
	Submitter   string                       `json:"submitter,omitempty"`
	Registry    string                       `json:"registry"`
	InstalledAt time.Time                    `json:"installed_at"`
	Interpreter string                       `json:"interpreter"`
	Caps        recipehub.PluginCapabilities `json:"capabilities"`
}

type pluginLock struct {
	SchemaVersion int                        `json:"schema_version"`
	Plugins       map[string]pluginLockEntry `json:"plugins"`
}

// pluginLockSchemaVersion is this binary's lockfile schema. Reads tolerate a
// future version; only write-back is guarded (schema-ceiling discipline), so an
// older binary can't strip a newer version's fields on a downgrade.
const pluginLockSchemaVersion = 1

func pluginLockPath() string { return support.Path("plugins.lock.json") }

func loadPluginLock() pluginLock {
	var l pluginLock
	data, err := os.ReadFile(pluginLockPath())
	if err == nil {
		if json.Unmarshal(data, &l) != nil {
			// Corrupt: quarantine + start empty (never silently overwrite bytes).
			_, _ = store.QuarantineCorrupt(pluginLockPath())
			l = pluginLock{}
		}
	}
	if l.SchemaVersion == 0 {
		l.SchemaVersion = 1
	}
	if l.Plugins == nil {
		l.Plugins = map[string]pluginLockEntry{}
	}
	return l
}

func savePluginLock(l pluginLock) error {
	if l.SchemaVersion > pluginLockSchemaVersion {
		return fmt.Errorf("plugins.lock.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
			l.SchemaVersion, pluginLockSchemaVersion)
	}
	l.SchemaVersion = pluginLockSchemaVersion
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(pluginLockPath(), data, 0o644)
}

// mutatePluginLock runs fn against the freshly-loaded lock under an exclusive
// flock, then persists it -- so two concurrent commandem processes (install +
// remove, or two installs) can't lose each other's update. (Review finding.)
func mutatePluginLock(fn func(l *pluginLock)) error {
	return store.WithLock(pluginLockPath(), func() error {
		l := loadPluginLock()
		fn(&l)
		return savePluginLock(l)
	})
}

// --- publish-token store (client side, 0600) --------------------------------

func pluginTokenPath() string { return support.Path("plugin_tokens.json") }

func loadPluginTokens() map[string]string {
	m := map[string]string{}
	if data, err := os.ReadFile(pluginTokenPath()); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

func savePluginTokens(m map[string]string) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(pluginTokenPath(), data, 0o600)
}

// --- verb dispatch -----------------------------------------------------------

// cmdPluginsCobra is the plugins verb: bare = list installed (the original
// behavior), subcommands = the marketplace surface.
func cmdPluginsCobra(cmd *cobra.Command, args []string) int {
	if p, _ := cmd.Flags().GetBool("path"); p {
		fmt.Println(pluginDir())
		return 0
	}
	if len(args) == 0 {
		return pluginsList(cmd)
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "hook":
		return pluginsWatermarkHook(cmd, rest)
	case "list", "ls":
		return pluginsList(cmd)
	case "run":
		return pluginsRun(cmd, rest)
	case "enable":
		return pluginsEnable(rest)
	case "timeout":
		return pluginsTimeout(rest)
	case "search":
		return pluginsSearch(cmd, rest)
	case "show":
		return pluginsShow(cmd, rest)
	case "official":
		return pluginsOfficial(cmd)
	case "link":
		return cmdInstallLink(cmd, "plugin", rest)
	case "install", "update":
		return pluginsInstall(cmd, rest)
	case "remove", "rm", "uninstall":
		return pluginsRemove(rest)
	case "publish":
		return pluginsPublish(cmd, rest)
	case "init":
		return pluginsInit(rest)
	case "verify":
		return pluginsVerify()
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown plugins subcommand %q (list|search|show|official|link|install|remove|publish|init|verify|hook).\n", sub)
		return 2
	}
}

// pluginsList is the original list, enriched with lockfile provenance.
func pluginsList(cmd *cobra.Command) int {
	names := listPlugins()
	lock := loadPluginLock()
	health := pluginrun.Load(pluginHealthPath())
	if onlyFeatured, _ := cmd.Flags().GetBool("featured"); onlyFeatured {
		return pluginsListFeatured(cmd, names, lock)
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		type row struct {
			Name    string `json:"name"`
			Managed bool   `json:"managed"`
			Version string `json:"version,omitempty"`
			SHA256  string `json:"sha256,omitempty"`
			// Shadowed: a built-in verb has this name, so the plugin can
			// never dispatch (the built-in wins).
			Shadowed bool `json:"shadowed,omitempty"`
			// Containment (additive): failure streak and disabled state.
			Disabled            bool   `json:"disabled,omitempty"`
			DisabledReason      string `json:"disabled_reason,omitempty"`
			ConsecutiveFailures int    `json:"consecutive_failures,omitempty"`
		}
		rows := make([]row, 0, len(names))
		for _, n := range names {
			e, ok := lock.Plugins[n]
			h := health.Plugins[n]
			rows = append(rows, row{Name: n, Managed: ok, Version: e.Version, SHA256: e.SHA256, Shadowed: verbShadowed(n),
				Disabled: h.Disabled, DisabledReason: h.DisabledReason, ConsecutiveFailures: h.ConsecutiveFailures})
		}
		return emitJSON(map[string]any{"dir": pluginDir(), "plugins": rows, "count": len(rows)})
	}
	if len(names) == 0 {
		fmt.Printf("No plugins installed (%s).\n", pluginDir())
		fmt.Println("Browse a registry: commandem plugins search   Hand-drop: place polaris-<name> executables there.")
		return 0
	}
	fmt.Printf("commandem: plugins (%s)\n\n", pluginDir())
	for _, n := range names {
		if verbShadowed(n) {
			fmt.Printf("  commandem %-20s %-9s never runs: a built-in verb has this name; rename the file\n", n, "")
			continue
		}
		if h := health.Plugins[n]; h.Disabled {
			fmt.Printf("  commandem %-20s %-9s DISABLED: %s\n", n, "", h.DisabledReason)
			continue
		}
		if e, ok := lock.Plugins[n]; ok {
			fmt.Printf("  commandem %-20s v%-8s marketplace (by %s)\n", n, e.Version, orDash(e.Submitter))
		} else {
			fmt.Printf("  commandem %-20s %-9s hand-dropped\n", n, "")
		}
	}
	fmt.Printf("\n%d plugin(s) installed.\n", len(names))
	return 0
}

// pluginsRun: `plugins run <name> [args...]` with --timeout (flag layer of the
// per-invocation timeout; plain `commandem <name>` uses env/saved/default).
func pluginsRun(cmd *cobra.Command, args []string) int {
	if len(args) == 0 || !validPluginName(args[0]) {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem plugins run <name> [--timeout 30s] [-- args...]")
		return 2
	}
	path := findPlugin(args[0])
	if path == "" {
		fmt.Fprintf(os.Stderr, "commandem: plugin %q is not installed\n", args[0])
		return 1
	}
	d, _ := cmd.Flags().GetDuration("timeout")
	return runPluginTimeout(path, args[1:], os.Stdin, os.Stdout, os.Stderr, d)
}

func pluginsEnable(args []string) int {
	if len(args) != 1 || !validPluginName(args[0]) {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem plugins enable <name>")
		return 2
	}
	changed, err := pluginrun.Enable(pluginHealthPath(), args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if changed {
		fmt.Printf("commandem: plugin %q re-enabled; failure streak cleared.\n", args[0])
	} else {
		fmt.Printf("commandem: plugin %q was not disabled.\n", args[0])
	}
	return 0
}

// pluginsTimeout shows or saves the default per-invocation plugin timeout.
func pluginsTimeout(args []string) int {
	path := pluginHealthPath()
	if len(args) == 0 {
		cur := pluginrun.ResolveTimeout(0, pluginrun.Load(path))
		fmt.Printf("commandem: plugin timeout %s (flag > COMMANDEM_PLUGIN_TIMEOUT > saved > %s default)\n", cur, pluginrun.DefaultTimeout)
		return 0
	}
	var d time.Duration
	if args[0] != "reset" {
		var err error
		if d, err = time.ParseDuration(args[0]); err != nil || d < time.Second {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem plugins timeout [<duration >= 1s>|reset]")
			return 2
		}
	}
	if err := pluginrun.SetTimeout(path, d); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: saved plugin timeout %s\n", pluginrun.ResolveTimeout(0, pluginrun.Load(path)))
	return 0
}

func pluginsSearch(cmd *cobra.Command, args []string) int {
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	q := ""
	if len(args) > 0 {
		q = args[0]
	}
	onlyFeatured, _ := cmd.Flags().GetBool("featured")
	endpoint := base + "/v1/plugins"
	if q != "" {
		endpoint += "?q=" + url.QueryEscape(q)
	}
	var res struct {
		Plugins  []pluginCatalogRow `json:"plugins"`
		Count    int                `json:"count"`
		Featured []string           `json:"featured"`
	}
	offline := ""
	if err := registryRequest("GET", endpoint, "", nil, &res); err != nil {
		if !isRegistryUnreachable(err) {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		// Unreachable: degrade to the builtin official + featured lists
		// instead of an empty failure, and say so.
		offline = err.Error()
		fmt.Fprintf(os.Stderr, "commandem: %s; showing the pinned upstream plugins only\n", offline)
		res.Plugins, res.Featured = nil, nil
	}
	featured := mergeFeatured(res.Featured)
	rows := composeCatalog(res.Plugins, q, featured, onlyFeatured)
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		out := map[string]any{"registry": base, "plugins": rows, "count": len(rows), "featured": featured}
		if offline != "" {
			out["registry_error"] = offline
		}
		return emitJSON(out)
	}
	if len(rows) == 0 {
		fmt.Println("No published plugins match.")
		return 0
	}
	for _, p := range rows {
		tag := ""
		if p.Featured {
			tag = " [featured]"
		}
		if p.Official {
			tag += " [third-party · version pinned]"
		}
		fmt.Printf("  %-22s v%-8s %4d↓  %s%s%s\n", p.Slug, p.Version, p.Downloads, p.Manifest.Description, capsSummary(p.Manifest.Caps), tag)
	}
	fmt.Println("\nInspect one: commandem plugins show <name>   Install: commandem plugins install <name>")
	return 0
}

type pluginCatalogRow struct {
	Slug      string                   `json:"slug"`
	Version   string                   `json:"version"`
	Manifest  recipehub.PluginManifest `json:"manifest"`
	Submitter string                   `json:"submitter,omitempty"`
	Downloads int                      `json:"downloads"`
	// Additive fields (the existing shape is frozen): Featured marks the
	// curated list, Official the legacy routing flag for a pinned entry,
	// Installed whether an official bundle is already on disk.
	Featured  bool `json:"featured,omitempty"`
	Official  bool `json:"official,omitempty"`
	Installed bool `json:"installed,omitempty"`
}

type pluginDetail struct {
	Slug      string                   `json:"slug"`
	Version   string                   `json:"version"`
	Manifest  recipehub.PluginManifest `json:"manifest"`
	Script    string                   `json:"script"`
	SHA256    string                   `json:"sha256"`
	Lint      []recipehub.LintFinding  `json:"lint"`
	Submitter string                   `json:"submitter,omitempty"`
	Downloads int                      `json:"downloads"`
}

func pluginsShow(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: plugins show <name>")
		return 2
	}
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if o, ok := officialByName(args[0]); ok {
		return pluginsShowOfficial(cmd, o)
	}
	var d pluginDetail
	if err := registryRequest("GET", base+"/v1/plugins/"+args[0], "", nil, &d); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"plugin": d})
	}
	printPluginDetail(d)
	return 0
}

// printPluginDetail renders the manifest, the honesty-labeled capability box,
// lint findings, and the FULL source -- what you see is what will run.
func printPluginDetail(d pluginDetail) {
	fmt.Printf("Plugin %q v%s", d.Slug, d.Version)
	if d.Submitter != "" {
		fmt.Printf(" by %s", d.Submitter)
	}
	fmt.Println()
	fmt.Printf("  %s\n", d.Manifest.Description)
	if d.Manifest.Homepage != "" {
		fmt.Printf("  homepage: %s (never fetched by polaris)\n", d.Manifest.Homepage)
	}
	fmt.Printf("  sha256: %s\n", d.SHA256)
	fmt.Println("\nCapabilities (enforced vs declared -- see docs/plugin-security.md):")
	printCapabilityBox(d.Manifest.Caps)
	if len(d.Lint) > 0 {
		fmt.Println("\nLint findings:")
		for _, f := range d.Lint {
			fmt.Printf("  [%s] line %d: %s (%s)\n", strings.ToUpper(f.Severity), f.Line, f.Match, f.Note)
		}
	}
	fmt.Println("\n--- full source (this is exactly what will run) ---")
	fmt.Println(strings.TrimRight(d.Script, "\n"))
	fmt.Println("--- end ---")
}

func printCapabilityBox(c recipehub.PluginCapabilities) {
	row := func(label string, v bool, enforced string) {
		val := "no"
		if v {
			val = "YES"
		}
		fmt.Printf("  %-16s %-4s %s\n", label+":", val, enforced)
	}
	if c.Network {
		row("network", true, "(allowed; NOT confined)")
	} else {
		row("network", false, "(ENFORCED: runs network-denied via sandbox)")
	}
	row("read project", c.ReadProject, "(declared, not enforced)")
	row("write project", c.WriteProject, "(declared, not enforced)")
	row("read support", c.ReadSupport, "(declared, not enforced)")
	row("write support", c.WriteSupport, "(declared, not enforced)")
	row("read home", c.ReadHome, "(declared, not enforced)")
	row("write home", c.WriteHome, "(declared, not enforced)")
	if len(c.Exec) > 0 {
		fmt.Printf("  %-16s %s (declared, not enforced)\n", "exec:", strings.Join(c.Exec, ", "))
	}
	if len(c.Env) > 0 {
		fmt.Printf("  %-16s %s (ENFORCED: only these + basics pass through)\n", "env:", strings.Join(c.Env, ", "))
	} else {
		fmt.Printf("  %-16s (ENFORCED: only PATH/HOME/basics + the commandem contract vars)\n", "env:")
	}
}

func capsSummary(c recipehub.PluginCapabilities) string {
	var tags []string
	if c.Network {
		tags = append(tags, "net")
	}
	if c.WriteProject || c.WriteHome || c.WriteSupport {
		tags = append(tags, "writes")
	}
	if len(tags) == 0 {
		return ""
	}
	return "  [" + strings.Join(tags, ",") + "]"
}

// verbShadowed reports whether installing <name> would collide with a real
// commandem verb (the plugin would never dispatch -- cobra wins -- but refuse
// for clarity, and so a malicious registry can't squat on verb names).
func verbShadowed(name string) bool {
	for _, c := range newRootCmd().Commands() {
		if c.Name() == name {
			return true
		}
		for _, a := range c.Aliases {
			if a == name {
				return true
			}
		}
	}
	return false
}

// capabilityExpansion lists human-readable capability GROWTH from old to new
// (bool false->true, new exec/env entries). Empty = no expansion.
func capabilityExpansion(old, new recipehub.PluginCapabilities) []string {
	var grew []string
	boolGrew := func(label string, o, n bool) {
		if !o && n {
			grew = append(grew, label)
		}
	}
	boolGrew("network", old.Network, new.Network)
	boolGrew("read_project", old.ReadProject, new.ReadProject)
	boolGrew("write_project", old.WriteProject, new.WriteProject)
	boolGrew("read_support", old.ReadSupport, new.ReadSupport)
	boolGrew("write_support", old.WriteSupport, new.WriteSupport)
	boolGrew("read_home", old.ReadHome, new.ReadHome)
	boolGrew("write_home", old.WriteHome, new.WriteHome)
	oldSet := func(xs []string) map[string]bool {
		m := map[string]bool{}
		for _, x := range xs {
			m[x] = true
		}
		return m
	}
	oe, on := oldSet(old.Exec), oldSet(old.Env)
	for _, x := range new.Exec {
		if !oe[x] {
			grew = append(grew, "exec:"+x)
		}
	}
	for _, x := range new.Env {
		if !on[x] {
			grew = append(grew, "env:"+x)
		}
	}
	return grew
}

func pluginsInstall(cmd *cobra.Command, args []string) int {
	if len(args) >= 1 {
		if o, ok := officialByName(args[0]); ok {
			return pluginsInstallOfficial(cmd, o, args)
		}
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: plugins install <name>")
		return 2
	}
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	slug := args[0]
	var d pluginDetail
	if err := registryRequest("GET", base+"/v1/plugins/"+slug+"/install", "", nil, &d); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// SECURITY: the server-returned slug becomes a filesystem path, so a
	// malicious/compromised registry (or a plain-HTTP MITM) must NOT be able to
	// return a path-traversing or mismatched slug. Require it to (a) equal the
	// slug the user asked for and (b) be its own sanitized form -- no `/`, no
	// `..`. Without this a returned slug like "x/../../../.zshrc" would write an
	// 0755 file outside the plugin dir. (Review finding, 2026-07.)
	if d.Slug != slug || recipehub.SanitizeSlug(d.Slug) != d.Slug {
		fmt.Fprintf(os.Stderr, "commandem: registry returned an unexpected plugin name %q for request %q; refusing.\n", d.Slug, slug)
		return 1
	}

	// Client-side integrity: recompute sha256 over the received script and
	// compare to the registry's pinned value. (Defends transit corruption and
	// a confused registry; NOT a registry that lies consistently -- honesty.)
	sum := sha256.Sum256([]byte(d.Script))
	if hex.EncodeToString(sum[:]) != d.SHA256 {
		fmt.Fprintln(os.Stderr, "commandem: sha256 mismatch between received script and the registry's pinned value; refusing.")
		return 1
	}
	if err := recipehub.ValidatePluginContent(d.Manifest, d.Script); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid registry plugin descriptor: %v; refusing.\n", err)
		return 1
	}
	if d.Manifest.Name != d.Slug || d.Manifest.Version != d.Version {
		fmt.Fprintln(os.Stderr, "commandem: registry plugin manifest does not match the selected name/version; refusing.")
		return 1
	}
	// Pin: if the caller (the app's review sheet) reviewed a specific version +
	// sha, refuse to install anything else -- closes the review->install TOCTOU
	// where a newer version could be approved in between.
	if wantVer, _ := cmd.Flags().GetString("version"); wantVer != "" && wantVer != d.Version {
		fmt.Fprintf(os.Stderr, "commandem: registry served v%s but you pinned v%s; refusing (re-review).\n", d.Version, wantVer)
		return 1
	}
	if wantSHA, _ := cmd.Flags().GetString("expect-sha"); wantSHA != "" && wantSHA != d.SHA256 {
		fmt.Fprintf(os.Stderr, "commandem: registry served a different build than you reviewed (sha mismatch); refusing.\n")
		return 1
	}
	if verbShadowed(d.Slug) {
		fmt.Fprintf(os.Stderr, "commandem: %q is a built-in commandem verb; a plugin by that name would never dispatch. Refusing.\n", d.Slug)
		return 1
	}

	prev, isUpdate := loadPluginLock().Plugins[d.Slug]
	yes, _ := cmd.Flags().GetBool("yes")
	acceptCaps, _ := cmd.Flags().GetBool("accept-capabilities")

	printPluginDetail(d)

	if isUpdate {
		fmt.Printf("\nUPDATE: %s v%s -> v%s\n", d.Slug, prev.Version, d.Version)
		if grew := capabilityExpansion(prev.Caps, d.Manifest.Caps); len(grew) > 0 {
			fmt.Println("\n*** CAPABILITY CHANGES (this update asks for MORE than the installed version) ***")
			for _, g := range grew {
				fmt.Printf("  + %s\n", g)
			}
			if !acceptCaps {
				// A scripted --yes habit must stop exactly here: an unattended
				// --yes cannot have seen the expansion.
				fmt.Fprintln(os.Stderr, "\ncommandem: capability expansion requires an explicit --accept-capabilities (a plain --yes is not enough).")
				return 1
			}
		}
	}

	fmt.Println("\nThis executable will run with your user account's full permissions" +
		" (network access is denied by the runtime when the manifest declares network = false).")
	if !yes {
		fmt.Print("Install? [y/N] ")
		if !confirmYes() {
			fmt.Println("Aborted.")
			return 1
		}
	}

	dir := pluginDir()
	if err := os.MkdirAll(filepath.Join(dir, "manifests"), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	scriptPath := filepath.Join(dir, pluginPrefix+d.Slug)
	if err := store.WriteAtomic(scriptPath, []byte(d.Script), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// WriteAtomic does not chmod an existing inode's replacement mode on some
	// paths; assert the exec bit explicitly.
	_ = os.Chmod(scriptPath, 0o755)
	// Manifest sidecar: provenance/debugging convenience (the LOCKFILE is the
	// exec-policy authority).
	var mb strings.Builder
	if err := toml.NewEncoder(&mb).Encode(d.Manifest); err == nil {
		_ = store.WriteAtomic(filepath.Join(dir, "manifests", d.Slug+".toml"), []byte(mb.String()), 0o644)
	}

	if err := mutatePluginLock(func(l *pluginLock) {
		l.Plugins[d.Slug] = pluginLockEntry{
			Version: d.Version, SHA256: d.SHA256, Submitter: d.Submitter, Registry: base,
			InstalledAt: time.Now().UTC(), Interpreter: d.Manifest.Interpreter, Caps: d.Manifest.Caps,
		}
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: installed %s v%s. Run it: commandem %s\n", d.Slug, d.Version, d.Slug)
	return 0
}

func pluginsRemove(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: plugins remove <name>")
		return 2
	}
	name := args[0]
	if _, ok := loadPluginLock().Plugins[name]; !ok {
		if findPlugin(name) != "" {
			fmt.Fprintf(os.Stderr, "commandem: %q is hand-dropped (not marketplace-managed); remove it yourself: %s\n",
				name, findPlugin(name))
			return 1
		}
		fmt.Fprintf(os.Stderr, "commandem: no installed plugin %q.\n", name)
		return 1
	}
	// Remove whichever brand the file carries (new installs are commandem-<name>;
	// a legacy polaris-<name> stays removable).
	_ = os.Remove(filepath.Join(pluginDir(), pluginPrefix+name))
	_ = os.Remove(filepath.Join(pluginDir(), legacyPluginPrefix+name))
	_ = os.Remove(filepath.Join(pluginDir(), "manifests", name+".toml"))
	if err := mutatePluginLock(func(l *pluginLock) { delete(l.Plugins, name) }); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: removed %s.\n", name)
	return 0
}

func pluginsPublish(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: plugins publish <file.plugin>")
		return 2
	}
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	raw, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Fail fast locally: same parser the server runs.
	manifest, _, err := recipehub.ParsePluginArtifact(string(raw))
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if verbShadowed(manifest.Name) {
		fmt.Fprintf(os.Stderr, "commandem: %q is a built-in commandem verb; pick another plugin name.\n", manifest.Name)
		return 1
	}
	submitter, _ := cmd.Flags().GetString("submitter")
	tokens := loadPluginTokens()
	body := map[string]string{"raw": string(raw), "submitter": submitter, "token": tokens[manifest.Name]}
	var res struct {
		Slug         string                  `json:"slug"`
		Version      string                  `json:"version"`
		Status       string                  `json:"status"`
		Lint         []recipehub.LintFinding `json:"lint"`
		PublishToken string                  `json:"publish_token"`
	}
	if err := registryRequest("POST", base+"/v1/plugins", "", body, &res); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: submitted %s v%s (%s). It's pending moderation before it's installable.\n",
		res.Slug, res.Version, res.Status)
	for _, f := range res.Lint {
		fmt.Printf("  lint [%s] line %d: %s (%s)\n", strings.ToUpper(f.Severity), f.Line, f.Match, f.Note)
	}
	if res.PublishToken != "" {
		tokens[res.Slug] = res.PublishToken
		if err := savePluginTokens(tokens); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: could not store the publish token: %v\n", err)
		}
		fmt.Println("\nYour PUBLISH TOKEN for this name (shown once, stored in " + pluginTokenPath() + "):")
		fmt.Println("  " + res.PublishToken)
		fmt.Println("Updates to this name require it. Lost tokens can be rekeyed by the registry admin.")
	}
	return 0
}

func pluginsInit(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: plugins init <name>")
		return 2
	}
	name := args[0]
	path := name + ".plugin"
	if _, err := os.Stat(path); err == nil {
		fmt.Fprintf(os.Stderr, "commandem: %s already exists.\n", path)
		return 1
	}
	scaffold := `+++
schema = 1
name = "` + name + `"
version = "0.1.0"
description = "One line: what does this plugin do?"
interpreter = "/bin/bash"
platforms = ["darwin"]

[capabilities]
# Declare honestly -- the moderator and every installer read these.
# network=false is ENFORCED (the runtime denies network); the rest is disclosure.
network = false
read_project = false
write_project = false
# exec = ["git"]        # external commands you shell out to
# env = ["MY_TOKEN"]    # env vars you need beyond the contract below
+++
#!/bin/bash
# Polaris plugin contract (set by the dispatcher):
#   COMMANDEM_PLUGIN=1
#   COMMANDEM_SUPPORT_DIR  commandem state dir
#   COMMANDEM_REGISTRY_DIR the project registry dir
#   COMMANDEM_BIN          path to the commandem binary (call verbs via "$COMMANDEM_BIN")
set -euo pipefail

echo "hello from ` + name + `"
`
	if err := os.WriteFile(path, []byte(scaffold), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: scaffolded %s. Develop it locally (copy to %s/polaris-%s to test),\nthen publish: commandem plugins publish %s --registry <url>\n",
		path, pluginDir(), name, path)
	return 0
}

func pluginsVerify() int {
	lock := loadPluginLock()
	if len(lock.Plugins) == 0 {
		fmt.Println("No marketplace-managed plugins to verify.")
		return 0
	}
	names := make([]string, 0, len(lock.Plugins))
	for n := range lock.Plugins {
		names = append(names, n)
	}
	sort.Strings(names)
	bad := 0
	for _, n := range names {
		e := lock.Plugins[n]
		path := filepath.Join(pluginDir(), pluginPrefix+n)
		if _, statErr := os.Stat(path); statErr != nil {
			path = filepath.Join(pluginDir(), legacyPluginPrefix+n)
		}
		data, err := os.ReadFile(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			fmt.Printf("  %-22s MISSING (locked v%s)\n", n, e.Version)
			bad++
		case err != nil:
			fmt.Printf("  %-22s unreadable: %v\n", n, err)
			bad++
		default:
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) == e.SHA256 {
				fmt.Printf("  %-22s ok (v%s)\n", n, e.Version)
			} else {
				fmt.Printf("  %-22s HASH MISMATCH: on-disk bytes differ from the installed v%s. Reinstall or remove it.\n", n, e.Version)
				bad++
			}
		}
	}
	if bad > 0 {
		fmt.Printf("\n%d plugin(s) failed verification.\n", bad)
		return 1
	}
	return 0
}

// pluginsListFeatured lists the builtin featured plugins with their install
// state. Installed script plugins that are featured keep the frozen list rows.
func pluginsListFeatured(cmd *cobra.Command, names []string, lock pluginLock) int {
	featured := mergeFeatured(nil)
	rows := composeCatalog(nil, "", featured, true)
	isFeat := map[string]bool{}
	for _, s := range featured {
		isFeat[s] = true
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		type row struct {
			Name    string `json:"name"`
			Managed bool   `json:"managed"`
			Version string `json:"version,omitempty"`
			SHA256  string `json:"sha256,omitempty"`
		}
		inst := []row{}
		for _, n := range names {
			if e, ok := lock.Plugins[n]; ok && isFeat[n] {
				inst = append(inst, row{Name: n, Managed: true, Version: e.Version, SHA256: e.SHA256})
			}
		}
		return emitJSON(map[string]any{"dir": pluginDir(), "plugins": inst, "count": len(inst), "featured": rows})
	}
	fmt.Println("commandem: featured plugins")
	fmt.Println()
	for _, r := range rows {
		state := "not installed"
		if r.Installed {
			state = "installed"
		}
		fmt.Printf("  %-22s v%-8s %-14s %s\n", r.Slug, r.Version, state, r.Manifest.Description)
	}
	fmt.Println("\nInstall: commandem plugins install <name>")
	return 0
}

func pluginsShowOfficial(cmd *cobra.Command, o officialPlugin) int {
	row := officialRow(o, true)
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"plugin": row, "commit": o.Commit, "archive_sha256": o.ArchiveSHA, "archive_url": o.ArchiveURL})
	}
	fmt.Printf("Third-party plugin %q v%s (by %s)\n%s\n\nUpstream commit: %s\nArchive: %s\nArchive SHA-256 (pinned): %s\n",
		o.Slug, o.Version, o.Author, o.Description, o.Commit, o.ArchiveURL, o.ArchiveSHA)
	fmt.Println("Installing fetches and verifies the bundle only. Turning it on is a separate, owner-confirmed step per project (Off, Check or Clean).")
	return 0
}

// pluginsOfficial prints the pinned upstream catalog. It is offline (no
// registry call) and is what the website build reads, so the storefront and
// the app list the same pinned entries from one Go source of truth.
func pluginsOfficial(cmd *cobra.Command) int {
	type item struct {
		Slug        string `json:"slug"`
		Title       string `json:"title"`
		Author      string `json:"author"`
		Version     string `json:"version"`
		Description string `json:"description"`
		Commit      string `json:"commit"`
		ArchiveURL  string `json:"archive_url"`
		ArchiveSHA  string `json:"archive_sha256"`
		Featured    bool   `json:"featured"`
	}
	feat := map[string]bool{}
	for _, s := range builtinFeatured {
		feat[s] = true
	}
	items := make([]item, 0, len(officialPlugins))
	for _, o := range officialPlugins {
		items = append(items, item{o.Slug, o.Title, o.Author, o.Version, o.Description, o.Commit, o.ArchiveURL, o.ArchiveSHA, feat[o.Slug]})
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"official": items, "count": len(items)})
	}
	for _, it := range items {
		fmt.Printf("  %-22s v%-8s %s\n", it.Slug, it.Version, it.Description)
	}
	fmt.Println("\nInstall: commandem plugins install <name>   Details: commandem plugins show <name>")
	return 0
}
