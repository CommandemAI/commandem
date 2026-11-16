package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/antigravitybin"
)

const (
	antigravityCatalogMaxBytes    = 128 * 1024
	antigravityCatalogMaxRows     = 256
	antigravityDiagnosticMaxBytes = 32 * 1024
)

var antigravityModelSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9._:-]{0,127}$`)

type antigravityModelCatalog struct {
	Agent         string            `json:"agent"`
	CatalogText   string            `json:"catalog_text"`
	Models        []string          `json:"models"`
	ModelLabels   map[string]string `json:"model_labels"`
	CatalogStatus string            `json:"catalog_status"`
}

// The observed agy1.4.7 catalog is exact slug TAB display-label, one per line;
// its models subcommand refuses --output-format json. Accept only that narrow
// format, not arbitrary whitespace tables. A changed format stays inspectable
// as catalog_text but cannot silently become guessed selectable model IDs.
func parseAntigravityModelCatalog(raw string) antigravityModelCatalog {
	result := antigravityModelCatalog{Agent: "antigravity", CatalogText: strings.TrimSpace(raw),
		Models: []string{}, ModelLabels: map[string]string{}, CatalogStatus: "unrecognized"}
	if !utf8.ValidString(raw) || len(raw) > antigravityCatalogMaxBytes {
		return result
	}
	if strings.TrimSpace(raw) == "" {
		result.CatalogStatus = "empty"
		return result
	}
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if len(lines) > antigravityCatalogMaxRows {
		return result
	}
	models := make([]string, 0, len(lines))
	labels := make(map[string]string, len(lines))
	for _, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if strings.Count(line, "\t") != 1 {
			return result
		}
		slug, label, _ := strings.Cut(line, "\t")
		if !antigravityModelSlug.MatchString(slug) || label == "" || strings.TrimSpace(label) != label || len(label) > 256 || strings.ContainsFunc(label, unicode.IsControl) {
			return result
		}
		if _, exists := labels[slug]; exists {
			return result
		}
		models = append(models, slug)
		labels[slug] = label
	}
	result.Models = models
	result.ModelLabels = labels
	result.CatalogStatus = "available"
	return result
}

// Bound memory while still draining the vendor pipes until its existing
// thirty-second deadline. An oversized response is refused, never reported as
// a complete truncated catalog. stderr is never used as selector input.
type antigravityCatalogBuffer struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

func (b *antigravityCatalogBuffer) Len() int       { return b.buffer.Len() }
func (b *antigravityCatalogBuffer) String() string { return b.buffer.String() }

func (b *antigravityCatalogBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.Len()
	if remaining < len(p) {
		b.overflow = true
	}
	if remaining > len(p) {
		remaining = len(p)
	}
	if remaining > 0 {
		_, _ = b.buffer.Write(p[:remaining])
	}
	return len(p), nil
}

func cmdModelAntigravity(jsonOut bool, home string) int {
	if home != "" {
		if err := antigravitybin.EnsureHome(home); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := antigravitybin.CommandAt(ctx, home, "models")
	stdout := antigravityCatalogBuffer{limit: antigravityCatalogMaxBytes}
	stderr := antigravityCatalogBuffer{limit: antigravityDiagnosticMaxBytes}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Antigravity model check failed: %v\n%s%s", err, stderr.String(), stdout.String())
		return 1
	}
	if stderr.Len() > 0 {
		fmt.Fprint(os.Stderr, stderr.String())
	}
	if stderr.overflow {
		fmt.Fprintln(os.Stderr, "Antigravity model diagnostic exceeded the display limit.")
	}
	if stdout.overflow {
		fmt.Fprintln(os.Stderr, "Antigravity model catalog exceeds the 128 KiB limit; no model list was accepted.")
		return 1
	}
	if !jsonOut {
		fmt.Fprint(os.Stdout, stdout.String())
		return 0
	}
	return emitJSON(parseAntigravityModelCatalog(stdout.String()))
}
