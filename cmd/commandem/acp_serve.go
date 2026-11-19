package main

// `commandem acp serve`: Commandem as an ACP agent for editors. Thin: the
// protocol and bridge live in internal/acpserver; this file resolves the
// project from the editor's cwd and launches `commandem chat` as the
// underlying agent. See docs/design-commandem-acp-agent.md.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/acpserver"
	"github.com/CommandemAI/commandem/internal/policy"
	registrySrc "github.com/CommandemAI/commandem/internal/sources/registrysrc"
	"github.com/spf13/cobra"
)

// acpServeRefused: serving changes spend and dispatch, so an unattended run or
// a plugin must not start it.
func acpServeRefused() bool {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: `acp serve` is refused inside an unattended agent run or a plugin-invoked commandem. An editor starts it.")
		return true
	}
	return false
}

// acpResolvePlan maps a cwd to the registered project with the longest
// working_dir prefix.
func acpResolvePlan(cwd, engine string) (acpserver.Plan, error) {
	if !registrySrc.Available() {
		return acpserver.Plan{}, acpserver.ErrNoProject
	}
	projects, err := registrySrc.Fetch(context.Background())
	if err != nil {
		return acpserver.Plan{}, err
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return acpserver.Plan{}, err
	}
	best, bestLen := -1, -1
	for i, p := range projects {
		wd := filepath.Clean(p.WorkingDir)
		if wd == "." || wd == "" {
			continue
		}
		if (abs == wd || strings.HasPrefix(abs, wd+string(filepath.Separator))) && len(wd) > bestLen {
			best, bestLen = i, len(wd)
		}
	}
	if best < 0 {
		return acpserver.Plan{}, acpserver.ErrNoProject
	}
	p := projects[best]
	argv := []string{"chat", p.Name, "--approve"}
	label := "the project's default agent"
	if engine != "" {
		argv = append(argv, "--agent", engine)
		label = engine
	}
	return acpserver.Plan{
		Project: p.Name, WorkingDir: abs, Engine: label, Mode: "default", Argv: argv,
		Disclosure: fmt.Sprintf("Commandem: %s on %s. Owner deny rules always apply and receipts are kept. Editor files and terminals are not used.\n", p.Name, label),
	}, nil
}

// acpOwnerDeny re-tests a gated call against effective owner policy.
func acpOwnerDeny(workingDir, tool, input string) string {
	eff := policy.EffectiveFor(workingDir)
	probe := input
	if tool != "Bash" {
		probe = tool
	}
	if verdict, rule := eff.Test(probe); verdict == "deny" {
		return fmt.Sprintf("denied by %s policy rule %q", rule.Source, policy.FriendlyName(rule.Entry))
	}
	return ""
}

// chatProcBackend runs `commandem chat` (JSONL on stdio) as the underlying agent.
type chatProcBackend struct{}

type chatProc struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	events chan acpserver.Event
	mu     sync.Mutex
}

func (chatProcBackend) Start(ctx context.Context, p acpserver.Plan) (acpserver.Chat, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, p.Argv...)
	cmd.Dir = p.WorkingDir
	cmd.Stderr = os.Stderr // diagnostics only; stdout stays protocol frames
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &chatProc{cmd: cmd, in: in, events: make(chan acpserver.Event, 64)}
	go func() {
		defer close(c.events)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 0, 1<<16), 16<<20)
		for sc.Scan() {
			var ev acpserver.Event
			if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Kind != "" {
				c.events <- ev
			}
		}
	}()
	return c, nil
}

func (c *chatProc) Events() <-chan acpserver.Event { return c.events }
func (c *chatProc) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.in.Write(append(b, '\n'))
	return err
}
func (c *chatProc) Send(text string) error { return c.write(map[string]any{"text": text}) }
func (c *chatProc) Interrupt() error       { return c.write(map[string]any{"interrupt": true}) }
func (c *chatProc) Decide(id string, allow bool) error {
	d := "deny"
	if allow {
		d = "allow"
	}
	return c.write(map[string]any{"confirm_id": id, "decision": d})
}
func (c *chatProc) Close() error {
	_ = c.in.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	return nil
}

func cmdAcpServe(cmd *cobra.Command, args []string) int {
	fail := func(err error) int { fmt.Fprintf(os.Stderr, "commandem: %v\n", err); return 1 }
	if len(args) != 1 {
		return fail(fmt.Errorf("usage: commandem acp serve [--dry-run] [--agent A] [--cwd DIR]"))
	}
	if acpServeRefused() {
		return 1
	}
	dry, _ := cmd.Flags().GetBool("dry-run")
	jsonOut, _ := cmd.Flags().GetBool("json")
	engine, _ := cmd.Flags().GetString("agent")
	cwd, _ := cmd.Flags().GetString("cwd")
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	if dry {
		plan, err := acpResolvePlan(cwd, engine)
		if err != nil {
			return fail(err)
		}
		if jsonOut {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"plan": plan})
			return 0
		}
		fmt.Printf("project:  %s\nworkdir:  %s\nagent:    %s\nmode:     %s\nchat:     commandem %s\n",
			plan.Project, plan.WorkingDir, plan.Engine, plan.Mode, strings.Join(plan.Argv, " "))
		return 0
	}
	s := &acpserver.Server{
		In: os.Stdin, Out: os.Stdout, Backend: chatProcBackend{}, Deny: acpOwnerDeny,
		Resolve: func(c string) (acpserver.Plan, error) { return acpResolvePlan(c, engine) },
	}
	if err := s.Serve(context.Background()); err != nil {
		return fail(err)
	}
	return 0
}
