package main

// Chat tab Persona (Mission m-c34c201d): the desktop client exports
// COMMANDEM_CHAT_PERSONA=<definition slug> for a tab that picked a persona.
// The slug resolves against the project's own .commandem/agents definitions
// first, then the built-in templates, and is delivered to claude through
// agents.ChatOpts.Persona. Env-only on purpose, the same skew-safe pattern as
// the approval and role fields: an older binary ignores an unknown variable
// but would reject an unknown flag. An unresolvable slug degrades to no persona
// with a stderr note, never a failed chat.

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentdef/compile"
	agentdeftemplates "github.com/CommandemAI/commandem/internal/agentdef/templates"
	"github.com/CommandemAI/commandem/internal/agents"
)

const chatPersonaEnv = "COMMANDEM_CHAT_PERSONA"

// resolveChatPersona loads the definition named by slug. A project definition
// shadows a built-in template of the same slug.
func resolveChatPersona(workingDir, slug string) (*agents.ChatPersona, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, nil
	}
	if !agentdef.IsSlug(slug) {
		return nil, fmt.Errorf("invalid persona slug %q", slug)
	}
	var def agentdef.Definition
	if workingDir != "" {
		if doc, err := agentdef.OpenProject(workingDir).LoadProject(slug); err == nil {
			def = doc.Definition
		}
	}
	if def.Slug == "" {
		doc, err := agentdeftemplates.Store().LoadTemplate(slug)
		if err != nil {
			return nil, fmt.Errorf("persona %q not found in the project or the built-in templates", slug)
		}
		def = doc.Definition
	}
	return &agents.ChatPersona{
		Slug:   def.Slug,
		Name:   def.Name,
		Role:   string(agentdef.PersonaRoleOf(def)),
		System: def.System,
		Tools:  compile.ClaudeBuiltinTools(def),
	}, nil
}

// chatPersonaFromEnv is the chat verb's seam: env -> persona, with a stderr
// note (and no persona) when it cannot be resolved.
func chatPersonaFromEnv(workingDir string) *agents.ChatPersona {
	p, err := resolveChatPersona(workingDir, os.Getenv(chatPersonaEnv))
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: chat persona ignored: %v\n", err)
		return nil
	}
	return p
}
