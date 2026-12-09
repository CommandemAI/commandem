package policy

import (
	"os"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// ClaudeChatFallbackModel is the owner's preference for Claude chat's
// --fallback-model, read from the GLOBAL policy.toml only (the confined agent
// cannot write it, and a project file is never consulted):
//
//	[claude_chat]
//	fallback_model = "sonnet"        # one model or a comma-separated list; unset = off
//
// Claude switches to the fallback when the primary model is overloaded or
// unavailable. Default off. A value that is not a plain model name is refused
// and the note says so; it never reaches an argv.
func ClaudeChatFallbackModel() (model, note string) {
	b, err := os.ReadFile(GlobalPath())
	if err != nil {
		if !os.IsNotExist(err) {
			return "", "global policy cannot be read; the Claude fallback model stays off"
		}
		return "", ""
	}
	var f struct {
		ClaudeChat struct {
			FallbackModel string `toml:"fallback_model"`
		} `toml:"claude_chat"`
	}
	if err := toml.Unmarshal(b, &f); err != nil {
		return "", "global policy is invalid TOML; the Claude fallback model stays off"
	}
	model, ok := NormalizeFallbackModel(f.ClaudeChat.FallbackModel)
	if !ok {
		return "", "ignored an invalid claude_chat fallback_model; the Claude fallback model stays off"
	}
	return model, ""
}

var fallbackModelPart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\[\]-]{0,63}$`)

// NormalizeFallbackModel trims a model or comma-separated list and reports
// whether every part is a plain model name. "" is valid and means off.
func NormalizeFallbackModel(value string) (string, bool) {
	var parts []string
	for _, p := range strings.Split(value, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if !fallbackModelPart.MatchString(p) {
			return "", false
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ","), true
}
