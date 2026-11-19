package main

// Workbench environment hooks ([workbench] in commandem.toml): copy ignored
// files, allocate a stable port block, run setup once, run teardown before
// removal. The mechanism and safety rules live in internal/workbench/env.go;
// this file only wires them into take/new/rm/ls/slot run and prints names,
// never file contents.

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

type workbenchPorts struct {
	Start int `json:"start"`
	Count int `json:"count"`
}

// envOutcome is the additive `env` object in take --json.
type envOutcome struct {
	Ports      *workbenchPorts  `json:"ports,omitempty"`
	Copied     []string         `json:"copied,omitempty"`
	Skipped    []workbench.Skip `json:"skipped,omitempty"`
	SetupRan   bool             `json:"setup_ran,omitempty"`
	SetupOK    bool             `json:"setup_ok,omitempty"`
	SetupError string           `json:"setup_error,omitempty"`
	Error      string           `json:"error,omitempty"`
	Log        string           `json:"log,omitempty"`

	cfg workbench.EnvConfig
	env []string
}

func workbenchEnvStore() workbench.EnvStore {
	return workbench.EnvStore{Dir: support.Dir()}
}

func workbenchPortsFor(base, agent string) *workbenchPorts {
	if e, ok := workbenchEnvStore().Lookup(base, agent); ok && e.PortCount > 0 {
		return &workbenchPorts{Start: e.PortStart, Count: e.PortCount}
	}
	return nil
}

// workbenchEnvPrepare does the fast, lock-safe part: copy ignored files and
// allocate the port block. Returns nil when the project has no [workbench]
// section. Failures are recorded in the outcome, never fatal to the take.
func workbenchEnvPrepare(base *registry.ProjectConfig, agent, dir string) *envOutcome {
	primary, err := workbench.PrimaryDir(base.WorkingDir)
	if err != nil {
		return nil
	}
	cfg, err := workbench.ReadEnvConfig(primary)
	if err != nil {
		return &envOutcome{Error: err.Error()}
	}
	if cfg.Empty() {
		return nil
	}
	out := &envOutcome{cfg: cfg}
	st := workbenchEnvStore()
	slot, err := st.Ensure(base.Name, agent, dir, cfg.PortCount())
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.env = slot.Environ()
	if slot.PortCount > 0 {
		out.Ports = &workbenchPorts{Start: slot.PortStart, Count: slot.PortCount}
	}
	rep, cerr := workbench.CopyIgnored(primary, dir, cfg.Copy)
	out.Copied, out.Skipped = rep.Copied, rep.Skipped
	if cerr != nil {
		out.Error = cerr.Error()
	}
	if cfg.Setup != "" && !slot.SetupDone {
		out.Log = st.LogPath(base.Name, agent)
	}
	return out
}

// workbenchEnvSetup runs setup once per slot (retried on the next take if it
// failed), bounded by the configured limit.
func workbenchEnvSetup(base *registry.ProjectConfig, agent, dir string, out *envOutcome) {
	if out == nil || out.cfg.Setup == "" || out.Log == "" {
		return
	}
	st := workbenchEnvStore()
	out.SetupRan = true
	if err := workbench.RunScript(dir, out.cfg.Setup, out.env, out.cfg.Timeout(), out.Log, "setup"); err != nil {
		out.SetupError = err.Error()
		return
	}
	out.SetupOK = true
	if err := st.MarkSetup(base.Name, agent, true); err != nil {
		out.Error = err.Error()
	}
}

// reportEnv prints the human summary to stderr (names only).
func reportEnv(out *envOutcome) {
	if out == nil {
		return
	}
	if out.Error != "" {
		fmt.Fprintf(os.Stderr, "commandem: workbench environment: %s\n", out.Error)
	}
	if out.Ports != nil {
		fmt.Fprintf(os.Stderr, "commandem: ports %d-%d (COMMANDEM_PORT=%d, COMMANDEM_PORT_COUNT=%d).\n",
			out.Ports.Start, out.Ports.Start+out.Ports.Count-1, out.Ports.Start, out.Ports.Count)
	}
	if len(out.Copied) > 0 {
		fmt.Fprintf(os.Stderr, "commandem: copied ignored files: %s.\n", strings.Join(out.Copied, ", "))
	}
	for _, s := range out.Skipped {
		fmt.Fprintf(os.Stderr, "commandem: not copied %s: %s.\n", s.Name, s.Reason)
	}
	switch {
	case out.SetupOK:
		fmt.Fprintf(os.Stderr, "commandem: setup ok (log %s).\n", out.Log)
	case out.SetupError != "":
		fmt.Fprintf(os.Stderr, "commandem: SETUP FAILED: %s. The slot is still yours; fix it and take again to retry setup.\n", out.SetupError)
	}
}

// workbenchEnvTeardown runs the project's teardown before a slot is removed.
// A failure is reported but does not block removal (the safety refusals for
// dirty or unmerged work come first, in DecideRemove).
func workbenchEnvTeardown(base *registry.ProjectConfig, agent string, st *workbench.State) {
	primary, err := workbench.PrimaryDir(base.WorkingDir)
	if err != nil {
		return
	}
	cfg, err := workbench.ReadEnvConfig(primary)
	if err != nil || cfg.Teardown == "" {
		return
	}
	es := workbenchEnvStore()
	slot, _ := es.Lookup(base.Name, agent)
	if err := workbench.RunScript(st.Dir, cfg.Teardown, slot.Environ(), cfg.Timeout(), es.LogPath(base.Name, agent), "teardown"); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: TEARDOWN FAILED: %v. Removing the workbench anyway.\n", err)
		return
	}
	fmt.Fprintf(os.Stderr, "commandem: teardown ok for %s.\n", agent)
}
