package main

import (
	"github.com/CommandemAI/commandem/internal/safegit"
	"strings"
)

// opLaneTip reads the commit a lane's branch points at right after its run
// returned, so integration can later detect the ref having been repointed.
// Empty on any failure (integration then falls back to reading the ref).
func opLaneTip(project, branch string) string {
	if strings.TrimSpace(branch) == "" {
		return ""
	}
	cfg, err := opResolveRegistryProject(project)
	if err != nil {
		return ""
	}
	out, err := safegit.Command(nil, cfg.WorkingDir, "rev-parse", "--verify", "-q", "refs/heads/"+branch+"^{commit}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
