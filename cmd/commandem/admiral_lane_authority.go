package main

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
)

type admiralLaneControlOrigin string

const (
	admiralLaneOwner   admiralLaneControlOrigin = "owner"
	admiralLaneAdmiral admiralLaneControlOrigin = "admiral"
)

type admiralLaneControlEvidence struct {
	agentRun, plugin, chatHint                bool
	interactive, complete, untrackedCommandem bool
	caller, currentAdmiral                    *chatlanes.Entry
	appParentVerified                         bool
	binding                                   announce.NameBinding
}

// preflightAdmiralLaneControl is the CLI's local eligibility check. A broker
// must independently authorize its authenticated peer. The returned origin
// is a label for local diagnostics, never an authority token.
func preflightAdmiralLaneControl() (admiralLaneControlOrigin, error) {
	root, rootErr := admiralLaneControlSupportRoot()
	return preflightAdmiralLaneControlAt(root, rootErr, func() bool { return term.IsTerminal(int(os.Stdin.Fd())) })
}

// preflightAdmiralLaneControlAt is the testable body: root and its error come
// from the account lookup, stdinTerminal reports whether the owner is at a
// terminal.
func preflightAdmiralLaneControlAt(root string, rootErr error, stdinTerminal func() bool) (admiralLaneControlOrigin, error) {
	e := admiralLaneControlEnvironment(os.LookupEnv)
	if err := e.contextRefusal(); err != nil {
		return "", err
	}
	if rootErr != nil {
		return "", rootErr
	}
	caller, err := laneid.ObserveControlCaller(filepath.Join(root, "chat_processes.json"), os.Getpid())
	if err != nil {
		// The ledger decides only whether the caller is a lane (the Admiral).
		// Without a terminal, or with a chat hint, the owner path is closed
		// anyway, so the answer is the authority refusal on every OS, never
		// a ledger error that depends on this machine's state.
		if e.chatHint || !stdinTerminal() {
			return "", fmt.Errorf("lane control requires the owner at a local terminal or the current Admiral")
		}
		return "", err
	}
	e.complete = true
	e.caller = caller.Lane
	e.untrackedCommandem = caller.UntrackedCommandem
	e.appParentVerified = caller.RecordedParentVerified
	if e.caller == nil {
		e.interactive = stdinTerminal()
	} else {
		binding, err := announce.LookupNameAt(filepath.Join(root, "announce_names.json"), admiralRegisteredName)
		if err != nil {
			return "", fmt.Errorf("lane control requires the current registered Admiral")
		}
		e.binding = binding
		if current, unique := caller.ResolveLiveKey(binding.PreferenceKey); unique {
			e.currentAdmiral = &current
		}
	}
	return admitAdmiralLaneControl(e)
}

func admiralLaneControlSupportRoot() (string, error) {
	if dir, ok := admiralLaneControlRootOverride(); ok {
		return dir, nil
	}
	uid := os.Getuid()
	if uid < 0 || uid != os.Geteuid() {
		return "", fmt.Errorf("lane control requires a verifiable local account")
	}
	// Unlike Current's pure-Go Unix fallback, LookupId does not consult
	// HOME or USER if the account database has no matching live user.
	account, err := user.LookupId(strconv.Itoa(uid))
	if err != nil || !filepath.IsAbs(account.HomeDir) {
		return "", fmt.Errorf("lane control requires a verifiable local account")
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(account.HomeDir, "Library", "Application Support", "commandem"), nil
	case "linux":
		return filepath.Join(account.HomeDir, ".local", "share", "commandem"), nil
	default:
		return "", fmt.Errorf("lane control requires verifiable process ancestry")
	}
}

func admiralLaneControlEnvironment(lookup func(string) (string, bool)) admiralLaneControlEvidence {
	_, agentRun := lookup("COMMANDEM_AGENT_RUN")
	_, legacyAgentRun := lookup("POLARIS_AGENT_RUN")
	_, plugin := lookup("COMMANDEM_PLUGIN")
	_, legacyPlugin := lookup("POLARIS_PLUGIN")
	e := admiralLaneControlEvidence{agentRun: agentRun || legacyAgentRun, plugin: plugin || legacyPlugin}
	for _, key := range announceOwnerEnv {
		if value, _ := lookup(key); strings.TrimSpace(value) != "" {
			e.chatHint = true
			return e
		}
	}
	for _, key := range []string{"COMMANDEM_SESSION_ID", "CLAUDE_CODE_SESSION_ID",
		"COMMANDEM_SQUADRON_MEMBER", "COMMANDEM_SQUADRON_PARENT_SESSION"} {
		if value, _ := lookup(key); strings.TrimSpace(value) != "" {
			e.chatHint = true
			return e
		}
	}
	return e
}

func (e admiralLaneControlEvidence) contextRefusal() error {
	if e.agentRun {
		return fmt.Errorf("lane control is refused inside an agent run")
	}
	if e.plugin {
		return fmt.Errorf("lane control is refused inside a plugin")
	}
	return nil
}

func admitAdmiralLaneControl(e admiralLaneControlEvidence) (admiralLaneControlOrigin, error) {
	if err := e.contextRefusal(); err != nil {
		return "", err
	}
	if !e.complete || e.untrackedCommandem {
		return "", fmt.Errorf("lane control cannot verify caller process ancestry")
	}
	if e.caller == nil {
		if !e.interactive || e.chatHint {
			return "", fmt.Errorf("lane control requires the owner at a local terminal or the current Admiral")
		}
		return admiralLaneOwner, nil
	}
	if e.binding.Name != admiralRegisteredName || e.binding.AliasFor != "" ||
		strings.TrimSpace(e.binding.Project) == "" || e.binding.PreferenceKey == "" ||
		!e.appParentVerified || !admiralStaffRegisteredLane(e.binding, e.caller) ||
		!admiralStaffRegisteredLane(e.binding, e.currentAdmiral) ||
		!sameAdmiralLaneProcess(e.caller, e.currentAdmiral) {
		return "", fmt.Errorf("lane control requires the current registered Admiral")
	}
	return admiralLaneAdmiral, nil
}

func sameAdmiralLaneProcess(caller, current *chatlanes.Entry) bool {
	return caller.PID != nil && current.PID != nil && *caller.PID > 1 && *caller.PID == *current.PID &&
		caller.Lstart != nil && current.Lstart != nil && *caller.Lstart != "" && *caller.Lstart == *current.Lstart
}
