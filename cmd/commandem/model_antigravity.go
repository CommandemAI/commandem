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

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agymodel"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/modelpool"
)

const (
	antigravityCatalogMaxBytes    = 128 * 1024
	antigravityCatalogMaxRows     = 256
	antigravityDiagnosticMaxBytes = 32 * 1024
)

var antigravityModelSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9._:-]{0,127}$`)

type antigravityModelCatalog struct {
	Agent         string                            `json:"agent"`
	CatalogText   string                            `json:"catalog_text"`
	Models        []string                          `json:"models"`
	ModelLabels   map[string]string                 `json:"model_labels"`
	CatalogStatus string                            `json:"catalog_status"`
	ModelFamilies []agymodel.AntigravityModelFamily `json:"model_families,omitempty"`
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
	result.ModelFamilies = agymodel.AntigravityModelFamilies(models, labels)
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

const antigravityModelHomeFailure = "Could not prepare the Antigravity account home. Check the account setup and try again."

func cmdModelAntigravity(jsonOut bool, profile agentaccount.Profile) int {
	var observed []string
	finish := modelpool.BeginAntigravityCatalogObservation(profile)
	defer func() { finish(observed) }()
	home := profile.RuntimeHome("antigravity")
	if home != "" {
		if err := antigravitybin.EnsureHome(home); err != nil {
			fmt.Fprintln(os.Stderr, antigravityModelHomeFailure)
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
		// Failed catalog probes can emit vendor text on either stream.
		// Classify it locally without copying it to the diagnostic.
		switch {
		case cmd.Err != nil:
			fmt.Fprintln(os.Stderr, antigravitybin.NotFoundMsg)
		case ctx.Err() != nil:
			fmt.Fprintln(os.Stderr, "Antigravity model check timed out. Try again.")
		case antigravitySignedOutText.MatchString(stdout.String() + "\n" + stderr.String()):
			login := "commandem account --agent antigravity login"
			if profile.Managed {
				login += fmt.Sprintf(" %q", profile.Name)
			}
			fmt.Fprintf(os.Stderr, "Antigravity model check needs sign-in. Run %s, then retry.\n", login)
		default:
			fmt.Fprintln(os.Stderr, "Antigravity model check failed. Check the Antigravity CLI setup and try again.")
		}
		return 1
	}
	if stderr.Len() > 0 {
		fmt.Fprintln(os.Stderr, "Antigravity reported a model catalog warning. Check the Antigravity CLI if the catalog looks incomplete.")
	}
	if stderr.overflow {
		fmt.Fprintln(os.Stderr, "Antigravity model diagnostic exceeded the display limit.")
	}
	if stdout.overflow {
		fmt.Fprintln(os.Stderr, "Antigravity model catalog exceeds the 128 KiB limit; no model list was accepted.")
		return 1
	}
	catalog := parseAntigravityModelCatalog(stdout.String())
	if catalog.CatalogStatus == "available" && !stderr.overflow && !antigravitySignedOutText.MatchString(stderr.String()) {
		observed = catalog.Models
	}
	if !jsonOut {
		fmt.Fprint(os.Stdout, stdout.String())
		return 0
	}
	return emitJSON(catalog)
}

// antigravitySignedOutText matches the wording agy prints when its read-only
// `models` probe is refused for lack of a sign-in. It decides only the
// signed_out report; an unmatched failure stays "could not be confirmed".
var antigravitySignedOutText = regexp.MustCompile(`(?i)(sign[ -]?in|log[ -]?in|logged out|not authenticated|unauthenticated|unauthorized|authenticate)`)

// antigravityAccountReport reports sign-in for one Antigravity profile using
// the read-only `agy models` probe under that profile's home: it spends no
// model tokens. ok is false when the state cannot be told (a missing binary, a
// timeout, an unrecognized failure), so the caller never guesses signed_in.
func antigravityAccountReport(ctx context.Context, home, accountName string) (report map[string]any, detail string, ok bool) {
	profile, _ := agentaccount.Resolve("antigravity", accountName)
	var observed []string
	if profile.RuntimeHome("antigravity") == home {
		finish := modelpool.BeginAntigravityCatalogObservation(profile)
		defer func() { finish(observed) }()
	}
	if home != "" {
		if err := antigravitybin.EnsureHome(home); err != nil {
			return nil, antigravityModelHomeFailure, false
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := antigravitybin.CommandAt(ctx, home, "models")
	stdout := antigravityCatalogBuffer{limit: antigravityCatalogMaxBytes}
	stderr := antigravityCatalogBuffer{limit: antigravityDiagnosticMaxBytes}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, "the probe timed out", false
	}
	report = map[string]any{"agent": "antigravity", "name": accountName}
	if runErr == nil && !stdout.overflow {
		if catalog := parseAntigravityModelCatalog(stdout.String()); catalog.CatalogStatus == "available" {
			report["signed_in"] = true
			report["model_count"] = len(catalog.Models)
			if !stderr.overflow && !antigravitySignedOutText.MatchString(stderr.String()) {
				observed = catalog.Models
			}
			return report, "", true
		}
	}
	if antigravitySignedOutText.MatchString(stdout.String() + "\n" + stderr.String()) {
		report["signed_in"] = false
		return report, "", true
	}
	if runErr != nil {
		return nil, runErr.Error(), false
	}
	return nil, "the model list was not in a recognized format", false
}
