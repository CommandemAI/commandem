package main

// `polaris auto-triage` runs a diagnostic Claude session on projects
// in the attention bucket. DRY-RUN by default (never calls Claude
// without --execute). Budget-capped to limit quota draw per invocation.

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/example-org/private-repo/internal/snapshot"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/claudebin"
	"github.com/example-org/private-repo/internal/rules"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// triageCandidate is a project eligible for auto-triage.
type triageCandidate struct {
	Name       string
	WorkingDir string
	Reason     string // why it's in the attention bucket
}

func cmdAutoTriage(args []string) int {
	fs := flag.NewFlagSet("auto-triage", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris auto-triage [--execute] [--budget N] [<pattern>]")
		fmt.Fprintln(fs.Output(),
			"  Run a diagnostic Claude session on attention-bucket projects.")
		fmt.Fprintln(fs.Output(),
			"  Default: dry-run (shows which projects would be triaged).")
		fs.PrintDefaults()
	}
	execute := fs.Bool("execute", false, "Actually call Claude for diagnosis (costs quota).")
	budget := fs.Int("budget", 3, "Maximum number of projects to triage per run.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *budget < 1 {
		*budget = 1
	}

	// Validate claude is available before gathering candidates.
	if *execute {
		if claudebin.Path() == "" {
			fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg)
			return 1
		}
	}

	positional := fs.Args()
	var pattern string
	if len(positional) == 1 {
		pattern = positional[0]
	} else if len(positional) > 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris auto-triage` takes at most one pattern argument.")
		return 2
	}

	candidates, err := gatherTriageCandidates(pattern)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	if len(candidates) == 0 {
		fmt.Println("No projects in the attention bucket to triage.")
		return 0
	}

	// Apply budget cap.
	if len(candidates) > *budget {
		candidates = candidates[:*budget]
	}

	if !*execute {
		fmt.Printf("Projects to triage (%d):\n\n", len(candidates))
		for _, c := range candidates {
			fmt.Printf("  %s\n", c.Name)
			fmt.Printf("    Reason: %s\n", c.Reason)
			fmt.Printf("    Prompt: %s\n\n", buildTriagePrompt(c))
		}
		costPerProject := 0.02
		fmt.Printf("Add --execute to run diagnosis (budget: %d projects, "+
			"estimated cost: ~$%.2f)\n", len(candidates),
			costPerProject*float64(len(candidates)))
		return 0
	}

	// Execute: run Claude on each candidate.
	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	for _, c := range candidates {
		fmt.Printf("Triaging %s...\n", c.Name)
		result, err := runTriageClaude(ctx, c)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  Error: %v\n\n", err)
			continue
		}
		fmt.Printf("  Diagnosis: %s\n\n", result)

		// Store the suggestion in project notes.
		if err := appendTriageNote(c.Name, result); err != nil {
			fmt.Fprintf(os.Stderr,
				"  Warning: could not save note: %v\n", err)
		}
	}
	return 0
}

// gatherTriageCandidates collects attention-bucket projects. If pattern
// is non-empty, only the matched project is returned (if it's in
// attention).
func gatherTriageCandidates(pattern string) ([]triageCandidate, error) {
	if pattern != "" {
		return gatherSingleCandidate(pattern)
	}
	return gatherAllCandidates()
}

func gatherSingleCandidate(pattern string) ([]triageCandidate, error) {
	p, code := resolveProject(pattern)
	if p == nil {
		return nil, fmt.Errorf("resolve failed (exit %d)", code)
	}
	bucket := rules.Bucket(*p)
	if bucket != "attention" {
		return nil, fmt.Errorf("%s is not in the attention bucket (bucket: %s)",
			p.Name, bucket)
	}
	return []triageCandidate{{
		Name:       p.Name,
		WorkingDir: p.WorkingDir,
		Reason:     rules.Suggest(*p),
	}}, nil
}

func gatherAllCandidates() ([]triageCandidate, error) {
	ctx := context.Background()
	snap, err := snapshot.Fetch(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch status: %w", err)
	}

	st, serr := loadState()
	if serr != nil {
		fmt.Fprintf(os.Stderr, "polaris: warning: state load failed; ack/snooze muting disabled: %v\n", serr)
	}
	if st == nil {
		st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	now := time.Now()

	var candidates []triageCandidate
	for _, p := range snap.Projects {
		if muted, _ := isMuted(p, st, now); muted {
			continue
		}
		if rules.Bucket(p) != "attention" {
			continue
		}
		candidates = append(candidates, triageCandidate{
			Name:       p.Name,
			WorkingDir: p.WorkingDir,
			Reason:     rules.Suggest(p),
		})
	}
	return candidates, nil
}

// buildTriagePrompt constructs the diagnostic prompt for one project.
func buildTriagePrompt(c triageCandidate) string {
	return fmt.Sprintf(
		"This project needs attention because: %s. "+
			"Diagnose the issue and suggest a concrete next step in 2-3 sentences.",
		c.Reason)
}

// runTriageClaude spawns `claude -p` in the project's working dir.
func runTriageClaude(ctx context.Context, c triageCandidate) (string, error) {
	bin := claudebin.Path()
	if bin == "" {
		return "", errors.New(claudebin.NotFoundMsg)
	}
	prompt := buildTriagePrompt(c)
	cmd := exec.CommandContext(ctx, bin,
		"-p",
		"--output-format", "text",
		"--max-tokens", "500",
		prompt,
	)
	cmd.Dir = c.WorkingDir
	cmd.Env = claudeEnvForTriage()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("claude failed: %s", msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// appendTriageNote stores the triage result in the project's notes.
func appendTriageNote(projectName, result string) error {
	notesDir := support.Path("notes")
	if notesDir == "" {
		return errors.New("could not resolve support directory")
	}
	slug := slugFromName(projectName)
	path := notesDir + "/" + slug + ".md"
	ts := time.Now().Format("2006-01-02 15:04")
	line := fmt.Sprintf("- [%s] [auto-triage] %s", ts, result)
	return store.AppendLine(path, []byte(line), 0o644)
}

// claudeEnvForTriage strips nested-session markers (same as agents).
func claudeEnvForTriage() []string {
	src := os.Environ()
	out := make([]string, 0, len(src))
	for _, kv := range src {
		drop := false
		for _, v := range []string{"CLAUDECODE", "CLAUDE_CODE_SSE_PORT"} {
			if strings.HasPrefix(kv, v+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return claudebin.EnsurePATH(out)
}
