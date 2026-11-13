package privacygate

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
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
// never coverable; their ack is a one-shot token for the same decision shape.
const ackTTL = 10 * time.Minute

var (
	ErrAckUnknown    = errors.New("privacy acknowledgement: unknown occurrence")
	ErrAckExpired    = errors.New("privacy acknowledgement: occurrence expired")
	ErrAckUsed       = errors.New("privacy acknowledgement: occurrence already used")
	ErrAckNotAllowed = errors.New("privacy acknowledgement: not accepted for this occurrence")
)

type occurrence struct {
	digests []string
	token   string
	expires time.Time
	used    bool
	ackable bool
}

var acks = struct {
	mu      sync.Mutex
	occ     map[string]*occurrence
	covered map[string]bool
	tokens  map[string]time.Time
}{occ: map[string]*occurrence{}, covered: map[string]bool{}, tokens: map[string]time.Time{}}

// ResetAckMemory clears the session memory (tests, and a new chat session).
func ResetAckMemory() {
	acks.mu.Lock()
	defer acks.mu.Unlock()
	acks.occ = map[string]*occurrence{}
	acks.covered = map[string]bool{}
	acks.tokens = map[string]time.Time{}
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

// coveredFindings reports whether every finding is personal data/financial
// from the composed text and every matched value was already acknowledged.
func coveredFindings(findings []privacy.Finding) bool {
	if !softFindings(findings) {
		return false
	}
	digests, all := findingDigests(findings)
	if !all {
		return false
	}
	acks.mu.Lock()
	defer acks.mu.Unlock()
	for _, d := range digests {
		if !acks.covered[d] {
			return false
		}
	}
	return true
}

func tokenKey(res Result) string {
	var parts []string
	for _, f := range res.Scan.Findings {
		parts = append(parts, f.Category+":"+f.Kind)
	}
	sort.Strings(parts)
	return string(res.Decision.Cause) + "|" + strings.Join(parts, ",")
}

// registerOccurrence records a refused, reviewable decision so the owner can
// acknowledge exactly it. Returns "" when no ack may be offered.
func registerOccurrence(res Result, ackable bool) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	id := "po-" + hex.EncodeToString(b[:])
	digests, _ := findingDigests(res.Scan.Findings)
	acks.mu.Lock()
	defer acks.mu.Unlock()
	now := time.Now()
	for k, o := range acks.occ { // bounded memory
		if now.After(o.expires) {
			delete(acks.occ, k)
		}
	}
	if len(acks.occ) > 256 {
		return ""
	}
	acks.occ[id] = &occurrence{digests: softDigests(res, digests), token: tokenKey(res), expires: now.Add(ackTTL), ackable: ackable}
	return id
}

func softDigests(res Result, digests []string) []string {
	if softFindings(res.Scan.Findings) {
		return digests
	}
	return nil
}

// Acknowledge records the owner's answer to one refused occurrence. It is
// refused in an agent run or plugin, for an unknown, expired or used id, and
// for an occurrence whose rule does not accept protocol acks (block).
func Acknowledge(id string) error {
	if AgentProcess() {
		return ErrAckNotAllowed
	}
	acks.mu.Lock()
	defer acks.mu.Unlock()
	o := acks.occ[id]
	switch {
	case o == nil:
		return ErrAckUnknown
	case time.Now().After(o.expires):
		delete(acks.occ, id)
		return ErrAckExpired
	case o.used:
		return ErrAckUsed
	case !o.ackable:
		return ErrAckNotAllowed
	}
	o.used = true
	for _, d := range o.digests {
		acks.covered[d] = true
	}
	if len(o.digests) == 0 {
		// Nothing value-keyed to remember (hard findings, declared categories):
		// a single resend of the same decision shape is admitted, once.
		acks.tokens[o.token] = o.expires
	}
	return nil
}

// consumeToken spends a one-shot acknowledgement for this decision shape.
func consumeToken(res Result) bool {
	acks.mu.Lock()
	defer acks.mu.Unlock()
	k := tokenKey(res)
	exp, ok := acks.tokens[k]
	if !ok {
		return false
	}
	delete(acks.tokens, k)
	return time.Now().Before(exp)
}
