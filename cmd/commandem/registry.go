package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/githubauth"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/recipehub"
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdRegistry is the recipe-registry surface: `serve` runs the (self-hostable)
// registry service; queue/approve/reject are the admin moderation clients.
func cmdRegistry(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: registry <serve|queue|approve|reject> ...")
		return 2
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "serve":
		return registryServe(cmd)
	case "queue":
		return registryQueue(cmd)
	case "approve":
		return registryModerate(cmd, rest, true)
	case "reject":
		return registryModerate(cmd, rest, false)
	case "rekey":
		return registryRekey(cmd, rest)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown registry subcommand %q (serve|queue|approve|reject|rekey).\n", sub)
		return 2
	}
}

// registryRekey mints a fresh publish token for a plugin slug -- the admin
// recovery path for a publisher's lost token. The old token stops working.
func registryRekey(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: registry rekey <plugin-slug>")
		return 2
	}
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	tok, err := adminToken(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	var res struct {
		Slug         string `json:"slug"`
		PublishToken string `json:"publish_token"`
	}
	if err := registryRequest("POST", base+"/v1/plugins/"+args[0]+"/rekey", tok, nil, &res); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: rekeyed %s. Hand this token to the verified publisher (shown once):\n  %s\n", res.Slug, res.PublishToken)
	return 0
}

func registryServe(cmd *cobra.Command) int {
	listen, _ := cmd.Flags().GetString("listen")
	dir, _ := cmd.Flags().GetString("dir")
	tokenFile, _ := cmd.Flags().GetString("token-file")
	rate, _ := cmd.Flags().GetInt("rate")
	if dir == "" {
		dir = filepath.Join(support.Dir(), "recipe-registry")
	}

	// Admin token: --token-file wins; else COMMANDEM_REGISTRY_ADMIN_TOKEN (the
	// 12-factor path for a container, where secrets arrive as env, not files).
	var admin string
	if tokenFile != "" {
		t, err := readControlToken(tokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		admin = t
	} else if env := strings.TrimSpace(os.Getenv("COMMANDEM_REGISTRY_ADMIN_TOKEN")); env != "" {
		admin = env
	}
	if admin == "" {
		fmt.Fprintln(os.Stderr, "commandem: no admin token (--token-file or COMMANDEM_REGISTRY_ADMIN_TOKEN); moderation endpoints are DISABLED (submit + browse only).")
	}

	trustProxy, _ := cmd.Flags().GetBool("trust-proxy")
	if !trustProxy && strings.TrimSpace(os.Getenv("COMMANDEM_REGISTRY_TRUST_PROXY")) == "1" {
		trustProxy = true
	}
	if trustProxy {
		fmt.Fprintln(os.Stderr, "commandem: --trust-proxy ON: the client IP for rate-limiting comes from CF-Connecting-IP / Fly-Client-IP / the rightmost X-Forwarded-For. This is safe ONLY behind a SINGLE trusted proxy (Cloudflare, Fly, or one appending reverse proxy) that terminates TLS. On a directly-exposed port the header is attacker-controlled and the limiter is spoofable.")
	}

	store, err := recipehub.Open(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// GitHub-verified submitter identity: the server resolves a submit request's
	// bearer token to a verified login via GitHub's /user (no server credentials
	// needed). Only kicks in when a client sends a device-flow token.
	handler := recipehub.Handler(store, admin, rate, trustProxy, githubauth.VerifyToken)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	srv := &http.Server{Addr: listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sc, c := context.WithTimeout(context.Background(), 3*time.Second)
		defer c()
		_ = srv.Shutdown(sc)
	}()
	fmt.Fprintf(os.Stderr, "commandem: recipe registry serving on %s (data: %s)\n", listen, dir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}

// --- shared client plumbing -----------------------------------------------

// resolveRegistryURL reads the registry base URL from --registry or the
// COMMANDEM_RECIPE_REGISTRY env, trimming a trailing slash.
func resolveRegistryURL(cmd *cobra.Command) (string, error) {
	u, _ := cmd.Flags().GetString("registry")
	if u == "" {
		u = os.Getenv("COMMANDEM_RECIPE_REGISTRY")
	}
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	if u == "" {
		// A fresh install had no registry at all and every search failed with
		// "no registry set"; the official marketplace is the default, and
		// --registry or COMMANDEM_RECIPE_REGISTRY still override it.
		u = defaultRegistryURL
	}
	return u, nil
}

// defaultRegistryURL is the official Commandem marketplace (registry.commandem.app,
// moved off Azure in July 2026).
const defaultRegistryURL = "https://registry.commandem.app"

// registryRequest does one JSON request to the registry; decodes into out (may
// be nil). A non-2xx returns the server's error message.
func registryRequest(method, url, bearer string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		// No HTTP response at all: say so in plain words (not a raw Go dial
		// error) and let callers fall back to the builtin catalog.
		return &registryUnreachableError{Base: req.URL.Scheme + "://" + req.URL.Host, Cause: err}
	}
	defer resp.Body.Close()
	// 24 MB: a plugin entry accumulates versions, each carrying raw+script (up
	// to ~512 KB); the admin full-entry view for a long-lived plugin can exceed
	// 1 MB, and a silent truncation would break moderator review.
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if resp.StatusCode >= 300 {
		var e struct{ Error string }
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			return fmt.Errorf("registry: %s (%d)", e.Error, resp.StatusCode)
		}
		return fmt.Errorf("registry returned %d", resp.StatusCode)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func adminToken(cmd *cobra.Command) (string, error) {
	tf, _ := cmd.Flags().GetString("token-file")
	if tf == "" {
		return "", errors.New("--token-file is required for moderation")
	}
	return readControlToken(tf)
}

// --- admin moderation clients ---------------------------------------------

func registryQueue(cmd *cobra.Command) int {
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	tok, err := adminToken(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	var res struct {
		Recipes []recipehub.Entry `json:"recipes"`
		Count   int               `json:"count"`
	}
	if err := registryRequest("GET", base+"/v1/queue", tok, nil, &res); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	var pres struct {
		Plugins []recipehub.PendingPlugin `json:"plugins"`
		Count   int                       `json:"count"`
	}
	// Best-effort: an older (recipe-only) registry has no /v1/plugins-queue, so
	// a failure here must not sink the recipe queue.
	if err := registryRequest("GET", base+"/v1/plugins-queue", tok, nil, &pres); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: (plugin queue unavailable: %v)\n", err)
	}
	var sres struct {
		Skills []recipehub.SkillEntry `json:"skills"`
		Count  int                    `json:"count"`
	}
	// Best-effort like plugins: an older registry has no /v1/skills-queue.
	if err := registryRequest("GET", base+"/v1/skills-queue", tok, nil, &sres); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: (skill queue unavailable: %v)\n", err)
	}
	if res.Count == 0 && pres.Count == 0 && sres.Count == 0 {
		fmt.Println("Moderation queue is empty.")
		return 0
	}
	if res.Count > 0 {
		fmt.Printf("Pending recipes (%d):\n\n", res.Count)
		for _, e := range res.Recipes {
			fmt.Printf("  %-24s by %-14s %s\n", e.Slug, orDash(e.Submitter), e.Recipe.Description)
		}
		fmt.Println()
	}
	if pres.Count > 0 {
		fmt.Printf("Pending plugins (%d) -- EXECUTABLES, review the source:\n\n", pres.Count)
		for _, p := range pres.Plugins {
			red, yellow := 0, 0
			for _, f := range p.Lint {
				if f.Severity == "red" {
					red++
				} else {
					yellow++
				}
			}
			lint := ""
			if red > 0 || yellow > 0 {
				lint = fmt.Sprintf("  [lint: %d red, %d yellow]", red, yellow)
			}
			fmt.Printf("  %-24s v%-8s by %-14s %s%s%s\n", p.Slug, p.Version,
				orDash(p.Submitter), p.Manifest.Description, capsSummary(p.Manifest.Caps), lint)
		}
		fmt.Println()
	}
	if sres.Count > 0 {
		fmt.Printf("Pending skills (%d) -- verdict state shown (unmeasured needs --override-unmeasured to approve):\n\n", sres.Count)
		for _, e := range sres.Skills {
			fmt.Printf("  %-24s by %-14s %-14s %s\n", e.Slug, orDash(e.Submitter),
				skillVerdictLabel(e.Verdict), e.Description)
		}
		fmt.Println()
	}
	fmt.Println("Approve: commandem registry approve <slug> [--plugin --version X.Y.Z | --skill]   Reject: registry reject <slug> --note ...")
	return 0
}

func registryModerate(cmd *cobra.Command, args []string, approve bool) int {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, "commandem: registry %s <slug>\n", map[bool]string{true: "approve", false: "reject"}[approve])
		return 2
	}
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	tok, err := adminToken(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	note, _ := cmd.Flags().GetString("note")
	if isPlugin, _ := cmd.Flags().GetBool("plugin"); isPlugin {
		return registryModeratePlugin(cmd, base, tok, args[0], approve, note)
	}
	if isSkill, _ := cmd.Flags().GetBool("skill"); isSkill {
		return registryModerateSkill(cmd, base, tok, args[0], approve, note)
	}
	var e recipehub.Entry
	body := map[string]any{"approve": approve, "note": note}
	if err := registryRequest("POST", base+"/v1/recipes/"+args[0]+"/moderate", tok, body, &e); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: %s is now %s.\n", e.Slug, e.Status)
	return 0
}

// registryModeratePlugin approves/rejects a plugin version. Deliberately one
// notch tighter than recipes: it fetches the pending version and puts the
// capability box + lint + source IN FRONT OF the moderator, then confirms
// (unless --yes). Red lint findings additionally require --override-lint,
// which the SERVER enforces too.
func registryModeratePlugin(cmd *cobra.Command, base, tok, slug string, approve bool, note string) int {
	version, _ := cmd.Flags().GetString("version")
	overrideLint, _ := cmd.Flags().GetBool("override-lint")
	yes, _ := cmd.Flags().GetBool("yes")

	if approve {
		// Fetch the full entry (admin view) and render the pending version.
		var entry recipehub.PluginEntry
		if err := registryRequest("GET", base+"/v1/plugins/"+slug, tok, nil, &entry); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		var pending *recipehub.PluginVersion
		for i := range entry.Versions {
			v := &entry.Versions[i]
			if v.Status == recipehub.StatusPending && (version == "" || v.Version == version) {
				pending = v
			}
		}
		if pending == nil {
			fmt.Fprintf(os.Stderr, "commandem: no pending version %s of %q.\n", version, slug)
			return 1
		}
		printPluginDetail(pluginDetail{
			Slug: slug, Version: pending.Version, Manifest: pending.Manifest,
			Script: pending.Script, SHA256: pending.SHA256, Lint: pending.Lint,
			Submitter: pending.Submitter,
		})
		fmt.Println("\nApproving publishes this EXECUTABLE to every installer of the registry.")
		if !yes {
			fmt.Print("Approve? [y/N] ")
			if !confirmYes() {
				fmt.Println("Aborted.")
				return 1
			}
		}
	}

	var v recipehub.PluginVersion
	body := map[string]any{"version": version, "approve": approve, "override_lint": overrideLint, "note": note}
	if err := registryRequest("POST", base+"/v1/plugins/"+slug+"/moderate", tok, body, &v); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: plugin %s v%s is now %s.\n", slug, v.Version, v.Status)
	return 0
}

// registryModerateSkill approves/rejects a skill. Approval shows the measured
// state first (the storefront's differentiator IS the verdict), and the
// measured gate is SERVER-enforced: an unmeasured or measured-HURTS skill
// refuses (409) without --override-unmeasured -- the plugin --override-lint
// precedent, so moderation fatigue can't silently stock unmeasured skills.
func registryModerateSkill(cmd *cobra.Command, base, tok, slug string, approve bool, note string) int {
	override, _ := cmd.Flags().GetBool("override-unmeasured")
	if approve {
		var entry recipehub.SkillEntry
		if err := registryRequest("GET", base+"/v1/skills/"+slug, tok, nil, &entry); err == nil {
			fmt.Printf("Skill %q by %s: %s\n", entry.Slug, orDash(entry.Submitter), entry.Description)
			fmt.Printf("Measured state: %s\n", skillVerdictLabel(entry.Verdict))
		}
	}
	var e recipehub.SkillEntry
	body := map[string]any{"approve": approve, "note": note, "override_unmeasured": override}
	if err := registryRequest("POST", base+"/v1/skills/"+slug+"/moderate", tok, body, &e); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: skill %s is now %s.\n", e.Slug, e.Status)
	return 0
}

// --- recipe client verbs (publish / search / install) ---------------------

func recipePublish(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: recipe publish <file.md>")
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
	name, _ := cmd.Flags().GetString("as")
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(args[0]), ".md")
	}
	submitter, _ := cmd.Flags().GetString("submitter")
	// GitHub-verified identity (default): sign in via the device flow so the
	// registry derives a verified login. --anonymous (or no OAuth app configured)
	// falls back to the self-claimed --submitter.
	bearer := ""
	if anon, _ := cmd.Flags().GetBool("anonymous"); !anon {
		if tok, err := resolveGitHubToken(cmd); err != nil {
			fmt.Fprintf(os.Stderr,
				"commandem: GitHub sign-in unavailable (%v); publishing UNVERIFIED. Set COMMANDEM_GITHUB_CLIENT_ID or pass --anonymous --submitter <handle>.\n", err)
		} else {
			bearer = tok
		}
	}

	var e recipehub.Entry
	body := map[string]string{"name": name, "raw": string(raw), "submitter": submitter}
	if err := registryRequest("POST", base+"/v1/recipes", bearer, body, &e); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		if bearer != "" {
			fmt.Fprintln(os.Stderr, "  (if the token expired, re-run with --reauth)")
		}
		return 1
	}
	who := ""
	if e.SubmitterVerified {
		who = fmt.Sprintf(" as verified @%s", e.Submitter)
	} else if e.Submitter != "" {
		who = fmt.Sprintf(" as %s (unverified)", e.Submitter)
	}
	fmt.Printf("commandem: submitted %q (%s)%s. It's pending moderation before it's installable.\n", e.Slug, e.Status, who)
	return 0
}

// resolveGitHubToken returns a GitHub token for verified publishing. Order:
//  1. COMMANDEM_GITHUB_CLIENT_ID set -> the OAuth DEVICE FLOW (a scoped read:user
//     token; the right choice for publishing to a registry you don't control).
//  2. else the local `gh` CLI's token (convenient for your OWN registry -- no
//     OAuth app needed; it is a broader token, so prefer the device flow for
//     an untrusted registry).
//
// An empty return + error means neither is available (caller falls back to
// --anonymous / --submitter).
func resolveGitHubToken(cmd *cobra.Command) (string, error) {
	clientID := strings.TrimSpace(os.Getenv("COMMANDEM_GITHUB_CLIENT_ID"))
	if clientID == "" {
		if out, err := exec.Command("gh", "auth", "token").Output(); err == nil {
			if tok := strings.TrimSpace(string(out)); tok != "" {
				return tok, nil
			}
		}
		return "", errors.New("no COMMANDEM_GITHUB_CLIENT_ID and gh is not authenticated")
	}
	reauth, _ := cmd.Flags().GetBool("reauth")
	if !reauth {
		if tok := cachedGitHubToken(); tok != "" {
			return tok, nil // optimistic; the server verifies + a 401 asks for --reauth
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	d, err := githubauth.StartDeviceFlow(ctx, clientID, "read:user")
	if err != nil {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "commandem: sign in to GitHub -- open %s and enter code: %s\n", d.VerificationURI, d.UserCode)
	tok, err := githubauth.PollToken(ctx, clientID, d)
	if err != nil {
		return "", err
	}
	cacheGitHubToken(tok)
	return tok, nil
}

func githubTokenPath() string { return support.Path("github_token") }

func cachedGitHubToken() string {
	b, _ := os.ReadFile(githubTokenPath())
	return strings.TrimSpace(string(b))
}

func cacheGitHubToken(tok string) {
	_ = os.MkdirAll(support.Dir(), 0o755)
	_ = os.WriteFile(githubTokenPath(), []byte(tok), 0o600)
}

func recipeSearch(cmd *cobra.Command, args []string) int {
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	q := ""
	if len(args) > 0 {
		q = args[0]
	}
	var res struct {
		Recipes []recipehub.Entry `json:"recipes"`
		Count   int               `json:"count"`
	}
	endpoint := base + "/v1/recipes"
	if q != "" {
		endpoint += "?q=" + url.QueryEscape(q)
	}
	if err := registryRequest("GET", endpoint, "", nil, &res); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"registry": base, "recipes": res.Recipes, "count": res.Count})
	}
	if res.Count == 0 {
		fmt.Println("No published recipes match.")
		return 0
	}
	for _, e := range res.Recipes {
		fmt.Printf("  %-24s %4d↓  %s\n", e.Slug, e.Downloads, e.Recipe.Description)
	}
	fmt.Printf("\nInstall one: commandem recipe install <slug>\n")
	return 0
}

func recipeInstall(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: recipe install <slug>")
		return 2
	}
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	var res struct {
		Slug      string        `json:"slug"`
		Raw       string        `json:"raw"`
		Recipe    recipe.Recipe `json:"recipe"`
		Submitter string        `json:"submitter"`
	}
	if err := registryRequest("GET", base+"/v1/recipes/"+args[0]+"/install", "", nil, &res); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if res.Slug != args[0] || res.Slug == "" || recipehub.SanitizeSlug(res.Slug) != res.Slug {
		fmt.Fprintf(os.Stderr, "commandem: registry returned invalid or mismatched recipe slug %q for %q\n", res.Slug, args[0])
		return 1
	}

	// A recipe is a prompt that will drive your coding agent -- show it and
	// confirm before writing it into your library.
	fmt.Printf("Recipe %q", res.Slug)
	if res.Submitter != "" {
		fmt.Printf(" by %s", res.Submitter)
	}
	fmt.Println()
	if res.Recipe.Description != "" {
		fmt.Printf("  %s\n", res.Recipe.Description)
	}
	fmt.Println("\n--- template ---")
	fmt.Println(strings.TrimRight(res.Raw, "\n"))
	fmt.Println("--- end ---")
	fmt.Println("\nThis prompt will drive your coding agent when you run it.")
	if yes, _ := cmd.Flags().GetBool("yes"); !yes {
		fmt.Print("Install into your recipe library? [y/N] ")
		if !confirmYes() {
			fmt.Println("Aborted.")
			return 1
		}
	}
	if err := recipe.SaveUser(res.Slug, res.Raw); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: installed %q. Run it: commandem recipe run %s <project>\n", res.Slug, res.Slug)
	return 0
}
