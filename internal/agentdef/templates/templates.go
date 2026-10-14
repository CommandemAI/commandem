// Package templates embeds Commandem's built-in commandem.agent templates
// (section 3.2 of docs/design-agent-builder.md). It owns no validation or
// compile logic; it is a read-only payload for internal/agentdef's
// TemplateStore. T1 ships the flagship slice first (D3, coordinator
// decision 2026-10-13): Blank, Deep researcher, and Bug hunter auditor as a
// single claude subagent. The remaining eleven Console-derived templates and
// the Swarm lead template follow in a later unit.
package templates

import (
	"embed"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// FS holds every built-in template at its root (slug.toml), matching the
// shape agentdef.TemplateStore.LoadTemplate expects (fs.FS, path = slug +
// ".toml"). go:embed cannot reach outside this directory, which is also why
// this package lives beside the .toml files rather than in internal/agentdef
// itself.
//
//go:embed *.toml
var FS embed.FS

// Store opens the embedded template set through the shared, read-only
// TemplateStore boundary (internal/agentdef/store.go).
func Store() *agentdef.TemplateStore { return agentdef.OpenTemplates(FS) }
