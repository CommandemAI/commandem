// Package terminals owns explicit user-level terminal holder references. It
// never logs terminal text, runs providers or silently recreates a lost shell.
package terminals

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type Session struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	Root      string    `json:"working_directory"`
	Socket    string    `json:"socket"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

const startingGrace = 30 * time.Second

type Manager struct{ Root, Sockets, Screen string }

var idPattern = regexp.MustCompile(`^[a-f0-9]{24}$`)

func Default() Manager {
	root := support.Path("terminal-sessions")
	hash := sha256.Sum256([]byte(root))
	return Manager{Root: root, Sockets: fmt.Sprintf("/tmp/cmterm-%d-%x", os.Getuid(), hash[:6]), Screen: "/usr/bin/screen"}
}
func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm() != 0700 || !owned(st) {
		return errors.New("terminal namespace must be an owned real 0700 directory")
	}
	return nil
}
func canonical(path string) (string, error) {
	p, e := filepath.Abs(path)
	if e != nil {
		return "", e
	}
	return filepath.EvalSymlinks(p)
}
func (m Manager) env() []string {
	var env []string
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "SCREENDIR=") && !strings.HasPrefix(v, "STY=") && !strings.HasPrefix(v, "WINDOW=") {
			env = append(env, v)
		}
	}
	env = append(env, "SCREENDIR="+m.Sockets)
	return withUTF8Locale(env)
}

// withUTF8Locale adds LANG=en_US.UTF-8 when no locale variable is set. An app
// launched by launchd has none, and screen then runs its window and display in
// a single-byte charset: multibyte prompt glyphs print as mojibake.
func withUTF8Locale(env []string) []string {
	for _, v := range env {
		for _, k := range []string{"LC_ALL=", "LC_CTYPE=", "LANG="} {
			if strings.HasPrefix(v, k) && len(v) > len(k) {
				return env
			}
		}
	}
	return append(env, "LANG=en_US.UTF-8")
}
func (m Manager) record(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", errors.New("invalid terminal id")
	}
	return filepath.Join(m.Root, id+".json"), nil
}
func (m Manager) save(s Session) error {
	p, e := m.record(s.ID)
	if e != nil {
		return e
	}
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	return store.WriteAtomic(p, b, 0600)
}
func (m Manager) load(id string) (Session, error) {
	var s Session
	p, e := m.record(id)
	if e != nil {
		return s, e
	}
	st, e := os.Lstat(p)
	if e != nil {
		return s, e
	}
	if !st.Mode().IsRegular() || !owned(st) || st.Mode().Perm() != 0600 || st.Size() > 16384 {
		return s, errors.New("invalid terminal reference shape")
	}
	f, e := os.Open(p)
	if e != nil {
		return s, e
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(st, opened) {
		return s, errors.New("terminal reference changed")
	}
	if e = json.NewDecoder(f).Decode(&s); e != nil {
		return s, e
	}
	if s.ID != id || s.Project == "" || s.Root == "" {
		return s, errors.New("invalid terminal reference")
	}
	return s, nil
}
func (m Manager) discover(s Session) string {
	if s.Socket != "" {
		return s.Socket
	}
	entries, err := os.ReadDir(m.Sockets)
	if err != nil {
		return ""
	}
	pattern := regexp.MustCompile(`^[0-9]+\.cmterm-` + regexp.QuoteMeta(s.ID) + `$`)
	for _, entry := range entries {
		if pattern.MatchString(entry.Name()) {
			return entry.Name()
		}
	}
	return ""
}

// holderAlive reports whether the screen server named by the recorded socket
// ("<pid>.cmterm-<id>") is still running, matching the id in its command line
// so a reused pid is not mistaken for the holder.
func holderAlive(s Session) bool {
	pid, _, ok := strings.Cut(s.Socket, ".")
	if !ok || pid == "" || strings.Trim(pid, "0123456789") != "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/ps", "-p", pid, "-o", "command=").Output()
	return err == nil && strings.Contains(string(out), "cmterm-"+s.ID)
}
func (m Manager) probe(s Session) string {
	if s.State == "closed" {
		return "closed"
	}
	if s.Socket == "" && s.State == "starting" {
		// A holder that never reported a socket within the readiness window
		// is not coming; a fresh one may still be starting.
		if time.Since(s.CreatedAt) > startingGrace {
			return "gone"
		}
		return "unknown"
	}
	if s.Socket == "" || filepath.Base(s.Socket) != s.Socket || !strings.HasSuffix(s.Socket, ".cmterm-"+s.ID) {
		return "gone"
	}
	path := filepath.Join(m.Sockets, s.Socket)
	st, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		// macOS prunes idle files under /tmp, so a missing socket alone does
		// not prove the shell is gone: check the recorded holder process.
		if holderAlive(s) {
			return "unknown"
		}
		return "gone"
	}
	if e != nil || st.Mode()&(os.ModeSocket|os.ModeNamedPipe) == 0 || !owned(st) {
		return "unknown"
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.Screen, "-c", "/dev/null", "-ls")
	cmd.Env = m.env()
	cmd.WaitDelay = time.Second
	out, e := cmd.Output()
	if e != nil {
		var exit *exec.ExitError
		if !errors.As(e, &exit) || exit.ExitCode() < 1 || exit.ExitCode() > 128 {
			return "unknown"
		}
	}
	if len(out) > 65536 {
		return "unknown"
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == s.Socket && (strings.Contains(line, "(Detached)") || strings.Contains(line, "(Attached)")) {
			return "running"
		}
	}
	return "unknown"
}
func (m Manager) List(project, root string) ([]Session, error) {
	out := []Session{}
	if err := privateDir(m.Root); err != nil {
		return nil, err
	}
	if err := privateDir(m.Sockets); err != nil {
		return nil, err
	}
	root, err := canonical(root)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(m.Root)
	if err != nil {
		return nil, err
	}
	if len(entries) > 128 {
		return nil, errors.New("terminal reference limit reached; close archived references explicitly")
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		s, err := m.load(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			// One unreadable reference must not hide every other shell.
			_, _ = store.QuarantineCorrupt(filepath.Join(m.Root, entry.Name()))
			continue
		}
		if s.Project != project {
			continue
		}
		if s.Root != root {
			// The project directory moved: its prior shells are retained on
			// disk but not offered here, and must not block other work.
			continue
		}
		s.Socket = m.discover(s)
		s.State = m.probe(s)
		out = append(out, s)
	}
	return out, nil
}
func (m Manager) Create(ctx context.Context, project, root, shell string, args []string) (Session, error) {
	var s Session
	if project == "" {
		return s, errors.New("terminal needs an explicit scope")
	}
	list, err := m.List(project, root)
	if err != nil {
		return s, err
	}
	if len(list) >= 24 {
		return s, errors.New("scope terminal limit reached")
	}
	root, err = canonical(root)
	if err != nil {
		return s, err
	}
	if !filepath.IsAbs(shell) {
		return s, errors.New("terminal shell must be absolute")
	}
	bytes := make([]byte, 12)
	if _, err = rand.Read(bytes); err != nil {
		return s, err
	}
	s = Session{ID: hex.EncodeToString(bytes), Project: project, Root: root, State: "starting", CreatedAt: time.Now().UTC()}
	if err = m.save(s); err != nil {
		return s, err
	}
	created, err := m.start(ctx, s, root, shell, args)
	if err != nil {
		// A failed start must not leave a reference that reads unknown
		// forever and counts toward the scope limits.
		if p, perr := m.record(s.ID); perr == nil {
			_ = os.Remove(p)
		}
		m.quitByName(s.ID)
		return s, err
	}
	return created, nil
}
func (m Manager) quitByName(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.Screen, "-c", "/dev/null", "-S", "cmterm-"+id, "-X", "quit")
	cmd.Env = m.env()
	cmd.WaitDelay = time.Second
	_ = cmd.Run()
}
func (m Manager) start(ctx context.Context, s Session, root, shell string, args []string) (Session, error) {
	var err error
	argv := []string{"-c", "/dev/null", "-U", "-dmS", "cmterm-" + s.ID, "-h", "10000", shell}
	argv = append(argv, args...)
	cmd := exec.CommandContext(ctx, m.Screen, argv...)
	cmd.Dir = root
	cmd.Env = m.env()
	cmd.WaitDelay = time.Second
	// Screen's diagnostic output is not terminal content and is never forwarded.
	if err = cmd.Run(); err != nil {
		return s, errors.New("terminal holder start failed; no reference was kept")
	}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		entries, e := os.ReadDir(m.Sockets)
		if e != nil {
			return s, e
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".cmterm-"+s.ID) {
				s.Socket = entry.Name()
				if m.probe(s) == "running" {
					s.State = "running"
					return s, m.save(s)
				}
			}
		}
		select {
		case <-ctx.Done():
			return s, ctx.Err()
		case <-timer.C:
			return s, errors.New("holder did not become available; no reference was kept")
		case <-tick.C:
		}
	}
}
func (m Manager) bound(project, root, id string) (Session, error) {
	if err := privateDir(m.Root); err != nil {
		return Session{}, err
	}
	if err := privateDir(m.Sockets); err != nil {
		return Session{}, err
	}
	s, e := m.load(id)
	if e != nil {
		return s, e
	}
	root, e = canonical(root)
	if e != nil {
		return s, e
	}
	if s.Project != project || s.Root != root {
		return s, errors.New("terminal scope does not match current project")
	}
	return s, nil
}
func (m Manager) Attach(project, root, id string) ([]string, []string, error) {
	s, e := m.bound(project, root, id)
	if e != nil {
		return nil, nil, e
	}
	s.Socket = m.discover(s)
	if m.probe(s) != "running" {
		return nil, nil, errors.New("terminal holder is gone or closed; create a new session explicitly")
	}
	return []string{m.Screen, "-U", "-c", "/dev/null", "-x", s.Socket}, m.env(), nil
}
func (m Manager) Close(ctx context.Context, project, root, id string) error {
	s, e := m.bound(project, root, id)
	if e != nil {
		return e
	}
	s.Socket = m.discover(s)
	state := m.probe(s)
	if state == "unknown" {
		return errors.New("terminal liveness is unknown; holder and reference retained")
	}
	if state == "running" {
		cmd := exec.CommandContext(ctx, m.Screen, "-c", "/dev/null", "-S", s.Socket, "-X", "quit")
		cmd.Env = m.env()
		cmd.WaitDelay = time.Second
		if cmd.Run() != nil {
			return errors.New("terminal holder did not acknowledge close; reference retained")
		}
	}
	s.State = "closed"
	if err := m.save(s); err != nil {
		return err
	}
	p, _ := m.record(s.ID)
	return os.Remove(p)
}

// CloseAll closes every holder this namespace's own references name, through
// the same quit path as Close. It matches only Commandem's references
// ("cmterm-<id>" sockets under the private namespace), so a screen session
// Commandem did not create is never addressed. Holders whose liveness is
// unknown are retained, as with Close. It reports how many were closed and how
// many were retained.
func (m Manager) CloseAll(ctx context.Context) (closed, retained int, err error) {
	if err = privateDir(m.Root); err != nil {
		return 0, 0, err
	}
	if err = privateDir(m.Sockets); err != nil {
		return 0, 0, err
	}
	entries, err := os.ReadDir(m.Root)
	if err != nil {
		return 0, 0, err
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		s, e := m.load(strings.TrimSuffix(entry.Name(), ".json"))
		if e != nil {
			continue
		}
		s.Socket = m.discover(s)
		state := m.probe(s)
		if state == "unknown" {
			retained++
			continue
		}
		if state == "running" {
			cmd := exec.CommandContext(ctx, m.Screen, "-c", "/dev/null", "-S", s.Socket, "-X", "quit")
			cmd.Env = m.env()
			cmd.WaitDelay = time.Second
			if cmd.Run() != nil {
				retained++
				continue
			}
		}
		if p, perr := m.record(s.ID); perr == nil && os.Remove(p) == nil {
			closed++
		}
	}
	return closed, retained, nil
}
