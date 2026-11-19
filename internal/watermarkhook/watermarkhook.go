package watermarkhook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

var (
	ErrUnavailable = errors.New("watermark hook is unavailable")
	ErrMode        = errors.New("watermark hook mode must be off, check, or clean")
)

const (
	maxConfig       = 256 << 10
	maxPayload      = 1 << 20
	maxTarget       = 16 << 20
	maxClosureFile  = 2 << 20
	maxClosureBytes = 16 << 20
	maxClosureFiles = 128
	maxInterpreter  = 128 << 20
	sandboxPath     = "/usr/bin/sandbox-exec"
	// This is required, never an optional fallback. It is network denial, not
	// a claim of filesystem confinement or hostile-code isolation.
	sandboxProfile = "(version 1)(allow default)(deny network*)"
	hookDeadline   = 12 * time.Second
	coverage       = "macOS interactive Claude file tools only, bound to the exact physical project folder; isolated workspaces require a separate binding. Other agents, ephemeral and unattended sessions are unsupported. Quiet upstream success alone is not a clean-file verdict."
)

type pin struct {
	Name       string `json:"name"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size"`
	Mode       uint32 `json:"mode"`
	ModifiedNS int64  `json:"modified_ns"`
	Device     uint64 `json:"device"`
	Inode      uint64 `json:"inode"`
	Owner      uint32 `json:"owner"`
}
type configuration struct {
	SchemaVersion int    `json:"schema_version"`
	ProjectRoot   string `json:"project_root"`
	Mode          string `json:"mode"`
	BundlePath    string `json:"bundle_path"`
	BundleSHA256  string `json:"bundle_sha256"`
	PythonPath    string `json:"python_path"`
	Python        pin    `json:"python"`
	Files         []pin  `json:"files"`
	DriverSHA256  string `json:"driver_sha256"`
	Revision      string `json:"revision"`
}

func digest(b []byte) string  { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func validMode(s string) bool { return s == "off" || s == "check" || s == "clean" }
func baseStatus(root string) Status {
	return Status{SchemaVersion: 1, ProjectRoot: filepath.Clean(root), Mode: "off", State: "off", Reason: "no local bundle bound", SupportedAgents: []string{"claude"}, CoverageNote: coverage}
}
func unavailable(s Status, reason string) Status {
	s.State = "unavailable"
	s.Reason = reason
	return s
}

// canonicalDirectory accepts an existing, physically spelled absolute path.
// Parent symlinks and dot-dot are refused rather than silently broadening scope.
func canonicalDirectory(p string) (string, error) {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p || hasDotDot(p) {
		return "", ErrUnavailable
	}
	if err := noSymlinks(p); err != nil {
		return "", ErrUnavailable
	}
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() {
		return "", ErrUnavailable
	}
	return p, nil
}
func hasDotDot(p string) bool {
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return true
		}
	}
	return false
}
func noSymlinks(p string) error {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return ErrUnavailable
	}
	cur := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(p, cur), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			return ErrUnavailable
		}
	}
	return nil
}
func ownedPrivate(path string, directory bool) error {
	if err := noSymlinks(path); err != nil {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if st.IsDir() != directory || (!directory && !st.Mode().IsRegular()) || st.Mode().Perm()&0077 != 0 || !owned(st) {
		return ErrUnavailable
	}
	return nil
}
func configPath(root string) (string, error) {
	if _, err := canonicalDirectory(root); err != nil {
		return "", err
	}
	base := support.InspectionPath("watermark-hooks")
	if base == "" || !filepath.IsAbs(base) {
		return "", ErrUnavailable
	}
	return filepath.Join(base, digest([]byte(root))+".json"), nil
}
func readConfig(root string) (configuration, []byte, string, error) {
	var c configuration
	path, err := configPath(root)
	if err != nil {
		return c, nil, "", err
	}
	if _, err = os.Lstat(path); os.IsNotExist(err) {
		return c, nil, path, os.ErrNotExist
	}
	if ownedPrivate(filepath.Dir(path), true) != nil || ownedPrivate(path, false) != nil {
		return c, nil, path, ErrUnavailable
	}
	f, err := openReadNoFollow(path)
	if err != nil {
		return c, nil, path, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0077 != 0 || !owned(before) || before.Size() > maxConfig {
		return c, nil, path, ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxConfig+1))
	if err != nil || len(raw) > maxConfig {
		return c, nil, path, ErrUnavailable
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) {
		return c, nil, path, ErrUnavailable
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&c) != nil || decoder.Decode(new(any)) != io.EOF || c.SchemaVersion != 1 || c.ProjectRoot != root || !validMode(c.Mode) || len(c.Revision) != 32 {
		return c, nil, path, ErrUnavailable
	}
	return c, raw, path, nil
}

// quarantineInvalid moves an unreadable/corrupt binding aside as
// <name>.corrupt (bytes preserved) so the project reverts to the explicit
// Off default and Off/Bind can proceed without a valid existing config.
func quarantineInvalid(path string) bool {
	if path == "" || support.GuardTestWrite(path) != nil {
		return false
	}
	if _, err := os.Lstat(path); err != nil {
		return os.IsNotExist(err)
	}
	_ = os.Remove(path + ".corrupt")
	if os.Rename(path, path+".corrupt") != nil {
		return false
	}
	fmt.Fprintln(os.Stderr, "commandem: watermark hook binding was unreadable or invalid; quarantined as "+filepath.Base(path)+".corrupt and treated as Off")
	return true
}

func statusOf(c configuration) Status {
	s := baseStatus(c.ProjectRoot)
	s.Mode = c.Mode
	s.State = "ready"
	s.Reason = ""
	s.BundlePath = c.BundlePath
	s.BundleSHA256 = c.BundleSHA256
	s.PythonPath = c.PythonPath
	return s
}
func sandboxReady() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	st, err := os.Lstat(sandboxPath)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 && st.Mode().Perm()&0022 == 0
}

// Inspect reads only bounded metadata and pins; it never executes, installs,
// changes mode, creates state, or probes Python by running it.
func Inspect(projectRoot string) Status {
	s := baseStatus(projectRoot)
	if runtime.GOOS != "darwin" {
		return unavailable(s, "the optional watermark hook is supported only on macOS")
	}
	c, _, _, err := readConfig(projectRoot)
	if errors.Is(err, os.ErrNotExist) {
		return s
	}
	if err != nil {
		return unavailable(s, "binding metadata is unavailable or invalid")
	}
	s = statusOf(c)
	if verify(c) != nil {
		return unavailable(s, "bound source or interpreter changed; rebind explicitly")
	}
	if !sandboxReady() {
		return unavailable(s, "required macOS network-denial sandbox is unavailable")
	}
	return s
}

func snapshot(path, name string, limit int64) (pin, error) {
	var p pin
	if noSymlinks(path) != nil {
		return p, ErrUnavailable
	}
	f, err := openReadNoFollow(path)
	if err != nil {
		return p, err
	}
	defer f.Close()
	a, err := f.Stat()
	if err != nil || !a.Mode().IsRegular() || a.Size() < 0 || a.Size() > limit || a.Mode().Perm()&0022 != 0 || !trustedOwner(a) {
		return p, ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return p, ErrUnavailable
	}
	b, err := os.Lstat(path)
	if err != nil || !os.SameFile(a, b) || a.Size() != b.Size() || a.ModTime() != b.ModTime() {
		return p, ErrUnavailable
	}
	dev, ino, uid := fileIdentity(a)
	return pin{Name: name, SHA256: digest(raw), Size: a.Size(), Mode: uint32(a.Mode()), ModifiedNS: a.ModTime().UnixNano(), Device: dev, Inode: ino, Owner: uid}, nil
}
func closure(bundle string) ([]pin, string, error) {
	if _, err := canonicalDirectory(bundle); err != nil {
		return nil, "", err
	}
	scripts := filepath.Join(bundle, "service", "scripts")
	if _, err := canonicalDirectory(scripts); err != nil {
		return nil, "", err
	}
	var pins []pin
	var total int64
	err := filepath.WalkDir(scripts, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return ErrUnavailable
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return ErrUnavailable
		}
		rel, err := filepath.Rel(scripts, path)
		if err != nil || len(rel) > 512 {
			return ErrUnavailable
		}
		if entry.IsDir() {
			st, e := entry.Info()
			if e != nil || st.Mode().Perm()&0022 != 0 || !trustedOwner(st) {
				return ErrUnavailable
			}
			return nil
		}
		if len(pins) >= maxClosureFiles {
			return ErrUnavailable
		}
		p, err := snapshot(path, filepath.ToSlash(rel), maxClosureFile)
		if err != nil {
			return err
		}
		total += p.Size
		if total > maxClosureBytes {
			return ErrUnavailable
		}
		pins = append(pins, p)
		return nil
	})
	if err != nil {
		return nil, "", ErrUnavailable
	}
	sort.Slice(pins, func(i, j int) bool { return pins[i].Name < pins[j].Name })
	for _, required := range []string{"hook_written_file.py", "audit_lib.py", "common.py", "clean_file.py"} {
		found := false
		for _, p := range pins {
			if p.Name == required {
				found = true
			}
		}
		if !found {
			return nil, "", ErrUnavailable
		}
	}
	raw, _ := json.Marshal(pins)
	return pins, digest(raw), nil
}
func verify(c configuration) error {
	if c.DriverSHA256 != digest([]byte(driverSource)) {
		return ErrUnavailable
	}
	files, sha, err := closure(c.BundlePath)
	if err != nil || sha != c.BundleSHA256 {
		return ErrUnavailable
	}
	a, _ := json.Marshal(files)
	b, _ := json.Marshal(c.Files)
	if string(a) != string(b) {
		return ErrUnavailable
	}
	python, err := snapshot(c.PythonPath, "python", maxInterpreter)
	if err != nil || python != c.Python || python.Mode&0111 == 0 {
		return ErrUnavailable
	}
	return nil
}
func save(c configuration, path string) error {
	// Only the adapter directory is created here. Existing support state must
	// already resolve physically; no ownership or mode of owner state is changed.
	if support.GuardTestWrite(path) != nil {
		return ErrUnavailable
	}
	parent := filepath.Dir(path)
	base := filepath.Dir(parent)
	if ensureDirectory(base) != nil {
		return ErrUnavailable
	}
	if err := os.Mkdir(parent, 0700); err != nil && !os.IsExist(err) {
		return ErrUnavailable
	}
	if ownedPrivate(parent, true) != nil {
		return ErrUnavailable
	}
	if _, err := os.Lstat(path); err == nil && ownedPrivate(path, false) != nil {
		return ErrUnavailable
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil || len(raw) > maxConfig {
		return ErrUnavailable
	}
	resolved, err := support.AtomicStateWritePath(path)
	if err != nil || resolved != path {
		return ErrUnavailable
	}
	return store.WriteAtomic(path, append(raw, '\n'), 0600)
}
func ensureDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return ErrUnavailable
	}
	st, err := os.Lstat(path)
	if err == nil {
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return ErrUnavailable
		}
		return noSymlinks(path)
	}
	if !os.IsNotExist(err) {
		return ErrUnavailable
	}
	parent := filepath.Dir(path)
	if parent == path || ensureDirectory(parent) != nil {
		return ErrUnavailable
	}
	if err = os.Mkdir(path, 0700); err != nil {
		return ErrUnavailable
	}
	return nil
}

// Bind pins an existing local closure and interpreter without executing them.
// Every successful bind disarms the hook. A second explicit mode action is
// required, including after rebind or source changes.
func Bind(projectRoot, bundleDir, pythonPath string) (Status, error) {
	s := baseStatus(projectRoot)
	if runtime.GOOS != "darwin" {
		return unavailable(s, "the optional watermark hook is supported only on macOS"), ErrUnavailable
	}
	path, err := configPath(projectRoot)
	if err != nil {
		return unavailable(s, "physical project root is invalid"), ErrUnavailable
	}
	// Refuse future/corrupt state instead of overwriting it during a rebind.
	// An invalid one is quarantined (never overwritten in place) so rebinding
	// works without a valid existing config.
	if _, _, _, err = readConfig(projectRoot); err != nil && !errors.Is(err, os.ErrNotExist) {
		if !quarantineInvalid(path) {
			return unavailable(s, "existing binding is invalid and could not be quarantined; no state changed"), ErrUnavailable
		}
	}
	files, sha, err := closure(bundleDir)
	if err != nil {
		return unavailable(s, "reviewed local scripts closure is invalid"), ErrUnavailable
	}
	python, err := snapshot(pythonPath, "python", maxInterpreter)
	if err != nil || python.Mode&0111 == 0 {
		return unavailable(s, "physical interpreter is invalid"), ErrUnavailable
	}
	if !sandboxReady() {
		return unavailable(s, "required macOS network-denial sandbox is unavailable"), ErrUnavailable
	}
	revision, err := newRevision()
	if err != nil {
		return unavailable(s, "cannot create binding revision"), ErrUnavailable
	}
	c := configuration{SchemaVersion: 1, ProjectRoot: projectRoot, Mode: "off", BundlePath: bundleDir, BundleSHA256: sha, PythonPath: pythonPath, Python: python, Files: files, DriverSHA256: digest([]byte(driverSource)), Revision: revision}
	if save(c, path) != nil {
		return unavailable(s, "cannot save private binding"), ErrUnavailable
	}
	return statusOf(c), nil
}
func SetMode(projectRoot, mode string) (Status, error) {
	if !validMode(mode) {
		return Inspect(projectRoot), ErrMode
	}
	if runtime.GOOS != "darwin" {
		return Inspect(projectRoot), ErrUnavailable
	}
	c, _, path, err := readConfig(projectRoot)
	if mode == "off" && err != nil {
		// Off must always be selectable: nothing bound is already Off, and an
		// invalid binding is quarantined.
		if errors.Is(err, os.ErrNotExist) || quarantineInvalid(path) {
			return Inspect(projectRoot), nil
		}
		return Inspect(projectRoot), ErrUnavailable
	}
	if err != nil {
		return Inspect(projectRoot), ErrUnavailable
	}
	if mode != "off" && (verify(c) != nil || !sandboxReady()) {
		return Inspect(projectRoot), ErrUnavailable
	}
	revision, err := newRevision()
	if err != nil {
		return Inspect(projectRoot), ErrUnavailable
	}
	c.Mode = mode
	c.Revision = revision
	if save(c, path) != nil {
		return Inspect(projectRoot), ErrUnavailable
	}
	return Inspect(projectRoot), nil
}
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func Spawn(projectRoot, selfPath string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", nil
	}
	c, raw, path, err := readConfig(projectRoot)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		// A corrupt binding must never stop chat. Degrade to Off with a note.
		if quarantineInvalid(path) {
			return "", nil
		}
		fmt.Fprintln(os.Stderr, "commandem: watermark hook binding is unreadable and could not be quarantined; hook skipped")
		return "", nil
	}
	if c.Mode == "off" {
		return "", nil
	}
	if verify(c) != nil || !sandboxReady() || !filepath.IsAbs(selfPath) || filepath.Clean(selfPath) != selfPath {
		return "", ErrUnavailable
	}
	return shellQuote(selfPath) + " __watermark-file-hook --project " + shellQuote(projectRoot) + " --config " + shellQuote(path) + " --generation " + shellQuote(digest(raw)), nil
}

type payload struct {
	Event string `json:"hook_event_name"`
	Tool  string `json:"tool_name"`
	Input struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	} `json:"tool_input"`
	Response json.RawMessage `json:"tool_response"`
}

func targetFor(root string, p payload) (string, error) {
	if p.Event != "PostToolUse" {
		return "", ErrUnavailable
	}
	var target string
	switch p.Tool {
	case "Write", "Edit", "MultiEdit":
		target = p.Input.FilePath
	case "NotebookEdit":
		target = p.Input.NotebookPath
	default:
		return "", ErrUnavailable
	}
	target, err := admitPath(root, target)
	if err != nil {
		return "", err
	}
	if responseFailed(p.Response, true) {
		return "", ErrUnavailable
	}
	return target, nil
}

// admitPath is the one path-security gate every agent shape passes through:
// no NUL, no "..", no "~", already clean, no symlinks, inside the project root,
// an existing regular file within the size cap.
func admitPath(root, target string) (string, error) {
	if target == "" || strings.ContainsRune(target, 0) || hasDotDot(target) || strings.HasPrefix(target, "~") || filepath.Clean(target) != target {
		return "", ErrUnavailable
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	if filepath.Clean(target) != target || noSymlinks(target) != nil {
		return "", ErrUnavailable
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrUnavailable
	}
	st, err := os.Lstat(target)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxTarget {
		return "", ErrUnavailable
	}
	return target, nil
}

// responseFailed reports a failed or unusable tool response. When required is
// false an absent response is accepted (some agents send none), but a present
// object still may not report an error.
func responseFailed(resp json.RawMessage, required bool) bool {
	if len(resp) == 0 || string(resp) == "null" {
		return required
	}
	var response map[string]json.RawMessage
	if json.Unmarshal(resp, &response) != nil {
		// A non-object response (for example plain text) is only tolerated
		// where a response is optional.
		return required
	}
	for _, key := range []string{"is_error", "isError", "error"} {
		if value, ok := response[key]; ok && string(value) != "false" && string(value) != "null" && string(value) != "\"\"" {
			return true
		}
	}
	for _, key := range []string{"success", "ok"} {
		if value, ok := response[key]; ok && string(value) == "false" {
			return true
		}
	}
	return false
}

// backupOriginal keeps the pre-clean bytes under the support dir
// (watermark-hooks/backups/<project digest>/), private, newest maxBackups kept.
func backupOriginal(configPath, root, target string, original []byte) error {
	dir := filepath.Join(filepath.Dir(configPath), "backups", digest([]byte(root)))
	if support.GuardTestWrite(dir) != nil || os.MkdirAll(dir, 0700) != nil {
		return ErrUnavailable
	}
	name := fmt.Sprintf("%020d-%s-%s.bak", time.Now().UnixNano(), digest([]byte(target))[:12], filepath.Base(target))
	if store.WriteAtomic(filepath.Join(dir, name), original, 0600) != nil {
		return ErrUnavailable
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".bak") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > maxBackups {
		_ = os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
	return nil
}
func refused(reason string) Result {
	return Result{ExitCode: 1, Stderr: "commandem: watermark hook " + reason + "; file was not confirmed checked\n"}
}

// Handle admits one successful Claude structural file tool. The sanitized
// payload contains no tool text/content/response. Source pins are checked at
// each invocation, before executing the fixed driver and actual pinned hook.
func Handle(ctx context.Context, projectRoot, providedPath, generation string, in io.Reader) Result {
	if runtime.GOOS != "darwin" {
		return refused("is supported only on macOS")
	}
	ctx, cancel := context.WithTimeout(ctx, hookDeadline)
	defer cancel()
	if ctx.Err() != nil {
		return refused("deadline has expired")
	}
	c, raw, path, err := readConfig(projectRoot)
	if err != nil || providedPath != path || generation != digest(raw) || c.Mode == "off" {
		return refused("configuration is missing, disabled or stale")
	}
	if verify(c) != nil || !sandboxReady() {
		return refused("bound runtime is unavailable")
	}
	rawPayload, err := readPayload(ctx, in)
	if err != nil || len(rawPayload) > maxPayload {
		return refused("payload is invalid, too large or timed out")
	}
	if rejectAmbiguousPayloadSecurity(rawPayload) != nil {
		return refused("payload is malformed or has ambiguous security fields")
	}
	adm, err := admitPayload(projectRoot, rawPayload)
	if err != nil {
		return refused("event or physical target is not admitted")
	}
	var messages []string
	for _, target := range adm.targets {
		one, failed, ok := handleTarget(ctx, c, projectRoot, path, generation, target, adm.tool)
		if !ok {
			return failed
		}
		if !contains(messages, one) {
			messages = append(messages, one)
		}
	}
	message := strings.Join(messages, " ")
	if adm.shape == shapeAntigravity {
		// Antigravity's PostToolUse reply is an empty object; the fixed
		// summary is not forwarded to it.
		return Result{ExitCode: 0, Stdout: "{}\n"}
	}
	// Provider output is Commandem-owned fixed text. Never forward upstream
	// additionalContext, original file bytes or raw tool output.
	response, _ := json.Marshal(map[string]any{"systemMessage": message, "hookSpecificOutput": map[string]string{"hookEventName": adm.event, "additionalContext": message}})
	return Result{ExitCode: 0, Stdout: string(response) + "\n"}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// handleTarget runs the pinned scanner on one admitted target and returns the
// fixed summary. ok is false when the Result is a refusal.
func handleTarget(ctx context.Context, c configuration, projectRoot, path, generation, target, tool string) (string, Result, bool) {
	before, err := os.Lstat(target)
	if err != nil {
		return "", refused("target disappeared"), false
	}
	// Re-read frozen config and pins after payload admission. This is a
	// best-effort race fence, not an OS-enforced immutable source boundary.
	_, current, _, err := readConfig(projectRoot)
	after, statErr := os.Lstat(target)
	if err != nil || digest(current) != generation || verify(c) != nil || statErr != nil || !os.SameFile(before, after) || before.ModTime() != after.ModTime() || before.Size() != after.Size() {
		return "", refused("binding or target changed before execution"), false
	}
	sanitized := map[string]any{"hook_event_name": "PostToolUse", "tool_name": tool, "cwd": projectRoot, "tool_input": map[string]string{"file_path": target, "notebook_path": target}}
	admitted, _ := json.Marshal(sanitized)
	if ctx.Err() != nil {
		return "", refused("deadline has expired"), false
	}
	var restoreMode os.FileMode
	if c.Mode == "clean" {
		// The upstream cleaner is not vendored and its handling of zero-width
		// joiners is not characterised: refuse rather than risk silently
		// corrupting emoji ZWJ sequences or Persian/Indic ZWNJ text.
		original, readErr := os.ReadFile(target)
		if readErr != nil {
			return "", refused("target could not be read for backup"), false
		}
		if bytes.Contains(original, []byte("\u200d")) || bytes.Contains(original, []byte("\u200c")) {
			return "", refused("Clean is refused for files containing ZWJ/ZWNJ (emoji sequences, Persian text); use Check mode"), false
		}
		if backupOriginal(path, projectRoot, target, original) != nil {
			return "", refused("could not keep a recoverable copy of the original"), false
		}
		restoreMode = before.Mode().Perm()
	}
	outcome := runDriver(ctx, c, target, admitted)
	if restoreMode != 0 {
		// Upstream may replace the file; keep the owner's permission bits.
		if st, e := os.Lstat(target); e == nil && st.Mode().IsRegular() && st.Mode().Perm() != restoreMode {
			_ = os.Chmod(target, restoreMode)
		}
	}
	if outcome.err != nil {
		return "", refused(outcome.reason), false
	}
	_, completedConfig, _, configErr := readConfig(projectRoot)
	if configErr != nil || digest(completedConfig) != generation || verify(c) != nil {
		return "", refused("binding changed during execution"), false
	}
	report, decodeErr := decodeReport(outcome.stdout)
	if decodeErr != nil {
		return "", refused("runtime returned an invalid completion witness"), false
	}
	var message string
	switch report.Outcome {
	case "unsupported":
		message = "Watermark check skipped: the pinned scanner does not support this file."
	case "checked_clear":
		if c.Mode != "check" {
			return "", refused("runtime returned an inconsistent completion witness"), false
		}
		message = "Watermark check completed: no actionable findings in this scanner's supported checks."
	case "findings":
		if c.Mode != "check" {
			return "", refused("runtime returned an inconsistent completion witness"), false
		}
		message = "Watermark check completed: actionable findings were detected. The file was not modified."
	case "clean_attempted":
		if c.Mode != "clean" {
			return "", refused("runtime returned an inconsistent completion witness"), false
		}
		message = "Watermark clean attempt completed. Re-read the file before further edits; removal of every mark is not guaranteed."
		if report.Residual {
			message += " The pinned scanner still reports actionable findings."
		}
	default:
		return "", refused("runtime did not confirm a supported outcome"), false
	}
	return message, Result{}, true
}

// CLI stdin is closeable, so cancellation releases a blocked reader. A custom
// non-closeable io.Reader may retain its own blocked goroutine after return;
// this adapter cannot interrupt arbitrary caller-supplied Go code.
func readPayload(ctx context.Context, in io.Reader) ([]byte, error) {
	type reply struct {
		raw []byte
		err error
	}
	done := make(chan reply, 1)
	go func() { raw, err := io.ReadAll(io.LimitReader(in, maxPayload+1)); done <- reply{raw, err} }()
	select {
	case r := <-done:
		return r.raw, r.err
	case <-ctx.Done():
		if closer, ok := in.(io.Closer); ok {
			_ = closer.Close()
		}
		return nil, ctx.Err()
	}
}

type driverReport struct {
	Version  int    `json:"version"`
	Outcome  string `json:"outcome"`
	Residual bool   `json:"residual"`
}

// Decode an exact three-key protocol: required fields, no duplicates/unknown
// fields/trailing values, and outcome/residual consistency. This does not
// attest a malicious bound executable's truthfulness.
func decodeReport(raw string) (driverReport, error) {
	var report driverReport
	d := json.NewDecoder(strings.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return report, ErrUnavailable
	}
	fields := make(map[string]json.RawMessage, 3)
	for d.More() {
		keyToken, err := d.Token()
		if err != nil {
			return report, ErrUnavailable
		}
		key, ok := keyToken.(string)
		if !ok {
			return report, ErrUnavailable
		}
		if key != "version" && key != "outcome" && key != "residual" {
			return report, ErrUnavailable
		}
		if _, duplicate := fields[key]; duplicate {
			return report, ErrUnavailable
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return report, ErrUnavailable
		}
		fields[key] = value
	}
	token, err = d.Token()
	if err != nil || token != json.Delim('}') || d.Decode(new(any)) != io.EOF || len(fields) != 3 {
		return report, ErrUnavailable
	}
	if json.Unmarshal(fields["version"], &report.Version) != nil || report.Version != 1 || json.Unmarshal(fields["outcome"], &report.Outcome) != nil || json.Unmarshal(fields["residual"], &report.Residual) != nil || strings.TrimSpace(string(fields["residual"])) == "null" {
		return report, ErrUnavailable
	}
	switch report.Outcome {
	case "unsupported", "checked_clear":
		if report.Residual {
			return report, ErrUnavailable
		}
	case "findings":
		if !report.Residual {
			return report, ErrUnavailable
		}
	case "clean_attempted":
	default:
		return report, ErrUnavailable
	}
	return report, nil
}
