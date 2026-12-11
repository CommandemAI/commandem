package main

// Chat tab Persona (Mission m-c34c201d): the desktop client exports
// COMMANDEM_CHAT_PERSONA=<definition slug> for a tab that picked a persona.
// The slug resolves against the project's own .commandem/agents definitions
// first, then the built-in templates, and is delivered to claude through
// agents.ChatOpts.Persona. Env-only on purpose, the same skew-safe pattern as
// the approval and role fields: an older binary ignores an unknown variable
// but would reject an unknown flag. An unresolvable slug REFUSES the chat start
// with a plain error: silently running with no persona would let the tab claim
// a posture it does not have.

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentdef/compile"
	agentdeftemplates "github.com/CommandemAI/commandem/internal/agentdef/templates"
	"github.com/CommandemAI/commandem/internal/agents"
)

const chatPersonaEnv = "COMMANDEM_CHAT_PERSONA"

// chatPersonaPromptOnlyEnv, set to "1", delivers only the persona's
// instructions and drops its tool and MCP limits. The app sets it for the
// Admiral chat: the commander template's tools.allow has no sub-agent tool, so
// a limited Admiral could not start the Coordinator or any helper.
const chatPersonaPromptOnlyEnv = "COMMANDEM_CHAT_PERSONA_PROMPT_ONLY"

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
		doc, err := agentdef.OpenProject(workingDir).LoadProject(slug)
		switch {
		case err == nil:
			def = doc.Definition
			noteProjectPersona(workingDir, slug)
		case errors.Is(err, agentdef.ErrNotFound) || errors.Is(err, os.ErrNotExist):
			if wasProjectPersona(workingDir, slug) {
				return nil, fmt.Errorf("persona %q was defined by this project and its file is gone; not substituting the built-in template of the same name", slug)
			}
			// Never project-defined: the built-in template below applies.
		default:
			// A project definition exists but cannot be loaded (malformed, a
			// newer schema, unreadable). Falling back to the built-in of the
			// same slug would start the chat with different instructions and
			// wider tools under the same persona name (audit H4): refuse.
			return nil, fmt.Errorf("persona %q: the project's definition could not be loaded (%v); not substituting the built-in template", slug, err)
		}
	}
	if def.Slug == "" {
		doc, err := agentdeftemplates.Store().LoadTemplate(slug)
		if err != nil {
			return nil, fmt.Errorf("persona %q not found in the project or the built-in templates", slug)
		}
		def = doc.Definition
	}
	set := compile.PersonaTools(def)
	return &agents.ChatPersona{
		Slug:          def.Slug,
		Name:          def.Name,
		Role:          string(agentdef.PersonaRoleOf(def)),
		System:        def.System,
		Tools:         compile.ClaudeBuiltinTools(def),
		Capabilities:  set.Capabilities,
		BashPatterns:  set.BashPatterns,
		LimitDeclared: set.Declared,
		DeclaresMCP:   len(def.MCPServers) > 0,
		MCPAllowed:    mcpNames(def),
		MCPConfig:     claudeMCPConfig(def),
	}, nil
}

// chatPersonaFromEnv is the chat verb's seam: env -> persona. A set but
// unresolvable slug is an error the caller must refuse the start with.
func chatPersonaFromEnv(workingDir string) (*agents.ChatPersona, error) {
	slug := strings.TrimSpace(os.Getenv(chatPersonaEnv))
	p, err := resolveChatPersona(workingDir, slug)
	if err != nil {
		return nil, fmt.Errorf("%w. The chat was not started so it cannot run without the persona the tab shows. Pick Persona > None in the tab menu, or restore the definition", err)
	}
	if p != nil && strings.TrimSpace(os.Getenv(chatPersonaPromptOnlyEnv)) == "1" {
		p.Tools, p.Capabilities, p.BashPatterns = nil, nil, nil
		p.LimitDeclared, p.DeclaresMCP = false, false
		p.MCPAllowed, p.MCPConfig = nil, ""
	}
	return p, nil
}
