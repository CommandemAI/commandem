package main

// `commandem verify-visual` is the design->code pipeline's closing loop (roadmap
// phase 28): launch the project's dev server, screenshot the live render,
// verify it against the design with claude (MATCHES/CLOSE/DIVERGES + gaps), and
// -- with --enqueue -- STAGE the gaps as a plan-only fix task. One command for
// what was three (run + analyze --against + enqueue). Composes the existing
// pieces: webshot.Capture, designVerifyPrompt/agents.Run, and the enqueue store.
//
// Guardrail-consistent: --enqueue only STAGES a queued task (the runner still
// executes only when you start it); nothing auto-fixes.

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/webshot"
)

const (
	serverReadyTimeout = 40 * time.Second
	defaultDevURL      = "http://localhost:3000"
)

func cmdVerifyVisual(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem verify-visual [flags] <pattern> --against <design>")
		return 2
	}
	against, _ := cmd.Flags().GetString("against")
	if strings.TrimSpace(against) == "" {
		fmt.Fprintln(os.Stderr, "commandem: verify-visual needs --against <design image> (the mockup to check the live render against).")
		return 2
	}
	design, aerr := filepath.Abs(against)
	if aerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", aerr)
		return 1
	}
	if info, serr := os.Stat(design); serr != nil || info.IsDir() {
		fmt.Fprintf(os.Stderr, "commandem: no readable design at %q\n", against)
		return 1
	}

	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}

	serveCmd, _ := cmd.Flags().GetString("serve")
	if strings.TrimSpace(serveCmd) == "" {
		serveCmd = cfg.RunCommand
	}
	if strings.TrimSpace(serveCmd) == "" {
		fmt.Fprintf(os.Stderr, "commandem: no --serve command and %s has no run_command; nothing to serve.\n", cfg.Name)
		return 1
	}
	url, _ := cmd.Flags().GetString("url")
	if strings.TrimSpace(url) == "" {
		url = cfg.HealthURL
	}
	if strings.TrimSpace(url) == "" {
		url = defaultDevURL
	}
	width, _ := cmd.Flags().GetInt("width")
	doEnqueue, _ := cmd.Flags().GetBool("enqueue")
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	jsonOut, _ := cmd.Flags().GetBool("json")

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// 1. Launch the dev server in its own process group so we can tear the whole
	//    tree down at the end (dev servers spawn children).
	srv := exec.CommandContext(ctx, "sh", "-c", serveCmd)
	srv.Dir = cfg.WorkingDir
	srv.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var srvLog bytes.Buffer
	srv.Stdout, srv.Stderr = &srvLog, &srvLog
	if err := srv.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: launching dev server: %v\n", err)
		return 1
	}
	defer killProcessGroup(srv)

	fmt.Fprintf(os.Stderr, "commandem: serving %q; waiting for %s ...\n", serveCmd, url)
	if !waitForURL(ctx, url, serverReadyTimeout) {
		fmt.Fprintf(os.Stderr, "commandem: dev server never answered at %s within %s.\n", url, serverReadyTimeout)
		if tail := lastLines(srvLog.String(), 12); tail != "" {
			fmt.Fprintf(os.Stderr, "commandem: dev-server output:\n%s\n", tail)
		}
		return 1
	}

	// 2. Screenshot the live render.
	shotFile, terr := os.CreateTemp("", "polaris-vv-*.png")
	if terr != nil {
		fmt.Fprintf(os.Stderr, "commandem: temp file: %v\n", terr)
		return 1
	}
	shotFile.Close()
	shot := shotFile.Name()
	defer os.Remove(shot)
	fmt.Fprintf(os.Stderr, "commandem: capturing %s ...\n", url)
	if cerr := webshot.Capture(ctx, url, shot, webshot.Options{Width: width}); cerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", cerr)
		return 1
	}

	// 3. Verify the render against the design (spends claude quota).
	fmt.Fprintln(os.Stderr, "commandem: verifying against the design ...")
	prompt := designVerifyPrompt(design, shot, "")
	out, _, rerr := agents.Run(ctx, cfg.WorkingDir, prompt, "default", model, effort, resolveMemLimit(cfg))
	if rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: verify failed: %v\n", rerr)
		return 1
	}
	out = strings.TrimSpace(out)
	verdict := verifyVerdict(out)
	gaps := parseGaps(out)

	// 4. Stage the gaps as a plan-only fix task (opt-in; never auto-executes).
	staged := ""
	if doEnqueue && verdict != "MATCHES" && len(gaps) > 0 {
		if id, err := enqueueGapFix(cfg, design, gaps, model, effort); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: enqueue failed: %v\n", err)
		} else {
			staged = id
		}
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"project": cfg.Name, "url": url, "verdict": verdict,
			"gaps": gaps, "staged_run": staged,
		})
	}
	fmt.Println(out)
	if staged != "" {
		fmt.Printf("\ncommandem: staged a fix task for %d gap(s) (run %s). `commandem queue` to review; `commandem approve --run %s` to execute.\n",
			len(gaps), shortID(staged), staged)
	}
	return 0
}

// waitForURL polls until the dev server answers (any HTTP response == up) or the
// timeout elapses. A connection-refused just means "not ready yet".
func waitForURL(ctx context.Context, url string, timeout time.Duration) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
	return false
}

// killProcessGroup tears down the dev server and every child it spawned (it runs
// in its own process group via Setpgid), then reaps it.
func killProcessGroup(c *exec.Cmd) {
	if c == nil || c.Process == nil {
		return
	}
	if pgid, err := syscall.Getpgid(c.Process.Pid); err == nil {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		time.Sleep(300 * time.Millisecond)
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	} else {
		_ = c.Process.Kill()
	}
	_ = c.Wait()
}

var gapLineRE = regexp.MustCompile(`(?m)^\s*[-*]?\s*\[(high|medium|low)\]\s+(.+?)\s*$`)

// parseGaps pulls the "- [sev] <what> -> <fix>" gap lines out of the verify
// output (designVerifyPrompt's format).
func parseGaps(out string) []string {
	var gaps []string
	for _, m := range gapLineRE.FindAllStringSubmatch(out, -1) {
		gaps = append(gaps, fmt.Sprintf("[%s] %s", m[1], strings.TrimSpace(m[2])))
	}
	return gaps
}

// verifyVerdict extracts the MATCHES/CLOSE/DIVERGES verdict from the first
// meaningful line; "" if none is recognizable.
func verifyVerdict(out string) string {
	up := strings.ToUpper(out)
	for _, v := range []string{"DIVERGES", "MATCHES", "CLOSE"} {
		if strings.Contains(up, v) {
			return v
		}
	}
	return ""
}

// enqueueGapFix stages a single plan-only fix task covering the visual gaps.
func enqueueGapFix(cfg *registry.ProjectConfig, design string, gaps []string, model, effort string) (string, error) {
	store, err := agents.LoadStore()
	if err != nil {
		return "", err
	}
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Visual gaps vs the design (%s). Fix the implementation so the live render matches:\n", filepath.Base(design))
	for _, g := range gaps {
		b.WriteString("- " + g + "\n")
	}
	b.WriteString("Then re-run `commandem verify-visual` to confirm.")
	r := &agents.AgentRun{
		RunID:      agents.NewRunID(),
		Project:    cfg.Name,
		Task:       b.String(),
		Mode:       "bypassPermissions",
		Model:      model,
		Effort:     effort,
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
	}
	if err := store.PutRun(r); err != nil {
		return "", err
	}
	return r.RunID, nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
