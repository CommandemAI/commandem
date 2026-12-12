package brief

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/instructions"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// WriteOrigin supplies fixed call-site labels, not independent authentication.
type WriteOrigin struct{ Writer, Trigger string }

// GuidanceWriteError reports only fixed reasons and canonical guidance names.
// Filesystem and Git diagnostics can contain private paths, so are not wrapped.
type GuidanceWriteError struct {
	Reason, Target string
	cause          error
}

func (e *GuidanceWriteError) Unwrap() error { return e.cause }

func (e *GuidanceWriteError) Error() string {
	if e.Target != "" {
		return "guidance update refused: " + e.Reason + " (" + e.Target + ")"
	}
	return "guidance update refused: " + e.Reason
}

// GuidanceWriteReason lets adapters retain their existing marker-conflict policy.
func GuidanceWriteReason(err error) string {
	var blocked *GuidanceWriteError
	if errors.As(err, &blocked) {
		return blocked.Reason
	}
	return ""
}

type GuidanceTarget struct {
	Name    string
	Action  Action
	Changed bool
}

type guidanceSnapshot struct {
	name, path string
	before     []byte
	next       []byte
	info       os.FileInfo
	exists     bool
	action     Action
	temp       string
	tempInfo   os.FileInfo
	written    bool
}

// GuidancePlan snapshots the complete project write set. Targets is a display
// projection: Apply uses private snapshots, not caller-mutable exported fields.
// This is a checked-preimage protocol, not a multi-file filesystem transaction.
type GuidancePlan struct {
	Targets        []GuidanceTarget
	root           string
	mirrors        bool
	requireTracked bool
	files          []guidanceSnapshot
	mu             sync.Mutex
	used           bool
}

var guidanceNames = []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"}

// PlanGuidance does not write files or receipts. For refreshLessons=false,
// composed must be directive-only; existing validated lessons are preserved.
func PlanGuidance(workingDir, composed string, mirrors, refreshLessons bool) (*GuidancePlan, error) {
	root, err := filepath.Abs(workingDir)
	if err != nil {
		return nil, guidanceFailure("project_unavailable", "")
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, guidanceFailure("project_unavailable", "")
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, guidanceFailure("project_unavailable", "")
	}
	p := &GuidancePlan{root: root, mirrors: mirrors}
	for _, name := range Targets(root, mirrors) {
		file, err := guidanceReadSnapshot(root, name)
		if err != nil {
			return nil, err
		}
		// Preserve malformed-marker classification before asking the lessons
		// helper to inspect a block whose boundaries are already ambiguous.
		next, action := Merge(string(file.before), RenderBlock(composed))
		if !refreshLessons && action != ActionSkip {
			effective, err := ComposeWithExistingLessons(string(file.before), composed)
			if err != nil {
				return nil, &GuidanceWriteError{Reason: "ambiguous_lesson_boundary", Target: name, cause: err}
			}
			next, action = Merge(string(file.before), RenderBlock(effective))
		}
		file.next, file.action = []byte(next), action
		p.files = append(p.files, file)
		p.Targets = append(p.Targets, GuidanceTarget{Name: name, Action: action, Changed: guidanceChanged(action)})
	}
	// A blocked marker projection takes precedence over pending writes, just
	// as it does in Apply. Preserve its named, manual-repair preview.
	for _, target := range p.Targets {
		if target.Action == ActionSkip {
			return p, nil
		}
	}
	for _, target := range p.Targets {
		if target.Changed {
			// Preview must not offer writes that the current tracked state
			// already forbids. This is only a point-in-time check: Apply
			// still rechecks Git and preimages before any replacement.
			if err := guidanceCheckGit(root, false); err != nil {
				return nil, err
			}
			break
		}
	}
	return p, nil
}

func guidanceFailure(reason, target string) error {
	return &GuidanceWriteError{Reason: reason, Target: target}
}

func guidanceChanged(action Action) bool {
	return action == ActionCreate || action == ActionAppend || action == ActionUpdate
}

func guidanceReadSnapshot(root, name string) (guidanceSnapshot, error) {
	file := guidanceSnapshot{name: name, path: filepath.Join(root, name)}
	before, err := os.Lstat(file.path)
	if os.IsNotExist(err) {
		return file, nil
	}
	if err != nil || !before.Mode().IsRegular() {
		return file, guidanceFailure("target_unreadable", name)
	}
	data, err := os.ReadFile(file.path)
	if err != nil {
		return file, guidanceFailure("target_unreadable", name)
	}
	after, err := os.Lstat(file.path)
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) || int64(len(data)) != after.Size() ||
		before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return file, guidanceFailure("preimage_changed", name)
	}
	file.before, file.info, file.exists = data, after, true
	return file, nil
}

func (p *GuidancePlan) preflight() error {
	names := Targets(p.root, p.mirrors)
	if len(names) != len(p.files) {
		return guidanceFailure("preimage_changed", "")
	}
	for i, file := range p.files {
		if names[i] != file.name {
			return guidanceFailure("preimage_changed", "")
		}
		if err := guidanceCheckPreimage(p.root, file); err != nil {
			return err
		}
	}
	if p.requireTracked {
		if reason := autoBriefSkip(p.root); reason != "" {
			return guidanceFailure(reason, "")
		}
	}
	return guidanceCheckGit(p.root, p.requireTracked)
}

func guidanceCheckPreimage(root string, file guidanceSnapshot) error {
	current, err := guidanceReadSnapshot(root, file.name)
	if err != nil || current.exists != file.exists || !bytes.Equal(current.before, file.before) {
		return guidanceFailure("preimage_changed", file.name)
	}
	if file.exists && (!os.SameFile(file.info, current.info) || file.info.Mode() != current.info.Mode() ||
		!file.info.ModTime().Equal(current.info.ModTime())) {
		return guidanceFailure("preimage_changed", file.name)
	}
	return nil
}

// Apply checks the entire set before mutation and rechecks each target before
// rename. An editor can still race the final check; that is not a claimed CAS.
// After a mid-commit failure, written reports actual successful renames. It never
// rolls back files that could now belong to a different writer.
func (p *GuidancePlan) Apply(origin WriteOrigin) (written int, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.used {
		return 0, guidanceFailure("plan_already_used", "")
	}
	p.used = true
	validOrigin := map[string]string{"brief_apply": "explicit", "health_claudemd_fix": "health_fix", "directive_sync_auto": "notify_tick"}
	if want, ok := validOrigin[origin.Writer]; !ok || origin.Trigger != want {
		return 0, guidanceFailure("origin_invalid", "")
	}
	changed := false
	for _, file := range p.files {
		if file.action == ActionSkip {
			return 0, guidanceFailure("marker_conflict", file.name)
		}
		changed = changed || guidanceChanged(file.action)
	}
	if !changed {
		return 0, nil
	}
	journal, release, err := guidanceOpenJournal()
	if err != nil {
		return 0, err
	}
	defer release()
	defer func() {
		if closeErr := journal.Close(); closeErr != nil && err == nil {
			err = guidanceFailure("receipt_unavailable", "")
		}
	}()
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return 0, guidanceFailure("receipt_unavailable", "")
	}
	operation := hex.EncodeToString(random[:])
	finish := func(phase, reason string, cause error) (int, error) {
		if err := p.appendReceipt(journal, origin, operation, phase, reason, written); err != nil {
			return written, err
		}
		return written, cause
	}
	if err := p.preflight(); err != nil {
		return finish("refused", GuidanceWriteReason(err), err)
	}
	if err := p.appendReceipt(journal, origin, operation, "intent", "prepared", 0); err != nil {
		return 0, err
	}
	defer func() {
		for _, file := range p.files {
			if file.temp == "" || file.tempInfo == nil {
				continue
			}
			if current, e := os.Lstat(file.temp); e == nil && os.SameFile(file.tempInfo, current) {
				if e := os.Remove(file.temp); e != nil && err == nil {
					err = guidanceFailure("temporary_cleanup_failed", file.name)
				}
			}
		}
	}()
	for i := range p.files {
		file := &p.files[i]
		if !guidanceChanged(file.action) {
			continue
		}
		if err := guidancePrepareTemp(p.root, file); err != nil {
			return finish("failed", GuidanceWriteReason(err), err)
		}
	}
	if err := p.preflight(); err != nil {
		return finish("failed", GuidanceWriteReason(err), err)
	}
	for i := range p.files {
		file := &p.files[i]
		if !guidanceChanged(file.action) {
			continue
		}
		if err := guidanceCheckPreimage(p.root, *file); err != nil {
			return finish("failed", GuidanceWriteReason(err), err)
		}
		if err := os.Rename(file.temp, file.path); err != nil {
			failure := guidanceFailure("target_write_failed", file.name)
			return finish("failed", "target_write_failed", failure)
		}
		file.temp, file.written = "", true
		// Our own write: refresh the instruction fingerprint so it never reads as an outside edit.
		instructions.RecordOwnWrite(instructions.DefaultPaths(), "", file.path, file.next)
		written++
	}
	// Same best-effort parent-directory durability as AtomicWrite. The new
	// protocol does not claim multi-file crash atomicity or a durable rollback.
	if directory, e := os.Open(p.root); e == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return finish("complete", "written", nil)
}

func guidancePrepareTemp(root string, file *guidanceSnapshot) error {
	f, err := os.CreateTemp(root, ".commandem-guidance-*.tmp")
	if err != nil {
		return guidanceFailure("target_write_failed", file.name)
	}
	file.temp = f.Name()
	file.tempInfo, err = f.Stat()
	if err != nil {
		_ = f.Close()
		return guidanceFailure("target_write_failed", file.name)
	}
	perm := os.FileMode(0644)
	if file.exists {
		perm = file.info.Mode().Perm()
	}
	n, writeErr := f.Write(file.next)
	modeErr := f.Chmod(perm)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || n != len(file.next) || modeErr != nil || syncErr != nil || closeErr != nil {
		return guidanceFailure("target_write_failed", file.name)
	}
	return nil
}

type guidanceReceiptTarget struct {
	Name         string `json:"name"`
	Action       Action `json:"action"`
	BeforeExists bool   `json:"before_exists"`
	BeforeHash   string `json:"before_sha256"`
	AfterHash    string `json:"intended_after_sha256"`
	Written      bool   `json:"written"`
}

type guidanceReceipt struct {
	SchemaVersion int                     `json:"schema_version"`
	TS            string                  `json:"ts"`
	OperationID   string                  `json:"operation_id"`
	Writer        string                  `json:"writer"`
	Trigger       string                  `json:"trigger"`
	Scope         string                  `json:"scope_sha256"`
	Phase         string                  `json:"phase"`
	Reason        string                  `json:"reason"`
	Written       int                     `json:"written"`
	Targets       []guidanceReceiptTarget `json:"targets"`
}

func guidanceHash(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func guidanceOpenJournal() (*os.File, func(), error) {
	path := support.Path("guidance_writes.jsonl")
	if path == "" || support.GuardTestWrite(path) != nil {
		return nil, nil, guidanceFailure("receipt_unavailable", "")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, nil, guidanceFailure("receipt_unavailable", "")
	}
	// Known unsafe static entries are refused. This is not an ancestry or
	// arbitrary filesystem-race guarantee for mutable support-state paths.
	for _, candidate := range []string{path, path + ".lck"} {
		info, err := os.Lstat(candidate)
		if err != nil && !os.IsNotExist(err) || err == nil && !info.Mode().IsRegular() {
			return nil, nil, guidanceFailure("receipt_unavailable", "")
		}
	}
	release, ok, err := store.TryLock(path)
	if err != nil {
		return nil, nil, guidanceFailure("receipt_unavailable", "")
	}
	if !ok {
		return nil, nil, guidanceFailure("writer_busy", "")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		release()
		return nil, nil, guidanceFailure("receipt_unavailable", "")
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		_ = f.Close()
		release()
		return nil, nil, guidanceFailure("receipt_unavailable", "")
	}
	return f, release, nil
}

func (p *GuidancePlan) appendReceipt(f *os.File, origin WriteOrigin, operation, phase, reason string, written int) error {
	row := guidanceReceipt{SchemaVersion: 1, TS: time.Now().UTC().Format(time.RFC3339Nano), OperationID: operation,
		Writer: origin.Writer, Trigger: origin.Trigger, Scope: guidanceHash([]byte(p.root)), Phase: phase, Reason: reason, Written: written}
	for _, file := range p.files {
		target := guidanceReceiptTarget{Name: file.name, Action: file.action, BeforeExists: file.exists,
			AfterHash: guidanceHash(file.next), Written: file.written}
		if file.exists {
			target.BeforeHash = guidanceHash(file.before)
		}
		row.Targets = append(row.Targets, target)
	}
	data, err := json.Marshal(row)
	if err != nil {
		return guidanceFailure("receipt_unavailable", "")
	}
	data = append(data, '\n')
	if n, err := f.Write(data); err != nil || n != len(data) {
		return guidanceFailure("receipt_unavailable", "")
	}
	if err := f.Sync(); err != nil {
		return guidanceFailure("receipt_unavailable", "")
	}
	return nil
}

func guidanceCheckGit(root string, requireTracked bool) error {
	git, err := exec.LookPath("git")
	if err != nil {
		if requireTracked || guidanceGitMarker(root) {
			return guidanceFailure("guidance_git_state_unknown", "")
		}
		return nil
	}
	inside, code, err := guidanceGitRead(git, root, "rev-parse", "--is-inside-work-tree")
	if err != nil || code != 0 || strings.TrimSpace(string(inside)) != "true" {
		if requireTracked || guidanceGitMarker(root) || err != nil {
			return guidanceFailure("guidance_git_state_unknown", "")
		}
		return nil // A plain non-Git project keeps its existing supported path.
	}
	// On a case-insensitive filesystem, opening CLAUDE.md can read a tracked
	// claude.md even though a canonical-case Git pathspec reports no changes.
	// Refuse noncanonical stored aliases rather than claiming general support
	// for writing through them. These are fixed literal queries, not user globs.
	aliasArgs := []string{"ls-files", "-z", "--"}
	for _, name := range guidanceNames {
		aliasArgs = append(aliasArgs, ":(icase,literal)"+name)
	}
	aliases, code, err := guidanceGitRead(git, root, aliasArgs...)
	if err != nil || code != 0 {
		return guidanceFailure("guidance_git_state_unknown", "")
	}
	for _, alias := range bytes.Split(aliases, []byte{0}) {
		if len(alias) == 0 {
			continue
		}
		canonical := false
		for _, name := range guidanceNames {
			canonical = canonical || string(alias) == name
		}
		if !canonical {
			return guidanceFailure("guidance_git_state_unknown", "")
		}
	}
	args := append([]string{"check-attr", "-z", "filter", "--"}, guidanceNames...)
	attributes, code, err := guidanceGitRead(git, root, args...)
	if err != nil || code != 0 {
		return guidanceFailure("guidance_git_state_unknown", "")
	}
	parts := bytes.Split(attributes, []byte{0})
	if len(parts) != len(guidanceNames)*3+1 || len(parts[len(parts)-1]) != 0 {
		return guidanceFailure("guidance_git_state_unknown", "")
	}
	for i, name := range guidanceNames {
		base := i * 3
		value := string(parts[base+2])
		if string(parts[base]) != name || string(parts[base+1]) != "filter" || value != "unspecified" && value != "unset" {
			return guidanceFailure("guidance_git_state_unknown", "")
		}
	}
	args = append([]string{"ls-files", "-v", "-z", "--"}, guidanceNames...)
	tracked, code, err := guidanceGitRead(git, root, args...)
	if err != nil || code != 0 {
		return guidanceFailure("guidance_git_state_unknown", "")
	}
	trackedNames := make(map[string]bool)
	for _, entry := range bytes.Split(tracked, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		// H is an ordinary cached file. Lowercase/skip-worktree tags can
		// conceal working-tree edits from status, so do not treat them as
		// evidence that a tracked guidance file is clean.
		if len(entry) < 3 || entry[0] != 'H' || entry[1] != ' ' {
			return guidanceFailure("guidance_git_state_unknown", "")
		}
		trackedNames[string(entry[2:])] = true
	}
	if requireTracked {
		for _, name := range Targets(root, false) {
			if !trackedNames[name] {
				return guidanceFailure("untracked_guidance", name)
			}
		}
	}
	args = append([]string{"status", "--porcelain=v1", "-z", "--untracked-files=no", "--"}, guidanceNames...)
	status, code, err := guidanceGitRead(git, root, args...)
	if err != nil || code != 0 {
		return guidanceFailure("guidance_git_state_unknown", "")
	}
	if len(status) != 0 {
		return guidanceFailure("dirty_tracked_guidance", "")
	}
	return nil
}

func guidanceGitMarker(root string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(root, ".git")); err == nil || !os.IsNotExist(err) {
			return true
		}
		parent := filepath.Dir(root)
		if parent == root {
			return false
		}
		root = parent
	}
}

type guidanceGitBuffer struct {
	bytes.Buffer
	invalid bool
}

func (b *guidanceGitBuffer) Write(data []byte) (int, error) {
	if b.Len()+len(data) > 64<<10 {
		b.invalid = true
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(data)
}

func guidanceGitRead(git, root string, args ...string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	base := []string{"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-C", root}
	cmd := exec.CommandContext(ctx, git, append(base, args...)...)
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_OPTIONAL_LOCKS", "GIT_TERMINAL_PROMPT", "GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS":
			continue
		}
		cmd.Env = append(cmd.Env, item)
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	var output, diagnostic guidanceGitBuffer
	cmd.Stdout, cmd.Stderr = &output, &diagnostic
	err := cmd.Run()
	if ctx.Err() != nil || output.invalid || diagnostic.invalid {
		return nil, -1, guidanceFailure("guidance_git_state_unknown", "")
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return output.Bytes(), exit.ExitCode(), nil
		}
		return nil, -1, guidanceFailure("guidance_git_state_unknown", "")
	}
	return output.Bytes(), 0, nil
}
