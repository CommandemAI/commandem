// Package clitracking describes CLI maintenance targets and reads public
// release metadata. It never launches a CLI, authenticates, or installs one.
package clitracking

import (
	"runtime"
	"strings"
)

type SourceKind string

const (
	SourceNPM         SourceKind = "npm"
	SourcePyPI        SourceKind = "pypi"
	SourceGitHub      SourceKind = "github_release"
	SourceAntigravity SourceKind = "antigravity_manifest"
	SourceNone        SourceKind = "none"
)

// LatestSource identifies an upstream channel, not the version a particular
// package manager will install. Reason explains an intentionally absent URL.
type LatestSource struct {
	Kind    SourceKind
	URL     string
	Channel string
	Package string
	Reason  string
}

// Identity is syntax evidence for a free help probe, not cryptographic vendor
// identity or an authorization to update an executable. Goose's basename is
// shared with pressly/goose, which does not offer these agent commands.
type Identity struct {
	HelpContainsAll []string
}

type Target struct {
	ID           string
	Label        string
	Binary       string
	VersionArgs  []string
	HelpArgs     []string
	Identity     Identity
	LatestSource LatestSource
}

// Registry returns independent values in stable display order. This registry
// is separate from agent engine/model capabilities: gh is a support tool and
// local has no standalone CLI. Listing a target starts no discovery or probe.
func Registry() []Target { return RegistryForPlatform(runtime.GOOS, runtime.GOARCH) }

func Lookup(id string) (Target, bool) {
	return LookupForPlatform(id, runtime.GOOS, runtime.GOARCH)
}

func LookupForPlatform(id, goos, goarch string) (Target, bool) {
	for _, target := range RegistryForPlatform(goos, goarch) {
		if strings.EqualFold(id, target.ID) {
			return target, true
		}
	}
	return Target{}, false
}

// RegistryForPlatform makes unsupported Antigravity platforms explicit. Only
// darwin_arm64 is currently qualified by the official installer/manifest
// observation; an inferred URL for another platform is not evidence it exists.
func RegistryForPlatform(goos, goarch string) []Target {
	npm := func(name string) LatestSource {
		return LatestSource{Kind: SourceNPM, URL: "https://registry.npmjs.org/" + name + "/latest", Channel: "latest", Package: name}
	}
	agy := LatestSource{Kind: SourceNone, Reason: "unsupported_platform"}
	if goos == "darwin" && goarch == "arm64" {
		agy = LatestSource{Kind: SourceAntigravity,
			URL: "https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/darwin_arm64.json", Channel: "darwin_arm64"}
	}
	targets := []Target{
		{ID: "claude", Label: "Claude Code", Binary: "claude", LatestSource: npm("@anthropic-ai/claude-code")},
		{ID: "codex", Label: "OpenAI Codex", Binary: "codex", LatestSource: npm("@openai/codex")},
		{ID: "gemini", Label: "Gemini CLI", Binary: "gemini", LatestSource: npm("@google/gemini-cli")},
		{ID: "grok", Label: "Grok Build", Binary: "grok", LatestSource: npm("@xai-official/grok")},
		{ID: "copilot", Label: "GitHub Copilot CLI", Binary: "copilot", LatestSource: npm("@github/copilot")},
		{ID: "aider", Label: "Aider", Binary: "aider", LatestSource: LatestSource{Kind: SourcePyPI, URL: "https://pypi.org/pypi/aider-chat/json", Channel: "latest", Package: "aider-chat"}},
		{ID: "goose", Label: "Block Goose", Binary: "goose", Identity: Identity{HelpContainsAll: []string{"configure", "session", "recipe"}},
			LatestSource: LatestSource{Kind: SourceGitHub, URL: "https://api.github.com/repos/aaif-goose/goose/releases/latest", Channel: "latest_stable"}},
		{ID: "gh", Label: "GitHub CLI", Binary: "gh", LatestSource: LatestSource{Kind: SourceGitHub, URL: "https://api.github.com/repos/cli/cli/releases/latest", Channel: "latest_stable"}},
		{ID: "antigravity", Label: "Antigravity", Binary: "agy", LatestSource: agy},
		// Meta Muse is installed from a vendor script (dev.meta.ai/install.sh)
		// with no public version feed Commandem has verified, so the latest
		// version is an explicit unknown rather than an invented channel.
		{ID: "muse", Label: "Meta Muse", Binary: "muse", LatestSource: LatestSource{Kind: SourceNone, Reason: "no_public_release_channel"}},
		{ID: "local", Label: "Local", LatestSource: LatestSource{Kind: SourceNone, Reason: "no_standalone_cli"}},
	}
	for i := range targets {
		if targets[i].Binary != "" {
			targets[i].VersionArgs = []string{"--version"}
			targets[i].HelpArgs = []string{"--help"}
		}
		if targets[i].ID == "grok" {
			targets[i].VersionArgs = []string{"version"}
		}
	}
	return targets
}
