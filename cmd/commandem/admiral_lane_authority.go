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
	"github.com/CommandemAI/commandem/internal/squadron"
)

type admiralLaneControlOrigin string

const (
	admiralLaneOwner   admiralLaneControlOrigin = "owner"
	admiralLaneAdmiral admiralLaneControlOrigin = "admiral"
	// admiralLaneCoordinator is the registered coordinator lane (reload only).
	admiralLaneCoordinator admiralLaneControlOrigin = "coordinator"
)

type admiralLaneControlEvidence struct {
	agentRun, plugin, chatHint                bool
	interactive, complete, untrackedCommandem bool
	caller, currentAdmiral                    *chatlanes.Entry
	appParentVerified                         bool
	binding                                   announce.NameBinding
	// allowedName is the registered lane name this admission is for; empty
	// means the Admiral (every pre-existing caller).
	allowedName string
	// coordinatorKey is the lane key an open board records, verified, for its
	// current coordinator. The coordinator is admitted by it, never by name.
	coordinatorKey string
}

// coordinatorRegisteredName selects the coordinator in a lane-control check. It
// is NOT a lane name to look up: the coordinator is the lane an open board
// records, verified, as its current coordinator (coordinatorLaneKeys).
const coordinatorRegisteredName = "commandem-coord"

// coordinatorLaneKeys lists the lane keys of open boards' verified current
// coordinators, excluding the Admiral (which has its own path). A var so tests
// can pin it.
var coordinatorLaneKeys = squadronCoordinatorLaneKeys

func squadronCoordinatorLaneKeys() []string {
	all, _, err := squadron.Open().ListReadOnly()
	if err != nil {
		return nil
	}
	var keys []string
	for _, sq := range all {
		if sq.Closed() || sq.CoordinatorBinding == nil || sq.CoordinatorBinding.MemberID == "admiral" {
			continue
		}
		if key := sq.VerifiedCoordinatorLaneKey(); key != "" {
			keys = append(keys, key)
		}
	}
	return keys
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
	return preflightLaneControlAt(root, rootErr, stdinTerminal, admiralRegisteredName)
}

// preflightLaneControl is preflightAdmiralLaneControl for a set of registered
// lane names: the owner at a terminal is always admitted; a lane only when it
// is the current, app-verified lane bound to one of names (the Admiral always,
// the coordinator only where a verb allows it).
func preflightLaneControl(names ...string) (admiralLaneControlOrigin, error) {
	root, rootErr := admiralLaneControlSupportRoot()
	return preflightLaneControlAt(root, rootErr, func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }, names...)
}

func preflightLaneControlAt(root string, rootErr error, stdinTerminal func() bool, names ...string) (admiralLaneControlOrigin, error) {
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
		var lastErr error = fmt.Errorf("lane control requires the current registered Admiral")
		for _, name := range names {
			if name == coordinatorRegisteredName {
				for _, key := range coordinatorLaneKeys() {
					current, unique := caller.ResolveLiveKey(key)
					if !unique {
						continue
					}
					trial := e
					trial.allowedName, trial.coordinatorKey, trial.currentAdmiral = name, key, &current
					if origin, aerr := admitAdmiralLaneControl(trial); aerr == nil {
						return origin, nil
					}
				}
				continue
			}
			binding, err := announce.LookupNameAt(filepath.Join(root, "announce_names.json"), name)
			if err != nil {
				continue
			}
			trial := e
			trial.allowedName = name
			trial.binding = binding
			if current, unique := caller.ResolveLiveKey(binding.PreferenceKey); unique {
				trial.currentAdmiral = &current
			}
			origin, aerr := admitAdmiralLaneControl(trial)
			if aerr == nil {
				return origin, nil
			}
			lastErr = aerr
		}
		return "", lastErr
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
	want := e.allowedName
	if want == "" {
		want = admiralRegisteredName
	}
	if want == coordinatorRegisteredName {
		// By verified binding, never by lane name: a builder lane held this name.
		c, cur := e.caller, e.currentAdmiral
		if e.coordinatorKey == "" || !e.appParentVerified || c == nil || cur == nil ||
			c.Project == nil || strings.TrimSpace(*c.Project) == "" || c.PreferenceKey == nil ||
			laneid.NormalizeKey(*c.PreferenceKey) != laneid.NormalizeKey(e.coordinatorKey) ||
			cur.PreferenceKey == nil || laneid.NormalizeKey(*cur.PreferenceKey) != laneid.NormalizeKey(e.coordinatorKey) ||
			!sameAdmiralLaneProcess(c, cur) {
			return "", fmt.Errorf("lane control requires the registered coordinator or the current Admiral")
		}
		return admiralLaneCoordinator, nil
	}
	if e.binding.Name != want || e.binding.AliasFor != "" ||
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
