package agents

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/support"
)

type claudeChatSandboxKey struct{}

// gateSockPattern finds the approval gate socket the PreToolUse hook command
// dials (`__chat-permission-hook --sock '<path>'`).
var gateSockPattern = regexp.MustCompile(`--sock '([^'\\]+)'`)

// claudeSandboxAvailable is the backend probe; tests replace it to prove the
// launcher refuses to start rather than run unconfined.
var claudeSandboxAvailable = sandbox.Available

type claudeChatSandbox struct {
	roots, files, protected   []string
	temp, goCache, goModCache string
	// readDenials are private paths the confined agent may not read.
	readDenials []string
	// entries are paths whose own directory entry is immutable (see
	// sandbox.WrapWithApprovedEntries), such as a repository's .git.
	entries []string
	// patterns are sandbox regex denials for paths that may not exist yet
	// (git worktree pointer files).
	patterns []string
	// allows are regex write allows (coordinator lanes: /tmp/claude-* cwd files).
	allows []string
	// widened discloses primary-checkout landing roots at spawn.
	widened string
	// notes are extra facts for the spawn notice (cache fallbacks).
	notes []string
	// gitNote discloses the slot's packed-refs grant or why it is withheld.
	gitNote string
	// supportStores names the support-folder stores the floor grants.
	supportStores []string
	// netDenied reports refused egress hosts into the chat.
	netDenied *netDenialSink
	// network is the pinned owner setting ((owner request), (owner request), (owner request));
	// proxyAddr is the per-chat egress proxy ("" when network is open) and
	// allowHosts the hosts it admits.
	network    string
	proxyAddr  string
	proxyCred  string // per-chat Basic proxy credential
	allowHosts []string
	// lifted: the owner turned the sandbox off (global policy.toml, pinned
	// when the chat spawned). The launch is unconfined and says so.
	lifted  bool
	setting policy.ClaudeSandbox
}

// claudeModelHosts are the hosts the claude process itself needs: the model
// API, sign-in and token refresh, plus a custom ANTHROPIC_BASE_URL host.
func claudeModelHosts() []string {
	hosts := []string{"api.anthropic.com", ".anthropic.com", ".claude.com", ".claude.ai"}
	if bu := os.Getenv("ANTHROPIC_BASE_URL"); bu != "" {
		if u, err := url.Parse(bu); err == nil && u.Hostname() != "" {
			hosts = append(hosts, u.Hostname())
		}
	}
	return hosts
}

// claudeChatNetworkNotice describes the pinned network posture for the spawn
// notice. The limits are stated, not implied: loopback ports stay reachable and
// name resolution still goes through the system resolver.
func claudeChatNetworkNotice(p claudeChatSandbox) string {
	switch p.network {
	case "open":
		return "Network egress is not confined by this profile (owner network=open)."
	case "allowlist":
		return "Network: model API hosts plus the owner allow list (" + strings.Join(p.allowHosts, ", ") +
			") through a per-chat authenticated proxy; direct outbound connections to other hosts are refused by the sandbox. Loopback ports stay reachable; ssh and tools that ignore HTTPS_PROXY fail."
	}
	return "Network: only the model API hosts, through a per-chat authenticated proxy; direct outbound connections to other hosts are refused by the sandbox. " +
		"Loopback ports stay reachable; ssh and tools that ignore HTTPS_PROXY fail."
}

// claudeChatScopeNotice lists what the profile hides and protects, so the
// disclosure states the read scope and protected paths and not only the roots.
func claudeChatScopeNotice(p claudeChatSandbox) string {
	text := "Reads are otherwise open."
	denials, reallows := sandbox.SplitReadReallows(p.readDenials)
	if len(denials) > 0 {
		text += " Read denied: " + strings.Join(denials, ", ") + "."
	}
	if len(reallows) > 0 {
		text += " Transcripts re-allowed: " + strings.Join(reallows, ", ") + "."
	}
	if len(p.protected)+len(p.entries) > 0 {
		text += " Write-protected inside writable roots: " + strings.Join(append(append([]string(nil), p.protected...), p.entries...), ", ") + "."
	}
	return text
}

// claudeChatLiftNotice is the spawn notice for an owner-lifted sandbox.
func claudeChatLiftNotice(setting policy.ClaudeSandbox) string {
	text := "Claude chat sandbox lifted by the owner (" + setting.Source + "): file writes and network are NOT confined for this chat."
	if setting.Note != "" {
		text += " " + setting.Note + "."
	}
	return text
}

// PrepareClaudeChatSandbox sets the macOS interactive launcher posture for this
// chat, including any later provider respawn. Its caller owns the scratch
// directory until Chat returns.
func PrepareClaudeChatSandbox(ctx context.Context, opts ChatOpts) (context.Context, func(), error) {
	if runtime.GOOS != "darwin" {
		return ctx, func() {}, nil
	}
	// The owner's setting is read from the global policy file, which the
	// confined agent cannot write, once per spawn. A lift is audited here.
	setting := policy.SnapshotClaudeSandbox(opts.WorkingDir)
	if setting.Lifted() {
		// A lift nobody can audit is refused: the sandbox stays the owner's
		// decision only while that decision is on the record.
		if err := appendAuditStrict(auditEntry{
			Project: opts.WorkingDir, Tool: "claude_chat_sandbox", Kind: "sandbox", Decision: "lifted",
			Agent: "claude", Mode: opts.Mode, Reason: "owner lift: " + setting.Source,
		}); err != nil {
			return ctx, nil, fmt.Errorf("Claude chat sandbox lift refused: cannot write the policy audit row: %w", err)
		}
		return context.WithValue(ctx, claudeChatSandboxKey{}, claudeChatSandbox{lifted: true, setting: setting}), func() {}, nil
	}
	if !claudeSandboxAvailable() {
		return ctx, nil, errors.New("Claude chat requires macOS Seatbelt (sandbox-exec)")
	}
	workspace, err := filepath.EvalSymlinks(opts.WorkingDir)
	if err != nil {
		return ctx, nil, fmt.Errorf("resolve Claude workspace: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ctx, nil, fmt.Errorf("resolve Claude user home: %w", err)
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return ctx, nil, fmt.Errorf("canonicalize Claude user home: %w", err)
	}
	profile := opts.AgentHome
	if profile == "" {
		profile = filepath.Join(home, ".claude")
	}
	// A provider state directory that does not exist yet (a fresh default, or
	// a CLAUDE_CONFIG_DIR claude will create) is made private here; an existing
	// symlink is still refused below.
	if _, err := os.Lstat(profile); os.IsNotExist(err) {
		if err := os.Mkdir(profile, 0700); err != nil && !os.IsExist(err) {
			return ctx, nil, fmt.Errorf("create Claude provider state: %w", err)
		}
	}
	// A profile symlink must never silently widen the writable root.
	if info, err := os.Lstat(profile); err != nil || !info.IsDir() {
		return ctx, nil, errors.New("Claude provider state must be a real directory")
	}
	profile, err = filepath.EvalSymlinks(profile)
	if err != nil {
		return ctx, nil, fmt.Errorf("canonicalize Claude provider state: %w", err)
	}
	supportRoot, err := filepath.EvalSymlinks(support.Dir())
	if err != nil {
		return ctx, nil, fmt.Errorf("canonicalize Commandem support directory: %w", err)
	}
	contains := func(root, path string) bool {
		rel, err := filepath.Rel(root, path)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if contains(workspace, home) || contains(workspace, supportRoot) ||
		contains(profile, home) || contains(profile, supportRoot) ||
		contains(profile, workspace) || contains(workspace, profile) {
		return ctx, nil, errors.New("Claude chat requires separate workspace, provider state, and Commandem support roots")
	}
	// Every chat's scratch lives under one folder so a chat's floor can deny
	// reading the whole folder and re-allow only its own (security review
	// 2026-12-09: the push key sits in the scratch, and the app TMPDIR is a
	// granted root, so a sibling chat could read it). Names stay short: the
	// scratch is a unix-socket parent.
	chatsDir := chatScratchBase()
	if err := ensureChatsDir(chatsDir); err != nil {
		return ctx, nil, fmt.Errorf("create Claude chat scratch folder: %w", err)
	}
	temp, err := os.MkdirTemp(chatsDir, "c")
	if err != nil {
		return ctx, nil, fmt.Errorf("create Claude chat scratch: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(temp) }
	resolved, err := filepath.EvalSymlinks(temp)
	if err != nil {
		cleanup()
		return ctx, nil, fmt.Errorf("canonicalize Claude chat scratch: %w", err)
	}
	// The provider state is writable (transcripts, sessions) but its settings
	// and hooks run code in the owner's own unconfined terminal claude, so the
	// confined agent may not plant or edit them.
	hooks := filepath.Join(profile, "hooks")
	if err := os.MkdirAll(hooks, 0o700); err != nil {
		return ctx, nil, fmt.Errorf("create Claude hooks directory: %w", err)
	}
	if opts.Mode == "plan" && contains(workspace, resolved) {
		cleanup()
		return ctx, nil, errors.New("Claude Plan requires scratch outside the workspace")
	}
	prepared := claudeChatSandbox{roots: []string{profile, resolved}, temp: resolved, setting: setting, network: setting.Network}
	// Claude Code writes each shell task's output under
	// /tmp/claude-<uid>/<encoded cwd>/, ignoring TMPDIR. Without this root
	// every Bash call in a confined chat failed with EPERM (Mission
	// m-f3cedb8a). Only this workspace's folder is granted, not the shared
	// base, so other projects' task output stays unwritable.
	taskOutput, err := sandboxClaudeScratchDirs(opts.WorkingDir)
	if err != nil {
		cleanup()
		return ctx, nil, fmt.Errorf("Claude task output directory: %w", err)
	}
	prepared.roots = append(prepared.roots, taskOutput...)
	// Owner decision 2026-12-08 (Mission m-f3cedb8a): the app's own TMPDIR is
	// writable too. In Plan a root that contains the workspace is skipped, so
	// the project stays read-only.
	//
	// The Commandem support folder is NOT a root (sandbox review 2026-12-09,
	// owner approved): granting it let a chat plant settings or hooks in
	// another account's home under agent-accounts/ (they run when that
	// account's chat starts) and edit agent-accounts.toml, approvals and
	// settings.toml. Only the lane stores in addLanePaths are writable there;
	// policy.toml stays protected as well, in case a later root covers it.
	parentTemp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		cleanup()
		return ctx, nil, fmt.Errorf("canonicalize the app TMPDIR: %w", err)
	}
	for _, root := range []string{parentTemp} {
		if opts.Mode == "plan" && contains(root, workspace) {
			continue
		}
		// A root holding the user home would be refused as too broad and stop
		// the chat; skip it instead (only an unusual TMPDIR does this).
		if contains(root, home) {
			continue
		}
		// With TMPDIR unset Go falls back to the shared /tmp, which the root
		// validator refuses as too broad. That must not stop the chat: the
		// shared folder stays unwritable and only the private scratch above
		// is granted.
		if sandbox.ValidateApprovedRoots([]string{root}) != nil {
			continue
		}
		prepared.roots = append(prepared.roots, root)
	}
	prepared.protected = append(prepared.protected, filepath.Join(supportRoot, "policy.toml"))
	for _, name := range []string{"settings.json", "settings.local.json", "hooks", "scripts", "CLAUDE.md", "agents", ".claude.json"} {
		prepared.protected = append(prepared.protected, filepath.Join(profile, name))
	}
	// Read denials apply in every mode, Plan included.
	prepared.readDenials = laneReadDenials(home, profile)
	chatsResolved, err := filepath.EvalSymlinks(chatsDir)
	if err != nil {
		cleanup()
		return ctx, nil, fmt.Errorf("canonicalize the chat scratch folder: %w", err)
	}
	prepared.readDenials = append(prepared.readDenials, chatsResolved, sandbox.ReadReallowPrefix+resolved)
	if opts.Mode != "plan" {
		prepared.roots = append(prepared.roots, workspace)
		if err := prepared.addLanePaths(opts.WorkingDir, workspace, home, supportRoot); err != nil {
			cleanup()
			return ctx, nil, err
		}
		if opts.LaneRole == contract.LaneRoleCoordinator || opts.LaneRole == contract.LaneRoleAdmiral {
			if err := prepared.addCoordinatorRoots(workspace, home); err != nil {
				cleanup()
				return ctx, nil, err
			}
			if opts.LaneRole == contract.LaneRoleAdmiral {
				if err := prepared.addAdmiralInstallRoots(home); err != nil {
					cleanup()
					return ctx, nil, err
				}
			}
		} else if common, ok := registeredPrimaryCheckout(workspace); ok {
			// Mission m-f3cedb8a: a chat in a registered project's primary
			// checkout lands its lanes' work whatever its lane role, so it
			// gets that repository's own worktrees, not every lane folder.
			if err := prepared.addPrimaryCheckoutRoots(workspace, common, home); err != nil {
				cleanup()
				return ctx, nil, err
			}
		}
	}
	prepared.addRenameGuards()
	if err := sandbox.ValidateApprovedRoots(prepared.roots); err != nil {
		cleanup()
		return ctx, nil, err
	}
	if prepared.network != "open" {
		prepared.allowHosts = append([]string(nil), setting.AllowHosts...)
		hosts := claudeModelHosts()
		if prepared.network == "allowlist" {
			hosts = append(hosts, prepared.allowHosts...)
		} else {
			prepared.allowHosts = nil
		}
		secret := make([]byte, 24)
		if _, err := rand.Read(secret); err != nil {
			cleanup()
			return ctx, nil, fmt.Errorf("create Claude chat proxy credential: %w", err)
		}
		prepared.proxyCred = hex.EncodeToString(secret)
		prepared.netDenied = newNetDenialSink()
		proxy, err := egressproxy.NewWithOptions(egressproxy.Options{Allow: hosts, Credential: prepared.proxyCred, OnDeny: func(host string) {
			auditSandbox(auditEntry{
				Project: opts.WorkingDir, Tool: "claude_chat_network", Kind: "sandbox", Decision: "refused",
				Agent: "claude", Mode: opts.Mode, Reason: "egress refused: " + host,
			})
			prepared.netDenied.deny(host)
		}})
		if err != nil {
			cleanup()
			return ctx, nil, fmt.Errorf("start Claude chat egress proxy: %w", err)
		}
		prepared.proxyAddr = proxy.Addr()
		inner := cleanup
		cleanup = func() { _ = proxy.Close(); inner() }
	} else {
		if err := appendAuditStrict(auditEntry{
			Project: opts.WorkingDir, Tool: "claude_chat_network", Kind: "sandbox", Decision: "lifted",
			Agent: "claude", Mode: opts.Mode, Reason: "owner network=open: " + setting.Source,
		}); err != nil {
			cleanup()
			return ctx, nil, fmt.Errorf("Claude chat network lift refused: cannot write the policy audit row: %w", err)
		}
	}
	return context.WithValue(ctx, claudeChatSandboxKey{}, prepared), cleanup, nil
}

// addCoordinatorRoots widens a coordinator lane's floor (Mission m-f3cedb8a):
// lane worktrees, the repo's git common dir, SwiftPM and Go caches, and
// /tmp/claude-* cwd files. The common dir's hooks and config stay protected
// because the owner's unconfined git runs them.
func (p *claudeChatSandbox) addCoordinatorRoots(workspace, home string) error {
	common := filepath.Join(workspace, ".git")
	if _, linked, ok := linkedWorktree(workspace); ok {
		common = linked
	} else if info, err := os.Lstat(common); err != nil || !info.IsDir() {
		common = ""
	}
	roots, allows, err := sandbox.CoordinatorLaneRoots(home, common)
	if err != nil {
		return fmt.Errorf("coordinator floor: %w", err)
	}
	p.roots = append(p.roots, roots...)
	p.allows = append(p.allows, allows...)
	if common != "" {
		if rc, err := filepath.EvalSymlinks(common); err == nil {
			for _, name := range []string{"hooks", "config", "config.lock"} {
				p.protected = append(p.protected, filepath.Join(rc, name))
			}
		}
	}
	return nil
}

// addAdmiralInstallRoots lets the Admiral lane install the CLI and app
// (owner decision 2026-12-09) and discloses the exact paths at spawn.
func (p *claudeChatSandbox) addAdmiralInstallRoots(home string) error {
	gobin, files, allows, err := sandbox.AdmiralInstallRoots(home)
	if err != nil {
		return fmt.Errorf("admiral install floor: %w", err)
	}
	p.files = append(p.files, files...)
	p.allows = append(p.allows, allows...)
	p.widened = strings.TrimSpace(p.widened + fmt.Sprintf(" Admiral install paths: %s (plus %s/.commandem-install-* staging; nothing else in %s) and %s (plus its .old.<pid> swap path).",
		filepath.Join(gobin, "commandem"), gobin, gobin, sandbox.AdmiralAppBundle))
	return nil
}

// claudeChatTmpPrefix is the zsh here-document prefix inside the chat's
// writable scratch; zsh's default /tmp/zsh sits outside the floor.
func claudeChatTmpPrefix(temp string) string { return filepath.Join(temp, "zsh") }

// registeredPrimaryCheckout reports whether workspace (canonical) is the
// primary checkout of a registered project, not a linked worktree, and
// returns its git common dir.
func registeredPrimaryCheckout(workspace string) (string, bool) {
	if _, _, linked := linkedWorktree(workspace); linked {
		return "", false
	}
	common := filepath.Join(workspace, ".git")
	if info, err := os.Lstat(common); err != nil || !info.IsDir() {
		return "", false
	}
	projects, err := registry.Load()
	if err != nil {
		return "", false
	}
	for _, p := range projects {
		if p.WorkingDir == "" {
			continue
		}
		if dir, err := filepath.EvalSymlinks(p.WorkingDir); err == nil && dir == workspace {
			return common, true
		}
	}
	return "", false
}

// repoLinkedWorktrees lists the repository's own linked worktrees (every
// `git worktree list` entry after the primary).
func repoLinkedWorktrees(workspace string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := safegit.CommandWithoutInheritedGitEnv(ctx, workspace, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return nil
	}
	var trees []string
	for _, line := range strings.Split(string(out), "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			trees = append(trees, path)
		}
	}
	if len(trees) > 0 {
		trees = trees[1:]
	}
	return trees
}

// addPrimaryCheckoutRoots widens a primary-checkout chat's floor with the
// landing roots from sandbox.PrimaryCheckoutRoots and discloses them. The
// common dir's hooks and config stay protected.
func (p *claudeChatSandbox) addPrimaryCheckoutRoots(workspace, common, home string) error {
	roots, allows, err := sandbox.PrimaryCheckoutRoots(home, common, repoLinkedWorktrees(workspace))
	if err != nil {
		return fmt.Errorf("primary checkout floor: %w", err)
	}
	p.roots = append(p.roots, roots...)
	p.allows = append(p.allows, allows...)
	if rc, err := filepath.EvalSymlinks(common); err == nil {
		// A landing chat takes root-level ref locks (cherry-pick --quit,
		// branch delete and worktree remove all lock packed-refs). Lift only
		// the packed-refs pair that addGitGuards protects; hooks and config
		// stay protected, and the root entry stays rename-guarded.
		lifted := map[string]bool{}
		for _, base := range []string{common, rc} {
			lifted[filepath.Join(base, "packed-refs")] = true
			lifted[filepath.Join(base, "packed-refs.lock")] = true
		}
		kept := make([]string, 0, len(p.protected))
		for _, path := range p.protected {
			if !lifted[path] {
				kept = append(kept, path)
			}
		}
		p.protected = kept
		for _, name := range []string{"hooks", "config", "config.lock"} {
			p.protected = append(p.protected, filepath.Join(rc, name))
		}
		// Gap 1 (Mission m-f3cedb8a): `git worktree add` writes the new
		// slot's gitdir and commondir, which the any-name pointer pattern
		// refused. Swap that pattern for literal guards on the slots that
		// exist at spawn: existing slots cannot be repointed, and a slot the
		// chat creates itself is writable.
		if pattern, err := sandbox.WorktreePointerPattern(common); err == nil {
			patterns := p.patterns[:0]
			for _, pat := range p.patterns {
				if pat != pattern {
					patterns = append(patterns, pat)
				}
			}
			p.patterns = patterns
		}
		if slots, err := os.ReadDir(filepath.Join(rc, "worktrees")); err == nil {
			for _, slot := range slots {
				if !slot.IsDir() {
					continue
				}
				for _, name := range []string{"commondir", "gitdir", "config.worktree"} {
					for _, base := range []string{common, rc} {
						path := filepath.Join(base, "worktrees", slot.Name(), name)
						p.protected = append(p.protected, path, path+".lock")
					}
				}
			}
		}
	}
	p.widened = fmt.Sprintf("Primary checkout landing roots: %d (git common dir, this repository's worktrees, SwiftPM and Go caches, /tmp/claude-*).", len(roots))
	return nil
}

// claudeChatRoadmapLockFiles grants the chat directory's own roadmap lock and
// the lock of every registered project whose git common dir equals this
// repository's. The registry is the source, not `git worktree list`: a chat
// can plant .git/worktrees/*/gitdir. Antigravity does not receive these files.
// An unrelated repository is not listed.
func claudeChatRoadmapLockFiles(repoPath, supportRoot string) ([]string, error) {
	lockDir := filepath.Join(supportRoot, "roadmap_locks")
	seen := map[string]bool{}
	var files []string
	add := func(dir string) error {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return nil
		}
		lock, err := registry.RoadmapLockTarget(dir)
		if err != nil {
			return err
		}
		file := lock + ".lck"
		if filepath.Dir(file) != lockDir {
			file = filepath.Join(lockDir, filepath.Base(lock)+".lck")
		}
		if seen[file] {
			return nil
		}
		seen[file] = true
		files = append(files, file)
		return nil
	}
	if err := add(repoPath); err != nil {
		return nil, err
	}
	common, err := claudeChatGitCommonDir(repoPath)
	if err != nil {
		return files, nil
	}
	projects, err := registry.Load()
	if err != nil {
		return files, nil
	}
	for _, project := range projects {
		if strings.TrimSpace(project.WorkingDir) == "" {
			continue
		}
		other, err := claudeChatGitCommonDir(project.WorkingDir)
		if err != nil || other != common {
			continue
		}
		if err := add(project.WorkingDir); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// claudeChatGitCommonDir is this checkout's git common dir. Inherited GIT_*
// settings are discarded so a chat cannot redirect the comparison.
func claudeChatGitCommonDir(repoPath string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := safegit.CommandWithoutInheritedGitEnv(ctx, repoPath, "rev-parse", "--git-common-dir").Output()
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", fmt.Errorf("empty git common dir")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(repoPath, dir)
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return dir, nil
}

func (p *claudeChatSandbox) addLanePaths(repoPath, workspace, home, supportRoot string) error {
	// The roadmap writer hashes the registered manifest path. Grant the
	// chat directory's lock and the lock of each registered project that
	// shares this repository. orchestration/evidence stays the other
	// reviewed directory. Mission evidence is not granted.
	locks, err := claudeChatRoadmapLockFiles(repoPath, supportRoot)
	if err != nil {
		return err
	}
	lockDir := filepath.Join(supportRoot, "roadmap_locks")
	evidence := filepath.Join(supportRoot, "orchestration", "evidence")
	for _, dir := range []string{lockDir, evidence} {
		if err := ensureClaudeChatDirectory(dir); err != nil {
			return err
		}
	}
	p.roots = append(p.roots, evidence)
	p.files = append(p.files, locks...)
	stores, err := laneStoreGrantList()
	if err != nil {
		return err
	}
	p.roots = append(p.roots, stores.Dirs...)
	p.files = append(p.files, stores.Files...)
	// Name what the support grant exposes for the spawn notice (finding 6).
	p.supportStores = nil
	notice := append(append([]string{evidence}, locks...), stores.Dirs...)
	for _, path := range append(notice, stores.Files...) {
		if strings.HasSuffix(path, ".lck") && !strings.HasPrefix(path, lockDir) {
			continue
		}
		if rel, err := filepath.Rel(supportRoot, path); err == nil && filepath.IsLocal(rel) {
			p.supportStores = append(p.supportStores, rel)
		}
	}
	// SwiftPM caches (finding 4): a worker slot builds the app too, and only
	// coordinator and primary-checkout chats had them. Created if missing,
	// refused if redirected.
	for _, dir := range []string{filepath.Join(home, "Library", "Caches", "org.swift.swiftpm"), filepath.Join(home, "Library", "org.swift.swiftpm")} {
		if err := ensureClaudeChatDirectory(dir); err != nil {
			return fmt.Errorf("SwiftPM cache: %w", err)
		}
		p.roots = append(p.roots, dir)
	}

	if err := p.addGitGuards(workspace); err != nil {
		return err
	}

	buildBase := filepath.Join(home, "Library", "Caches")
	modBase := filepath.Join(home, "go", "pkg")
	// A cache setting must never stop a chat from starting. A cache that is
	// not under the standard cache base falls back to a private directory in
	// this chat's scratch (already writable, removed with the chat); the
	// shared cache stays unwritable, and the fallback is disclosed.
	p.goCache, err = claudeChatCache("GOCACHE", buildBase, "go-build")
	if err != nil {
		if p.goCache, err = p.privateCache("go-build", err); err != nil {
			return err
		}
	} else {
		p.roots = append(p.roots, p.goCache)
	}
	p.goModCache, err = claudeChatCache("GOMODCACHE", modBase, "mod")
	if err != nil {
		if p.goModCache, err = p.privateCache("go-mod", err); err != nil {
			return err
		}
	} else {
		p.roots = append(p.roots, p.goModCache)
	}
	return nil
}

// privateCache makes a per-chat cache directory inside the scratch root.
func (p *claudeChatSandbox) privateCache(leaf string, cause error) (string, error) {
	dir := filepath.Join(p.temp, leaf)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create private Claude chat cache: %w", err)
	}
	p.notes = append(p.notes, fmt.Sprintf("%s uses a private per-chat directory (%v)", leaf, cause))
	return dir, nil
}

func claudeChatCache(key, base, leaf string) (string, error) {
	path := os.Getenv(key)
	if path == "" {
		path = filepath.Join(base, leaf)
	}
	path = filepath.Clean(path)
	// macOS exposes /var and /tmp as aliases under /private. Normalize
	// only these system aliases; directory validation still rejects other
	// redirects before authorizing a write path.
	for _, alias := range []string{"/var/", "/tmp/"} {
		if strings.HasPrefix(path, alias) {
			path = "/private" + path
			break
		}
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("Claude chat %s must name a cache directory below %s", key, base)
	}
	if err := ensureClaudeChatDirectory(path); err != nil {
		return "", err
	}
	return path, nil
}

func ensureClaudeChatDirectory(path string) error {
	// Check the nearest existing ancestor before creating a missing path.
	for parent := path; ; parent = filepath.Dir(parent) {
		resolved, err := filepath.EvalSymlinks(parent)
		if err == nil {
			if resolved != parent {
				return fmt.Errorf("Claude chat write directory is redirected: %s", parent)
			}
			break
		}
		if !os.IsNotExist(err) || filepath.Dir(parent) == parent {
			return fmt.Errorf("resolve Claude chat write directory: %w", err)
		}
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return sandbox.ValidateApprovedRoots([]string{path})
}

// auditSandbox records a sandbox decision that cannot stop the request it
// describes (a refused egress). A failed write is reported, never dropped.
func auditSandbox(e auditEntry) {
	if err := appendAuditStrict(e); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: warning: could not write the policy audit row for %s: %v\n", e.Reason, err)
	}
}

// addRenameGuards makes every writable root that holds a protected path, and
// every existing directory between that root and the protected path, immune to
// rename and unlink. Seatbelt denials are path based: without this, moving the
// root (or an intermediate directory) aside lets the agent edit the protected
// file at its new path and then move everything back.
func (p *claudeChatSandbox) addRenameGuards() {
	seen := map[string]bool{}
	for _, entry := range p.entries {
		seen[entry] = true
	}
	guard := func(dir string) {
		if info, err := os.Lstat(dir); err == nil && info.IsDir() && !seen[dir] {
			seen[dir] = true
			p.entries = append(p.entries, dir)
		}
	}
	protected := append(append([]string(nil), p.protected...), p.files...)
	for _, root := range p.roots {
		for _, path := range protected {
			rel, err := filepath.Rel(root, path)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
				guard(dir)
				if dir == root || dir == filepath.Dir(dir) {
					break
				}
			}
		}
	}
}

// addGitGuards protects the git state that redirects or runs code, for every
// kind of workspace and whatever its branch is called. A plain-name guard (only
// the agent/ branches) left a worktree on any other branch, a detached one and
// the primary checkout able to repoint git at an attacker's directory, which
// the owner's own unconfined git then trusts.
//
//   - The workspace .git entry: a .git FILE names the gitdir and is protected
//     as a file; a .git DIRECTORY keeps commits working but its hooks, config
//     and pointer files are protected and the directory entry cannot be moved
//     aside.
//   - Every <common>/worktrees/*/{commondir,gitdir,config.worktree} file (and the
//     lock files git renames over them), by pattern, so a worktree created
//     later is covered too. The worktrees directory itself cannot be renamed.
//   - A linked worktree on an agent/ branch additionally gets its own gitdir,
//     the object store and its own branch ref, so it can commit.
func (p *claudeChatSandbox) addGitGuards(workspace string) error {
	dotGit := filepath.Join(workspace, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return nil // not a repository root: nothing to redirect
	}
	if !info.IsDir() {
		p.protected = append(p.protected, dotGit)
	}
	common := dotGit
	if gitDir, linked, ok := linkedWorktree(workspace); ok {
		common = linked
		if err := p.addSlotGit(workspace, gitDir, common); err != nil {
			return err
		}
	} else if info.IsDir() {
		// An ordinary repository: the workspace grant already covers .git, so
		// commits work. Keep the paths that run code or redirect it outside
		// the agent's reach: hooks, config and the pointer files (and the
		// lock files git renames over them). packed-refs is not protected:
		// every loose ref here is already writable, so it adds no reach, and
		// protecting it broke branch -d and cherry-pick --quit (review
		// 2026-12-09, finding 3).
		for _, name := range []string{"hooks", "config", "config.lock", "commondir", "gitdir", "config.worktree"} {
			p.protected = append(p.protected, filepath.Join(dotGit, name))
		}
		// Moving .git aside and writing a .git file would redirect git entirely.
		p.entries = append(p.entries, dotGit)
	} else {
		return nil // a .git file we cannot resolve: protected above, nothing more to grant
	}
	pattern, err := sandbox.WorktreePointerPattern(common)
	if err != nil {
		return err
	}
	p.patterns = append(p.patterns, pattern)
	wt := filepath.Join(common, "worktrees")
	if info, err := os.Lstat(wt); err == nil && info.IsDir() {
		p.entries = append(p.entries, wt)
	}
	return nil
}

// claudeSandboxSpawnNotices are the spawn notices for one Claude launch, in
// order: the Custom auto notice (naming the sandbox that is really in force,
// seatbelt for a confined launch from either source and none when the owner
// lifted it), then either the owner-lift notice or the confinement disclosure.
// A launcher-confined chat (the Claude chat sandbox) carries no approved
// handoff in the context, so both sources count as confined.
func claudeSandboxSpawnNotices(ctx context.Context, opts ChatOpts, gateLive bool) []string {
	roots, approved := sandbox.ApprovedSpawnRoots(ctx)
	launcher, hasLauncher := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)
	lifted := hasLauncher && launcher.lifted && !approved
	confined := approved || (hasLauncher && !launcher.lifted)
	if !approved && confined {
		roots = append(append([]string(nil), launcher.roots...), launcher.files...)
	}
	var notices []string
	if opts.Autonomy == AutonomyFull && gateLive {
		// Custom auto: say what it lifts at spawn (blocker 5).
		profile := sandbox.NoSandbox
		if confined {
			profile = "seatbelt"
		}
		notices = append(notices, sandbox.SpawnDisclosure{Profile: profile}.CustomAutoNotice(customAutoLifted()))
	}
	if lifted {
		return append(notices, claudeChatLiftNotice(launcher.setting))
	}
	if !confined {
		return notices
	}
	mode := opts.Mode
	if mode == "" {
		mode = "default"
	}
	disclosure := claudeSandboxDisclosure(mode, roots, gateLive)
	text := disclosure.Notice() + " Network egress is not confined by this profile."
	if hasLauncher && !launcher.lifted {
		text = disclosure.Notice() + " " + claudeChatNetworkNotice(launcher) + " " + claudeChatScopeNotice(launcher) + " " + claudeChatSupportNotice(launcher)
		if len(launcher.notes) > 0 {
			text += " Go caches: " + strings.Join(launcher.notes, "; ") + "."
		}
		if launcher.widened != "" {
			text += " " + launcher.widened
		}
		if launcher.gitNote != "" {
			text += " " + launcher.gitNote
		}
	}
	return append(notices, text)
}

// chatScratchBase is the one folder under the app TMPDIR that holds every
// chat's scratch (and its push key).
func chatScratchBase() string { return filepath.Join(os.TempDir(), "cmdm-chats") }

// ensureChatsDir creates the shared chat scratch folder and requires it to be
// a real directory (not a symlink) owned by this user at mode 0700. The app
// TMPDIR can be a shared place, so anything else planted at that name is
// refused rather than followed (final review 2026-12-09).
func ensureChatsDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a real directory", dir)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s is not owned by the current user", dir)
	}
	if info.Mode().Perm() != 0o700 {
		return fmt.Errorf("%s has mode %04o, want 0700", dir, info.Mode().Perm())
	}
	return nil
}
