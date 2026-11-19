// Package grokmodels reads the model list the installed Grok CLI reports
// (`grok models`). It is read-only discovery: nothing here invents a model,
// and an unreadable answer is the explicit "unknown" state, never a guess.
package grokmodels

import (
	"bytes"
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/grokbin"
)

const (
	StateReady   = "ready"
	StateUnknown = "unknown"
)

// Catalog is the honest result of one discovery attempt.
type Catalog struct {
	State   string   `json:"state"`
	Models  []string `json:"models"`
	Default string   `json:"default,omitempty"`
	// Reason says why the state is unknown (never raw provider output).
	Reason string `json:"reason,omitempty"`
}

var modelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

func unknown(reason string) Catalog {
	return Catalog{State: StateUnknown, Models: []string{}, Reason: reason}
}

// Parse reads `grok models` output. Only lines under "Available models:" that
// start with a valid model id are kept.
func Parse(out string) Catalog {
	var models []string
	def := ""
	inList := false
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "Default model:"):
			def = strings.TrimSpace(strings.TrimPrefix(line, "Default model:"))
			if !modelID.MatchString(def) {
				def = ""
			}
		case strings.HasPrefix(line, "Available models:"):
			inList = true
		case inList && line != "":
			line = strings.TrimLeft(line, "*- \t")
			fields := strings.Fields(line)
			if len(fields) == 0 || len(fields) > 2 || !modelID.MatchString(fields[0]) ||
				(len(fields) == 2 && fields[1] != "(default)") {
				continue
			}
			models = append(models, fields[0])
			if len(fields) > 1 && fields[1] == "(default)" && def == "" {
				def = fields[0]
			}
		}
	}
	if len(models) == 0 {
		return unknown("the Grok CLI did not report a model list")
	}
	found := false
	for _, m := range models {
		found = found || m == def
	}
	if !found {
		def = ""
	}
	return Catalog{State: StateReady, Models: models, Default: def}
}

// Discover runs `grok models` under the given account home ("" means Grok's
// own default state). It never writes and never reads credential files.
func Discover(ctx context.Context, accountHome string) Catalog {
	bin := grokbin.Path()
	if bin == "" {
		return unknown("Grok Build is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "models")
	if accountHome != "" {
		env, err := grokbin.EnvAt(bin, accountHome)
		if err != nil {
			return unknown("the Grok account directory is not usable")
		}
		cmd.Env = env
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return unknown("the Grok CLI could not list models")
	}
	return Parse(stdout.String())
}
