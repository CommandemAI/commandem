package agents

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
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

// engineCardTraces holds traces until the card is observed. Bounded: the
// oldest entry is evicted first, so a burst never drops the newest trace.
var engineCardTraces = struct {
	sync.Mutex
	m     map[string]engineCardTrace
	order []string
}{m: map[string]engineCardTrace{}}

const engineCardTraceCap = 256

func noteEngineCardTrace(id string, t engineCardTrace) {
	if id == "" {
		return
	}
	engineCardTraces.Lock()
	defer engineCardTraces.Unlock()
	if _, ok := engineCardTraces.m[id]; !ok {
		engineCardTraces.order = append(engineCardTraces.order, id)
	}
	engineCardTraces.m[id] = t
	for len(engineCardTraces.order) > engineCardTraceCap {
		delete(engineCardTraces.m, engineCardTraces.order[0])
		engineCardTraces.order = engineCardTraces.order[1:]
	}
}

func takeEngineCardTrace(id string) (engineCardTrace, bool) {
	engineCardTraces.Lock()
	defer engineCardTraces.Unlock()
	t, ok := engineCardTraces.m[id]
	delete(engineCardTraces.m, id)
	return t, ok
}

// auditSalt returns the per-install salt (0600, support dir), creating it on
// first use. Empty on any failure: the caller then omits the hash rather than
// write an unsalted one.
func auditSalt() []byte {
	path := support.Path("audit_salt")
	if b, err := os.ReadFile(path); err == nil && len(b) >= 32 {
		return b
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil
	}
	enc := []byte(hex.EncodeToString(raw))
	if err := store.WriteAtomic(path, enc, 0o600); err != nil {
		return nil
	}
	return enc
}

// commandDigest is a salted (HMAC-SHA256, per-install salt) 16-hex prefix and
// the length of the command. An empty command (an edit card) has neither; an
// unreadable salt omits the hash. The salt stops a reader of the audit log from
// confirming a guessed low-entropy command by hashing it.
func commandDigest(command string) (string, int) {
	if command == "" {
		return "", 0
	}
	salt := auditSalt()
	if salt == nil {
		return "", len(command)
	}
	m := hmac.New(sha256.New, salt)
	m.Write([]byte(command))
	return hex.EncodeToString(m.Sum(nil)[:8]), len(command)
}

// codexCardReasons lists every reason a Codex request reached the owner card,
// in precedence order (the first is the branch label). It mirrors the handler
// and codexGuardedAllowsWithPolicy; it only labels, it never decides. An ask
// rule, an unlifted floor entry or a named stop outranks a widening, because
// under a lifted sandbox those still decline the guard on their own.
func codexCardReasons(eff policy.Effective, opts ChatOpts, tool, command string, nativeExpansion, staleGrant bool, childAsk string, paths []string) (reasons []string, askNote string) {
	if childAsk != "" {
		reasons, askNote = append(reasons, codexBranchChildAsk), childAsk
	}
	if staleGrant {
		reasons = append(reasons, codexBranchSavedGrantStale)
	}
	if note, ask := policyAskMatch(eff, tool, command); ask {
		reasons = append(reasons, codexBranchPolicyAsk)
		if askNote == "" {
			askNote = note
		}
	}
	if codexFullAuto(opts) {
		if _, unlifted := sharedUnliftedFloorMatch(eff, tool, command); unlifted {
			reasons = append(reasons, codexBranchUnliftedFloor)
		}
		if codexNamedStop(eff, opts, tool, command, paths) != "" {
			reasons = append(reasons, codexBranchNamedStop)
		}
	}
	if nativeExpansion {
		reasons = append(reasons, codexBranchNativeExpansion)
	}
	if !codexFullAuto(opts) {
		reasons = append(reasons, codexBranchNotFull)
	}
	if len(reasons) == 0 {
		reasons = append(reasons, codexBranchFallback)
	}
	return reasons, askNote
}

// codexCardBranch is the primary (first) reason.
func codexCardBranch(eff policy.Effective, opts ChatOpts, tool, command string, nativeExpansion, staleGrant bool, childAsk string, paths []string) (branch, askNote string) {
	reasons, askNote := codexCardReasons(eff, opts, tool, command, nativeExpansion, staleGrant, childAsk, paths)
	return reasons[0], askNote
}

// codexCardFacts are the request facts a trace records beside the branch.
type codexCardFacts struct {
	ThreadMatch, TurnMatch, HasItem bool
	Autonomy                        AutonomyTier
	FullAuto, FullLifted            bool
	Actions                         int
	GrantRoot, EnvironmentID, Net   bool
}

// codexCardTrace builds the trace for one presented Codex card.
func codexCardTrace(reasons []string, command string, f codexCardFacts) engineCardTrace {
	sha, n := commandDigest(command)
	var widen []string
	if f.GrantRoot {
		widen = append(widen, "grant_root")
	}
	if f.EnvironmentID {
		widen = append(widen, "environment_id")
	}
	if f.Net {
		widen = append(widen, "network")
	}
	branch := codexBranchFallback
	if len(reasons) > 0 {
		branch = reasons[0]
	}
	return engineCardTrace{
		Branch: branch,
		Detail: fmt.Sprintf("reasons=%s autonomy=%s full_auto=%t full_lifted=%t actions=%d widening=%s thread_match=%t turn_match=%t item_present=%t",
			strings.Join(reasons, ","), f.Autonomy, f.FullAuto, f.FullLifted, f.Actions, strings.Join(widen, ","), f.ThreadMatch, f.TurnMatch, f.HasItem),
		CmdSHA: sha, CmdLen: n,
	}
}

// applyCodexCardCause sets cause ask_rule whenever an owner ask rule matched
// (including a widening request that also asks), unless an earlier gate result
// such as a stale saved grant already named one.
func applyCodexCardCause(card *ChatEvent, reasons []string, askNote string) {
	for _, r := range reasons {
		if r == codexBranchPolicyAsk && card.approvalPolicyCause == "" {
			card.approvalPolicyCause, card.approvalPolicyNote = CauseAskRule, askNote
		}
	}
}
