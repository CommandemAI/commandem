package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Engine card trace (Mission m-54f50827). On 2026-12-11 a Codex Full request
// presented a card with cause "unknown" and no way to tell which handler branch
// asked. The handler now records the branch, the id match and a hash and length
// of the full command here, keyed by the card's ConfirmID; observeEngineApprovalCard
// copies it into the presented audit row. Additive and best effort.
type engineCardTrace struct {
	Branch string
	Detail string
	CmdSHA string
	CmdLen int
}

// Codex card branches, in the order the handler decides them.
const (
	codexBranchChildAsk        = "child_ask"            // a sub-agent request met an ask rule
	codexBranchSavedGrantStale = "saved_grant_inactive" // a saved grant could not cover the call
	codexBranchNativeExpansion = "native_expansion"     // GrantRoot, EnvironmentID or network widening
	codexBranchPolicyAsk       = "policy_ask"           // an owner ask rule matched
	codexBranchUnliftedFloor   = "floor_unlifted"       // an unlifted floor entry (Full)
	codexBranchNamedStop       = "named_protected_stop" // the named protected classifier (Full)
	codexBranchNotFull         = "tier_requires_owner"  // a narrower tier: guard did not allow
	codexBranchFallback        = "guard_declined_other" // the guard declined and no named reason matched
)

var engineCardTraces = struct {
	sync.Mutex
	m map[string]engineCardTrace
}{m: map[string]engineCardTrace{}}

func noteEngineCardTrace(id string, t engineCardTrace) {
	if id == "" {
		return
	}
	engineCardTraces.Lock()
	defer engineCardTraces.Unlock()
	if len(engineCardTraces.m) >= 256 { // bounded: a card never observed must not grow memory
		engineCardTraces.m = map[string]engineCardTrace{}
	}
	engineCardTraces.m[id] = t
}

func takeEngineCardTrace(id string) (engineCardTrace, bool) {
	engineCardTraces.Lock()
	defer engineCardTraces.Unlock()
	t, ok := engineCardTraces.m[id]
	delete(engineCardTraces.m, id)
	return t, ok
}

func commandDigest(command string) (string, int) {
	sum := sha256.Sum256([]byte(command))
	return hex.EncodeToString(sum[:8]), len(command)
}

// codexCardBranch names why a Codex request reached the owner card. It mirrors
// the decision order in the request handler and codexGuardedAllowsWithPolicy;
// it only labels, it never decides.
func codexCardBranch(eff policy.Effective, opts ChatOpts, tool, command string, nativeExpansion, staleGrant bool, childAsk string, paths []string) (branch, askNote string) {
	switch {
	case childAsk != "":
		return codexBranchChildAsk, childAsk
	case staleGrant:
		return codexBranchSavedGrantStale, ""
	case nativeExpansion:
		return codexBranchNativeExpansion, ""
	}
	if note, ask := policyAskMatch(eff, tool, command); ask {
		return codexBranchPolicyAsk, note
	}
	if !codexFullAuto(opts) {
		return codexBranchNotFull, ""
	}
	if _, unlifted := sharedUnliftedFloorMatch(eff, tool, command); unlifted {
		return codexBranchUnliftedFloor, ""
	}
	if codexNamedStop(eff, opts, tool, command, paths) != "" {
		return codexBranchNamedStop, ""
	}
	return codexBranchFallback, ""
}

// codexCardTrace builds the trace for one presented Codex card.
func codexCardTrace(branch, command string, threadMatch, turnMatch, hasItem bool) engineCardTrace {
	sha, n := commandDigest(command)
	return engineCardTrace{
		Branch: branch,
		Detail: fmt.Sprintf("thread_match=%t turn_match=%t item_present=%t", threadMatch, turnMatch, hasItem),
		CmdSHA: sha, CmdLen: n,
	}
}
