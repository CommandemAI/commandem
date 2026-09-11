// Package capbroker is the hard-floor authorization broker (CapBroker phase 1,
// docs/cap-broker-design.md). It gives an unattended run a THIRD state between
// "denied forever" and "granted by config": mediated. The hard floor never
// leaves --disallowedTools; the agent's only path to a floor capability is the
// `cap exec` verb, which marshals argv (never a shell string) to a supervisor
// socket. The supervisor matches it against an IN-MEMORY grant minted by a live
// human ceremony, then EXECUTES the command itself with a clean env and pinned
// config -- so argument-level scoping and config-side-channel neutralization
// are real for the first time (a --disallowedTools pattern could do neither).
//
// The invariant: no file, config key, env var, argv, socket write, TTY answer,
// or process the agent can spawn ever creates, widens, extends, or replays
// capability. Capability lives only in the broker's memory and dies with it.
// Stated ceiling (§2.1): this defends config-file self-escalation (the real
// 2026-07-24 class) + confused agents; it does NOT defend a hostile same-uid
// agent that rewrites the commandem binary -- that needs a sandbox/Outpost.
//
// This file is the PURE core: the Grant, the whole-argv matcher, the
// per-binary dangerous-flag blocklist, and Suggest. No I/O, golden-testable.
package capbroker

import (
	"strings"
	"time"
)

// Grant is a single in-memory authorization. It is NEVER serialized to disk;
// there is deliberately no Marshal method. Counters live here and die with the
// broker (design attack #7: no artifact to forge, no ledger to roll back).
type Grant struct {
	Pattern  string    // exact argv joined by \x00, or a pinned pattern (see Match)
	RunID    string    // bound to the run that requested it
	WorkDir  string    // bound to the run's working dir
	Uses     int       // remaining uses; -1 = unlimited within TTL
	Deadline time.Time // hard expiry; zero = life of the run (broker lifetime)
	Factor   string    // "touchid" | "device:<name>" | "passphrase" (audit only)
	// BoundConfigHashes pins the resolved-effect inputs (.git/config, aws
	// config, source manifest) sampled at approval; a drift at exec => deny +
	// re-page (design attack #11: TOCTOU becomes a second card, not a bypass).
	BoundConfigHashes map[string]string
}

// expired reports whether the grant is past its deadline or out of uses.
func (g *Grant) expired(now time.Time) bool {
	if !g.Deadline.IsZero() && now.After(g.Deadline) {
		return true
	}
	return g.Uses == 0
}

// Match reports whether an argv is authorized by this grant's pattern. The
// pattern is either an EXACT argv (what `cap suggest` emits: every token fixed)
// or a PINNED pattern: fixed tokens, `*` allowed only WITHIN a single token
// (never as a whole trailing token that swallows the rest), and any token
// starting with `-` must be explicitly present in the pattern (a flag can never
// be introduced by a wildcard). Whole-command match; no shell string is ever
// parsed, so metacharacters can't appear.
func Match(pattern string, argv []string) bool {
	pats := strings.Split(pattern, "\x00")
	if len(pats) != len(argv) {
		return false // whole-argv: token count must match exactly
	}
	for i, p := range pats {
		if !tokenMatch(p, argv[i]) {
			return false
		}
	}
	return true
}

// tokenMatch matches ONE pattern token against ONE argv token. A `*` matches
// any run of non-space characters WITHIN the token but cannot cross the token
// boundary (there is no cross-token wildcard in a marshalled argv). A pattern
// token that is a bare flag prefix ("-", "--...") requires the argv token to
// equal it exactly UNLESS the pattern itself contains the wildcard -- so a
// wildcard can never conjure a flag the human did not type.
func tokenMatch(pat, tok string) bool {
	if !strings.Contains(pat, "*") {
		return pat == tok
	}
	// Glob within the token. Split on '*' and walk the fixed segments; a flag
	// (leading '-') with a wildcard is allowed only when the pattern's fixed
	// prefix is itself a flag (so `--profile=*` is fine, but `*` alone never
	// matches a token that starts with '-').
	if strings.HasPrefix(tok, "-") && !strings.HasPrefix(pat, "-") {
		return false
	}
	segs := strings.Split(pat, "*")
	// First segment must be a prefix.
	if !strings.HasPrefix(tok, segs[0]) {
		return false
	}
	rest := tok[len(segs[0]):]
	for i := 1; i < len(segs); i++ {
		seg := segs[i]
		if seg == "" {
			continue // trailing/adjacent '*'
		}
		idx := strings.Index(rest, seg)
		if idx < 0 {
			return false
		}
		rest = rest[idx+len(seg):]
	}
	// Last segment must be a suffix (index-walk above leaves `rest` after it;
	// if the pattern ends with a fixed segment it must reach the token end).
	last := segs[len(segs)-1]
	return strings.HasSuffix(tok, last)
}

// dangerousFlags is the per-binary flag blocklist -- flags that turn a
// scoped command back into a general one (redirect the endpoint, follow
// symlinks, run a subcommand). Shipped as DATA with a lockstep test so a new
// binary can't be brokered until its blocklist is written. Even inside an
// approved pattern, an argv containing one of these is denied (design §2.4).
var dangerousFlags = map[string][]string{
	"aws":   {"--endpoint-url", "--profile", "--cli-read-timeout", "--no-verify-ssl"},
	"git":   {"--receive-pack", "--upload-pack", "-c", "--exec"},
	"ssh":   {"-o", "-F", "-e", "-i"},
	"rsync": {"--rsync-path", "-e", "--rsh"},
	"scp":   {"-o", "-F", "-i", "-S"},
	"tar":   {"--use-compress-program", "--to-command"},
}

// binaryName is the first argv token's basename (the binary being brokered).
func binaryName(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	b := argv[0]
	if i := strings.LastIndex(b, "/"); i >= 0 {
		b = b[i+1:]
	}
	return b
}

// blockedFlag returns the first dangerous flag present in argv for its binary,
// or "" if none. Matches a flag token exactly or with an `=value` suffix.
func blockedFlag(argv []string) string {
	bad := dangerousFlags[binaryName(argv)]
	if bad == nil {
		return ""
	}
	for _, tok := range argv[1:] {
		key := tok
		if i := strings.Index(tok, "="); i >= 0 {
			key = tok[:i]
		}
		for _, f := range bad {
			if key == f {
				return f
			}
		}
	}
	return ""
}

// Suggest emits the narrowest pattern that authorizes exactly this argv: the
// exact argv (every token fixed), joined by \x00. `cap suggest` prints it in a
// human-readable form; this is the internal marshalled shape.
func Suggest(argv []string) string {
	return strings.Join(argv, "\x00")
}

// prettyPattern renders a marshalled pattern for display (nul -> space, a
// literal space inside a token is not possible in argv so this is unambiguous).
func prettyPattern(pattern string) string {
	return strings.ReplaceAll(pattern, "\x00", " ")
}
