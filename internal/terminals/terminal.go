// Package terminals owns explicit user-level terminal holder references. It
// never logs terminal text, runs providers or silently recreates a lost shell.
package terminals

import (
	"bytes"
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
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/shellinteg"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// schemaVersion is what this binary writes (absent on disk means 1). A writer
// refuses to rewrite a record stamped with a newer version than it knows.
const schemaVersion = 2

// Session is the on-disk terminal reference. Fields after CreatedAt are
// additive (schema 2); none of them holds terminal text or the mark nonce.
type Session struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	Root      string    `json:"working_directory"`
	Socket    string    `json:"socket"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`

	SchemaVersion  int    `json:"schema_version,omitempty"`
	Label          string `json:"label,omitempty"`
	Origin         string `json:"origin,omitempty"` // owner | agent
	Agent          string `json:"agent,omitempty"`
	Lane           string `json:"lane,omitempty"`
	RequestID      string `json:"request_id,omitempty"`
	Integration    string `json:"integration,omitempty"` // zsh | bash | fish | none | disabled
	BracketedPaste bool   `json:"bracketed_paste,omitempty"`
}

// StartOptions are the explicit, owner-facing choices for a new tab.
type StartOptions struct {
	Label         string
	Origin        string // "", owner or agent
	Agent, Lane   string
	RequestID     string
	NoIntegration bool
	// ArgvPrefix runs the shell under a prefix command, e.g.
	// {"/usr/bin/arch", "-x86_64"}. It is the seam for an Intel (Rosetta)
	// tab; nothing sets it yet. The first element must be absolute.
	ArgvPrefix []string
	// RestorePrefix prepares scrollback for this exact holder after the
	// launcher has been installed. A failed start calls its cleanup.
	RestorePrefix     func(Session) ([]string, func())
	ExcludeScrollback bool
}

const startingGrace = 30 * time.Second

// deadListingSamples bounds how often probe reads `screen -ls` when a live
// holder is listed "(Dead ???)". macOS screen serves its session on a named
// pipe, and a client that opens it while the server has no reader on it lists
// the holder as dead (the server evidently closes and reopens the pipe around
// each client). Two -ls pollers against one idle live holder saw that 1 time
// in 300, and the shell launcher polls -ls while it waits for the first
// attach, so one reading could call a just-started holder not running
// (Mission m-df0336ef). Client commands meet the same moment: with one -ls
// poller beside it, `screen -S <holder> -X` failed 30 times in 300 with
// "No screen session found" against a live holder (0 in 300 without the
// poller), and a close then read as unacknowledged (push 32). Every reading
// and client command here goes through listing or command, which reread
// within this bound while the holder process is alive.
const deadListingSamples = 5

const deadListingPause = 50 * time.Millisecond

type Manager struct {
	Root, Sockets, Screen string
	AfterClose            func(Session)
	// noLauncher starts the shell at once instead of at the first attach. It
	// exists so a test can show the blank-gap mechanism the launcher removes.
	noLauncher bool
}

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
	if b, err := os.ReadFile(p); err == nil {
		var have struct {
			SchemaVersion int `json:"schema_version"`
		}
		if json.Unmarshal(b, &have) == nil && have.SchemaVersion > schemaVersion {
			return errors.New("terminal record is stamped with a newer schema; refusing to rewrite it")
		}
	}
	s.SchemaVersion = schemaVersion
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
	if listed := m.listing(s); listed == "attached" || listed == "detached" {
		return "running"
	}
	return "unknown"
}

// listing reads how `screen -ls` lists s's holder. A dead reading of a holder
// whose process is alive is read again, within deadListingSamples; any other
// answer, or a gone process, is final.
func (m Manager) listing(s Session) string {
	for sample := 1; ; sample++ {
		listed := m.listed(s.Socket)
		if listed != "dead" || sample >= deadListingSamples || !holderAlive(s) {
			return listed
		}
		time.Sleep(deadListingPause)
	}
}

// command runs one screen client command (-S <socket> args...) at s's holder.
// A failure that says screen found no session, from a holder whose process is
// alive, means the command never reached the holder, so it is safe to send
// again: it is, within deadListingSamples. Any other failure is final.
func (m Manager) command(ctx context.Context, s Session, args ...string) error {
	argv := append([]string{"-c", "/dev/null", "-S", s.Socket}, args...)
	for sample := 1; ; sample++ {
		cmd := exec.CommandContext(ctx, m.Screen, argv...)
		cmd.Env = m.env()
		cmd.WaitDelay = time.Second
		out, err := cmd.CombinedOutput()
		if err == nil {
			return nil
		}
		missed := bytes.Contains(out, []byte("No screen session found")) || bytes.Contains(out, []byte("(Dead ???)"))
		if !missed || ctx.Err() != nil || sample >= deadListingSamples || !holderAlive(s) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(deadListingPause):
		}
	}
}

// listed runs `screen -ls` once and reports how it lists socket: "attached",
// "detached", "dead" (Dead ???), or "unknown".
func (m Manager) listed(socket string) string {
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
		if len(fields) > 1 && fields[0] == socket {
			switch {
			case strings.Contains(line, "(Attached)"):
				return "attached"
			case strings.Contains(line, "(Detached)"):
				return "detached"
			case strings.Contains(line, "(Dead ???)"):
				return "dead"
			}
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
	records := 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".json") {
			records++
		}
	}
	if records > 128 {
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
	return m.CreateWith(ctx, project, root, shell, args, StartOptions{})
}

// shimDir is where the shell integration scripts live: next to the terminal
// namespace, inside the support directory.
func (m Manager) shimDir() string {
	return filepath.Join(filepath.Dir(m.Root), "shell-integration", "v1")
}

func validOptions(o StartOptions) error {
	if len(o.Label) > 64 || len(o.Agent) > 64 || len(o.Lane) > 64 || len(o.RequestID) > 64 {
		return errors.New("terminal label, agent, lane and request must be at most 64 characters")
	}
	for _, v := range []string{o.Label, o.Agent, o.Lane, o.RequestID} {
		for _, r := range v {
			if r < 0x20 || r == 0x7f {
				return errors.New("terminal metadata cannot contain control characters")
			}
		}
	}
	if o.Origin != "" && o.Origin != "owner" && o.Origin != "agent" {
		return errors.New("terminal origin must be owner or agent")
	}
	if len(o.ArgvPrefix) > 0 && !filepath.IsAbs(o.ArgvPrefix[0]) {
		return errors.New("terminal argv prefix must start with an absolute path")
	}
	return nil
}

// CreateWith starts a holder with shell integration (unless disabled) and the
// metadata in o. The shell does not start until the first display attaches,
// so it starts at the attached size.
func (m Manager) CreateWith(ctx context.Context, project, root, shell string, args []string, o StartOptions) (Session, error) {
	var s Session
	if err := validOptions(o); err != nil {
		return s, err
	}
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
	s = Session{ID: hex.EncodeToString(bytes), Project: project, Root: root, State: "starting", CreatedAt: time.Now().UTC(), SchemaVersion: schemaVersion,
		Label: o.Label, Origin: o.Origin, Agent: o.Agent, Lane: o.Lane, RequestID: o.RequestID}
	paths := shellinteg.Paths{Dir: m.shimDir(), Marks: m.marksPath(s.ID)}
	if err = createMarks(paths.Marks); err != nil {
		return s, err
	}
	// A script set that cannot be written degrades to a plain shell: a tab
	// without marks beats no tab.
	launcher := paths.LauncherPath()
	if m.noLauncher || shellinteg.Materialize(paths) != nil {
		launcher = ""
		o.NoIntegration = true
	}
	nonce := make([]byte, 8)
	if _, err = rand.Read(nonce); err != nil {
		return s, err
	}
	launch := shellinteg.Build(shell, args, s.ID, hex.EncodeToString(nonce), paths, m.env(), o.NoIntegration)
	s.Integration = launch.Kind
	s.BracketedPaste = launch.Kind == shellinteg.KindZsh || launch.Kind == shellinteg.KindFish
	if launch.Kind == shellinteg.KindBash {
		s.BracketedPaste = bashSupportsBracketedPaste(shell)
	}
	if launch.Kind == shellinteg.KindZsh || launch.Kind == shellinteg.KindBash || launch.Kind == shellinteg.KindFish {
		if err = writePrivate(m.noncePath(s.ID), []byte(hex.EncodeToString(nonce))); err != nil {
			m.removeSidecars(s.ID)
			return s, err
		}
	} else {
		_ = os.Remove(paths.Marks) // nothing will write marks
	}
	if err = m.save(s); err != nil {
		m.removeSidecars(s.ID)
		return s, err
	}
	if o.ExcludeScrollback {
		if err = m.markScrollbackExcluded(s.ID); err != nil {
			p, _ := m.record(s.ID)
			_ = os.Remove(p)
			m.removeSidecars(s.ID)
			return s, err
		}
	}
	prefix := o.ArgvPrefix
	cleanup := func() {}
	if launcher != "" && o.RestorePrefix != nil {
		prefix, cleanup = o.RestorePrefix(s)
	}
	created, err := m.start(ctx, s, root, launch, launcher, prefix)
	if err != nil {
		// A failed start must not leave a reference that reads unknown
		// forever and counts toward the scope limits.
		if p, perr := m.record(s.ID); perr == nil {
			_ = os.Remove(p)
		}
		m.removeSidecars(s.ID)
		m.quitByName(s.ID)
		cleanup()
		return s, err
	}
	return created, nil
}

// attachMarkerPath is the file Attach creates to tell the launcher a display
// is coming. It lives beside the session record, not as a ".json" entry.
func (m Manager) attachMarkerPath(id string) string { return filepath.Join(m.Root, id+".attach") }

func (m Manager) noncePath(id string) string { return filepath.Join(m.Root, id+".nonce") }

// removeSidecars deletes a terminal's marks and nonce files.
func (m Manager) removeSidecars(id string) {
	_ = os.Remove(m.attachMarkerPath(id))
	_ = os.Remove(m.marksPath(id))
	_ = os.Remove(m.noncePath(id))
	_ = os.Remove(m.scrollbackExclusionPath(id))
}

func writePrivate(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// bashSupportsBracketedPaste reports whether the shell is bash 5.1 or newer
// (macOS /bin/bash is 3.2 and has none).
func bashSupportsBracketedPaste(shell string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, shell, "-c", `echo "${BASH_VERSINFO[0]}.${BASH_VERSINFO[1]}"`).Output()
	if err != nil {
		return false
	}
	var maj, min int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%d.%d", &maj, &min); err != nil {
		return false
	}
	return maj > 5 || (maj == 5 && min >= 1)
}

func (m Manager) quitByName(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.Screen, "-c", "/dev/null", "-S", "cmterm-"+id, "-X", "quit")
	cmd.Env = m.env()
	cmd.WaitDelay = time.Second
	_ = cmd.Run()
}
func (m Manager) start(ctx context.Context, s Session, root string, launch shellinteg.Launch, launcher string, prefix []string) (Session, error) {
	var err error
	argv := []string{"-c", "/dev/null", "-U", "-dmS", "cmterm-" + s.ID, "-h", "10000"}
	prog := append(append([]string{}, prefix...), launch.Argv...)
	env := append(m.env(), launch.Env...)
	if launcher != "" {
		// The launcher holds the shell until the first attach, then execs it.
		argv = append(argv, "/bin/sh", launcher)
		env = append(env, "COMMANDEM_TERM_SCREEN="+m.Screen, "COMMANDEM_TERM_ATTACH="+m.attachMarkerPath(s.ID))
	}
	argv = append(argv, prog...)
	cmd := exec.CommandContext(ctx, m.Screen, argv...)
	cmd.Dir = root
	cmd.Env = env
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
	// Tell the launcher a display is coming. This is an explicit signal that
	// persists, so a launcher that was slow or descheduled still sees it.
	_ = os.WriteFile(m.attachMarkerPath(s.ID), nil, 0600)
	argv := []string{m.Screen, "-U", "-c", "/dev/null", "-x", s.Socket}
	return append([]string{"/bin/sh", "-c", attachScript, "cmterm-attach", strconv.Itoa(deadListingSamples),
		strconv.FormatFloat(deadListingPause.Seconds(), 'f', -1, 64), s.ID}, argv...), m.env(), nil
}

// attachScript is what Attach's argv runs. screen -x meets the same
// missing-reader moment as -ls and -X (a live holder answered "(Dead ???) ...
// There is no screen to be attached", push 47), and only the caller runs the
// attach, so the reread lives in the argv itself: the app, the attach verb
// and the tests all get it. $1 tries, $2 pause in seconds, $3 session id, then the
// screen argv, whose last word is the holder's socket ("<pid>.cmterm-<id>").
// An attach that fails within 3 s while that process is alive is tried again;
// a gone holder, a longer attach, or a clean exit is final. The screen
// client's own message is the user's text on each failed try.
const attachScript = `tries=$1; pause=$2; id=$3; shift 3
for last; do :; done
pid=${last%%.*}
n=0
while :; do
  n=$((n + 1)); t0=$(date +%s)
  "$@"; rc=$?
  [ $rc -eq 0 ] && exit 0
  [ $(( $(date +%s) - t0 )) -le 3 ] || exit $rc
  ps -p "$pid" -o command= 2>/dev/null | grep -q "cmterm-$id" || exit $rc
  if [ $n -ge $tries ]; then
    echo "commandem: terminal holder is alive but did not accept the attach after $n tries" >&2
    exit $rc
  fi
  sleep "$pause"
done`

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
		if m.command(ctx, s, "-X", "quit") != nil {
			return errors.New("terminal holder did not acknowledge close; reference retained")
		}
	}
	s.State = "closed"
	if err := m.save(s); err != nil {
		return err
	}
	m.removeSidecars(s.ID)
	if m.AfterClose != nil {
		m.AfterClose(s)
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
	return m.CloseAllBeforeQuit(ctx, nil)
}

// CloseAllBeforeQuit runs before an eligible attached holder is closed.
func (m Manager) CloseAllBeforeQuit(ctx context.Context, before func(Session)) (closed, retained int, err error) {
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
			if before != nil && m.listing(s) == "attached" {
				before(s)
			}
			if m.command(ctx, s, "-X", "quit") != nil {
				retained++
				continue
			}
		}
		m.removeSidecars(s.ID)
		if m.AfterClose != nil {
			m.AfterClose(s)
		}
		if p, perr := m.record(s.ID); perr == nil && os.Remove(p) == nil {
			closed++
		}
	}
	return closed, retained, nil
}
