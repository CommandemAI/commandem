package main

// The skill registry CLIENT: publish a skill package to the marketplace and
// search the published set. Mirrors the recipe client (registry.go); the shared
// helpers (resolveRegistryURL / registryRequest / resolveGitHubToken) are reused
// so identity + transport behave identically across kinds.

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/recipehub"
)

// skillPublish submits a skill package (a dir with SKILL.md, optional eval.toml)
// to the registry, GitHub-verified by default. It lands PENDING until moderated.
func skillPublish(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: skills publish <skill-dir>")
		return 2
	}
	base, err := resolveRegistryURL(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	dir := args[0]
	md, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %s has no SKILL.md (not a skill package)\n", dir)
		return 1
	}
	// eval.toml is optional but is the measured-DB entry gate -- warn when absent.
	eval, _ := os.ReadFile(filepath.Join(dir, "eval.toml"))
	if len(strings.TrimSpace(string(eval))) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: note: no eval.toml -- this skill can't be measured (no verdict, ranks below measured skills).")
	}
	name, _ := cmd.Flags().GetString("as")
	if name == "" {
		name = filepath.Base(strings.TrimRight(dir, string(os.PathSeparator)))
	}
	submitter, _ := cmd.Flags().GetString("submitter")
	bearer := ""
	if anon, _ := cmd.Flags().GetBool("anonymous"); !anon {
		if tok, err := resolveGitHubToken(cmd); err != nil {
			fmt.Fprintf(os.Stderr,
				"commandem: GitHub sign-in unavailable (%v); publishing UNVERIFIED. Set COMMANDEM_GITHUB_CLIENT_ID or pass --anonymous --submitter <handle>.\n", err)
		} else {
			bearer = tok
		}
	}

	var e recipehub.SkillEntry
	body := map[string]string{
		"name": name, "skill_md": string(md), "eval": string(eval), "submitter": submitter,
	}
	if err := registryRequest("POST", base+"/v1/skills", bearer, body, &e); err != nil {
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
	fmt.Printf("commandem: submitted skill %q (%s)%s. Pending moderation before it's installable.\n", e.Slug, e.Status, who)
	return 0
}

// skillSearch lists published skills, MEASURED-FIRST (the registry sorts a
// confirmed HELPS above unmeasured), showing each verdict inline.
func skillSearch(cmd *cobra.Command, args []string) int {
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
		Skills []recipehub.SkillEntry `json:"skills"`
		Count  int                    `json:"count"`
	}
	endpoint := base + "/v1/skills"
	if q != "" {
		endpoint += "?q=" + url.QueryEscape(q)
	}
	if err := registryRequest("GET", endpoint, "", nil, &res); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"registry": base, "skills": res.Skills, "count": res.Count})
	}
	if res.Count == 0 {
		fmt.Println("No published skills match.")
		return 0
	}
	for _, e := range res.Skills {
		fmt.Printf("  %-26s %4d↓  %-14s  %s\n", e.Slug, e.Downloads, skillVerdictLabel(e.Verdict), e.Description)
	}
	fmt.Printf("\nInstall one: commandem skills install <slug>\n")
	return 0
}

// skillVerdictStaleAfter is the re-measure cadence (phase 296c): a verdict is
// model-relative and models churn, so an aged measurement is an honest
// "re-measure me" flag, not a permanent badge. 90 days roughly tracks the
// model-release cadence. Display-only: the verdict is never dropped (stale
// data beats no data -- it just says so).
const skillVerdictStaleAfter = 90 * 24 * time.Hour

// skillVerdictLabel renders a compact, honest verdict cell for the search list.
func skillVerdictLabel(v *recipehub.SkillVerdict) string {
	if v == nil {
		return "unmeasured"
	}
	sign := "+"
	if v.Delta < 0 {
		sign = ""
	}
	label := v.Verdict
	if v.Verdict == "HELPS" {
		label = fmt.Sprintf("HELPS %s%.0fpt", sign, v.Delta)
	}
	// Staleness names BOTH what it was measured on and that it's due again --
	// self-describing output, per the causal-design directive.
	if !v.MeasuredAt.IsZero() && time.Since(v.MeasuredAt) > skillVerdictStaleAfter {
		model := v.Model
		if model == "" {
			model = "unknown model"
		}
		label += fmt.Sprintf(" [stale %s, %s: re-measure]", v.MeasuredAt.Format("2006-01"), model)
	}
	return label
}
