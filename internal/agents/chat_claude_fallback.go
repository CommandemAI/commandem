package agents

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Mission m-7d8da19f task 4: Claude chat's --fallback-model ("Enable automatic
// fallback to specified model(s) when the default model is overloaded or not
// available", claude --help). Default off. The model comes from the per-spawn
// ChatOpts.FallbackModel (the app's preference) or the owner's policy.toml
// [claude_chat] fallback_model; the per-spawn value wins. It is disclosed at
// spawn, and claude's own refusal of a fallback equal to the main model is
// answered by skipping the flag, with a notice.

// claudeFallbackExtras returns the argv to append and the spawn notices.
func claudeFallbackExtras(opts ChatOpts) (args, notices []string) {
	model, ok := policy.NormalizeFallbackModel(opts.FallbackModel)
	if !ok {
		return nil, []string{"Fallback model ignored: the value is not a plain model name."}
	}
	if model == "" {
		var note string
		model, note = policy.ClaudeChatFallbackModel()
		if note != "" {
			notices = append(notices, "Fallback model off: "+note+".")
		}
	}
	if model == "" {
		return nil, notices
	}
	primary := strings.TrimSpace(opts.Model)
	for _, m := range strings.Split(model, ",") {
		if primary != "" && primary != "default" && m == primary {
			return nil, append(notices, "Fallback model skipped: "+m+" is the same as this chat's model.")
		}
	}
	return []string{"--fallback-model", model}, append(notices,
		"Fallback model on: if "+modelLabel(primary)+" is overloaded or unavailable, Claude switches to "+
			strings.ReplaceAll(model, ",", ", then ")+" (--fallback-model).")
}

func modelLabel(primary string) string {
	if primary == "" || primary == "default" {
		return "the default model"
	}
	return primary
}
