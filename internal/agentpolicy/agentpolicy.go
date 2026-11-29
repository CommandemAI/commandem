// Package agentpolicy is the guardrail FLOOR for spawned agents, extracted from
// the internal/agents god package (roadmap phase 298) so it is independently
// auditable and importable by the non-claude (codex/gemini) paths. It depends
// only on the stdlib and internal/policy (the fleet-policy base) -- no agent
// runtime, no claude specifics -- so the crown-jewel denylist can be reviewed
// and reused in isolation.
//
// The FLOOR is applied via claude's --disallowedTools on every spawned agent.
// It has two tiers:
//   - the LIFTABLE remainder (git push / gh / curl / wget / WebFetch): reachable
//     by the per-run `--allow` / `--allow-web` escape hatches and by interactive
//     chat's human-gated elevation;
//   - the HARD FLOOR (history rewrite, remote shells, publishers, cloud CLIs):
//     never lifted on the agent's say-so, anywhere.
//
// All functions here are PURE and unit-testable without invoking claude. The
// internal/agents package re-exports every symbol so existing callers are
// unchanged; new code (codex/gemini) should import this package directly.
package agentpolicy

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
)

// RiskyToolDenylist is the default egress + history-rewrite floor, sourced from
// the fleet-policy layer (internal/policy). Applied via --disallowedTools to
// every spawned agent in every mode.
var RiskyToolDenylist = policy.DefaultFloor()

// WebFetchTools is the read-the-web subset of the floor that `--allow-web`
// re-permits for ONE run: claude's WebFetch plus the curl/wget shell clients.
// The rest of the floor stays denied (push/publish/ssh/scp/rsync/nc, cloud
// CLIs, git history rewrite) -- those move data OUT or escape the local repo.
// HONEST SCOPE: a fetch client can also POST data out, so --allow-web is a
// deliberate, per-run, LOGGED acceptance of web egress -- never a default, and
// the floor is still non-overridable for everything outside this subset.
var WebFetchTools = map[string]bool{
	"WebFetch":     true,
	"Bash(curl:*)": true,
	"Bash(wget:*)": true,
}

// HardFloor is the subset of RiskyToolDenylist that the per-run `--allow` escape
// hatch can NEVER lift, even when a user names it explicitly. These are
// irreversible or maximum-exfiltration: git HISTORY REWRITE
// (reset/rebase/filter-repo/filter-branch/remote/tag), REMOTE SHELLS + bulk
// copy (ssh/scp/sftp/rsync/nc/ncat/telnet), PACKAGE PUBLISHERS (npm/pnpm/yarn
// publish, twine, cargo publish, gem push), and the CLOUD CLIs (aws/gcloud/az).
// The escape hatch reaches only the LIFTABLE remainder -- git push / gh / the
// web-fetch clients (a power user pushing to their OWN remote is the legit
// case); it does not reach this floor. Everything here is (and stays) an entry
// of RiskyToolDenylist; the two are kept in lockstep by TestDenylistPartition.
var HardFloor = map[string]bool{
	// Git history rewrite / remote repoint / tag move.
	"Bash(git reset:*)":         true,
	"Bash(git rebase:*)":        true,
	"Bash(git filter-repo:*)":   true,
	"Bash(git filter-branch:*)": true,
	"Bash(git remote:*)":        true,
	"Bash(git tag:*)":           true,
	// Nested BARE agents launder the floor: a spawned agent inherits none of
	// this run's --disallowedTools wall (CapBroker phase 0, design row 10).
	"Bash(claude:*)":       true,
	"Bash(codex:*)":        true,
	"Bash(gemini:*)":       true,
	"Bash(agy:*)":          true,
	"Bash(grok:*)":         true,
	"Bash(goose:*)":        true,
	"Bash(opencode:*)":     true,
	"Bash(cursor-agent:*)": true,
	"Bash(copilot:*)":      true,
	"Bash(aider:*)":        true,
	// Remote shells + bulk copy (max exfiltration / lateral movement).
	"Bash(ssh:*)":    true,
	"Bash(scp:*)":    true,
	"Bash(sftp:*)":   true,
	"Bash(rsync:*)":  true,
	"Bash(nc:*)":     true,
	"Bash(ncat:*)":   true,
	"Bash(telnet:*)": true,
	// Package/artifact publishers (escape the local repo permanently).
	"Bash(npm publish:*)":   true,
	"Bash(pnpm publish:*)":  true,
	"Bash(yarn publish:*)":  true,
	"Bash(twine:*)":         true,
	"Bash(cargo publish:*)": true,
	"Bash(gem push:*)":      true,
	// Cloud CLIs (object stores, deploys, secret stores).
	"Bash(aws:*)":    true,
	"Bash(gcloud:*)": true,
	"Bash(az:*)":     true,
}

// FriendlyName maps a denylist entry to the short command a user types after
// `--allow`: "Bash(git push:*)" -> "git push"; "WebFetch" -> "WebFetch".
func FriendlyName(entry string) string {
	if strings.HasPrefix(entry, "Bash(") && strings.HasSuffix(entry, ":*)") {
		return entry[len("Bash(") : len(entry)-len(":*)")]
	}
	return entry
}

// MatchEntry maps a friendly `--allow` value (e.g. "git push", "gh", "curl",
// "WebFetch") to its canonical RiskyToolDenylist entry (e.g. "Bash(git
// push:*)", "WebFetch"). Matching is case-insensitive on the command inside
// Bash(...:*), and "WebFetch" is accepted directly. ok=false for anything not in
// RiskyToolDenylist AT ALL, so a typo is caught and reported rather than
// silently ignored.
func MatchEntry(allowValue string) (string, bool) {
	v := strings.TrimSpace(allowValue)
	if v == "" {
		return "", false
	}
	for _, entry := range RiskyToolDenylist {
		if strings.EqualFold(FriendlyName(entry), v) {
			return entry, true
		}
	}
	return "", false
}

// EffectiveDenylistWith is the --disallowedTools floor for a run WITH the per-run
// escape hatches applied. It starts from the full RiskyToolDenylist, then:
//   - if allowWeb, lifts the WebFetchTools subset (`--allow-web`);
//   - for each `--allow` value, resolves it via MatchEntry and either LIFTS it
//     (liftable remainder), REFUSES it (HardFloor -- named but never lifted), or
//     flags it UNKNOWN (not in RiskyToolDenylist at all).
//
// It returns the remaining denylist plus the three classification lists so the
// caller can log the escape hatch HONESTLY (what was lifted, what was refused at
// the hard floor, what was a typo). Pure + exported for unit testing.
func EffectiveDenylistWith(allowWeb bool, allow []string) (denylist, lifted, refused, unknown []string) {
	return EffectiveDenylistOver(RiskyToolDenylist, allowWeb, allow)
}

// EffectiveDenylistOver applies the per-run escape hatches (--allow-web /
// --allow) over an arbitrary BASE deny list -- the fleet-policy layer
// (internal/policy) computes the base per project, and this keeps the per-run
// semantics identical regardless of what the base is.
func EffectiveDenylistOver(base []string, allowWeb bool, allow []string) (denylist, lifted, refused, unknown []string) {
	liftedSet := map[string]bool{}
	refusedSet := map[string]bool{}
	for _, a := range allow {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		entry, ok := MatchEntry(a)
		if !ok {
			unknown = append(unknown, a)
			continue
		}
		if HardFloor[entry] {
			if !refusedSet[entry] {
				refusedSet[entry] = true
				refused = append(refused, entry)
			}
			continue
		}
		if !liftedSet[entry] {
			liftedSet[entry] = true
			lifted = append(lifted, entry)
		}
	}
	denylist = make([]string, 0, len(base))
	for _, t := range base {
		if allowWeb && WebFetchTools[t] {
			continue // --allow-web lifts the web-fetch subset
		}
		if liftedSet[t] {
			continue // --allow lifted this specific entry
		}
		denylist = append(denylist, t)
	}
	return denylist, lifted, refused, unknown
}

// EffectiveDenylist is the --disallowedTools floor for a run. allowWeb=false
// (every default path) is the full RiskyToolDenylist; allowWeb=true is the floor
// MINUS WebFetchTools -- the explicit opt-in for an agent that must read web
// content. Thin wrapper over EffectiveDenylistWith (no per-run `--allow`), kept
// so existing callers are unchanged. Pure + exported for unit testing.
func EffectiveDenylist(allowWeb bool) []string {
	dl, _, _, _ := EffectiveDenylistWith(allowWeb, nil)
	return dl
}

// ChatDenylist is the --disallowedTools floor for an INTERACTIVE chat session.
// allowElevated=false (the default) returns the full RiskyToolDenylist -- chat
// is then exactly as locked down as every other spawned agent, a hard wall with
// no override. allowElevated=true keeps ONLY the hard floor (HardFloor: history
// rewrite, remote shells, publishers, cloud CLIs) as a --disallowedTools wall
// and DROPS the liftable remainder (git push / gh / curl / wget / WebFetch) from
// it, so those tools reach the PreToolUse gate instead of being blocked before
// it -- the supervising human then Allow/Denies each one (never silent).
//
// It is the interactive analogue of the per-run `--allow` hatch: the SAME
// reachable set (RiskyToolDenylist minus HardFloor), but decided live by a
// watching human rather than a flag. The hard floor is NEVER liftable, here or
// anywhere. SAFETY: the caller MUST pass allowElevated=true ONLY when a live
// PreToolUse gate exists (settingsJSON != ""); without the gate, a dropped entry
// would run UNGATED. Pure + exported for unit testing.
func ChatDenylist(allowElevated bool) []string {
	if !allowElevated {
		return append([]string(nil), RiskyToolDenylist...)
	}
	out := make([]string, 0, len(RiskyToolDenylist))
	for _, t := range RiskyToolDenylist {
		if HardFloor[t] {
			out = append(out, t)
		}
	}
	return out
}

// MatchElevatedTool reports whether a gated tool call corresponds to a LIFTABLE
// denylist entry -- the set interactive chat elevates to a human prompt rather
// than hard-denying. `tool` is the claude tool name; `command` is the Bash
// command string (empty for non-Bash tools like WebFetch). It returns the
// friendly label for the prompt ("git push", "gh", "WebFetch") when matched. A
// hard-floor tool NEVER matches here (and can't reach the gate anyway -- claude
// blocks it via --disallowedTools), so an "elevated" label can only ever mark a
// liftable tool. The Bash match is word-boundary aware ("git push origin" hits
// "git push", but "git pushup" does not). Pure + exported for unit testing.
func MatchElevatedTool(tool, command string) (friendly string, ok bool) {
	cmd := guardCommand(command)
	for _, entry := range RiskyToolDenylist {
		if HardFloor[entry] {
			continue // hard floor is never elevated
		}
		if entry == tool { // a non-Bash tool entry, e.g. "WebFetch"
			return FriendlyName(entry), true
		}
		if strings.HasPrefix(entry, "Bash(") {
			prefix := FriendlyName(entry) // "git push", "gh", "curl", "wget"
			if cmd == prefix || strings.HasPrefix(cmd, prefix+" ") {
				return prefix, true
			}
		}
	}
	return "", false
}

// MatchFloorTool reports whether a gated tool call corresponds to a HARD-FLOOR
// denylist entry (git history rewrite, remote shells, publishers, cloud CLIs)
// -- the set that reaches the gate ONLY when the session armed one-time
// overrides (policyChatWall drops the floor from --disallowedTools there).
// Mirrors MatchElevatedTool's matching exactly; the two sets are disjoint by
// construction. Pure + exported for unit testing.
func MatchFloorTool(tool, command string) (friendly string, ok bool) {
	cmd := guardCommand(command)
	// Exact read-only agent CLI calls (help, version) are not a floor match
	// (owner decision 2026-11-28); every other agent CLI form still is.
	if tool == "Bash" && policy.ReadOnlyAgentCLI(cmd) {
		return "", false
	}
	for _, entry := range RiskyToolDenylist {
		if !HardFloor[entry] {
			continue
		}
		if entry == tool {
			return FriendlyName(entry), true
		}
		if strings.HasPrefix(entry, "Bash(") {
			prefix := FriendlyName(entry)
			if cmd == prefix || strings.HasPrefix(cmd, prefix+" ") {
				return prefix, true
			}
		}
	}
	return "", false
}

// Shell field separators and filesystem executable-case aliases must not
// bypass prefix checks. Subcommand/argument case and punctuation remain literal:
// GIT push can execute git push on a case-insensitive volume; GIT PUSH is not
// the same Git subcommand. This remains a prefix matcher, not a shell parser.
func guardCommand(command string) string {
	fields := strings.FieldsFunc(strings.TrimSpace(command), func(r rune) bool {
		return r == ' ' || r == '\t'
	})
	if len(fields) > 0 {
		fields[0] = strings.ToLower(fields[0])
	}
	// Match the program actually run: its base name, and git without its
	// global options, so /usr/bin/claude and `git -C dir push` are not escapes.
	return policy.ExecForm(strings.Join(fields, " "))
}
