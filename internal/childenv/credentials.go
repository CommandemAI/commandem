// Package childenv keeps server authority out of implicitly inherited agent
// environments. Provider authentication and policy context remain intact.
package childenv

import "strings"

// WithoutServerTokens returns a copy without Commandem's web dispatch token.
// The server keeps its own environment and configured authentication. This is
// an inheritance boundary, not protection against same-user filesystem/process
// access or explicit owner-provided agent configuration.
func WithoutServerTokens(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if key == "COMMANDEM_WEB_TOKEN" || key == "POLARIS_WEB_TOKEN" {
			continue
		}
		out = append(out, entry)
	}
	return out
}
