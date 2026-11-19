package compile

import "github.com/CommandemAI/commandem/internal/agentdef"

// compileLocal is the "local" engine's compile target. Per the design doc's
// own table (section 2.1), local has no target FILE -- "Compiled at
// dispatch into the system prompt plus the tool schemas Commandem owns (the
// `local` adapter)". That assembly happens at CHAT/RUN time, over the
// resolved model and live provider state neither this definition nor
// `workingDir` carries (internal/agents' chat/dispatch path, a different
// unit's concern) -- so there is nothing this package can write ahead of
// time without inventing a second, divergent prompt-builder.
//
// compileLocal therefore returns an empty Plan: no Files, no Warnings. This
// is not a silent drop -- it is the honest shape for a target that is, by
// design, never a file. It still goes through agentdef.Validate (via
// Compile, its only caller) like every other target, so `--compile --engine
// local` (or `--engine all`) at least confirms the definition itself is
// well-formed before a future dispatch-time consumer reads it.
func compileLocal(def agentdef.Definition, workingDir string) (Plan, error) {
	return Plan{Target: agentdef.CompileLocal}, nil
}
