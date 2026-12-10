// Package policy is the FLEET POLICY layer: an editable never / ask-first /
// allowed command policy applied across every repo and agent commandem
// dispatches. No orchestrator on the market has this layer -- single-agent
// tools have per-repo lists (claude's settings.json permissions), but nothing
// spans 40 repos and several agent CLIs with one policy and one audit surface.
//
// DOCTRINE (user decision, 2026-07-18, recorded in memory as
// editable-guardrail-floor): every tier is user-editable, INCLUDING the
// shipped default floor -- lifts via the explicit `unsafe_allow` key. The
// invariant is DISCLOSURE, not immutability: a lift must be explicit in
// config (greppable), surfaced by `commandem policy ls/test`, and disclosed
// at run start by the enforcement callers. "An unattended agent cannot push
// UNLESS you explicitly allowed it" is the honest claim.
//
// Tiers, top to bottom (later = closer to the run, all editable):
//
//	default floor  -- DefaultFloor(), ships with commandem; just the default
//	                  content of the deny tier, not a special immutable kind
//	global policy  -- ~/.../commandem/policy.toml (hand-editable; the verb
//	                  edits it comment-preservingly via internal/tomledit)
//	project policy -- a [policy] table in the repo's commandem.toml; Ask/Deny
//	                  restrict, Allow/unsafe_allow need owner admission
//	per-run flags  -- --allow-web / --allow (agents.EffectiveDenylistWith,
//	                  unchanged semantics, applied by the runtime last)
//
// Enforcement mapping is HONEST per agent: claude gets the deny tier
// precisely (--disallowedTools) and ask-first via the PreToolUse gate where
// a human is present; in an UNATTENDED run ask-first folds into deny (no
// human to ask -- "ask me first" means "not without me"). codex/gemini get
// best-effort sandbox mapping (the existing cross-agent parity doctrine).
package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/manifestfix"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// DefaultFloor is the shipped default deny tier. It moved here from
// internal/agents (agents.RiskyToolDenylist now aliases it) so the policy
// layer owns the canonical data without an import cycle. Content unchanged:
// git history/remote, network clients, publishers, cloud CLIs, WebFetch.
func DefaultFloor() []string {
	return []string{
		"Bash(git push:*)",
		"Bash(git reset:*)",
		"Bash(git rebase:*)",
		"Bash(git filter-repo:*)",
		"Bash(git filter-branch:*)",
		"Bash(git remote:*)",
		"Bash(git tag:*)",
		"Bash(gh:*)",
		// Nested BARE agents (CapBroker phase 0, design row 10): the floor
		// can be laundered through `Bash(claude ...)` -- a spawned bare
		// claude inherits none of --disallowedTools, so every entry above
		// evaporates one process down. Deny the agent binaries themselves.
		"Bash(claude:*)",
		"Bash(codex:*)",
		"Bash(gemini:*)",
		"Bash(agy:*)",
		"Bash(grok:*)",
		"Bash(goose:*)",
		"Bash(opencode:*)",
		"Bash(cursor-agent:*)",
		"Bash(copilot:*)",
		"Bash(aider:*)",
		"Bash(curl:*)",
		"Bash(wget:*)",
		"Bash(rsync:*)",
		"Bash(scp:*)",
		"Bash(sftp:*)",
		"Bash(ssh:*)",
		"Bash(nc:*)",
		"Bash(ncat:*)",
		"Bash(telnet:*)",
		"Bash(npm publish:*)",
		"Bash(pnpm publish:*)",
		"Bash(yarn publish:*)",
		"Bash(twine:*)",
		"Bash(cargo publish:*)",
		"Bash(gem push:*)",
		"Bash(aws:*)",
		"Bash(gcloud:*)",
		"Bash(az:*)",
		"WebFetch",
	}
}

// ProtectedFloor is the subset of DefaultFloor that stays enforced in Full
// access (and walled, not prompted, in the Guarded tiers) unless the owner
// lifts it: git history rewrite, remote shells and bulk copy, package
// publishers, cloud CLIs and nested agent CLIs. It is NOT a never-liftable
// tier (owner decision 2026-12-06, Mission m-f3cedb8a, restoring 2026-07-18):
// every floor entry lifts from the owner's own policy via unsafe_allow, and
// every lift is disclosed. What the set decides is only which entries Full
// keeps enforced; git push / gh / curl / wget / WebFetch stay allowed in Full.
//
// The self-escalation fix of 2026-07-24 stays: a lift counts only from the
// owner-controlled global policy, never from a repository's commandem.toml.
func ProtectedFloor() []string {
	return []string{
		// The floor cannot be laundered through a nested bare claude -- the
		// nested bare agents launder the wall -- a spawned agent inherits none
		// of this run's --disallowedTools (CapBroker phase 0, design row 10).
		"Bash(claude:*)",
		"Bash(codex:*)",
		"Bash(gemini:*)",
		"Bash(agy:*)",
		"Bash(grok:*)",
		"Bash(goose:*)",
		"Bash(opencode:*)",
		"Bash(cursor-agent:*)",
		"Bash(copilot:*)",
		"Bash(aider:*)",
		"Bash(git reset:*)", "Bash(git rebase:*)", "Bash(git filter-repo:*)",
		"Bash(git filter-branch:*)", "Bash(git remote:*)", "Bash(git tag:*)",
		"Bash(ssh:*)", "Bash(scp:*)", "Bash(sftp:*)", "Bash(rsync:*)",
		"Bash(nc:*)", "Bash(ncat:*)", "Bash(telnet:*)",
		"Bash(npm publish:*)", "Bash(pnpm publish:*)", "Bash(yarn publish:*)",
		"Bash(twine:*)", "Bash(cargo publish:*)", "Bash(gem push:*)",
		"Bash(aws:*)", "Bash(gcloud:*)", "Bash(az:*)",
	}
}

func protectedFloorSet() map[string]bool {
	m := make(map[string]bool, 40)
	for _, e := range ProtectedFloor() {
		m[e] = true
	}
	return m
}

// Policy is one tier's user-authored rules, as written in TOML. Entries are
// FRIENDLY command prefixes ("git push", "gh", "WebFetch") or full canonical
// forms ("Bash(git push:*)"); NormalizeEntry maps between them.
type Policy struct {
	readErr            error         // unavailable owner rules must never be mistaken for defaults
	fallback           *FallbackNote // set when Deny/Ask come from the last-known-good snapshot
	refusedUnsafeAllow []string      // changed after authorization; disclosed as refusals
	Deny               []string      `toml:"deny"`
	Ask                []string      `toml:"ask"`
	Allow              []string      `toml:"allow"`
	UnsafeAllow        []string      `toml:"unsafe_allow"`
	// FloorMode is a RETIRED key (owner decision 2026-12-06, Mission
	// m-f3cedb8a): it once decided whether unsafe_allow could reach the hard
	// floor. Every floor entry is now liftable by the owner, so the value is
	// parsed and echoed for old files and has no effect.
	FloorMode string `toml:"floor_mode"`
	// SiteDeployProjects (global policy.toml only) names the owner's own
	// Cloudflare Pages projects whose `wrangler pages deploy` runs without a
	// card outside Ask mode. See SiteDeployProjects.
	SiteDeployProjects []string `toml:"site_deploy_projects"`
}

// Rule is one effective entry with its provenance, for `policy ls/test` and
// the run-start disclosure.
type Rule struct {
	Entry  string `json:"entry"`  // canonical form ("Bash(git push:*)")
	Tier   string `json:"tier"`   // "deny" | "ask" | "allow" | "lift"
	Source string `json:"source"` // "floor" | "global" | "project"
}

// Effective is the merged policy for one project.
type Effective struct {
	ReadErrors []string `json:"read_errors,omitempty"`
	// Unavailable names each rule source that could not be read and why, so
	// a readout can still show the rules that did load. Added beside
	// ReadErrors, which is unchanged.
	Unavailable   []UnavailableSource `json:"unavailable,omitempty"`
	fallbackCause error
	// Fallbacks name a project policy enforced from its last-known-good
	// snapshot because the manifest no longer parses. Never silent.
	Fallbacks []string `json:"fallbacks,omitempty"`
	Deny      []Rule   `json:"deny"`
	Ask       []Rule   `json:"ask"`
	Allow     []Rule   `json:"allow"`
	// Lifts are floor entries REMOVED by unsafe_allow -- the disclosure
	// payload: enforcement callers print these at run start.
	Lifts []Rule `json:"lifts"`
	// NamedLifts are the named floor entries (named.go) the owner lifted.
	// Kept apart from Lifts so no consumer that matches Lifts against command
	// prefixes ever sees a class name.
	NamedLifts []Rule `json:"named_lifts,omitempty"`
	// RefusedLifts are unsafe_allow entries that named a HARD-FLOOR command:
	// the request is IGNORED (the entry stays denied) and recorded here so the
	// attempt is visible in `policy ls/test` rather than silently dropped.
	RefusedLifts []Rule `json:"refused_lifts,omitempty"`
	// FloorMode is the resolved hardness posture (see Policy.FloorMode).
	FloorMode string `json:"floor_mode,omitempty"`
}

// GlobalPath is the hand-editable global policy file.
func GlobalPath() string { return support.Path("policy.toml") }

// LoadGlobal reads policy.toml. Missing means the shipped default; unreadable
// or invalid rules carry an error through Effective.ReadError.
func LoadGlobal() Policy {
	b, err := os.ReadFile(GlobalPath())
	return parseGlobal(b, err)
}

// parseGlobal turns the bytes (or the read error) of policy.toml into a Policy.
func parseGlobal(b []byte, err error) Policy {
	var p Policy
	path := GlobalPath()
	if err != nil {
		if os.IsNotExist(err) {
			return p
		}
		return Policy{readErr: fmt.Errorf("global policy cannot be read: %w", err)}
	}
	if err := toml.Unmarshal(b, &p); err != nil {
		return Policy{readErr: fmt.Errorf("global policy %s is invalid TOML; repair it before dispatch", path)}
	}
	return p
}

// LoadProject reads the hand-authored [policy] table. Missing is optional;
// unreadable/invalid is unavailable, not an empty owner policy, unless a
// last-known-good snapshot exists (cache.go), which is enforced instead and
// announced.
func LoadProject(workingDir string) Policy { return loadProject(workingDir, true) }

func loadProject(workingDir string, announce bool) Policy {
	if strings.TrimSpace(workingDir) == "" {
		return Policy{}
	}
	var wrap struct {
		Policy Policy `toml:"policy"`
	}
	path := registry.ManifestPath(workingDir)
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Policy{}
		}
		return Policy{readErr: fmt.Errorf("project policy cannot be read: %w", err)}
	}
	if err := toml.Unmarshal(b, &wrap); err != nil {
		cause := brokenManifestError(path, b)
		rec, ok := readCache(path)
		if !ok {
			return Policy{readErr: cause}
		}
		d := manifestfix.Diagnose(b)
		note := &FallbackNote{ManifestPath: path, Cause: d.Message(filepath.Base(path)), SnapshotFrom: rec.SavedAt, sourceError: cause}
		if d.Kind == manifestfix.KindOK {
			note.Cause = filepath.Base(path) + " has an invalid [policy] table"
		}
		if announce {
			announceFallback(*note)
		}
		return Policy{Deny: rec.Deny, Ask: rec.Ask, fallback: note}
	}
	saveGoodPolicy(path, b, wrap.Policy)
	return wrap.Policy
}

// ReadError refuses dispatch when required owner rules could not be loaded.
func (e Effective) ReadError() error {
	if len(e.ReadErrors) == 0 {
		return nil
	}
	return fmt.Errorf("policy unavailable: %s; repair the named file, or move it aside before retrying. Moving the owner policy file aside restores shipped defaults", strings.Join(e.ReadErrors, "; "))
}

// ApprovalSourceError also reports a project fallback. The cached restrictions
// can support dispatch, but cannot authorize grant reuse or a scoped approval.
func (e Effective) ApprovalSourceError() error {
	if err := e.ReadError(); err != nil {
		return err
	}
	return e.fallbackCause
}

// NormalizeEntry maps a user pattern to canonical form:
//
//	"WebFetch" / "webfetch"        -> "WebFetch"
//	"Bash(git push:*)"             -> unchanged
//	"git push" / "gh" / "aws s3"   -> "Bash(git push:*)" etc.
func NormalizeEntry(s string) string {
	v := strings.TrimSpace(s)
	if v == "" {
		return ""
	}
	if strings.EqualFold(v, "WebFetch") {
		return "WebFetch"
	}
	if strings.HasPrefix(v, "Bash(") && strings.HasSuffix(v, ":*)") {
		return v
	}
	return "Bash(" + v + ":*)"
}

// FriendlyName is the inverse: the human form of a canonical entry.
func FriendlyName(entry string) string {
	if strings.HasPrefix(entry, "Bash(") && strings.HasSuffix(entry, ":*)") {
		return entry[len("Bash(") : len(entry)-len(":*)")]
	}
	return entry
}

// EffectiveFor merges floor + global + project for one project. workingDir may
// be "" (no project context: global-only).
func EffectiveFor(workingDir string) Effective {
	return effective(pinnedGlobal(), pinnedProject(workingDir))
}

// pinnedProject is workingDir's project policy for an authorized run. While
// the run pin is active, the first read of each directory takes a
// ProjectSnapshot and later reads go through it, so a run that rewrites its
// own commandem.toml can tighten itself but never delete a deny or ask rule.
// Outside a pinned run the file is read live. Honest scope: the pin lives in
// this process; a separate hook process re-reads the file. Task t-ed6f8fde.
func pinnedProject(workingDir string) Policy {
	pinned.Lock()
	if !pinned.active {
		pinned.Unlock()
		if os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
			return childProjectPolicy(workingDir)
		}
		return LoadProject(workingDir)
	}
	s := pinProjectLocked(workingDir)
	pinned.Unlock()
	return s.Load()
}

// PinProject takes workingDir's project snapshot now and, inside an
// authorized run (PinGlobal), registers it so every later EffectiveFor read
// of that directory goes through it. Called at a run's start so a write
// before the first read cannot win. An existing run snapshot is reused.
func PinProject(workingDir string) ProjectSnapshot {
	pinned.Lock()
	defer pinned.Unlock()
	if !pinned.active {
		return SnapshotProject(workingDir)
	}
	return pinProjectLocked(workingDir)
}

// PinProjectFrom registers dir (a fan-out worker's fresh worktree) with the
// rules the run pinned for from (its primary checkout), so the worker keeps
// the primary's deny and ask rules and gains no allow the primary lacked.
// Outside a run pin it is a no-op. The return value releases a newly
// registered worktree pin when its caller's claim ends. Existing pins are
// retained, and the key is resolved now because the worktree may be gone
// by the time the caller releases the pin.
func PinProjectFrom(dir, from string) func() {
	pinned.Lock()
	defer pinned.Unlock()
	if !pinned.active || dir == "" {
		return func() {}
	}
	// Use the primary baseline. A transient live read error must not
	// become a later worktree's permanent starting state.
	base := pinProjectLocked(from).pol
	key := projectPinKey(dir)
	_, alreadyPinned := pinned.projects[key]
	own := pinProjectLocked(dir)
	if base.readErr != nil {
		own.pol.readErr = base.readErr
	} else if own.pol.readErr == nil {
		own.pol.Deny = unionEntries(base.Deny, own.pol.Deny)
		own.pol.Ask = unionEntries(base.Ask, own.pol.Ask)
		own.pol.Allow = intersectEntries(base.Allow, own.pol.Allow)
		own.pol.UnsafeAllow = intersectEntries(base.UnsafeAllow, own.pol.UnsafeAllow)
	}
	pinned.projects[key] = own
	if alreadyPinned {
		return func() {}
	}
	return func() {
		pinned.Lock()
		defer pinned.Unlock()
		delete(pinned.projects, key)
	}
}

func pinProjectLocked(workingDir string) ProjectSnapshot {
	key := projectPinKey(workingDir)
	s, ok := pinned.projects[key]
	if !ok {
		s = SnapshotProject(workingDir)
		if os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
			// A child re-pin starts from what its parent authorized.
			s.pol = childProjectPolicy(workingDir)
		}
		if pinned.projects == nil {
			pinned.projects = map[string]ProjectSnapshot{}
		}
		pinned.projects[key] = s
	}
	return s
}

// projectPinKey names one project directory however it is spelled (trailing
// slash, relative path, symlink), so an alias cannot read around the pin.
func projectPinKey(dir string) string {
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return filepath.Clean(dir)
}

// AUTHORIZATION PIN (release gate H2).
//
// The global policy.toml is the OWNER's posture, and unsafe_allow
// there is a sanctioned way to lift the floor -- unlike a repo manifest,
// which is refused because the repo is agent-writable (audit C2, 2026-07-24).
//
// The gap that leaves: claudeArgs calls EffectiveFor on EVERY turn, re-reading
// that file, and an unattended agent holds ordinary write tools with absolute
// paths. Nothing denies writing the support dir -- deliberately, since local
// writes are reversible. So the C2 escalation was reachable through the other
// file: rewrite policy.toml on turn N, run ssh on turn N+1, with only a stderr
// disclosure nobody reads.
//
// The fix is not to distrust the owner. It is to fix WHEN the posture is read:
// a run operates under the policy that was in force when it was AUTHORIZED,
// and a mid-flight edit of that file does not reach the run that made it. So
// PinGlobal captures the bytes at run start; while pinned, a global file whose
// content has CHANGED is not honored for hard-floor lifts.
//
// Honest scope, in the denylist's own class: this stops the run from editing
// its own permissions underneath itself. It does not stop a user (or a second
// process) from legitimately changing policy between runs, which is the point.
var pinned struct {
	sync.RWMutex
	active   bool
	sum      [32]byte
	projects map[string]ProjectSnapshot
}

// PinGlobal freezes the global policy as it stands right now. Called where a
// run is authorized (autopilot, the runner), never on an interactive path.
func PinGlobal() {
	b, _ := os.ReadFile(GlobalPath())
	pinned.Lock()
	if !pinned.active {
		pinned.projects = nil // a fresh authorization; a re-pin keeps snapshots
	}
	pinned.active = true
	pinned.sum = sha256.Sum256(b)
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
		pinned.sum = inheritedPin()
	}
	pinned.Unlock()
}

const pinEnv = "COMMANDEM_POLICY_PIN_SHA256"

// inheritedPin refuses a missing or malformed child authorization by using a
// digest that cannot match an ordinary policy file. This is best-effort like
// the unattended marker itself; stripping environment is not sandboxed here.
func inheritedPin() (sum [32]byte) {
	b, err := hex.DecodeString(os.Getenv(pinEnv))
	if err == nil && len(b) == len(sum) {
		copy(sum[:], b)
	}
	return sum
}

// PinnedEnvironment carries the original authorization to provider children.
// It contains only a digest, never policy contents or credentials.
func PinnedEnvironment() string {
	pinned.RLock()
	active, sum := pinned.active, pinned.sum
	pinned.RUnlock()
	if !active {
		if os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
			sum = inheritedPin()
		} else {
			b, _ := os.ReadFile(GlobalPath())
			sum = sha256.Sum256(b)
		}
	}
	return pinEnv + "=" + hex.EncodeToString(sum[:])
}

// UnpinGlobal releases the pin (run finished, or a test).
func UnpinGlobal() {
	pinned.Lock()
	pinned.active = false
	pinned.projects = nil
	pinned.Unlock()
}

// pinnedGlobal returns the global policy for evaluation. While pinned, a
// global file that no longer matches what the run was authorized under loses
// its floor-lifting power -- the rest of the file still applies, since a
// DENY-tightening edit is never an escalation and there is no reason to ignore
// one.
func pinnedGlobal() Policy {
	b, err := os.ReadFile(GlobalPath())
	return restrictGlobalRunPin(parseGlobal(b, err), sha256.Sum256(b))
}

func restrictGlobalRunPin(g Policy, digest [32]byte) Policy {
	pinned.RLock()
	active, want := pinned.active, pinned.sum
	pinned.RUnlock()
	if !active {
		if os.Getenv("COMMANDEM_AGENT_RUN") != "1" {
			return g
		}
		want = inheritedPin()
	}
	if digest == want {
		return g
	}
	// Changed under a live run: keep the file's rules, drop its authority to
	// lift the floor. effective() then records the attempt in RefusedLifts,
	// so the refusal is visible rather than silent.
	g.FloorMode = "hard"
	g.refusedUnsafeAllow = unionEntries(g.refusedUnsafeAllow, g.UnsafeAllow)
	g.UnsafeAllow = nil
	return g
}

// GlobalSnapshot is the global policy as one chat session found it at start
// (parsed from the very bytes that were hashed, so the digest and the rules
// cannot disagree). Mission m-9f0d252a.
type GlobalSnapshot struct {
	pol Policy
	sum [32]byte
	ok  bool
}

// SnapshotGlobal captures the global policy now.
func SnapshotGlobal() GlobalSnapshot {
	b, err := os.ReadFile(GlobalPath())
	return GlobalSnapshot{pol: parseGlobal(b, err), sum: sha256.Sum256(b), ok: true}
}

// Load is the global policy for one decision in the session that took the
// snapshot. The process-wide pin above covers agent runs; an interactive chat
// lives in the long-running app process, so each chat gate keeps its own
// snapshot. A mid-session edit of policy.toml, by the agent or anyone, may
// TIGHTEN this session at once (deny and ask rules are the union of the start
// and the current file, so deleting an Ask rule changes nothing until the next
// session) but never LOOSEN it: allow rules and floor lifts are the
// intersection of the start and the current file, and a lift needs
// floor_mode "disclosed" in both. The next session starts from the new file.
func (s GlobalSnapshot) Load() Policy {
	b, err := os.ReadFile(GlobalPath())
	digest := sha256.Sum256(b)
	// A session snapshot must keep any earlier process authorization pin.
	cur := restrictGlobalRunPin(parseGlobal(b, err), digest)
	if s.ok && s.pol.readErr != nil {
		// The policy could not be read when this chat started. Fail closed for
		// the whole session: never adopt a file that appears later as the pin
		// (it would let the next edit, valid or not, define what this session
		// may do). Rules in the current file still tighten; the read error makes
		// the gate ask for every call and refuse unattended runs until the owner
		// repairs the file AND starts a new chat.
		cur.readErr = fmt.Errorf("the global policy was unreadable when this chat started (%v); repair it, then start a new chat", s.pol.readErr)
		// Only tightening carries over: no allow rule and no floor lift from a
		// file this session never pinned.
		cur.refusedUnsafeAllow = unionEntries(cur.refusedUnsafeAllow, cur.UnsafeAllow)
		cur.Allow, cur.UnsafeAllow, cur.FloorMode = nil, nil, "hard"
		return cur
	}
	if !s.ok || digest == s.sum || cur.readErr != nil {
		return cur
	}
	out := cur
	out.Deny = unionEntries(s.pol.Deny, cur.Deny)
	out.Ask = unionEntries(s.pol.Ask, cur.Ask)
	out.Allow = intersectEntries(s.pol.Allow, cur.Allow)
	out.UnsafeAllow = intersectEntries(s.pol.UnsafeAllow, cur.UnsafeAllow)
	out.refusedUnsafeAllow = unionEntries(cur.refusedUnsafeAllow, subtractEntries(cur.UnsafeAllow, out.UnsafeAllow))
	return out
}

// ProjectSnapshot is the project's commandem.toml [policy] as one chat
// session found it at spawn. The repository file is writable by the agent
// itself, so without a pin it could DELETE a deny or ask rule mid-session and
// loosen its own next call. (An allow it adds is already inert: effective()
// ignores repository allow.) Load follows GlobalSnapshot.Load (deny and ask are
// the union of start and now, allow and unsafe_allow the intersection) with
// three differences: there is no start/now digest shortcut (the union and
// intersection are idempotent on an unchanged file); there is no floor_mode
// handling (retired, and a repository can never lift the floor); and a
// current read error returns the current file as is (the live error already
// fails the decision closed). A policy unreadable at start stays failed for
// the session, as for the global pin. Because repository allow is inert, the
// allow/unsafe_allow intersections currently change no decision; they are kept
// so the pin stays correct if repository allow ever gains authority.
// Mission m-9f0d252a.
type ProjectSnapshot struct {
	dir string
	pol Policy
	ok  bool
}

// SnapshotProject captures workingDir's project policy now.
func SnapshotProject(workingDir string) ProjectSnapshot {
	return ProjectSnapshot{dir: workingDir, pol: LoadProject(workingDir), ok: true}
}

// Dir is the project directory this snapshot was taken for.
func (s ProjectSnapshot) Dir() string { return s.dir }

// Valid reports whether a snapshot was taken.
func (s ProjectSnapshot) Valid() bool { return s.ok }

// Load is the project policy for one decision in the session that took the
// snapshot.
func (s ProjectSnapshot) Load() Policy {
	cur := LoadProject(s.dir)
	if !s.ok {
		return cur
	}
	if s.pol.readErr != nil {
		cur.readErr = fmt.Errorf("the project policy was unreadable when this authorized session started (%v); repair it, then restart the runner or start a new session", s.pol.readErr)
		cur.Allow, cur.refusedUnsafeAllow, cur.UnsafeAllow = nil, cur.UnsafeAllow, nil
		return cur
	}
	if cur.readErr != nil {
		return cur
	}
	out := cur
	out.Deny = unionEntries(s.pol.Deny, cur.Deny)
	out.Ask = unionEntries(s.pol.Ask, cur.Ask)
	out.Allow = intersectEntries(s.pol.Allow, cur.Allow)
	out.UnsafeAllow = intersectEntries(s.pol.UnsafeAllow, cur.UnsafeAllow)
	out.refusedUnsafeAllow = subtractEntries(cur.UnsafeAllow, out.UnsafeAllow)
	return out
}

func entrySet(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, e := range list {
		m[NormalizeEntry(e)] = true
	}
	return m
}

func unionEntries(a, b []string) []string {
	seen := entrySet(a)
	out := append([]string(nil), a...)
	for _, e := range b {
		if !seen[NormalizeEntry(e)] {
			seen[NormalizeEntry(e)] = true
			out = append(out, e)
		}
	}
	return out
}

func intersectEntries(a, b []string) []string {
	in := entrySet(a)
	var out []string
	for _, e := range b {
		if in[NormalizeEntry(e)] {
			out = append(out, e)
		}
	}
	return out
}

func subtractEntries(a, b []string) []string {
	drop := entrySet(b)
	var out []string
	for _, e := range a {
		if !drop[NormalizeEntry(e)] {
			out = append(out, e)
		}
	}
	return out
}

// GlobalReadError is the owner policy.toml read or parse error, if any, on its
// own so health can report it once for the fleet.
func GlobalReadError() error { return LoadGlobal().readErr }

// ProjectReadError is this project's own commandem.toml [policy] read or
// parse error, if any.
func ProjectReadError(workingDir string) error { return loadProject(workingDir, false).readErr }

// EffectiveMerge merges two explicit tiers -- the exported form of the merge
// for callers/tests that construct policies in memory (EffectiveFor is the
// file-loading production path).
func EffectiveMerge(global, project Policy) Effective { return effective(global, project) }

func effective(global, project Policy) Effective {
	var eff Effective
	for i, p := range []Policy{global, project} {
		if p.readErr != nil {
			eff.ReadErrors = append(eff.ReadErrors, p.readErr.Error())
			src := "owner"
			if i == 1 {
				src = "project"
			}
			eff.Unavailable = append(eff.Unavailable, UnavailableSource{Source: src, Reason: p.readErr.Error()})
		}
	}
	if project.fallback != nil {
		eff.Fallbacks = append(eff.Fallbacks, project.fallback.Line())
		eff.fallbackCause = project.fallback.sourceError
	}
	for _, s := range global.refusedUnsafeAllow {
		if n := NamedEntryName(s); n != "" {
			eff.RefusedLifts = append(eff.RefusedLifts, Rule{Entry: n, Tier: "deny", Source: "global"})
			continue
		}
		if e := NormalizeEntry(s); e != "" {
			eff.RefusedLifts = append(eff.RefusedLifts, Rule{Entry: e, Tier: "deny", Source: "global"})
		}
	}

	// unsafe_allow lifts: canonical set + provenance.
	lifted := map[string]string{} // entry -> source
	for _, s := range global.UnsafeAllow {
		if n := NamedEntryName(s); n != "" {
			eff.NamedLifts = append(eff.NamedLifts, Rule{Entry: n, Tier: "lift", Source: "global"})
			continue
		}
		if e := NormalizeEntry(s); e != "" {
			lifted[e] = "global"
		}
	}
	for _, s := range project.UnsafeAllow {
		if n := NamedEntryName(s); n != "" {
			eff.RefusedLifts = append(eff.RefusedLifts, Rule{Entry: n, Tier: "deny", Source: "project"})
			continue
		}
		if e := NormalizeEntry(s); e != "" {
			// A repository declaration is not an owner decision, attended or
			// unattended. Keep its request visible without granting the lift.
			eff.RefusedLifts = append(eff.RefusedLifts, Rule{Entry: e, Tier: "deny", Source: "project"})
		}
	}

	// Floor minus lifts. Only the owner's global policy lifts (repository
	// lifts were refused above). floor_mode is read for compatibility and
	// has no effect: no floor entry is non-liftable.
	eff.FloorMode = global.FloorMode
	seen := map[string]bool{}
	for _, e := range DefaultFloor() {
		if src, ok := lifted[e]; ok {
			eff.Lifts = append(eff.Lifts, Rule{Entry: e, Tier: "lift", Source: src})
			continue
		}
		eff.Deny = append(eff.Deny, Rule{Entry: e, Tier: "deny", Source: "floor"})
		seen["floor\x00deny\x00"+e] = true
	}
	// User deny additions (an unsafe_allow does NOT lift a user deny -- to
	// un-deny a rule you remove the rule; lifts only reach the shipped floor).
	addDeny := func(list []string, src string) {
		for _, s := range list {
			e := NormalizeEntry(s)
			key := src + "\x00deny\x00" + e
			if e == "" || seen[key] {
				continue
			}
			eff.Deny = append(eff.Deny, Rule{Entry: e, Tier: "deny", Source: src})
			seen[key] = true
		}
	}
	addDeny(global.Deny, "global")
	// Keep repository restrictions even when the owner has an equal rule:
	// a more-specific owner allow must not erase the repository constraint.
	projectDenySeen := map[string]bool{}
	for _, value := range project.Deny {
		if entry := NormalizeEntry(value); entry != "" && !projectDenySeen[entry] {
			eff.Deny = append(eff.Deny, Rule{Entry: entry, Tier: "deny", Source: "project"})
			projectDenySeen[entry] = true
		}
	}

	// Owner Ask retains its tier even when another source/tier has the same
	// entry. Repository Ask remains a separate restriction below.
	allowSet := map[string]string{}
	for _, s := range global.Allow {
		if e := NormalizeEntry(s); e != "" {
			allowSet[e] = "global"
		}
	}
	// Project Allow declarations are unapproved proposals, not operative
	// permission grants. Owner rules and existing explicit operation grants
	// remain independent authority; this merge creates no admission record.

	askSeen := map[string]bool{}
	addAsk := func(list []string, src string) {
		for _, s := range list {
			e := NormalizeEntry(s)
			key := src + "\x00ask\x00" + e
			if e == "" || askSeen[key] {
				continue
			}
			eff.Ask = append(eff.Ask, Rule{Entry: e, Tier: "ask", Source: src})
			askSeen[key] = true
		}
	}
	addAsk(global.Ask, "global")
	projectAskSeen := map[string]bool{}
	for _, value := range project.Ask {
		if entry := NormalizeEntry(value); entry != "" && !projectAskSeen[entry] {
			eff.Ask = append(eff.Ask, Rule{Entry: entry, Tier: "ask", Source: "project"})
			projectAskSeen[entry] = true
		}
	}

	// Allow entries recorded for ls/test visibility (sorted for stable output).
	allows := make([]string, 0, len(allowSet))
	for e := range allowSet {
		allows = append(allows, e)
	}
	sort.Strings(allows)
	for _, e := range allows {
		eff.Allow = append(eff.Allow, Rule{Entry: e, Tier: "allow", Source: allowSet[e]})
	}
	return eff
}

// DenyEntries returns the deny tier as plain --disallowedTools entries.
func (e Effective) DenyEntries() []string {
	out := make([]string, 0, len(e.Deny))
	for _, r := range e.Deny {
		out = append(out, r.Entry)
	}
	return out
}

// UnattendedDenyEntries is the deny set for a run with NO human present:
// ask-first folds into deny ("ask me first" means "not without me").
func (e Effective) UnattendedDenyEntries() []string {
	out := e.DenyEntries()
	for _, r := range e.Ask {
		out = append(out, r.Entry)
	}
	return out
}

// DisclosureLines renders the run-start disclosure for any lifts -- the
// invariant that replaced immutability. Empty when nothing is lifted.
func (e Effective) DisclosureLines() []string {
	var out []string
	if err := e.ReadError(); err != nil {
		out = append(out, err.Error())
	}
	out = append(out, e.Fallbacks...)
	for _, l := range e.Lifts {
		out = append(out, fmt.Sprintf(
			"policy: floor lifted: %q is PERMITTED by unsafe_allow (%s policy)",
			FriendlyName(l.Entry), l.Source))
	}
	for _, l := range e.NamedLifts {
		out = append(out, namedDisclosure(l))
	}
	for _, r := range e.RefusedLifts {
		reason := "global policy changed after run authorization"
		if r.Source == "project" {
			reason = "repository policy needs an explicit owner decision to lift the floor: a repository's commandem.toml cannot lift it because an agent in that repo can write it; lift it in your own Commandem policy instead"
		}
		out = append(out, fmt.Sprintf("policy: unsafe_allow of %q IGNORED -- %s (%s policy)", FriendlyName(r.Entry), reason, r.Source))
	}
	return out
}

// Test evaluates a raw command line against the effective policy and returns
// the verdict + the matching rule. verdict is "deny" | "ask" | "allow".
// Matching mirrors claude's --disallowedTools prefix semantics: the entry's
// inner command is a token-prefix of the evaluated command; "WebFetch" matches
// the WebFetch tool name. The most specific (longest) match wins; on a tie the
// stricter tier wins (deny > ask > allow); equal Deny retains explicit owner
// provenance over the shipped floor. Repository Ask/Deny are then
// intersected with that owner baseline, independently of prefix specificity.
func (e Effective) Test(command string) (string, Rule) {
	// A failed source cannot remove its own restrictions by looking empty.
	// Keep an actual loaded Deny's provenance; all other results fail closed.
	// The armed interactive gate may present a repair-needed Ask separately.
	checked := func(verdict string, rule Rule) (string, Rule) {
		if verdict != "deny" {
			if err := e.ReadError(); err != nil {
				return "deny", Rule{Entry: err.Error(), Tier: "deny", Source: "unavailable"}
			}
		}
		return verdict, rule
	}
	cmd := strings.ToLower(strings.Join(strings.Fields(command), " "))
	if cmd == "" {
		return checked("allow", Rule{})
	}
	// Token-aware hook-bypass floor: judged on the original text (quotes
	// matter), liftable only by an explicit global allow shaped like it.
	if hb, ok := e.hookBypassUnlifted(command); ok {
		return "deny", Rule{Entry: hb.Entry(), Tier: "deny", Source: "floor"}
	}
	if entry := NestedCommandemAgent(cmd); entry != "" && !e.NamedLifted(entry) {
		return "deny", Rule{Entry: entry, Tier: "deny", Source: "floor"}
	}
	best := Rule{}
	bestLen := -1
	verdict := "allow"
	rank := map[string]int{"deny": 3, "ask": 2, "allow": 1}
	consider := func(r Rule, tier string) {
		var pat string
		if r.Entry == "WebFetch" {
			pat = "webfetch"
		} else {
			pat = strings.ToLower(FriendlyName(r.Entry))
		}
		subject := cmd
		if r.Source == "floor" {
			subject = ExecForm(cmd)
		}
		if !tokenPrefix(subject, pat) {
			return
		}
		// Exact read-only agent CLI calls (help, version) are exempt from the
		// shipped agent-binary floor only; owner and repository rules still win.
		if r.Source == "floor" && tier == "deny" && ReadOnlyAgentCLI(command) {
			return
		}
		// Equal Deny verdicts retain the explicit owner's authority instead
		// of reporting only the earlier shipped floor. Longer owner matches
		// still win before this tie rule; no specificity behavior changes.
		explicitDenyTie := len(pat) == bestLen && tier == "deny" && verdict == "deny" &&
			r.Source == "global" && best.Source == "floor"
		if len(pat) > bestLen || (len(pat) == bestLen && rank[tier] > rank[verdict]) || explicitDenyTie {
			best, bestLen, verdict = r, len(pat), tier
		}
	}
	for _, r := range e.Deny {
		if r.Source != "project" {
			consider(r, "deny")
		}
	}
	for _, r := range e.Ask {
		if r.Source != "project" {
			consider(r, "ask")
		}
	}
	for _, r := range e.Allow {
		consider(r, "allow")
	}
	// Resolve the owner's baseline first, then intersect repository
	// restrictions. Specificity cannot turn a restriction into a grant.
	ownerVerdict, ownerRule := verdict, best
	repairAsk := false
	if ownerVerdict == "allow" && e.NarrowExceptionReason(command) != "" {
		// Keep the configured rule's provenance; Ask is the repair decision,
		// not a fabricated owner Ask row. Repository restrictions still apply.
		ownerVerdict = "ask"
		repairAsk = true
	}
	ownerLen := bestLen
	best, bestLen, verdict = Rule{}, -1, "allow"
	for _, r := range e.Deny {
		if r.Source == "project" {
			consider(r, "deny")
		}
	}
	projectDeny, projectDenyLen := best, bestLen
	if projectDenyLen >= 0 && (rank["deny"] > rank[ownerVerdict] || ownerRule.Source == "floor") {
		return "deny", projectDeny
	}
	best, bestLen, verdict = Rule{}, -1, "allow"
	for _, r := range e.Ask {
		if r.Source == "project" {
			consider(r, "ask")
		}
	}
	if bestLen >= 0 && (rank["ask"] > rank[ownerVerdict] || repairAsk) {
		// A real repository Ask retains provenance over a synthetic repair
		// Ask. Ordinary owner-Ask ties keep their existing behavior.
		return checked("ask", best)
	}
	if ownerLen < 0 {
		return checked("allow", Rule{Entry: "", Tier: "allow", Source: "default"})
	}
	return checked(ownerVerdict, ownerRule)
}

// qualifiedNativeBashPrefix is the conservative native routing subset, not
// a parser for Claude permission patterns or shell programs. Keep unknown
// syntax out of automatic exception routing.
func qualifiedNativeBashPrefix(entry string) (string, bool) {
	if !strings.HasPrefix(entry, "Bash(") || !strings.HasSuffix(entry, ":*)") {
		return "", false
	}
	command := entry[len("Bash(") : len(entry)-len(":*)")]
	if command == "" || strings.Join(strings.Fields(command), " ") != command {
		return "", false
	}
	for _, c := range command {
		if c == ' ' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= '0' && c <= '9' || strings.ContainsRune("_-./", c) {
			continue
		}
		return "", false
	}
	return strings.ToLower(command), true
}

// NarrowExceptionReason explains an unsupported winning OWNER Allow exception
// to a qualified broad OWNER Deny. It resolves only the owner baseline, before
// repository intersection; callers must give a resolved Deny precedence. The
// matcher stays literal token-prefix, and unrelated configured Allow is intact.
func (e Effective) NarrowExceptionReason(command string) string {
	if e.ReadError() != nil {
		return ""
	}
	cmd := strings.ToLower(strings.Join(strings.Fields(command), " "))
	if cmd == "" {
		return ""
	}
	matchLen := func(entry string) int {
		pattern := strings.ToLower(FriendlyName(entry))
		if tokenPrefix(cmd, pattern) {
			return len(pattern)
		}
		return -1
	}
	winning, bestLen := Rule{}, -1
	for _, rule := range e.Allow {
		if n := matchLen(rule.Entry); n > bestLen {
			winning, bestLen = rule, n
		}
	}
	if bestLen < 0 || winning.Source != "global" || winning.Tier != "allow" ||
		!strings.HasPrefix(winning.Entry, "Bash(") || !strings.HasSuffix(winning.Entry, ":*)") {
		return ""
	}
	// Either stricter tier wins an equal or longer match. A more-specific
	// explicit owner Allow keeps the existing precedence over broader rules.
	for _, rules := range [][]Rule{e.Deny, e.Ask} {
		for _, rule := range rules {
			if rule.Source != "project" && matchLen(rule.Entry) >= bestLen {
				return ""
			}
		}
	}
	if _, qualified := qualifiedNativeBashPrefix(winning.Entry); qualified {
		return ""
	}
	child := strings.ToLower(FriendlyName(winning.Entry))
	parent, parentLen := Rule{}, -1
	for _, rule := range e.Deny {
		if rule.Source != "global" || rule.Tier != "deny" {
			continue
		}
		prefix, qualified := qualifiedNativeBashPrefix(rule.Entry)
		if qualified && strings.HasPrefix(child, prefix+" ") && len(prefix) > parentLen {
			parent, parentLen = rule, len(prefix)
		}
	}
	if parentLen < 0 {
		return ""
	}
	return fmt.Sprintf("Owner policy needs repair: owner Allow %q narrows owner Deny %q using syntax not qualified for native enforcement; use supported literal Bash prefixes.", FriendlyName(winning.Entry), FriendlyName(parent.Entry))
}

// tokenPrefix reports whether pat is a whole-token prefix of cmd
// ("git push" prefixes "git push origin main" but not "git pushy").
func tokenPrefix(cmd, pat string) bool {
	if !strings.HasPrefix(cmd, pat) {
		return false
	}
	return len(cmd) == len(pat) || cmd[len(pat)] == ' '
}

// ReadOnlyAgentCLI reports whether command is exactly one read-only form of
// an agent CLI that cannot start a session: `<bin> --help|-h|--version|help`,
// or `<bin> <subcommand> --help`, with no other arguments. Owner decision
// 2026-11-28: the hard guardrail stays on every other agent CLI call. The
// match is token-exact (only the binary name is case-folded), so redirects,
// pipes, substitutions, assignments, wrappers, extra flags and paths all fail
// it. Shell compounds are split into candidates by the callers, so each
// segment is judged on its own. Shared by Effective.Test and
// agentpolicy.MatchFloorTool so the gate and `policy test` agree.
func ReadOnlyAgentCLI(command string) bool {
	f := strings.Fields(command)
	if len(f) < 2 || len(f) > 3 {
		return false
	}
	switch strings.ToLower(f[0]) {
	case "claude", "codex", "gemini", "agy":
	default:
		return false
	}
	for _, t := range f[1:] {
		if !safeSubcommandToken(t) {
			return false
		}
	}
	if len(f) == 2 {
		switch f[1] {
		case "--help", "-h", "--version", "help":
			return true
		}
		return false
	}
	return f[2] == "--help" && !strings.HasPrefix(f[1], "-")
}

// safeSubcommandToken admits plain words and the help/version flags only.
func safeSubcommandToken(t string) bool {
	for _, c := range t {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

// ExecForm reduces a command segment to the form the floor matches by prefix:
// the program's base name, and for git, its global options removed
// (`git -C dir push` becomes `git push`). It reads no shell syntax beyond
// whitespace; callers split compounds first. A word that is not a plain path
// is left untouched. Shared by the gate (agentpolicy) and Effective.Test so
// `policy test` and the gate agree.
func ExecForm(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return command
	}
	if i := strings.LastIndex(fields[0], "/"); i >= 0 && i+1 < len(fields[0]) {
		fields[0] = fields[0][i+1:]
	}
	fields = agentLauncherForm(fields)
	if strings.EqualFold(fields[0], "git") {
		i := 1
		for i < len(fields) && strings.HasPrefix(fields[i], "-") {
			switch fields[i] {
			case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env", "--exec-path":
				if i+1 < len(fields) {
					i += 2
					continue
				}
			}
			i++
		}
		fields = append(fields[:1], fields[i:]...)
	}
	return strings.Join(fields, " ")
}

// NestedCommandemAgent names the floor entry for a nested `commandem chat`,
// `ask` or `autopilot` (Fable B1, 2026-12-08): each is a nested agent, and a
// nested chat reads control lines such as a YOLO arm on its stdin. It is a
// gate check, not a --disallowedTools entry, because Claude's native wall
// matches plain prefixes and would also block `commandem chat
// switch-account`, which ExecForm keeps apart. Liftable by name.
func NestedCommandemAgent(command string) string {
	fields := strings.Fields(ExecForm(command))
	if len(fields) < 2 || !strings.EqualFold(fields[0], "commandem") {
		return ""
	}
	switch v := strings.ToLower(fields[1]); v {
	case "chat", "ask", "autopilot":
		return "Bash(commandem " + v + ":*)"
	}
	return ""
}

// agentLauncherPackages maps the npm packages that launch an agent CLI to the
// agent binary the floor names (Fable B1, 2026-12-08: `npx
// @anthropic-ai/claude-code --dangerously-skip-permissions` passed under Full).
var agentLauncherPackages = map[string]string{
	"@anthropic-ai/claude-code": "claude",
	"@openai/codex":             "codex",
	"@google/gemini-cli":        "gemini",
	"opencode-ai":               "opencode",
}

// agentLauncherForm rewrites an npx/bunx/pnpm dlx/yarn dlx launch of an agent
// package to the agent binary, and keeps `commandem chat switch-account` (an
// account move, not a nested chat) out of the `commandem chat` floor entry.
func agentLauncherForm(fields []string) []string {
	prog := strings.ToLower(fields[0])
	if prog == "commandem" && len(fields) >= 3 && strings.EqualFold(fields[1], "chat") && strings.EqualFold(fields[2], "switch-account") {
		return append([]string{"commandem", "chat-switch-account"}, fields[3:]...)
	}
	i := 1
	switch {
	case prog == "npx" || prog == "bunx":
	case (prog == "pnpm" || prog == "yarn") && len(fields) > 1 && strings.EqualFold(fields[1], "dlx"):
		i = 2
	default:
		return fields
	}
	for i < len(fields) && strings.HasPrefix(fields[i], "-") {
		switch strings.ToLower(fields[i]) {
		case "-p", "--package":
			i += 2
			continue
		case "--":
			i++
			goto pkg
		}
		i++
	}
pkg:
	if i >= len(fields) {
		return fields
	}
	name := strings.ToLower(fields[i])
	if at := strings.LastIndex(name, "@"); at > 0 {
		name = name[:at] // a version suffix: @scope/pkg@1.2.3
	}
	if agent, ok := agentLauncherPackages[name]; ok {
		return append([]string{agent}, fields[i+1:]...)
	}
	return fields
}

const projectPinEnv = "COMMANDEM_PROJECT_POLICY_PINS"

// PinnedProjectEnvironment carries this run's project policy pins to a
// provider child (Mission m-9f0d252a gap b). Like PinnedEnvironment it holds
// digests only: hashed directory keys and hashed rule sets, never contents.
func PinnedProjectEnvironment() string {
	pinned.RLock()
	var parts []string
	for key, snap := range pinned.projects {
		parts = append(parts, hashHex(key)+":"+projectRulesDigest(snap.pol))
	}
	pinned.RUnlock()
	if len(parts) == 0 {
		parts = inheritedProjectPins() // a nested child passes its own pins on
	}
	sort.Strings(parts)
	// The marker makes an emptied variable distinguishable from a run that
	// pinned no project, so a child can fail closed on the former.
	return projectPinEnv + "=" + strings.Join(append([]string{projectPinMarker}, parts...), ",")
}

func hashHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// projectRulesDigest hashes only the [policy] rules, so a roadmap or name
// edit elsewhere in commandem.toml does not fail a child closed.
func projectRulesDigest(p Policy) string {
	if p.readErr != nil {
		return "unreadable"
	}
	var b strings.Builder
	for _, list := range [][]string{p.Deny, p.Ask, p.Allow, p.UnsafeAllow} {
		norm := make([]string, 0, len(list))
		for _, e := range list {
			norm = append(norm, NormalizeEntry(e))
		}
		sort.Strings(norm)
		b.WriteString(strings.Join(norm, "\x00"))
		b.WriteString("\x01")
	}
	return hashHex(b.String())
}

const projectPinMarker = "v1"

// inheritedProjectPins is the parent's pin list and whether it was passed
// intact (the variable present and carrying the marker).
func inheritedProjectPins() []string {
	pins, _ := inheritedProjectPinList()
	return pins
}

func inheritedProjectPinList() (pins []string, intact bool) {
	for _, part := range strings.Split(strings.TrimSpace(os.Getenv(projectPinEnv)), ",") {
		switch {
		case part == projectPinMarker:
			intact = true
		case part != "":
			pins = append(pins, part)
		}
	}
	return pins, intact
}

// childProjectPolicy is the project policy for a provider child of an
// authorized run. A directory the run pinned must still carry the same
// rules; otherwise the child keeps the current deny and ask rules, drops
// allow, and reports an approval source error so unattended calls refuse.
//
// Best effort, like the global pin: it catches a policy file that changed
// under an honest child. A child process that controls its own environment
// can set the bare marker or drop COMMANDEM_AGENT_RUN and read live policy.
// The boundary against that is the engine sandbox or autopilot --sandbox.
//
// A child of a parent built before this pin (install skew) has the run
// marker but no pin variable, so it fails closed with "did not receive its
// project policy pin" until a new run starts. That is a refusal, not a lift.
func childProjectPolicy(workingDir string) Policy {
	cur := LoadProject(workingDir)
	pins, intact := inheritedProjectPinList()
	want := ""
	prefix := hashHex(projectPinKey(workingDir)) + ":"
	for _, part := range pins {
		if strings.HasPrefix(part, prefix) {
			want = strings.TrimPrefix(part, prefix)
		}
	}
	var why error
	switch {
	case cur.readErr != nil:
		return cur
	case !intact:
		why = fmt.Errorf("this run did not receive its project policy pin; start a new run")
	case want == "" || projectRulesDigest(cur) == want:
		return cur
	default:
		why = fmt.Errorf("the project policy in %s changed after this run started; start a new run to use it", projectPinKey(workingDir))
	}
	cur.readErr = why
	cur.refusedUnsafeAllow = unionEntries(cur.refusedUnsafeAllow, cur.UnsafeAllow)
	cur.Allow, cur.UnsafeAllow = nil, nil
	return cur
}

// UnavailableSource is one owner or project rule source that could not be
// read (unreadable or corrupt), with the reason.
type UnavailableSource struct {
	Source string `json:"source"` // "owner" or "project"
	Reason string `json:"reason"`
}
