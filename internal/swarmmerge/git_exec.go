package swarmmerge

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/verifyguard"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type executeCommand struct {
	kind, dir string
	args      []string
	limit     int64
}
type executeReply struct {
	data, output                          []byte
	read                                  int64
	started, waited, exitKnown, truncated bool
	exit, pid                             int
	reason                                string
	// groupDetail is set only with reason owned_group_not_absent. It is
	// diagnostic text (present vs unresolved, probes, elapsed, errno) and never
	// an input to a decision.
	groupDetail string
}
type executeRunner interface {
	run(context.Context, executeCommand) executeReply
}
type executeAdapter struct {
	request                 ExecuteRequest
	runner                  executeRunner
	metadataLeft, humanLeft int64
	groupRefusal            string
	env                     []string
	binary                  string
	identities              map[string]os.FileInfo
	administrative          map[string]string
}

func newExecuteAdapter(r ExecuteRequest, injected executeRunner) (*executeAdapter, string) {
	binary, err := gitbin.Path()
	if err != nil {
		return nil, "git_unavailable"
	}
	binary, err = filepath.Abs(binary)
	if err != nil {
		return nil, "git_unavailable"
	}
	env := executeEnvironment()
	a := &executeAdapter{request: r, metadataLeft: swarmExecuteLimits.totalMetadata, humanLeft: swarmExecuteLimits.human, env: env, binary: binary, identities: map[string]os.FileInfo{}, administrative: map[string]string{}}
	if injected != nil {
		a.runner = injected
	} else {
		a.runner = &realExecuteRunner{binary: binary, environment: env, identity: r.Identity}
	}
	return a, ""
}
func executeEnvironment() []string {
	keys := []string{"HOME", "PATH", "USERPROFILE", "LOCALAPPDATA", "TMPDIR", "TMP", "TEMP", "LANG", "LC_ALL", "TZ", "GOTOOLCHAIN", "GOROOT", "GOENV", "GOWORK", "GOFLAGS", "GOPROXY", "GOSUMDB", "GOMAXPROCS", "GOCACHE", "GOMODCACHE", "GOPATH", "PRE_COMMIT_HOME", "CGO_ENABLED", "CC", "CXX", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_NO_ROADMAP_AUTOSYNC", "COMMANDEM_NO_STASH_GUARD", "COMMANDEM_NO_DOTENV", "POLARIS_NO_DOTENV"}
	sort.Strings(keys)
	env := []string{}
	for _, key := range keys {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}
func (a *executeAdapter) meta(ctx context.Context, dir string, args ...string) ([]byte, string) {
	r := a.metadata(ctx, "meta", dir, args...)
	if r.reason != "" {
		return nil, r.reason
	}
	if !r.exitKnown || r.exit != 0 {
		return nil, "git_observation_failed"
	}
	return r.data, ""
}
func (a *executeAdapter) metadata(ctx context.Context, kind, dir string, args ...string) executeReply {
	limit := swarmExecuteLimits.metadata
	if a.metadataLeft < limit {
		limit = a.metadataLeft
	}
	if limit < 0 {
		return executeReply{reason: "metadata_total_limit"}
	}
	r := a.runner.run(ctx, executeCommand{kind, dir, args, limit})
	a.noteGroupRefusal(kind, args, r)
	a.metadataLeft -= r.read
	if r.reason == "" && (!r.started || !r.waited || !r.exitKnown) {
		r.reason = "observation_incomplete"
		r.data = nil
	}
	return r
}

// noteGroupRefusal remembers which command's owned group was not observed
// absent, so the outcome can say so. Only the kind and git subcommand name are
// kept (no paths or payloads). The first refusal wins.
func (a *executeAdapter) noteGroupRefusal(kind string, args []string, r executeReply) {
	if r.reason != "owned_group_not_absent" || a.groupRefusal != "" {
		return
	}
	sub := ""
	if kind != "gate" && len(args) > 0 {
		sub = ":" + args[0]
	}
	a.groupRefusal = "command=" + kind + sub + " pid=" + strconv.Itoa(r.pid) + " group=" + r.groupDetail
}
func (a *executeAdapter) human(ctx context.Context, kind, dir string, args ...string) executeReply {
	r := a.runner.run(ctx, executeCommand{kind, dir, args, a.humanLeft})
	a.noteGroupRefusal(kind, args, r)
	a.humanLeft -= int64(len(r.output))
	return r
}
func (a *executeAdapter) preflight(ctx context.Context, trunk string, candidates []Candidate, sources map[string]SourceBinding) string {
	r := a.request.Repository
	if r.Project == "" || !objectID(trunk) || !strings.HasPrefix(r.TrunkRef, "refs/heads/") || !executeDirectory(r.Primary) || !executeDirectory(r.CommonDir) || !executeDirectory(a.request.ScratchParent) {
		return "repository_binding_invalid"
	}
	p, err := os.Lstat(a.request.ScratchParent)
	if err != nil || p.Mode().Perm()&0o077 != 0 {
		return "scratch_parent_not_private"
	}
	if why := a.identity(a.request.ScratchParent); why != "" {
		return why
	}
	if _, why := a.meta(ctx, r.Primary, "check-ref-format", r.TrunkRef); why != "" {
		return "trunk_ref_invalid"
	}
	if why := a.primary(ctx, trunk); why != "" {
		return why
	}
	for _, c := range candidates {
		if why := a.source(ctx, sources[c.WorkerID]); why != "" {
			return why
		}
	}
	return ""
}
func executeDirectory(path string) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsAny(path, "\x00\r\n") {
		return false
	}
	i, err := os.Lstat(path)
	if err != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && resolved == path
}

// Retain observed filesystem identities, including the source .git pointer and
// linked administrative directory. Repeated equal path/ref/OID is not enough.
// Checks are observations, not atomic namespace CAS against same-UID writers.
func (a *executeAdapter) identity(path string) string {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() && !info.Mode().IsRegular() {
		return "repository_identity_unknown"
	}
	if initial, exists := a.identities[path]; exists {
		if !os.SameFile(info, initial) || info.Mode().Type() != initial.Mode().Type() {
			return "repository_identity_changed"
		}
	} else {
		a.identities[path] = info
	}
	return ""
}

func (a *executeAdapter) topology(ctx context.Context, dir string) (string, string, string) {
	return a.topologyObserved(ctx, dir, "")
}

// Only the failed, waited, engine-started scratch rebase may admit its own
// rebase-merge marker for an abort. Every other caller rejects every operation.
func (a *executeAdapter) topologyObserved(ctx context.Context, dir, ownFailedRebaseGit string) (string, string, string) {
	if !executeDirectory(dir) {
		return "", "", "directory_binding_invalid"
	}
	for _, path := range []string{dir, a.request.Repository.CommonDir, filepath.Join(dir, ".git")} {
		if why := a.identity(path); why != "" {
			return "", "", why
		}
	}
	top, why := a.meta(ctx, dir, "rev-parse", "--show-toplevel")
	if why != "" || string(top) != dir+"\n" {
		return "", "", "topology_invalid"
	}
	common, why := a.meta(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if why != "" || string(common) != a.request.Repository.CommonDir+"\n" {
		return "", "", "common_directory_mismatch"
	}
	git, why := a.meta(ctx, dir, "rev-parse", "--absolute-git-dir")
	gitDir := strings.TrimSuffix(string(git), "\n")
	if why != "" || !executeDirectory(gitDir) {
		return "", "", "git_directory_invalid"
	}
	if initial, exists := a.administrative[dir]; exists && initial != gitDir {
		return "", "", "git_administrative_binding_changed"
	}
	if why := a.identity(gitDir); why != "" {
		return "", "", why
	}
	a.administrative[dir] = gitDir
	for _, base := range []string{gitDir, a.request.Repository.CommonDir} {
		for _, name := range []string{"index.lock", "HEAD.lock", "config.lock", "packed-refs.lock", "shallow.lock", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer"} {
			marker, err := os.Lstat(filepath.Join(base, name))
			if os.IsNotExist(err) {
				continue
			}
			if err == nil && base == gitDir && gitDir == ownFailedRebaseGit && name == "rebase-merge" && marker.IsDir() && marker.Mode()&os.ModeSymlink == 0 {
				continue
			}
			return "", "", "repository_operation_active"
		}
	}
	// Read effective config names with normal config discovery, but no commands.
	cfg := a.metadata(ctx, "config", dir, "config", "--name-only", "--get-regexp", `^filter\..*\.(clean|smudge|process|required)$`)
	if cfg.reason != "" || !cfg.exitKnown || cfg.exit != 0 && cfg.exit != 1 {
		return "", "", "filter_config_unknown"
	}
	if len(cfg.data) != 0 {
		return "", "", "executable_filter_unsupported"
	}
	return gitDir, a.request.Repository.CommonDir, ""
}
func (a *executeAdapter) clean(ctx context.Context, dir string) string {
	flags, why := a.meta(ctx, dir, "ls-files", "-v", "-z")
	if why != "" {
		return why
	}
	for _, entry := range bytes.Split(flags, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		if len(entry) < 3 || entry[1] != ' ' || entry[0] == 'S' || entry[0] >= 'a' && entry[0] <= 'z' {
			return "index_visibility_unsupported"
		}
	}
	status, why := a.meta(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none")
	if why != "" {
		return why
	}
	if len(status) != 0 {
		return "working_tree_dirty"
	}
	return ""
}
func (a *executeAdapter) head(ctx context.Context, dir string) (string, string) {
	b, why := a.meta(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}")
	id := strings.TrimSuffix(string(b), "\n")
	if why != "" || !objectID(id) {
		return "", "head_unreadable"
	}
	return id, ""
}
func (a *executeAdapter) ref(ctx context.Context, dir string) (string, string) {
	b, why := a.meta(ctx, dir, "symbolic-ref", "--quiet", "HEAD")
	if why != "" {
		return "", why
	}
	return strings.TrimSuffix(string(b), "\n"), ""
}
func (a *executeAdapter) primary(ctx context.Context, head string) string {
	r := a.request.Repository
	git, _, why := a.topology(ctx, r.Primary)
	if why != "" {
		return why
	}
	if git != r.CommonDir {
		return "primary_not_primary"
	}
	ref, why := a.ref(ctx, r.Primary)
	if why != "" || ref != r.TrunkRef {
		return "trunk_ref_mismatch"
	}
	id, why := a.head(ctx, r.Primary)
	if why != "" || id != head {
		return "trunk_head_drift"
	}
	return a.clean(ctx, r.Primary)
}
func (a *executeAdapter) source(ctx context.Context, s SourceBinding) string {
	if !strings.HasPrefix(s.Ref, "refs/heads/") || !objectID(s.OID) {
		return "source_binding_invalid"
	}
	if _, _, why := a.topology(ctx, s.Directory); why != "" {
		return why
	}
	if _, why := a.meta(ctx, s.Directory, "check-ref-format", s.Ref); why != "" {
		return "source_ref_invalid"
	}
	ref, why := a.ref(ctx, s.Directory)
	if why != "" || ref != s.Ref {
		return "source_ref_mismatch"
	}
	id, why := a.head(ctx, s.Directory)
	if why != "" || !strings.EqualFold(id, s.OID) {
		return "source_head_drift"
	}
	return a.clean(ctx, s.Directory)
}
func (a *executeAdapter) bindings(ctx context.Context, trunk string, source SourceBinding) string {
	if why := a.primary(ctx, trunk); why != "" {
		return why
	}
	return a.source(ctx, source)
}
func (a *executeAdapter) observedPrimary(ctx context.Context) (string, string) {
	head, why := a.head(ctx, a.request.Repository.Primary)
	if why != "" {
		return "", why
	}
	if problem := a.primary(ctx, head); problem != "" {
		return head, problem
	}
	return head, ""
}

func (a *executeAdapter) inspectGuard(ctx context.Context, dir, base, head string) GuardEvidence {
	if a.metadataLeft < committedGuardLimits.metadata {
		return GuardEvidence{BaseOID: base, CandidateOID: head, Blocked: true, Reason: "guard_metadata_allowance_unavailable", Findings: []verifyguard.Finding{}}
	}
	evidence := InspectCommitted(ctx, dir, base, head)
	a.metadataLeft -= evidence.MetadataBytes
	if a.metadataLeft < 0 {
		evidence.Valid = false
		evidence.Blocked = true
		evidence.Reason = "metadata_total_limit"
	}
	return evidence
}

type executeReservation struct {
	path     string
	file     *os.File
	identity os.FileInfo
	nonce    []byte
}

func (a *executeAdapter) reserve() (*executeReservation, string) {
	return reserveExecuteFile(filepath.Join(a.request.Repository.CommonDir, "commandem-swarmmerge.lock"), reservationOperations{nonce: rand.Read, stat: func(f *os.File) (os.FileInfo, error) { return f.Stat() }, write: func(f *os.File, p []byte) (int, error) { return f.Write(p) }})
}

// Failure hooks are private tests only; public Execute always selects real IO.
type reservationOperations struct {
	nonce func([]byte) (int, error)
	stat  func(*os.File) (os.FileInfo, error)
	write func(*os.File, []byte) (int, error)
}

func reserveExecuteFile(path string, operations reservationOperations) (*executeReservation, string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, "reservation_unavailable"
	}
	r := &executeReservation{path: path, file: f, nonce: []byte{}}
	info, err := operations.stat(f)
	if err != nil || !info.Mode().IsRegular() {
		return r, "reservation_identity_invalid"
	}
	r.identity = info
	random := make([]byte, 16)
	if n, err := operations.nonce(random); err != nil || n != len(random) {
		return r, "reservation_nonce_failed"
	}
	nonce := []byte(hex.EncodeToString(random) + "\n")
	n, err := operations.write(f, nonce)
	if n < 0 || n > len(nonce) {
		return r, "reservation_write_invalid"
	}
	r.nonce = nonce[:n]
	if err != nil || n != len(nonce) {
		return r, "reservation_write_failed"
	}
	return r, ""
}
func (r *executeReservation) check() string {
	info, err := r.file.Stat()
	if err != nil || !info.Mode().IsRegular() || r.identity == nil || !os.SameFile(info, r.identity) {
		return "reservation_identity_changed"
	}
	if _, err = r.file.Seek(0, 0); err != nil {
		return "reservation_identity_unknown"
	}
	content, err := io.ReadAll(io.LimitReader(r.file, int64(len(r.nonce)+1)))
	if err != nil || !bytes.Equal(content, r.nonce) {
		return "reservation_nonce_changed"
	}
	// Never reopen an attacker-replaced pathname (FIFO/symlink included).
	current, err := os.Lstat(r.path)
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(current, r.identity) {
		return "reservation_path_changed"
	}
	return ""
}
func (r *executeReservation) release() string {
	defer r.file.Close()
	if why := r.check(); why != "" {
		return why
	}
	if err := os.Remove(r.path); err != nil {
		return "reservation_remove_failed"
	}
	return ""
}

// executeGroupProbe is the owned-group observation for engine commands. It is a
// variable only so tests can inject a deterministic scheduler stall; production
// always uses the real probe.
var executeGroupProbe = guardGroupState

type executeScratch struct {
	container, directory, gitDir string
	outer, inner                 os.FileInfo
}

func (a *executeAdapter) scratch(ctx context.Context, head string) (*executeScratch, string) {
	if why := a.identity(a.request.ScratchParent); why != "" {
		return nil, why
	}
	outer, err := os.MkdirTemp(a.request.ScratchParent, "swarmmerge-")
	if err != nil {
		return nil, "scratch_create_failed"
	}
	info, err := os.Lstat(outer)
	if err != nil {
		return nil, "scratch_identity_unknown"
	}
	ticket := &executeScratch{container: outer, directory: filepath.Join(outer, "tree"), outer: info}
	r := a.human(ctx, "scratch", a.request.Repository.Primary, "worktree", "add", "--detach", ticket.directory, head)
	if r.reason != "" || !r.exitKnown || r.exit != 0 {
		return ticket, "scratch_git_create_failed"
	}
	inner, err := os.Lstat(ticket.directory)
	if err != nil || !inner.IsDir() || inner.Mode()&os.ModeSymlink != 0 {
		return ticket, "scratch_identity_unknown"
	}
	ticket.inner = inner
	git, _, why := a.topology(ctx, ticket.directory)
	if why != "" {
		return ticket, why
	}
	ticket.gitDir = git
	actual, why := a.scratchHead(ctx, ticket)
	if why != "" || actual != strings.ToLower(head) {
		return ticket, "scratch_initial_head_mismatch"
	}
	return ticket, ""
}
func (a *executeAdapter) scratchIdentity(ctx context.Context, s *executeScratch) string {
	return a.scratchIdentityObserved(ctx, s, false)
}
func (a *executeAdapter) scratchIdentityObserved(ctx context.Context, s *executeScratch, ownFailedRebase bool) string {
	outer, err := os.Lstat(s.container)
	if err != nil || !outer.IsDir() || !os.SameFile(outer, s.outer) {
		return "scratch_outer_changed"
	}
	inner, err := os.Lstat(s.directory)
	if err != nil || s.inner == nil || !inner.IsDir() || inner.Mode()&os.ModeSymlink != 0 || !os.SameFile(inner, s.inner) {
		return "scratch_path_changed"
	}
	allowedGit := ""
	if ownFailedRebase {
		allowedGit = s.gitDir
	}
	git, _, why := a.topologyObserved(ctx, s.directory, allowedGit)
	if why != "" || git != s.gitDir {
		return "scratch_git_identity_changed"
	}
	return ""
}
func (a *executeAdapter) scratchHead(ctx context.Context, s *executeScratch) (string, string) {
	if why := a.scratchIdentity(ctx, s); why != "" {
		return "", why
	}
	r := a.metadata(ctx, "meta", s.directory, "symbolic-ref", "--quiet", "HEAD")
	if r.reason != "" || !r.exitKnown || r.exit != 1 {
		return "", "scratch_not_detached"
	}
	return a.head(ctx, s.directory)
}
func (a *executeAdapter) verifyScratch(ctx context.Context, s *executeScratch, head string) string {
	observed, why := a.scratchHead(ctx, s)
	if why != "" || observed != head {
		return "scratch_head_changed"
	}
	return a.clean(ctx, s.directory)
}
func (a *executeAdapter) mergeBase(ctx context.Context, trunk, source string) (string, string) {
	raw, why := a.meta(ctx, a.request.Repository.Primary, "merge-base", "--all", trunk, strings.ToLower(source))
	id := strings.TrimSuffix(string(raw), "\n")
	if why != "" || !objectID(id) {
		return "", "merge_base_ambiguous_or_missing"
	}
	merges, why := a.meta(ctx, a.request.Repository.Primary, "rev-list", "--min-parents=2", id+".."+strings.ToLower(source))
	if why != "" {
		return "", why
	}
	if len(merges) != 0 {
		return "", "merged_source_history_unsupported"
	}
	return id, ""
}
func (a *executeAdapter) rebase(ctx context.Context, dir, trunk, base string) string {
	r := a.human(ctx, "scratch", dir, "rebase", "--no-autostash", "--no-update-refs", "--no-autosquash", "--no-rebase-merges", "--onto", trunk, base)
	if r.reason != "" {
		return r.reason
	}
	if !r.exitKnown || r.exit != 0 {
		return "scratch_rebase_conflict_or_failure"
	}
	return ""
}
func (a *executeAdapter) abortScratch(ctx context.Context, s *executeScratch) {
	if ctx.Err() == nil && a.scratchIdentityObserved(ctx, s, true) == "" {
		_ = a.human(ctx, "scratch", s.directory, "rebase", "--abort")
	}
}
func (a *executeAdapter) divergence(ctx context.Context, dir, trunk, head string) (int, int, string) {
	raw, why := a.meta(ctx, dir, "rev-list", "--left-right", "--count", trunk+"..."+head)
	if why != "" {
		return 0, 0, why
	}
	fields := strings.Fields(string(raw))
	if len(fields) != 2 {
		return 0, 0, "divergence_invalid"
	}
	behind, e1 := strconv.Atoi(fields[0])
	ahead, e2 := strconv.Atoi(fields[1])
	if e1 != nil || e2 != nil || ahead < 0 || behind < 0 {
		return 0, 0, "divergence_invalid"
	}
	return ahead, behind, ""
}
func (a *executeAdapter) gate(ctx context.Context, dir, gate string) executeReply {
	return a.human(ctx, "gate", dir, gate)
}
func (a *executeAdapter) merge(ctx context.Context, head string) executeReply {
	return a.human(ctx, "merge", a.request.Repository.Primary, "merge", "--ff-only", "--no-autostash", "--no-edit", head)
}
func (a *executeAdapter) cleanup(ctx context.Context, s *executeScratch) string {
	if ctx.Err() != nil {
		return "retained_context_expired"
	}
	if s.inner == nil {
		entries, err := os.ReadDir(s.container)
		if err == nil && len(entries) == 0 {
			if current, err := os.Lstat(s.container); err == nil && os.SameFile(current, s.outer) && os.Remove(s.container) == nil {
				return "removed"
			}
		}
		return "retained_partial_creation"
	}
	if why := a.scratchIdentity(ctx, s); why != "" {
		return "retained_identity_changed"
	}
	r := a.human(ctx, "scratch", a.request.Repository.Primary, "worktree", "remove", s.directory)
	if r.reason != "" || !r.exitKnown || r.exit != 0 {
		return "retained_normal_remove_refused"
	}
	// Git may reuse an administrative basename for the next owned scratch.
	// Forget only this completed ticket AFTER real nonforce removal and an
	// observed absent admin entry; never discard primary/source/common pins.
	if _, err := os.Lstat(s.gitDir); !os.IsNotExist(err) {
		return "retained_administrative_removal_unknown"
	}
	delete(a.identities, s.gitDir)
	delete(a.identities, s.directory)
	delete(a.identities, filepath.Join(s.directory, ".git"))
	delete(a.administrative, s.directory)
	current, err := os.Lstat(s.container)
	if err != nil || !os.SameFile(current, s.outer) {
		return "retained_outer_identity_changed"
	}
	if os.Remove(s.container) != nil {
		return "retained_container_not_empty"
	}
	return "removed"
}

func executeGitArgumentsAllowed(c executeCommand) bool {
	if c.kind != "meta" && c.kind != "config" && c.kind != "scratch" && c.kind != "merge" && c.kind != "gate" {
		return false
	}
	a := c.args
	if c.kind == "gate" {
		return len(a) == 1 && len(a[0]) <= 32<<10 && strings.IndexByte(a[0], 0) < 0
	}
	if len(a) == 0 {
		return false
	}
	oid := func(s string) bool { return objectID(s) }
	switch a[0] {
	case "rev-parse":
		return len(a) == 2 && (a[1] == "--show-toplevel" || a[1] == "--absolute-git-dir") || len(a) == 3 && (a[1] == "--path-format=absolute" && a[2] == "--git-common-dir" || a[1] == "--verify" && a[2] == "HEAD^{commit}")
	case "symbolic-ref":
		return len(a) == 3 && a[1] == "--quiet" && a[2] == "HEAD"
	case "status":
		return strings.Join(a, "\x00") == "status\x00--porcelain=v1\x00-z\x00--untracked-files=all\x00--ignore-submodules=none"
	case "ls-files":
		return strings.Join(a, "\x00") == "ls-files\x00-v\x00-z"
	case "config":
		return c.kind == "config" && len(a) == 4 && a[1] == "--name-only" && a[2] == "--get-regexp" && a[3] == `^filter\..*\.(clean|smudge|process|required)$`
	case "check-ref-format":
		return len(a) == 2 && strings.HasPrefix(a[1], "refs/heads/")
	case "merge-base":
		return len(a) == 4 && a[1] == "--all" && oid(a[2]) && oid(a[3])
	case "rev-list":
		if len(a) == 3 && a[1] == "--min-parents=2" {
			parts := strings.Split(a[2], "..")
			return len(parts) == 2 && oid(parts[0]) && oid(parts[1])
		}
		if len(a) == 4 && a[1] == "--left-right" && a[2] == "--count" {
			parts := strings.Split(a[3], "...")
			return len(parts) == 2 && oid(parts[0]) && oid(parts[1])
		}
	case "worktree":
		return c.kind == "scratch" && (len(a) == 5 && a[1] == "add" && a[2] == "--detach" && filepath.IsAbs(a[3]) && oid(a[4]) || len(a) == 3 && a[1] == "remove" && filepath.IsAbs(a[2]))
	case "rebase":
		return c.kind == "scratch" && (len(a) == 2 && a[1] == "--abort" || len(a) == 8 && strings.Join(a[:6], "\x00") == "rebase\x00--no-autostash\x00--no-update-refs\x00--no-autosquash\x00--no-rebase-merges\x00--onto" && oid(a[6]) && oid(a[7]))
	case "merge":
		return c.kind == "merge" && len(a) == 5 && a[1] == "--ff-only" && a[2] == "--no-autostash" && a[3] == "--no-edit" && oid(a[4])
	}
	return false
}

type realExecuteRunner struct {
	binary      string
	environment []string
	identity    RebaseIdentity
}

func (r *realExecuteRunner) run(parent context.Context, s executeCommand) executeReply {
	if !guardPlatformSupported() {
		return executeReply{reason: "unsupported_platform"}
	}
	if !executeGitArgumentsAllowed(s) || s.limit < 0 {
		return executeReply{reason: "command_invalid"}
	}
	budget := swarmExecuteLimits.command
	if s.kind == "gate" {
		budget = swarmExecuteLimits.gate
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	env := append([]string{}, r.environment...)
	env = append(env, "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	argv := []string{"--no-pager", "--no-optional-locks", "-c", "submodule.recurse=false", "-c", "protocol.allow=never"}
	if s.kind != "merge" {
		argv = append(argv, "-c", "core.hooksPath="+os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-c", "core.preloadIndex=false", "-c", "credential.helper=", "-c", "core.attributesFile="+os.DevNull)
		if s.kind != "config" {
			env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM="+os.DevNull, "GIT_CONFIG_GLOBAL="+os.DevNull)
		}
	}
	if s.kind == "scratch" {
		argv = append(argv, "-c", "commit.gpgsign=false", "-c", "rebase.updateRefs=false", "-c", "rerere.enabled=false", "-c", "rerere.autoupdate=false")
		env = append(env, "GIT_COMMITTER_NAME="+r.identity.Name, "GIT_COMMITTER_EMAIL="+r.identity.Email, "GIT_EDITOR=/usr/bin/true", "GIT_SEQUENCE_EDITOR=/usr/bin/true")
	}
	var cmd *exec.Cmd
	if s.kind == "gate" {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", s.args[0])
		cmd.Dir = s.dir
	} else {
		argv = append(argv, "-C", s.dir)
		cmd = exec.CommandContext(ctx, r.binary, append(argv, s.args...)...)
	}
	cmd.Env = env
	cmd.WaitDelay = swarmExecuteLimits.drain
	if !configureGuardProcess(cmd) {
		return executeReply{reason: "unsupported_platform"}
	}
	stdout := &guardCapture{limit: s.limit, cancel: cancel}
	stderr := &guardCapture{limit: 8 << 10, cancel: cancel}
	human := &executeHumanCapture{limit: s.limit}
	metadata := s.kind == "meta" || s.kind == "config"
	if metadata {
		cmd.Stdout, cmd.Stderr = stdout, stderr
	} else {
		cmd.Stdout, cmd.Stderr = human, human
	}
	if err := cmd.Start(); err != nil {
		return executeReply{reason: "command_start_failed"}
	}
	out := executeReply{started: true, pid: cmd.Process.Pid}
	waitErr := cmd.Wait()
	out.waited = true
	group := executeGroupProbe(out.pid)
	observed := groupObservation{initial: group, final: group}
	if group == "unknown" {
		group, observed = guardGroupObserveAfterWait(ctx, out.pid, group, guardGroupRetryDeadline, executeGroupProbe)
	}
	if group != "absent" {
		_ = terminateGuardGroup(out.pid)
		_ = awaitGuardGroupAbsent(out.pid, swarmExecuteLimits.drain)
	}
	if metadata {
		out.read = stdout.read
		out.data = stdout.data
	} else {
		out.output = human.data
		out.truncated = human.truncated
	}
	if waitErr == nil {
		out.exitKnown = true
	} else {
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) && exit.ExitCode() >= 0 {
			out.exitKnown = true
			out.exit = exit.ExitCode()
		}
	}
	switch {
	case metadata && (stdout.exceeded || stderr.exceeded):
		out.reason = "metadata_limit"
	case ctx.Err() != nil:
		out.reason = "command_canceled"
	case errors.Is(waitErr, exec.ErrWaitDelay):
		out.reason = "pipe_drain_failed"
	case !out.exitKnown:
		out.reason = "command_wait_invalid"
	case group != "absent":
		out.reason = "owned_group_not_absent"
		out.groupDetail = observed.describe()
	}
	if out.reason != "" && metadata {
		out.data = nil
	}
	return out
}

type executeHumanCapture struct {
	mu        sync.Mutex
	data      []byte
	limit     int64
	truncated bool
}

func (w *executeHumanCapture) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	left := w.limit - int64(len(w.data))
	if int64(n) > left {
		n = int(left)
		w.truncated = true
	}
	w.data = append(w.data, p[:n]...)
	return len(p), nil
}
