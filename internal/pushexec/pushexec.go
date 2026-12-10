// Package pushexec is the validated, fixed-argv `git push` that `commandem
// push` runs OUTSIDE a chat sandbox.
//
// Trigger (owner, 2026-12-09): chat agents could not push. The chat egress
// filter allows only model API hosts, so ssh to GitHub failed, and the owner
// was left editing policy.toml or running Terminal commands.
//
// Mechanism: the verb validates a (project, remote, branch) request. When the
// caller can write the support directory root it is unconfined (the chat
// profile cannot, by design) and pushes in process. When it cannot, it drops
// an inert request file in a directory the chat CAN write (the build-slot
// store) and waits. The chat's own proxy process (`commandem chat`, the
// parent of the sandboxed agent, never inside its seatbelt) drains requests
// for its project, and Execute runs the push there. The request carries three
// names and a requester claim, never a command, and Execute trusts nothing in
// it: it re-resolves the project from the registry, re-checks the remote
// against the repo's own configuration and the branch against git, builds the
// argv itself and runs git with a scrubbed environment.
//
// Why not a launchd job: measured 2026-12-09 on this Mac, `launchctl
// bootstrap` and `launchctl submit` fail (exit 5, I/O error) from inside even
// a no-op `sandbox-exec (allow default)` profile and succeed outside it, so a
// seatbelt-confined chat cannot start a detached job. The slot runner's
// launchd hand-off therefore cannot be the executor from a chat. (It also
// means a chat cannot use that route to escape the sandbox.)
//
// This is not a boundary against a process that is already unconfined; it
// narrows what a confined one can ask for.
//
// Visibility rule: Commandem cannot learn a remote repository's visibility
// without a network call and credentials, so every repository is treated as
// PRIVATE. A push is allowed only to the destination the repo has already
// been pinned to (the normalized identity of its first push destination,
// which must be the remote named origin). Any other remote that resolves to a
// different repository is refused, so private work can never be pushed to a
// mirror whose visibility is unknown.
package pushexec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// SchemaVersion stamps the pin store and every receipt. Fields are additive.
const SchemaVersion = 1

// Outcomes recorded in a receipt.
const (
	OutcomePushed  = "pushed"
	OutcomeFailed  = "failed"
	OutcomeRefused = "refused"
	OutcomeDryRun  = "dry-run"
	// OutcomeStarted is the row written just before the push runs; the final
	// row for the same id follows it.
	OutcomeStarted = "started"
)

const (
	pinsFile     = "push-pins.json"
	receiptsFile = "push-receipts.jsonl"
	policyFile   = "push-policy.toml"
	// ReceiptCap bounds the receipt log; the oldest rows go first.
	receiptCap = 2000
	outputTail = 2048
	// PushTimeout bounds one git push including the pre-push hook.
	PushTimeout = 5 * time.Minute
)

var (
	remoteRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	branchRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
	idRe     = regexp.MustCompile(`^[a-f0-9]{16}$`)
)

// Requester is who asked. Agent and Lane are signed into the request; the
// executor sets Authenticated only after it verified the request MAC against
// the draining chat's own key (a value in a request file is never trusted).
type Requester struct {
	Agent         string `json:"agent,omitempty"`
	Lane          string `json:"lane,omitempty"`
	Authenticated bool   `json:"authenticated,omitempty"`
}

// Request is everything the executor is told. It names no command.
type Request struct {
	ID        string
	Project   string
	Remote    string
	Branch    string
	Requester Requester
	// Claimed is what the requester said about itself (agent, lane). It is
	// recorded as claimed_agent / claimed_lane, never as an identity.
	Claimed Requester
	// KeyVerified is set by the drainer after the request MAC verified under
	// its own chat key.
	KeyVerified bool
}

// Plan is a validated request.
type Plan struct {
	Dir       string   `json:"dir"`
	Remote    string   `json:"remote"`
	Branch    string   `json:"branch"`
	SHA       string   `json:"sha"`
	Identity  string   `json:"remote_identity"`
	Pin       string   `json:"pin"` // "match" or "new"
	CommonDir string   `json:"-"`
	URL       string   `json:"-"` // the single push URL, the hook's second argument
	Argv      []string `json:"argv"`
}

// Receipt is one push-receipts.jsonl row.
type Receipt struct {
	SchemaVersion int      `json:"schema_version"`
	ID            string   `json:"id"`
	TS            string   `json:"ts"`
	Project       string   `json:"project"`
	Outcome       string   `json:"outcome"`
	Reason        string   `json:"reason,omitempty"`
	Remote        string   `json:"remote,omitempty"`
	Branch        string   `json:"branch,omitempty"`
	SHA           string   `json:"sha,omitempty"`
	Identity      string   `json:"remote_identity,omitempty"`
	Pin           string   `json:"pin,omitempty"`
	Argv          []string `json:"argv,omitempty"`
	ExitCode      int      `json:"exit_code"`
	Output        string   `json:"output,omitempty"`
	Executor      string   `json:"executor,omitempty"` // "launchd" or "in-process"
	// Requester is the identity the EXECUTOR knows: for a drained request, the
	// draining chat's own lane (authenticated by the chat ledger), not what the
	// request said. Authenticated is kept for older readers and means the
	// same as KeyVerified.
	Requester Requester `json:"requester"`
	// ClaimedAgent and ClaimedLane are what the request said about itself.
	ClaimedAgent string `json:"claimed_agent,omitempty"`
	ClaimedLane  string `json:"claimed_lane,omitempty"`
	// KeyVerified: the request signature verified under the draining chat's key.
	KeyVerified bool `json:"key_verified,omitempty"`
}

// Refusal is a validation failure with a stable machine rule.
type Refusal struct {
	Rule   string
	Detail string
}

func (r *Refusal) Error() string { return r.Detail }

func refuse(rule, format string, a ...any) *Refusal {
	return &Refusal{Rule: rule, Detail: fmt.Sprintf(format, a...)}
}

// ValidID reports whether id looks like a job id.
func ValidID(id string) bool { return idRe.MatchString(id) }

// ---- policy ----

// Policy is the user's push policy. The zero value, and an absent file, mean
// the first-run default: the owner's own interactive lanes may push through
// this path and unattended runs may not.
type Policy struct {
	// Disabled turns the verb off for everyone.
	Disabled bool `toml:"disabled"`
	// AllowUnattended lets COMMANDEM_AGENT_RUN and COMMANDEM_PLUGIN callers
	// push. Off by default.
	AllowUnattended bool `toml:"allow_unattended"`
}

// PolicyPath is where the policy lives. The file is optional.
func PolicyPath() string { return support.Path(policyFile) }

// Unattended reports whether the process is an unattended run or a plugin.
func Unattended() bool {
	return os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != ""
}

// LoadPolicy reads the optional policy file. An absent file is the default; an
// unreadable or malformed one is an error so a typo never widens access.
func LoadPolicy() (Policy, error) {
	var p Policy
	b, err := os.ReadFile(PolicyPath())
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("cannot read %s: %w", PolicyPath(), err)
	}
	if err := toml.Unmarshal(b, &p); err != nil {
		return Policy{Disabled: true}, fmt.Errorf("%s is malformed (%v); pushes through commandem are refused until it is fixed", PolicyPath(), err)
	}
	return p, nil
}

// ---- validation ----

// env is the scrubbed environment for every git call this package makes: no
// proxy, ssh command, askpass, config or repository override from the caller.
func env(home string) []string {
	e := []string{
		"PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:" + filepath.Join(home, "go", "bin"),
		"HOME=" + home,
		"LC_ALL=C",
		"GIT_TERMINAL_PROMPT=0",
	}
	for _, k := range []string{"USER", "LOGNAME", "SSH_AUTH_SOCK", "COMMANDEM_SUPPORT_DIR", "COMMANDEM_HOME"} {
		if v := os.Getenv(k); v != "" {
			e = append(e, k+"="+v)
		}
	}
	return e
}

func runGit(ctx context.Context, home, dir string, args ...string) (string, error) {
	gp, err := gitbin.Path()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, gp, append([]string{"-C", dir, "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Env = env(home)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// CheckBranch is the pure syntax check for a branch name. It refuses anything
// that could be a flag, a +force refspec, a source:destination pair or a
// revision expression.
func CheckBranch(b string) *Refusal {
	switch {
	case strings.HasPrefix(b, "+"):
		return refuse("force_refspec", "a branch may not start with + (a force refspec): %q", b)
	case !branchRe.MatchString(b):
		return refuse("bad_branch", "branch name %q is not a plain branch name", b)
	case strings.Contains(b, "..") || strings.Contains(b, "//") || strings.HasSuffix(b, "/") ||
		strings.HasSuffix(b, ".") || strings.HasSuffix(b, ".lock") || strings.Contains(b, "/."):
		return refuse("bad_branch", "branch name %q is not a valid ref name", b)
	case b == "HEAD":
		return refuse("bad_branch", "name the branch, not HEAD")
	}
	return nil
}

// CheckRemoteName is the pure syntax check for a remote name.
func CheckRemoteName(r string) *Refusal {
	if !remoteRe.MatchString(r) {
		return refuse("bad_remote", "remote %q is not a plain remote name (a remote is a configured name, never a URL or path)", r)
	}
	return nil
}

// Identity normalizes a push URL to the repository it names, or refuses a URL
// form that could run code or leave the git protocols. GitHub's own hosts and
// the owner's deploy-key aliases (github-<name>-deploy) normalize to github.com so an alias and the real host name one repository.
// The match is exact (githubHosts and the anchored githubAlias shape), never a
// substring: evilgithub.example is its own host.
func Identity(url string) (string, *Refusal) {
	u := strings.TrimSpace(url)
	switch {
	case u == "" || strings.HasPrefix(u, "-") || strings.Contains(u, "::") || strings.ContainsAny(u, "\x00\n\r\t "):
		return "", refuse("bad_url", "the remote's push URL is not a plain git URL")
	case strings.HasPrefix(u, "/"):
		return "local:" + canonLocal(u), nil
	case strings.HasPrefix(u, "file://"):
		return "local:" + canonLocal(strings.TrimPrefix(u, "file://")), nil
	}
	var host, path string
	switch {
	case strings.HasPrefix(u, "ssh://"), strings.HasPrefix(u, "https://"):
		rest := u[strings.Index(u, "://")+3:]
		hp, p, ok := strings.Cut(rest, "/")
		if !ok {
			return "", refuse("bad_url", "the remote's push URL has no repository path")
		}
		host, path = hp, p
		if i := strings.LastIndex(host, "@"); i >= 0 {
			host = host[i+1:]
		}
		if i := strings.Index(host, ":"); i >= 0 {
			host = host[:i]
		}
	case strings.Contains(u, "://"):
		return "", refuse("bad_url", "push URL scheme is not ssh, https or a local path")
	default: // scp-like [user@]host:path
		hp, p, ok := strings.Cut(u, ":")
		if !ok || strings.Contains(hp, "/") {
			return "", refuse("bad_url", "the remote's push URL is not a recognized git URL")
		}
		host, path = hp, p
		if i := strings.LastIndex(host, "@"); i >= 0 {
			host = host[i+1:]
		}
	}
	host = strings.ToLower(host)
	path = strings.ToLower(strings.TrimSuffix(strings.Trim(path, "/"), ".git"))
	if host == "" || path == "" || strings.Contains(path, "..") {
		return "", refuse("bad_url", "the remote's push URL has no host or repository path")
	}
	if githubHosts[host] || githubAlias.MatchString(host) {
		host = "github.com"
	}
	return host + "/" + path, nil
}

// githubHosts are GitHub's own ssh and web hosts. githubAlias is the owner's
// deploy-key alias shape (an ssh Host entry, never a DNS name: no dots).
var (
	githubHosts = map[string]bool{"github.com": true, "ssh.github.com": true, "www.github.com": true}
	githubAlias = regexp.MustCompile(`^github-[a-z0-9][a-z0-9-]*-deploy$`)
)

func canonLocal(p string) string {
	p = strings.TrimSuffix(filepath.Clean(p), ".git")
	if rp, err := filepath.EvalSymlinks(p + ".git"); err == nil {
		return strings.TrimSuffix(rp, ".git")
	}
	if rp, err := filepath.EvalSymlinks(p); err == nil {
		return rp
	}
	return p
}

// Validate resolves and checks a request against dir (the registry's working
// directory for the project, resolved by the caller) and returns the fixed
// argv. It never contacts the network. home is the owner's real home.
func Validate(ctx context.Context, home, dir, remote, branch string) (*Plan, *Refusal) {
	if r := CheckRemoteName(remote); r != nil {
		return nil, r
	}
	if branch == "" {
		b, err := runGit(ctx, home, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
		if err != nil || b == "" {
			return nil, refuse("no_branch", "no branch given and HEAD is detached; pass --branch")
		}
		branch = b
	}
	if r := CheckBranch(branch); r != nil {
		return nil, r
	}
	remotes, err := runGit(ctx, home, dir, "remote")
	if err != nil {
		return nil, refuse("not_a_repo", "cannot read the repository's remotes: %v", err)
	}
	known := false
	for _, n := range strings.Fields(remotes) {
		if n == remote {
			known = true
		}
	}
	if !known {
		return nil, refuse("unknown_remote", "remote %q is not configured in this repository (configured: %s)", remote, strings.Join(strings.Fields(remotes), ", "))
	}
	sha, err := runGit(ctx, home, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if err != nil || sha == "" {
		return nil, refuse("no_such_branch", "branch %q does not exist in this repository", branch)
	}
	urls, err := runGit(ctx, home, dir, "remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return nil, refuse("unknown_remote", "cannot resolve remote %q: %v", remote, err)
	}
	list := strings.Fields(urls)
	if len(list) != 1 {
		return nil, refuse("bad_url", "remote %q has %d push URLs; exactly one is required", remote, len(list))
	}
	ident, rf := Identity(list[0])
	if rf != nil {
		return nil, rf
	}
	common, err := runGit(ctx, home, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || common == "" {
		return nil, refuse("not_a_repo", "cannot find the repository's git directory")
	}
	if rp, e := filepath.EvalSymlinks(common); e == nil {
		common = rp
	}
	pin := "new"
	pins, perr := loadPins()
	if perr != nil {
		return nil, refuse("pin_store", "%v", perr)
	}
	if p, ok := pins.Pins[common]; ok {
		if p.Identity != ident {
			return nil, refuse("remote_mismatch", "remote %q resolves to %s, not this repository's pinned push destination %s. Visibility of other repositories cannot be verified, so they are treated as private and refused", remote, ident, p.Identity)
		}
		pin = "match"
	} else if remote != "origin" {
		return nil, refuse("unpinned_remote", "this repository has no pinned push destination yet; the first push through `commandem push` must use the remote named origin (got %q)", remote)
	}
	gp, err := gitbin.Path()
	if err != nil {
		return nil, refuse("no_git", "%v", err)
	}
	if rf := checkWorktreeConfig(ctx, home, dir); rf != nil {
		return nil, rf
	}
	// The pushed object is the sha recorded NOW, not the branch name: a branch
	// that moves after the check cannot change what is sent. The pre-push hook
	// ran before this argv (stageHook), so the push itself must not run it
	// again: core.hooksPath=/dev/null for this one invocation only.
	return &Plan{
		Dir: dir, Remote: remote, Branch: branch, SHA: sha, Identity: ident, Pin: pin, CommonDir: common, URL: list[0],
		Argv: []string{gp, "-C", dir,
			"-c", "protocol.ext.allow=never", "-c", "protocol.fd.allow=never",
			"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null",
			"-c", "core.sshCommand=ssh", "-c", "credential.helper=",
			"push", "--porcelain", "--no-follow-tags", "--no-recurse-submodules",
			list[0], sha + ":refs/heads/" + branch},
	}, nil
}

// worktreeConfigPrefixes are the config sections that can run code, redirect
// hooks or ssh, or rewrite a remote URL.
var worktreeConfigPrefixes = []string{"core.", "url.", "credential.", "remote.", "include", "gpg.", "protocol.", "http.", "ssh.", "pager.", "alias."}

// checkWorktreeConfig refuses a repository whose config.worktree (a file a
// sandboxed chat in that worktree may be able to write) sets a key that would
// change what the executor's own git runs or where it connects. The executor
// also passes -c overrides for the keys it can pin (hooksPath, fsmonitor,
// ext/fd protocols); this covers core.sshCommand, url.*.insteadOf and friends,
// which it cannot pin without knowing the owner's values.
func checkWorktreeConfig(ctx context.Context, home, dir string) *Refusal {
	out, err := runGit(ctx, home, dir, "config", "--list", "--show-origin", "--null")
	if err != nil {
		return refuse("not_a_repo", "cannot read the repository's config: %v", err)
	}
	toks := strings.Split(out, "\x00")
	for i := 0; i+1 < len(toks); i += 2 {
		origin, entry := toks[i], toks[i+1]
		if filepath.Base(strings.TrimPrefix(origin, "file:")) != "config.worktree" {
			continue
		}
		key, _, _ := strings.Cut(entry, "\n")
		lk := strings.ToLower(key)
		for _, pre := range worktreeConfigPrefixes {
			if strings.HasPrefix(lk, pre) {
				return refuse("worktree_config", "%s sets %s; config.worktree can be written by a sandboxed chat, so pushing through commandem is refused until the key is removed or moved to the repository's own config", origin, key)
			}
		}
	}
	return nil
}

// Wrapper runs name under a chat's sandbox floor (see agents.ChatHookSandbox).
type Wrapper func(name string, args []string) (string, []string, error)

// ExecOpts says how Execute runs the pre-push hook and who is asking.
type ExecOpts struct {
	// Wrap runs the hook under the requesting chat's own sandbox floor.
	Wrap Wrapper
	// NoSandbox runs the hook as the caller. Only a caller that is itself
	// unconfined (the owner's own process, or a lifted chat) may set it.
	NoSandbox bool
	// Unattended is the VERIFIED requester's own posture (not an env var in a
	// request): an unattended run or plugin chat may not push unless the owner's
	// policy allows it.
	Unattended bool
}

const zeroSHA = "0000000000000000000000000000000000000000"

// stageHook runs the repository's pre-push hook the way git would (same
// arguments and stdin) but under the requesting chat's sandbox floor, with
// loopback-only network and without ssh. Returns "" when the hook passed or
// does not exist; otherwise the reason it failed. The caller then pushes with
// the hook disabled, so the hook runs exactly once and never outside the floor.
func stageHook(ctx context.Context, home string, plan *Plan, x ExecOpts) (string, string) {
	hp, err := runGit(ctx, home, plan.Dir, "rev-parse", "--path-format=absolute", "--git-path", "hooks/pre-push")
	if err != nil || hp == "" {
		return "", ""
	}
	fi, err := os.Stat(hp)
	if err != nil || fi.IsDir() || fi.Mode()&0o111 == 0 {
		return "", "" // git skips a missing or non-executable hook
	}
	name, args := hp, []string{plan.Remote, plan.URL}
	if !x.NoSandbox {
		if x.Wrap == nil {
			return "", "no_sandbox: the chat's sandbox profile is not available, so the pre-push hook cannot run under it; refusing to run it unconfined"
		}
		if name, args, err = x.Wrap(name, args); err != nil {
			return "", "no_sandbox: cannot confine the pre-push hook: " + err.Error()
		}
	}
	remoteSHA := strings.Repeat("0", len(plan.SHA))
	if rs, err := runGit(ctx, home, plan.Dir, "rev-parse", "--verify", "--quiet", "refs/remotes/"+plan.Remote+"/"+plan.Branch+"^{commit}"); err == nil && rs != "" {
		remoteSHA = rs
	}
	hctx, cancel := context.WithTimeout(ctx, PushTimeout)
	defer cancel()
	cmd := exec.CommandContext(hctx, name, args...)
	cmd.Dir = plan.Dir
	// No ssh agent and no proxy for the hook: only the final push gets them.
	for _, e := range env(home) {
		if !strings.HasPrefix(e, "SSH_AUTH_SOCK=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Stdin = strings.NewReader("refs/heads/" + plan.Branch + " " + plan.SHA + " refs/heads/" + plan.Branch + " " + remoteSHA + "\n")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	runErr := cmd.Run()
	tail := out.String()
	if len(tail) > outputTail {
		tail = "..." + tail[len(tail)-outputTail:]
	}
	if runErr != nil {
		return strings.TrimSpace(tail), "pre-push hook failed under the chat sandbox: " + runErr.Error()
	}
	return strings.TrimSpace(tail), ""
}

// ---- pins ----

type pin struct {
	Identity string `json:"identity"`
	Remote   string `json:"remote"`
	Since    string `json:"since"`
}

type pinStore struct {
	SchemaVersion int            `json:"schema_version"`
	Pins          map[string]pin `json:"pins"`
}

func pinsPath() string { return support.Path(pinsFile) }

func loadPins() (pinStore, error) {
	ps := pinStore{SchemaVersion: SchemaVersion, Pins: map[string]pin{}}
	b, err := os.ReadFile(pinsPath())
	if errors.Is(err, os.ErrNotExist) {
		return ps, nil
	}
	if err != nil {
		return ps, fmt.Errorf("cannot read %s: %w", pinsPath(), err)
	}
	var got pinStore
	if json.Unmarshal(b, &got) != nil {
		_, _ = store.QuarantineCorrupt(pinsPath())
		return ps, nil
	}
	if got.SchemaVersion > SchemaVersion {
		return ps, fmt.Errorf("%s is from a newer Commandem (schema %d); update before pushing", pinsPath(), got.SchemaVersion)
	}
	if got.Pins != nil {
		ps.Pins = got.Pins
	}
	return ps, nil
}

func savePin(common, identity, remote string) error {
	return store.WithLock(pinsPath()+".lck", func() error {
		ps, err := loadPins()
		if err != nil {
			return err
		}
		if _, ok := ps.Pins[common]; ok {
			return nil
		}
		ps.Pins[common] = pin{Identity: identity, Remote: remote, Since: time.Now().UTC().Format(time.RFC3339)}
		b, err := json.MarshalIndent(ps, "", "  ")
		if err != nil {
			return err
		}
		return store.WriteAtomic(pinsPath(), b, 0o600)
	})
}

// ---- execution and receipts ----

// ReceiptsPath is the receipt log.
func ReceiptsPath() string { return support.Path(receiptsFile) }

// WriteReceipt appends one receipt row.
func WriteReceipt(r Receipt) error {
	r.SchemaVersion = SchemaVersion
	if r.TS == "" {
		r.TS = time.Now().UTC().Format(time.RFC3339)
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(ReceiptsPath(), b, 0o600, receiptCap)
}

// FindReceipt returns the newest receipt with this id.
func FindReceipt(id string) (Receipt, bool) {
	b, err := os.ReadFile(ReceiptsPath())
	if err != nil {
		return Receipt{}, false
	}
	var found Receipt
	ok := false
	for _, ln := range store.SplitLines(b) {
		var r Receipt
		if json.Unmarshal(ln, &r) == nil && r.ID == id {
			found, ok = r, true
		}
	}
	return found, ok
}

// FindFinalReceipt is FindReceipt that ignores the "started" row, for a caller
// that waits for the outcome.
func FindFinalReceipt(id string) (Receipt, bool) {
	rc, ok := FindReceipt(id)
	return rc, ok && rc.Outcome != OutcomeStarted
}

// Execute validates req from scratch against dir and runs the push. It always
// writes a receipt and returns it. executor names the launcher for the row.
func Execute(ctx context.Context, home, dir string, req Request, executor string, x ExecOpts) Receipt {
	rc := Receipt{ID: req.ID, Project: req.Project, Remote: req.Remote, Branch: req.Branch, Executor: executor, Requester: req.Requester, ExitCode: 1,
		ClaimedAgent: req.Claimed.Agent, ClaimedLane: req.Claimed.Lane, KeyVerified: req.KeyVerified}
	finish := func() Receipt {
		if err := WriteReceipt(rc); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: push: cannot write the receipt: %v\n", err)
		}
		return rc
	}
	pol, perr := LoadPolicy()
	if perr != nil || pol.Disabled {
		rc.Outcome, rc.Reason = OutcomeRefused, "policy_disabled: pushing through commandem is disabled"
		return finish()
	}
	if x.Unattended && !pol.AllowUnattended {
		rc.Outcome, rc.Reason = OutcomeRefused, "unattended: the requesting chat is an unattended run or plugin; push is the owner's own lanes' action"
		return finish()
	}
	plan, rf := Validate(ctx, home, dir, req.Remote, req.Branch)
	if rf != nil {
		rc.Outcome, rc.Reason = OutcomeRefused, rf.Rule+": "+rf.Detail
		return finish()
	}
	rc.Branch, rc.SHA, rc.Identity, rc.Pin, rc.Argv = plan.Branch, plan.SHA, plan.Identity, plan.Pin, plan.Argv
	hookOut, hookFail := stageHook(ctx, home, plan, x)
	if hookFail != "" {
		rc.Output = hookOut
		rc.Outcome, rc.Reason = OutcomeFailed, hookFail
		if strings.HasPrefix(hookFail, "no_sandbox") {
			rc.Outcome = OutcomeRefused
		}
		return finish()
	}
	// The hook is repository code: it may have rewritten the remote's URL or
	// the pin's inputs. Resolve again and refuse if the destination moved. The
	// sha is not compared: the argv pushes the sha recorded before the hook, so
	// a branch that moved cannot change what is sent.
	again, rf2 := Validate(ctx, home, dir, req.Remote, req.Branch)
	switch {
	case rf2 != nil:
		rc.Outcome, rc.Reason = OutcomeRefused, "changed_during_hook: "+rf2.Rule+": "+rf2.Detail
		return finish()
	case again.URL != plan.URL || again.Identity != plan.Identity || again.Pin != plan.Pin || again.CommonDir != plan.CommonDir:
		rc.Outcome, rc.Reason = OutcomeRefused, "changed_during_hook: the remote's push destination changed while the pre-push hook ran ("+plan.Identity+" -> "+again.Identity+")"
		return finish()
	}
	started := rc
	started.Outcome, started.Reason = OutcomeStarted, "the push is running"
	// No record that the push began means no push: an unwritable receipt log
	// must not hide a push that went out (final review 2026-12-09).
	if err := WriteReceipt(started); err != nil {
		rc.Outcome, rc.Reason = OutcomeRefused, "receipt_unwritable: cannot record that the push started: "+err.Error()
		return finish()
	}
	pctx, cancel := context.WithTimeout(ctx, PushTimeout)
	defer cancel()
	cmd := exec.CommandContext(pctx, plan.Argv[0], plan.Argv[1:]...)
	cmd.Env = env(home)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	tail := out.String()
	if len(tail) > outputTail {
		tail = "..." + tail[len(tail)-outputTail:]
	}
	rc.Output = strings.TrimSpace(tail)
	if err != nil {
		rc.Outcome, rc.Reason = OutcomeFailed, err.Error()
		if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
			rc.ExitCode = ee.ExitCode()
		}
		return finish()
	}
	rc.Outcome, rc.ExitCode = OutcomePushed, 0
	if plan.Pin == "new" {
		if err := savePin(plan.CommonDir, plan.Identity, plan.Remote); err != nil {
			rc.Reason = "pushed, but the destination pin was not saved: " + err.Error()
		}
	}
	return finish()
}

// ---- request queue (confined caller -> unconfined proxy) ----

const (
	queueDirName = "push-requests"
	maxReqBytes  = 4096
	// RequestTTL is how long a request stays valid; an older one is expired
	// with a receipt rather than run late.
	RequestTTL = 10 * time.Minute
)

type queued struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	Project       string    `json:"project"`
	Remote        string    `json:"remote"`
	Branch        string    `json:"branch"`
	Requester     Requester `json:"requester"`
	Created       string    `json:"created"`
	// KeyID names the chat whose secret signed the request; MAC is that
	// signature. A request without them is refused, one for another chat is
	// left alone.
	KeyID string `json:"key_id,omitempty"`
	MAC   string `json:"mac,omitempty"`
}

// QueueDir is the request directory. It sits in the build-slot store, which
// chat sandboxes may write (and nothing else under the support directory).
func QueueDir() string { return filepath.Join(buildslot.Dir(), queueDirName) }

// CanWriteSupport reports whether this process can write the support
// directory root. The chat sandbox profile cannot (sandbox review 2026-12-09),
// so a false answer means "confined: queue the request".
func CanWriteSupport() bool {
	d := support.Dir()
	if d == "" {
		return false
	}
	f, err := os.CreateTemp(d, ".push-probe-")
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	return true
}

// Enqueue writes a signed, inert request file.
func Enqueue(req Request, a Auth) error {
	if !ValidID(req.ID) {
		return errors.New("bad request id")
	}
	if err := os.MkdirAll(QueueDir(), 0o700); err != nil {
		return err
	}
	req.Requester.Authenticated = false // never a claim
	q := queued{SchemaVersion: SchemaVersion, ID: req.ID, Project: req.Project, Remote: req.Remote, Branch: req.Branch,
		Requester: req.Requester, Created: time.Now().UTC().Format(time.RFC3339), KeyID: a.KeyID}
	q.MAC = a.mac(q)
	b, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(QueueDir(), req.ID+".json"), b, 0o600)
}

// Pending reports whether the request file still waits (nobody claimed it).
func Pending(id string) bool {
	_, err := os.Lstat(filepath.Join(QueueDir(), id+".json"))
	return err == nil
}

// Withdraw removes an unclaimed request.
func Withdraw(id string) { _ = os.Remove(filepath.Join(QueueDir(), id+".json")) }

// Chat is the verified identity a draining proxy acts for: its project, its
// own key, its own posture and its own sandbox floor.
type Chat struct {
	Project string
	Auth    Auth
	// Unattended is this chat's own posture, known to its proxy; the executor
	// enforces the unattended/plugin refusal on it, not on env vars.
	Unattended bool
	Wrap       Wrapper
	// Identify returns the draining chat's own agent and lane as the chat
	// ledger knows them (not as a request said). Optional.
	Identify func() (agent, lane string)
	// NoSandbox is set only by a caller that is itself unconfined or already
	// confined (a lifted chat, `push --drain` run by hand).
	NoSandbox bool
}

// Drain claims and executes the queued requests that carry this chat's key id
// and a valid MAC, in order. resolve maps a registered project name to its
// working directory. Requests for another chat are left alone; a request with
// no key id, or a bad MAC, is refused with a receipt and removed. A request is
// claimed by removing its file first, so two drainers never run it twice.
func Drain(ctx context.Context, home string, chat Chat, resolve func(name string) (string, bool), executor string) []Receipt {
	qd := QueueDir()
	if fi, err := os.Lstat(qd); err != nil || !fi.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(qd)
	if err != nil {
		return nil
	}
	var out []Receipt
	// refuseQ writes a refusal. Rows that cannot be attributed to a chat (a
	// malformed or unreadable file: nobody's key signed it) are persisted but
	// not returned, so they never read as this chat's own result.
	refuseQ := func(id, project, reason string, rq Requester, attributed bool) {
		rc := Receipt{ID: id, Project: project, Outcome: OutcomeRefused, Reason: reason, Executor: executor, Requester: rq, ExitCode: 1}
		_ = WriteReceipt(rc)
		if attributed {
			out = append(out, rc)
		}
	}
	for _, e := range entries {
		name := e.Name()
		id := strings.TrimSuffix(name, ".json")
		if !strings.HasSuffix(name, ".json") || !ValidID(id) {
			continue
		}
		path := filepath.Join(qd, name)
		b, err := readRegular(path, maxReqBytes, false)
		var q queued
		if err != nil || json.Unmarshal(b, &q) != nil || q.ID != id {
			// Unreadable, a symlink, oversize or malformed: no chat signed it,
			// so any drainer may refuse it. Removing the entry claims it; only
			// one drainer wins, so the row is written once.
			why := "malformed: the request file is not a valid request"
			if err != nil {
				why = "unreadable: " + err.Error()
			}
			if os.Remove(path) == nil {
				refuseQ(id, "", why, Requester{}, false)
			}
			continue
		}
		switch {
		case q.KeyID == "":
			// Nobody signed it. Only the project's own drainer consumes it.
			if q.Project != chat.Project || os.Remove(path) != nil {
				continue
			}
			refuseQ(id, q.Project, "unauthenticated: the request carries no chat key", Requester{}, true)
			continue
		case q.KeyID != chat.Auth.KeyID:
			// Another chat's request: its own drainer takes it. One that
			// outlived the TTL has no live drainer; expire it with a receipt.
			if t, err := time.Parse(time.RFC3339, q.Created); err == nil && time.Since(t) > 2*RequestTTL && os.Remove(path) == nil {
				refuseQ(id, q.Project, "expired: no live chat claimed the request within "+(2*RequestTTL).String(), Requester{}, false)
			}
			continue
		}
		if os.Remove(path) != nil {
			continue // another drainer claimed it
		}
		if !chat.Auth.verify(q) {
			refuseQ(id, q.Project, "unauthenticated: the request signature does not match this chat's key", Requester{}, true)
			continue
		}
		// The receipt's requester is this chat's own identity; the request's
		// agent and lane are only claims.
		claimed := Requester{Agent: q.Requester.Agent, Lane: q.Requester.Lane}
		own := Requester{Authenticated: true}
		if chat.Identify != nil {
			own.Agent, own.Lane = chat.Identify()
		}
		if q.Project != chat.Project {
			refuseQ(id, q.Project, "wrong_project: the request names another project than this chat's", own, true)
			continue
		}
		req := Request{ID: id, Project: q.Project, Remote: q.Remote, Branch: q.Branch, Requester: own, Claimed: claimed, KeyVerified: true}
		if t, err := time.Parse(time.RFC3339, q.Created); err != nil || time.Since(t) > RequestTTL {
			refuseQ(id, q.Project, "expired: the request was older than "+RequestTTL.String(), own, true)
			continue
		}
		dir, ok := resolve(q.Project)
		if !ok {
			refuseQ(id, q.Project, "unknown_project: not a registered project", own, true)
			continue
		}
		out = append(out, Execute(ctx, home, dir, req, executor, ExecOpts{Wrap: chat.Wrap, NoSandbox: chat.NoSandbox, Unattended: chat.Unattended}))
	}
	return out
}
