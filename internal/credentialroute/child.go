package credentialroute

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ChildEnvSpec names one credential and the environment variable the child sees
// it under. An empty Env derives one from the credential name (upper case,
// every other character becomes an underscore).
type ChildEnvSpec struct{ Name, Env string }

// ChildRequest asks for credentials to place in ONE child process.
type ChildRequest struct {
	Project, Root, Agent, RunID string
	Specs                       []ChildEnvSpec
	// Unattended is true for autopilot, schedule and other runs no human is
	// watching. The environment rule also applies.
	Unattended bool
}

var envNamePattern = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

// reservedEnv names a credential may never be injected under: they steer how
// the child (or the loader) runs rather than carry a secret.
func reservedEnv(n string) bool {
	for _, p := range []string{"DYLD_", "LD_", "COMMANDEM_", "BASH_FUNC_"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	switch n {
	case "PATH", "HOME", "SHELL", "USER", "TMPDIR", "IFS", "ENV", "BASH_ENV", "NODE_OPTIONS", "PYTHONPATH", "PYTHONSTARTUP", "PERL5OPT", "RUBYOPT", "GOFLAGS":
		return true
	}
	return false
}

// EnvName derives the default environment variable for a credential name.
func EnvName(name string) string {
	b := []byte(strings.ToUpper(name))
	for i, c := range b {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			b[i] = '_'
		}
	}
	out := string(b)
	if out != "" && out[0] >= '0' && out[0] <= '9' {
		out = "_" + out
	}
	return out
}

// ResolveForChild resolves each named credential through the same grant,
// agent, expiry and presence rules as any read and returns NAME=value pairs
// for one child's environment, plus one receipt per read (also persisted).
// It is all or nothing: if any read is refused, no pair is returned. The
// caller must put the pairs only in that child's cmd.Env, never in argv, a
// file, a log or a message. Receipts and errors never contain a value.
func (s Store) ResolveForChild(ctx context.Context, req ChildRequest) (env []string, receipts []Access, err error) {
	seen := map[string]bool{}
	type pair struct{ name, env string }
	var plan []pair
	for _, sp := range req.Specs {
		e := sp.Env
		if e == "" {
			e = EnvName(sp.Name)
		}
		if !envNamePattern.MatchString(e) || reservedEnv(e) {
			return nil, nil, errors.New("credential environment name is invalid or reserved")
		}
		if seen[e] {
			return nil, nil, errors.New("credential environment name used twice")
		}
		seen[e] = true
		plan = append(plan, pair{sp.Name, e})
	}
	var out []string
	for _, p := range plan {
		var value string
		a, e := s.WithCredentialFor(ctx, Request{Name: p.name, Project: req.Project, Root: req.Root, Agent: req.Agent, RunID: req.RunID, Unattended: req.Unattended},
			func(v string) error { value = v; return nil })
		receipts = append(receipts, a)
		if e != nil || a.Status != "resolved" {
			return nil, receipts, errors.New("credential " + p.name + " refused: " + a.Reason + "; nothing was injected")
		}
		out = append(out, p.env+"="+value)
	}
	return out, receipts, nil
}

// AuditEntry is one read from the receipts. It never carries a value or the
// reference.
type AuditEntry struct {
	At      time.Time `json:"at"`
	Name    string    `json:"name"`
	Project string    `json:"project"`
	Agent   string    `json:"agent"`
	RunID   string    `json:"run_id,omitempty"`
	Outcome string    `json:"outcome"`
	Reason  string    `json:"reason"`
}

// Audit lists receipts at or after since (zero means all), oldest first.
func (s Store) Audit(since time.Time) ([]AuditEntry, error) {
	dir := filepath.Join(s.Root, "access")
	files, e := os.ReadDir(dir)
	if errors.Is(e, os.ErrNotExist) {
		return []AuditEntry{}, nil
	}
	if e != nil || len(files) > 4096 {
		return nil, errors.New("credential access history unavailable")
	}
	out := []AuditEntry{}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		b, e := os.ReadFile(filepath.Join(dir, f.Name()))
		if e != nil || len(b) > 64<<10 {
			continue
		}
		var a Access
		if json.Unmarshal(b, &a) != nil {
			continue
		}
		if !since.IsZero() && a.At.Before(since) {
			continue
		}
		out = append(out, AuditEntry{At: a.At, Name: a.Name, Project: a.Project, Agent: a.Agent, RunID: a.RunID, Outcome: a.Status, Reason: a.Reason})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

// ParseEnvList validates a project's [credentials] env entries, each
// "ENV_NAME=route", and returns them as ChildEnvSpecs. It is also the
// manifest validator: an entry with a bad variable name, a reserved one, a
// bad route name or a duplicate variable is refused with a message that names
// the entry's position, never a value.
func ParseEnvList(entries []string) ([]ChildEnvSpec, error) {
	if len(entries) > 32 {
		return nil, errors.New("at most 32 credential entries")
	}
	seen := map[string]bool{}
	out := make([]ChildEnvSpec, 0, len(entries))
	for i, entry := range entries {
		env, route, ok := strings.Cut(entry, "=")
		pos := "entry " + strconv.Itoa(i+1)
		switch {
		case !ok:
			return nil, errors.New(pos + " must look like ENV_NAME=route")
		case !envNamePattern.MatchString(env):
			return nil, errors.New(pos + ": environment name must be upper case letters, digits and underscores")
		case reservedEnv(env):
			return nil, errors.New(pos + ": environment name is reserved")
		case !namePattern.MatchString(route):
			return nil, errors.New(pos + ": route must be a credential route name")
		case seen[env]:
			return nil, errors.New(pos + ": environment name used twice")
		}
		seen[env] = true
		out = append(out, ChildEnvSpec{Name: route, Env: env})
	}
	return out, nil
}
