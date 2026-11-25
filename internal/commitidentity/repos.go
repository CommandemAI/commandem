package commitidentity

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/managedhook"
	"github.com/CommandemAI/commandem/internal/safegit"
)

// HookScript is the managed pre-commit hook. It is static: the expected
// address is read from the repository's own git config (ConfigKey), so the
// same bytes ship to every repository and the managed-hook content compare
// stays the version check. A repository without the key passes silently.
//
//go:embed precommit_hook.sh
var HookScript string

const (
	// HookFile is the git hook the identity check owns.
	HookFile = "pre-commit"
	// HookMarker identifies OUR copy; a pre-commit without it is foreign.
	HookMarker = "commandem commit-identity pre-commit"
	// ConfigKey is the repo-local git config key holding the expected
	// author email. The hook reads it; `identity --apply` writes it.
	ConfigKey = "commandem.commitidentity"
)

// Target is one registered project (a workbench is its own project).
type Target struct {
	Project string
	Dir     string
}

// Row is the plan, and after Apply the outcome, for one target.
type Row struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	// Kind is "project", or "workbench" for a linked git worktree.
	Kind   string `json:"kind"`
	Mode   string `json:"mode"`
	Source string `json:"source"`
	// WantName and WantEmail are the values the identity calls for.
	WantName  string `json:"want_name,omitempty"`
	WantEmail string `json:"want_email,omitempty"`
	// NameAction and EmailAction are "set", "ok" or "none".
	NameAction  string `json:"name_action"`
	EmailAction string `json:"email_action"`
	// CurrentName and CurrentEmail are the repo-local values today. They
	// are filled only when the caller asks to show emails.
	CurrentName  string `json:"current_name,omitempty"`
	CurrentEmail string `json:"current_email,omitempty"`
	Enforce      bool   `json:"enforce"`
	// Hook is "install", "update", "current", "remove", "foreign",
	// "unsupported" or "none".
	Hook     string `json:"hook"`
	HookNote string `json:"hook_note,omitempty"`
	// SharedWith names the project whose row owns this repository's git
	// config and hooks (a workbench shares both with its base checkout).
	SharedWith string `json:"shared_with,omitempty"`
	// Skipped is why nothing is planned for this target.
	Skipped string `json:"skipped,omitempty"`
	// Changes is true when --apply would write something here.
	Changes bool   `json:"changes"`
	Applied bool   `json:"applied"`
	Error   string `json:"error,omitempty"`

	hooksDir  string
	commonDir string
	keySet    bool // ConfigKey needs writing
	keyUnset  bool // ConfigKey needs removing
}

func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = safegit.CleanEnv()
	out, err := cmd.Output()
	return strings.TrimRight(string(out), "\r\n"), err
}

// localConfig reads one repo-local config value ("" when unset).
func localConfig(dir, key string) string {
	out, err := git(dir, "config", "--local", "--get", key)
	if err != nil {
		return ""
	}
	return out
}

func sameEmail(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func resolvePath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// inspect builds the plan row for one target without writing anything.
func inspect(c Config, t Target, showEmails bool) Row {
	eff := c.Resolve(t.Project)
	r := Row{Project: t.Project, Path: t.Dir, Kind: "project", Mode: eff.Mode, Source: eff.Source,
		NameAction: "none", EmailAction: "none", Hook: "none", Enforce: eff.Enforce}
	if fi, err := os.Stat(t.Dir); err != nil || !fi.IsDir() {
		r.Skipped = "folder not found"
		return r
	}
	top, err := git(t.Dir, "rev-parse", "--show-toplevel")
	if err != nil {
		r.Skipped = "not a git repository"
		return r
	}
	if resolvePath(top) != resolvePath(t.Dir) {
		// A project registered inside a larger repository: its config
		// and hooks belong to that repository, not to this project.
		r.Skipped = "not the root of its git repository"
		return r
	}
	dirs, err := git(t.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--git-dir")
	parts := strings.Split(dirs, "\n")
	if err != nil || len(parts) != 2 {
		r.Skipped = "could not read the git directory"
		return r
	}
	r.commonDir = resolvePath(parts[0])
	if resolvePath(parts[1]) != r.commonDir {
		r.Kind = "workbench"
	}
	r.hooksDir = filepath.Join(r.commonDir, "hooks")

	curName, curEmail := localConfig(t.Dir, "user.name"), localConfig(t.Dir, "user.email")
	curKey := localConfig(t.Dir, ConfigKey)
	if showEmails {
		r.CurrentName, r.CurrentEmail = curName, curEmail
	}
	if eff.Mode != ModeLeave && eff.Email != "" {
		r.WantName, r.WantEmail = eff.Name, eff.Email
		r.EmailAction = "ok"
		if !sameEmail(curEmail, eff.Email) {
			r.EmailAction = "set"
		}
		if eff.Name != "" {
			r.NameAction = "ok"
			if curName != eff.Name {
				r.NameAction = "set"
			}
		}
	}

	wantHook := eff.Mode != ModeLeave && eff.Email != "" && eff.Enforce
	state := managedhook.Inspect(r.hooksDir, HookFile, HookMarker, HookScript)
	custom, _ := git(t.Dir, "config", "--get", "core.hooksPath")
	switch {
	case wantHook && custom != "":
		// The expected address is still recorded, so the owner's own
		// hooks can chain `commandem identity --check`.
		r.keySet = curKey != eff.Email
		r.Hook = "unsupported"
		r.HookNote = "core.hooksPath is set, so git ignores .git/hooks; add `commandem identity --check` to your own pre-commit hook"
	case wantHook && state == managedhook.Foreign:
		r.keySet = curKey != eff.Email
		r.Hook = "foreign"
		r.HookNote = "a pre-commit hook that is not Commandem's is present and is never overwritten; add `commandem identity --check` to it"
	case wantHook:
		r.keySet = curKey != eff.Email
		switch {
		case state == managedhook.Missing:
			r.Hook = "install"
		case state == managedhook.Outdated || r.keySet:
			r.Hook = "update"
		default:
			r.Hook = "current"
		}
	default:
		r.keyUnset = curKey != ""
		if state == managedhook.Current || state == managedhook.Outdated {
			r.Hook = "remove"
		}
	}
	r.Changes = r.rowChanges()
	return r
}

func (r Row) rowChanges() bool {
	return r.EmailAction == "set" || r.NameAction == "set" || r.keySet || r.keyUnset ||
		r.Hook == "install" || r.Hook == "update" || r.Hook == "remove"
}

// Plan reports, per target, what Apply would write. It writes nothing.
// A workbench shares git config and hooks with its base checkout, so only
// one row per repository owns the writes; the others say SharedWith.
func Plan(c Config, targets []Target, showEmails bool) []Row {
	rows := make([]Row, len(targets))
	for i, t := range targets {
		rows[i] = inspect(c, t, showEmails)
	}
	owner := map[string]int{}
	for i, r := range rows {
		if r.commonDir == "" {
			continue
		}
		if j, ok := owner[r.commonDir]; !ok || (rows[j].Kind == "workbench" && r.Kind == "project") {
			owner[r.commonDir] = i
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.commonDir == "" {
			continue
		}
		if j := owner[r.commonDir]; j != i {
			r.SharedWith = rows[j].Project
			r.NameAction, r.EmailAction, r.Hook, r.HookNote = "none", "none", "none", ""
			r.WantName, r.WantEmail = rows[j].WantName, rows[j].WantEmail
			r.Mode, r.Source, r.Enforce = rows[j].Mode, rows[j].Source, rows[j].Enforce
			r.keySet, r.keyUnset, r.Changes = false, false, false
		}
	}
	return rows
}

// Apply plans and then writes: repo-local user.name and user.email, the
// expected-address key, and the managed hook. It never touches global git
// config (see ApplyGlobal) and never overwrites a foreign hook.
func Apply(c Config, targets []Target, showEmails bool) []Row {
	rows := Plan(c, targets, showEmails)
	for i := range rows {
		r := &rows[i]
		if r.Skipped != "" || r.SharedWith != "" || !r.Changes {
			continue
		}
		if err := applyRow(r); err != nil {
			r.Error = err.Error()
			continue
		}
		r.Applied = true
	}
	return rows
}

func applyRow(r *Row) error {
	if r.EmailAction == "set" {
		if _, err := git(r.Path, "config", "--local", "user.email", r.WantEmail); err != nil {
			return fmt.Errorf("set user.email: %w", err)
		}
	}
	if r.NameAction == "set" {
		if _, err := git(r.Path, "config", "--local", "user.name", r.WantName); err != nil {
			return fmt.Errorf("set user.name: %w", err)
		}
	}
	if r.keySet {
		if _, err := git(r.Path, "config", "--local", ConfigKey, r.WantEmail); err != nil {
			return fmt.Errorf("set %s: %w", ConfigKey, err)
		}
	}
	if r.keyUnset {
		if _, err := git(r.Path, "config", "--local", "--unset-all", ConfigKey); err != nil {
			return fmt.Errorf("unset %s: %w", ConfigKey, err)
		}
	}
	switch r.Hook {
	case "install", "update":
		if err := managedhook.Install(r.hooksDir, HookFile, HookMarker, HookScript); err != nil {
			if errors.Is(err, managedhook.ErrForeign) {
				return fmt.Errorf("foreign %s hook present; not overwriting", HookFile)
			}
			return fmt.Errorf("install %s hook: %w", HookFile, err)
		}
	case "remove":
		if _, err := managedhook.Remove(r.hooksDir, HookFile, HookMarker); err != nil {
			if errors.Is(err, managedhook.ErrForeign) {
				return fmt.Errorf("foreign %s hook present; not removing", HookFile)
			}
			return fmt.Errorf("remove %s hook: %w", HookFile, err)
		}
	}
	return nil
}

// CheckCommit is the managed hook's test as a function, for a repository
// whose own pre-commit hook chains `commandem identity --check`. It runs in
// the caller's environment on purpose (git exports the commit's author there)
// and reads the expected address from the same repo-local key the hook reads.
// want is "" when the repository is not held to an identity.
func CheckCommit(dir string) (ok bool, want, have string) {
	out := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		b, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	want = out("config", "--get", ConfigKey)
	if want == "" {
		return true, "", ""
	}
	ident := out("var", "GIT_AUTHOR_IDENT")
	if i, j := strings.LastIndexByte(ident, '<'), strings.LastIndexByte(ident, '>'); i >= 0 && j > i {
		have = ident[i+1 : j]
	}
	return sameEmail(have, want), want, have
}

// GlobalRow is the plan or outcome for the owner's global git config.
type GlobalRow struct {
	WantName    string `json:"want_name,omitempty"`
	WantEmail   string `json:"want_email,omitempty"`
	NameAction  string `json:"name_action"`
	EmailAction string `json:"email_action"`
	Applied     bool   `json:"applied"`
	Error       string `json:"error,omitempty"`
}

// ApplyGlobal plans (write=false) or writes the FLEET default identity to
// global git config. Only an explicit flag reaches this.
func ApplyGlobal(c Config, write bool) GlobalRow {
	g := GlobalRow{NameAction: "none", EmailAction: "none"}
	email := c.FleetEmail()
	if c.Mode == ModeLeave || email == "" {
		return g
	}
	home, _ := os.UserHomeDir()
	read := func(key string) string {
		out, err := git(home, "config", "--global", "--get", key)
		if err != nil {
			return ""
		}
		return out
	}
	g.WantEmail, g.EmailAction = email, "ok"
	if !sameEmail(read("user.email"), email) {
		g.EmailAction = "set"
	}
	if c.Name != "" {
		g.WantName, g.NameAction = c.Name, "ok"
		if read("user.name") != c.Name {
			g.NameAction = "set"
		}
	}
	if !write {
		return g
	}
	if g.EmailAction == "set" {
		if _, err := git(home, "config", "--global", "user.email", email); err != nil {
			g.Error = "set global user.email: " + err.Error()
			return g
		}
	}
	if g.NameAction == "set" {
		if _, err := git(home, "config", "--global", "user.name", c.Name); err != nil {
			g.Error = "set global user.name: " + err.Error()
			return g
		}
	}
	g.Applied = g.EmailAction == "set" || g.NameAction == "set"
	return g
}

// ScanRow is the history check for one target: counts only. Emails is
// filled only when the caller asked to show them.
type ScanRow struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Branch  string `json:"branch,omitempty"`
	// Commits is how many commits the current branch reaches.
	Commits int `json:"commits"`
	// Authors is how many distinct author emails those commits carry.
	Authors int `json:"authors"`
	// OtherCommits and OtherAuthors count commits (and distinct emails)
	// that differ from the chosen identity. Nil when no identity is
	// chosen for the project, so there is nothing to compare with.
	OtherCommits *int           `json:"other_commits,omitempty"`
	OtherAuthors *int           `json:"other_authors,omitempty"`
	Emails       map[string]int `json:"emails,omitempty"`
	Skipped      string         `json:"skipped,omitempty"`
}

// Scan counts, per target, the commits on the current branch whose author
// email differs from the chosen identity. It reads history and rewrites
// nothing.
func Scan(c Config, targets []Target, showEmails bool) []ScanRow {
	out := make([]ScanRow, 0, len(targets))
	for _, t := range targets {
		base := inspect(c, t, false)
		s := ScanRow{Project: t.Project, Path: t.Dir, Kind: base.Kind, Skipped: base.Skipped}
		if s.Skipped != "" {
			out = append(out, s)
			continue
		}
		s.Branch, _ = git(t.Dir, "symbolic-ref", "--quiet", "--short", "HEAD")
		counts := map[string]int{}
		if log, err := git(t.Dir, "log", "--format=%ae", "HEAD"); err == nil && log != "" {
			for _, line := range strings.Split(log, "\n") {
				counts[strings.ToLower(strings.TrimSpace(line))]++
				s.Commits++
			}
		}
		s.Authors = len(counts)
		if want := strings.ToLower(c.Resolve(t.Project).Email); want != "" {
			oc, oa := 0, 0
			for email, n := range counts {
				if email != want {
					oc += n
					oa++
				}
			}
			s.OtherCommits, s.OtherAuthors = &oc, &oa
		}
		if showEmails {
			s.Emails = counts
		}
		out = append(out, s)
	}
	return out
}

// SortedEmails lists a scan row's emails, most commits first.
func (s ScanRow) SortedEmails() []string {
	keys := make([]string, 0, len(s.Emails))
	for k := range s.Emails {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if s.Emails[keys[i]] != s.Emails[keys[j]] {
			return s.Emails[keys[i]] > s.Emails[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}

// DetectGitHub asks the GitHub CLI for the signed-in account's login and
// numeric id. COMMANDEM_GH_BIN pins the binary (tests use a fake).
func DetectGitHub(ctx context.Context) (login string, id int64, err error) {
	bin := os.Getenv("COMMANDEM_GH_BIN")
	if bin == "" {
		bin = "gh"
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "api", "user", "--jq", `"\(.id) \(.login)"`).Output()
	if err != nil {
		return "", 0, fmt.Errorf("could not read your GitHub account from gh (is it installed and signed in?): %w", err)
	}
	f := strings.Fields(string(out))
	if len(f) != 2 {
		return "", 0, fmt.Errorf("unexpected answer from gh api user")
	}
	id, perr := strconv.ParseInt(f[0], 10, 64)
	if perr != nil || id <= 0 || !ValidLogin(f[1]) {
		return "", 0, fmt.Errorf("unexpected answer from gh api user")
	}
	return f[1], id, nil
}
