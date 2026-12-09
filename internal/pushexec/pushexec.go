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

// Requester is who asked. Agent and Lane are claims read from the caller;
// Authenticated is true only when the process ancestry matched the chat ledger.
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
	Argv      []string `json:"argv"`
}

// Receipt is one push-receipts.jsonl row.
type Receipt struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	TS            string    `json:"ts"`
	Project       string    `json:"project"`
	Outcome       string    `json:"outcome"`
	Reason        string    `json:"reason,omitempty"`
	Remote        string    `json:"remote,omitempty"`
	Branch        string    `json:"branch,omitempty"`
	SHA           string    `json:"sha,omitempty"`
	Identity      string    `json:"remote_identity,omitempty"`
	Pin           string    `json:"pin,omitempty"`
	Argv          []string  `json:"argv,omitempty"`
	ExitCode      int       `json:"exit_code"`
	Output        string    `json:"output,omitempty"`
	Executor      string    `json:"executor,omitempty"` // "launchd" or "in-process"
	Requester     Requester `json:"requester"`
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
	cmd := exec.CommandContext(ctx, gp, append([]string{"-C", dir}, args...)...)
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
// form that could run code or leave the git protocols. Hosts that contain
// (owner request) (the owner's deploy-key aliases such as github-<name>-deploy)
// normalize to github.com so an alias and the real host name one repository.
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
	if strings.Contains(host, "github") {
		host = "github.com"
	}
	return host + "/" + path, nil
}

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
	return &Plan{
		Dir: dir, Remote: remote, Branch: branch, SHA: sha, Identity: ident, Pin: pin, CommonDir: common,
		Argv: []string{gp, "-C", dir,
			"-c", "protocol.ext.allow=never", "-c", "protocol.fd.allow=never",
			"push", "--porcelain", "--no-follow-tags", "--no-recurse-submodules",
			remote, "refs/heads/" + branch + ":refs/heads/" + branch},
	}, nil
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

// Execute validates req from scratch against dir and runs the push. It always
// writes a receipt and returns it. executor names the launcher for the row.
func Execute(ctx context.Context, home, dir string, req Request, executor string) Receipt {
	rc := Receipt{ID: req.ID, Project: req.Project, Remote: req.Remote, Branch: req.Branch, Executor: executor, Requester: req.Requester, ExitCode: 1}
	finish := func() Receipt {
		if err := WriteReceipt(rc); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: push: cannot write the receipt: %v\n", err)
		}
		return rc
	}
	if pol, err := LoadPolicy(); err != nil || pol.Disabled {
		rc.Outcome, rc.Reason = OutcomeRefused, "policy_disabled: pushing through commandem is disabled"
		return finish()
	}
	plan, rf := Validate(ctx, home, dir, req.Remote, req.Branch)
	if rf != nil {
		rc.Outcome, rc.Reason = OutcomeRefused, rf.Rule+": "+rf.Detail
		return finish()
	}
	rc.Branch, rc.SHA, rc.Identity, rc.Pin, rc.Argv = plan.Branch, plan.SHA, plan.Identity, plan.Pin, plan.Argv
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

// Enqueue writes an inert request file.
func Enqueue(req Request) error {
	if !ValidID(req.ID) {
		return errors.New("bad request id")
	}
	if err := os.MkdirAll(QueueDir(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(queued{SchemaVersion: SchemaVersion, ID: req.ID, Project: req.Project, Remote: req.Remote, Branch: req.Branch,
		Requester: req.Requester, Created: time.Now().UTC().Format(time.RFC3339)})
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

// Drain claims and executes every queued request for project, in order.
// resolve maps a registered project name to its working directory. A request
// is claimed by removing its file first, so two drainers never run it twice.
func Drain(ctx context.Context, home, project string, resolve func(name string) (string, bool), executor string) []Receipt {
	entries, err := os.ReadDir(QueueDir())
	if err != nil {
		return nil
	}
	var out []Receipt
	for _, e := range entries {
		name := e.Name()
		id := strings.TrimSuffix(name, ".json")
		if !strings.HasSuffix(name, ".json") || !ValidID(id) {
			continue
		}
		path := filepath.Join(QueueDir(), name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxReqBytes {
			continue
		}
		b, err := os.ReadFile(path)
		var q queued
		if err != nil || json.Unmarshal(b, &q) != nil || q.ID != id || q.Project != project {
			continue
		}
		if os.Remove(path) != nil {
			continue // another drainer claimed it
		}
		req := Request{ID: id, Project: q.Project, Remote: q.Remote, Branch: q.Branch, Requester: q.Requester}
		if t, err := time.Parse(time.RFC3339, q.Created); err != nil || time.Since(t) > RequestTTL {
			rc := Receipt{ID: id, Project: q.Project, Outcome: OutcomeRefused, Reason: "expired: the request was older than " + RequestTTL.String(), Executor: executor, Requester: q.Requester, ExitCode: 1}
			_ = WriteReceipt(rc)
			out = append(out, rc)
			continue
		}
		dir, ok := resolve(q.Project)
		if !ok {
			rc := Receipt{ID: id, Project: q.Project, Outcome: OutcomeRefused, Reason: "unknown_project: not a registered project", Executor: executor, Requester: q.Requester, ExitCode: 1}
			_ = WriteReceipt(rc)
			out = append(out, rc)
			continue
		}
		out = append(out, Execute(ctx, home, dir, req, executor))
	}
	return out
}
