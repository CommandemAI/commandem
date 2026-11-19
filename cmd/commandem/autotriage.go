package main

// `commandem auto-triage` runs a diagnostic Claude session on projects
// in the attention bucket. DRY-RUN by default (never calls Claude
// without --execute). Budget-capped to limit quota draw per invocation.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// triageCandidate is a project eligible for auto-triage.
type triageCandidate struct {
	Name       string
	WorkingDir string
	Reason     string // why it's in the attention bucket
}

func cmdAutoTriage(cmd *cobra.Command, args []string) int {
	execute, _ := cmd.Flags().GetBool("execute")
	budgetStr, _ := cmd.Flags().GetString("budget")
	budget, _ := strconv.Atoi(budgetStr)
	if budget < 1 {
		budget = 1
	}
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")

	// Validate claude is available before gathering candidates.
	if execute {
		if claudebin.Path() == "" {
			fmt.Fprintln(os.Stderr, "commandem: "+claudebin.NotFoundMsg)
			return 1
		}
	}

	var pattern string
	if len(args) == 1 {
		pattern = args[0]
	} else if len(args) > 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem auto-triage` takes at most one pattern argument.")
		return 2
	}

	candidates, err := gatherTriageCandidates(pattern)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// --tag/--group narrow the attention candidates to the matching projects.
	if filter, ferr := projectsMatchingTagGroup(tag, group); ferr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", ferr)
		return 1
	} else if filter != nil {
		kept := candidates[:0]
		for _, c := range candidates {
			if filter[c.Name] {
				kept = append(kept, c)
			}
		}
		candidates = kept
	}

	if len(candidates) == 0 {
		fmt.Println("No projects in the attention bucket to triage.")
		return 0
	}

	// Apply budget cap.
	if len(candidates) > budget {
		candidates = candidates[:budget]
	}

	if !execute {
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
	if bucket != rules.BucketAttention {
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
		fmt.Fprintf(os.Stderr, "commandem: warning: state load failed; ack/snooze muting disabled: %v\n", serr)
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
		if rules.Bucket(p) != rules.BucketAttention {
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
	// Triage sends real project context to a provider, so it is a model-spawning
	// seam like any other and passes the Data Use Gate before the process exists.
	if _, err := privacygate.Check(privacygate.Request{
		Project:         c.Name,
		WorkingDir:      c.WorkingDir,
		Provider:        "claude",
		Prompt:          prompt,
		Unattended:      true,
		OpaqueWorkspace: true,
	}); err != nil {
		return "", err
	}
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
func claudeEnvForTriage() []string { return claudebin.CleanEnv() }
