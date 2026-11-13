package privacygate

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// Acknowledgement memory. In-process only, never persisted, so Incognito and
// Strict leave nothing behind. An owner acknowledges ONE refused occurrence
// over the chat protocol (message type privacy_ack); the matched VALUES of that
// occurrence are then covered for the rest of the session, so the same email
// moved to another line or message does not prompt again, and a different one
// does. Credentials and configured patterns carry no value digest, so they are
// never coverable; their ack admits ONE resend of exactly the refused request:
// the same composed text, the same carried context and the same resolved
// authorship (see binding). It used to be keyed to the decision shape alone,
// so any later request of that shape, from any authorship, could spend it.
//
// An acknowledgement is offered and accepted only in a watched chat, from a
// process that is not an agent run or plugin and whose chat input is the
// owner's own stdio (see ackable, seam.go): for the owner's own text, and for
// other text only when the owner opted into (owner request) for it.
//
// A covered value belongs to the chat where the owner approved it: the
// project, its root, the provider and the account (chatScope). The same value
// in another project, or under another account, asks again. A covered value
// answers the rule "ask" and nothing else; it is consulted only after the
// rule has been resolved (owner.go), so it can never beat (owner request).
const ackTTL = 10 * time.Minute

// The memory is process-global, and one process can host many sessions (the
// web server), so it is bounded in both size and age: a covered value is
// forgotten after coveredTTL, at most maxCovered values and maxOccurrences
// refusals are remembered, and the oldest go first.
const (
	coveredTTL     = 12 * time.Hour
	maxCovered     = 4096
	maxOccurrences = 256
)

// ackNow is the clock; a variable so a test can move it.
var ackNow = time.Now

var (
	ErrAckUnknown    = errors.New("privacy acknowledgement: unknown occurrence")
	ErrAckExpired    = errors.New("privacy acknowledgement: occurrence expired")
	ErrAckUsed       = errors.New("privacy acknowledgement: occurrence already used")
	ErrAckNotAllowed = errors.New("privacy acknowledgement: not accepted for this occurrence")
)

type occurrence struct {
	scope   string
	digests []string
	// bind is HMAC(process key, occurrence id, chat scope, resolved
	// authorship, composed text, carried context). It never leaves the process.
	bind    []byte
	expires time.Time
	used    bool // the owner acknowledged it
	spent   bool // its one resend was admitted
	ackable bool
}

var acks = struct {
	mu      sync.Mutex
	occ     map[string]*occurrence
	covered map[string]time.Time // chat scope + value digest -> when it stops being covered
	key     []byte
	// process is the binding of the ONE request the legacy process-scope ack
	// (--privacy-ack) has admitted; nil until it admits one. See processAck.
	process []byte
}{occ: map[string]*occurrence{}, covered: map[string]time.Time{}}

// chatScope identifies the chat a decision belongs to within this process:
// the project, its resolved root, the provider and the account.
func chatScope(res Result) string {
	return strings.Join([]string{res.Project, res.root, res.Provider, res.Account}, "\x00")
}

func coveredKey(scope, digest string) string { return scope + "\x00" + digest }

// isCovered reports an unexpired covered value in this chat. Callers hold acks.mu.
func isCovered(scope, digest string) bool {
	key := coveredKey(scope, digest)
	expires, ok := acks.covered[key]
	if !ok {
		return false
	}
	if !ackNow().Before(expires) {
		delete(acks.covered, key)
		return false
	}
	return true
}

// cover remembers a value, dropping expired ones and then the soonest to
// expire when the bound is reached. Callers hold acks.mu.
func cover(scope, digest string) {
	now := ackNow()
	if len(acks.covered) >= maxCovered {
		for d, expires := range acks.covered {
			if !now.Before(expires) {
				delete(acks.covered, d)
			}
		}
	}
	for len(acks.covered) >= maxCovered {
		oldest, when := "", time.Time{}
		for d, expires := range acks.covered {
			if oldest == "" || expires.Before(when) {
				oldest, when = d, expires
			}
		}
		delete(acks.covered, oldest)
	}
	acks.covered[coveredKey(scope, digest)] = now.Add(coveredTTL)
}

// bindingKey is random per process and never persisted. Callers hold acks.mu.
func bindingKey() []byte {
	if acks.key == nil {
		k := make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			return nil
		}
		acks.key = k
	}
	return acks.key
}

// binding ties an occurrence to exactly the request that was refused. Fields
// are length-prefixed so no two different requests share an encoding. Callers
// hold acks.mu. A nil result (no entropy) binds nothing and matches nothing.
func binding(id, scope string, req Request) []byte {
	key := bindingKey()
	if key == nil {
		return nil
	}
	mac := hmac.New(sha256.New, key)
	for _, field := range []string{id, scope, string(ResolveAuthorship(req.Authorship, req.Unattended)), req.Prompt, req.CarriedContext} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(field)))
		mac.Write(n[:])
		mac.Write([]byte(field))
	}
	return mac.Sum(nil)
}

// ResetAckMemory clears the session memory (tests, and a new chat session).
func ResetAckMemory() {
	acks.mu.Lock()
	defer acks.mu.Unlock()
	acks.occ = map[string]*occurrence{}
	acks.covered = map[string]time.Time{}
	acks.process = nil
}

func findingDigests(findings []privacy.Finding) (digests []string, all bool) {
	all = len(findings) > 0
	for _, f := range findings {
		if f.MatchDigest == "" {
			all = false
			continue
		}
		digests = append(digests, strings.Split(f.MatchDigest, ",")...)
	}
	return digests, all
}

// coveredFindings reports whether every finding is personal data or
// financial in text that is sent (composed text or carried context) and every
// matched value was already acknowledged in THIS chat. Workspace files and
// findings with no value digest are never covered.
func coveredFindings(scope string, findings []privacy.Finding) bool {
	if len(findings) == 0 {
		return false
	}
	for _, f := range findings {
		if f.Path != "prompt" && f.Path != "context" {
			return false
		}
		if f.Category != "personal_data" && f.Category != "financial" {
			return false
		}
	}
	digests, all := findingDigests(findings)
	if !all {
		return false
	}
	acks.mu.Lock()
	defer acks.mu.Unlock()
	for _, d := range digests {
		if !isCovered(scope, d) {
			return false
		}
	}
	return true
}

// registerOccurrence records a refused, reviewable decision so the owner can
// acknowledge exactly it. Returns "" when no ack may be offered.
func registerOccurrence(req Request, res Result, ackable bool) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	id := "po-" + hex.EncodeToString(b[:])
	digests, _ := findingDigests(res.Scan.Findings)
	acks.mu.Lock()
	defer acks.mu.Unlock()
	now := ackNow()
	for k, o := range acks.occ { // bounded memory
		if now.After(o.expires) {
			delete(acks.occ, k)
		}
	}
	if len(acks.occ) >= maxOccurrences {
		return ""
	}
	scope := chatScope(res)
	acks.occ[id] = &occurrence{scope: scope, digests: softDigests(res, digests), bind: binding(id, scope, req), expires: now.Add(ackTTL), ackable: ackable}
	return id
}

func softDigests(res Result, digests []string) []string {
	if softFindings(res.Scan.Findings) {
		return digests
	}
	return nil
}

// Acknowledge records the owner's answer to one refused occurrence. It is
// refused in an agent run or plugin, from any process whose chat input is not
// the owner's own stdio (an attached transport client, a web request), for an
// unknown, expired or used id, and for an occurrence whose rule does not
// accept protocol acks (block).
func Acknowledge(id string) error {
	if AgentProcess() || !ownerStdio() {
		return ErrAckNotAllowed
	}
	acks.mu.Lock()
	defer acks.mu.Unlock()
	o := acks.occ[id]
	switch {
	case o == nil:
		return ErrAckUnknown
	case ackNow().After(o.expires):
		delete(acks.occ, id)
		return ErrAckExpired
	case o.used:
		return ErrAckUsed
	case !o.ackable:
		return ErrAckNotAllowed
	}
	o.used = true
	for _, d := range o.digests {
		cover(o.scope, d)
	}
	// With no value digests (configured patterns, declared categories, carried
	// context) nothing is remembered beyond this occurrence: consumeAck admits
	// one resend of exactly the refused request.
	if len(o.digests) > 0 {
		o.spent = true
	}
	return nil
}

// ackable reports whether a refusal of this request may be answered over the
// chat protocol. Never for an unattended request or an agent process (no one
// is there to click), never off the owner's own stdio (the client could not
// send the answer, and must not be shown a control that does nothing), never
// under a rule of block. The owner's own text is
// answerable; text the owner did not write is answerable only under the
// opt-in rule (owner request) for non-owner text (RowOtherAsk), where the owner asked to
// be asked. The ack is the owner's action: the text's authorship is unchanged
// and the binding still ties the ack to that exact text and authorship.
func ackable(req Request, res Result) bool {
	if req.Unattended || AgentProcess() || !ownerStdio() {
		return false
	}
	switch res.Decision.RuleID {
	case RowOwnerBlock, RowOtherBlock:
		return false
	case RowOtherAsk:
		return true
	}
	return ResolveAuthorship(req.Authorship, req.Unattended).owner()
}

// consumeAck spends an acknowledged occurrence when this request is exactly
// the one that was refused (same chat, text, carried context and resolved
// authorship). Single use. Anything else leaves the acknowledgement unspent.
func consumeAck(req Request, res Result) bool {
	if req.Unattended || AgentProcess() {
		return false
	}
	scope := chatScope(res)
	acks.mu.Lock()
	defer acks.mu.Unlock()
	now := ackNow()
	for id, o := range acks.occ {
		if !o.used || o.spent || o.bind == nil || now.After(o.expires) {
			continue
		}
		if hmac.Equal(o.bind, binding(id, scope, req)) {
			o.spent = true
			return true
		}
	}
	return false
}

// processAck is the legacy process-scope acknowledgement: the chat verb's
// --privacy-ack flag or COMMANDEM_CHAT_PRIVACY_ACK. It used to admit every
// reviewable decision, of any text and authorship, for the life of the
// process. It is now restricted two ways (choice recorded 2026-11-13):
//
//   - it is honoured only when the chat's own stdin is a terminal
//     (SeamTerminal): a person typing, not the app, a pipe, a web request or
//     an agent process;
//   - it covers ONE refused request: the first reviewable decision it admits,
//     bound like a turn ack to that chat, text, carried context and
//     authorship. The same request is admitted again; any other is refused
//     and can be answered with a privacy_ack line.
//
// The receipt records ack_scope "process". Request.Acknowledged is a different
// thing and is unchanged: a one-shot owner verb acknowledging its own request.
func processAck(req Request, res Result) bool {
	if !req.ProcessAck || req.Unattended || AgentProcess() || !ownerTerminal() {
		return false
	}
	acks.mu.Lock()
	defer acks.mu.Unlock()
	bind := binding("process", chatScope(res), req)
	if bind == nil {
		return false
	}
	if acks.process == nil {
		acks.process = bind
		return true
	}
	return hmac.Equal(acks.process, bind)
}
