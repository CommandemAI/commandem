package agents

// Antigravity lifecycle-hook installer (workspace `.agents/hooks.json`),
// additive and idempotent -- the same discipline `.mcp.json` already holds
// (cmd/commandem/mcpattach.go): a corrupt file is refused outright, never
// clobbered; every OTHER hook entry (a plugin's, or the owner's own) is
// preserved untouched; re-installing an already-current entry is a true
// no-op (no rewrite). Commandem owns exactly ONE key (antigravityHookKey) in
// that file -- agy's own docs say "multiple named hooks... for the same
// event type are merged and executed sequentially", so sharing the file is
// the documented, supported shape, not a workaround.
//
// Proven (antigravity-hooks-probe-20261027): "hooks load from workspace
// .agents/hooks.json (cwd up to .git root) even in headless -p, independent
// of folder trust" -- so the install target is the GIT ROOT containing the
// chat's working dir, matching exactly where agy itself will look.

import (
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

// antigravityHookKey is the one key Commandem owns in hooks.json. Specific
// enough that an accidental collision with an unrelated hook name is
// implausible; Install/Remove touch only this exact key.
const antigravityHookKey = "commandem-chat-approval"

// antigravityHookMatcher is "*": the hook sees EVERY agy tool call and the
// gate (MapAntigravityToolCall + antigravityApprovalGate.handle) decides. A
// name list here is the bug that let agy 1.5.1's write_file/edit_file write
// with no card (the list named tools that no longer existed), and the next
// rename would silently reopen it. Fail closed instead: only the explicit
// read-only allowlist passes; anything unknown asks. agy documents "*" (or "")
// as matching all tools (agy-1.5.1-builtin-hooks.md).
const antigravityHookMatcher = "*"

// antigravityHookTimeoutSecs is the agy hook `timeout` (seconds): a generous
// ceiling above permTimeout, matching claude's hookMatcherTimeoutSecs
// precedent, so Commandem's own gate is authoritative and decides first.
const antigravityHookTimeoutSecs = hookMatcherTimeoutSecs

func antigravityHooksPath(gitRoot string) string {
	return filepath.Join(gitRoot, ".agents", "hooks.json")
}

// antigravityGitRoot resolves the git repository root containing dir -- the
// same resolution agy performs for `.agents/hooks.json`. A non-repo dir (or
// a missing git binary) returns dir unchanged, so a non-git workspace still
// gets a hooks.json right where agy's own cwd-based fallback would look.
func antigravityGitRoot(dir string) string {
	out, err := safegit.Command(nil, dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return dir
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return dir
	}
	return root
}

func antigravityHookSpec(exe string) map[string]any {
	return map[string]any{
		"PreToolUse": []any{
			map[string]any{
				"matcher": antigravityHookMatcher,
				"hooks": []any{
					map[string]any{
						"type":    "command",
						"command": shellQuote(exe) + " __agy-permission-hook",
						"timeout": antigravityHookTimeoutSecs,
					},
				},
			},
		},
	}
}

// readAntigravityHooks loads path as a raw key->value map so every foreign
// hook entry survives byte-for-byte. A missing file is empty + existed=false;
// a file that fails to parse as a JSON object is refused outright (never
// treated as empty, which would silently clobber it on the next write).
func readAntigravityHooks(path string) (hooks map[string]json.RawMessage, existed bool, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]json.RawMessage{}, false, nil
		}
		return nil, false, err
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return nil, true, fmt.Errorf(".agents/hooks.json exists but is not a valid JSON object; refusing to modify it (fix or remove it first)")
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	return m, true, nil
}

// jsonValuesEqual compares two JSON-encoded values structurally (parsed, not
// by byte), so differing-but-equivalent whitespace/key-order never defeats
// an idempotence check.
func jsonValuesEqual(a, b json.RawMessage) bool {
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

func writeAntigravityHooks(path string, m map[string]json.RawMessage) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, append(out, '\n'), 0o644)
}

// InstallAntigravityHook additively merges Commandem's PreToolUse entry into
// workspaceRoot's (git-root-resolved) .agents/hooks.json, creating the file
// if absent. created reports whether the FILE ITSELF was newly created (not
// merely whether our key changed), so the caller can gate the one-time
// .git/info/exclude convenience on "we made this file exist", never on a
// file the owner already tracked some other way. Already holding our exact
// current spec is a true no-op: no rewrite, no exclude re-check.
func InstallAntigravityHook(workspaceRoot, exe string) (created bool, err error) {
	root := antigravityGitRoot(workspaceRoot)
	path := antigravityHooksPath(root)
	hooks, existed, err := readAntigravityHooks(path)
	if err != nil {
		return false, err
	}
	spec := antigravityHookSpec(exe)
	specJSON, err := json.Marshal(spec)
	if err != nil {
		return false, err
	}
	// Compare SEMANTICALLY, not byte-for-byte: a value re-read after
	// writeAntigravityHooks's json.MarshalIndent carries pretty-printed
	// whitespace (json.RawMessage preserves whatever bytes sit at that
	// position in the FILE), while specJSON here is freshly built with
	// plain json.Marshal (compact) -- a literal byte comparison would never
	// match and defeat idempotence on every single re-install.
	if existing, ok := hooks[antigravityHookKey]; ok && jsonValuesEqual(existing, specJSON) {
		return false, nil
	}
	hooks[antigravityHookKey] = json.RawMessage(specJSON)
	if err := writeAntigravityHooks(path, hooks); err != nil {
		return false, err
	}
	if !existed {
		_ = antigravityGitExclude(root, ".agents/hooks.json")
	}
	return !existed, nil
}

// RemoveAntigravityHook drops Commandem's entry, leaving every other hook
// untouched. A missing file, or a file with no entry of ours, is a no-op.
// The file is removed only once removing OUR key leaves it empty, so a
// hooks.json a plugin or the owner also uses is never deleted out from
// under them.
func RemoveAntigravityHook(workspaceRoot string) error {
	root := antigravityGitRoot(workspaceRoot)
	path := antigravityHooksPath(root)
	hooks, existed, err := readAntigravityHooks(path)
	if err != nil {
		return err
	}
	if !existed {
		return nil
	}
	if _, ok := hooks[antigravityHookKey]; !ok {
		return nil
	}
	delete(hooks, antigravityHookKey)
	if len(hooks) == 0 {
		return os.Remove(path)
	}
	return writeAntigravityHooks(path, hooks)
}

// antigravityGitExclude appends relPath to gitRoot's .git/info/exclude,
// once, and ONLY for a freshly-created file (InstallAntigravityHook's
// created==true case) -- a hooks.json the owner already tracked, or
// otherwise manages, is left alone. Best-effort: a non-ordinary repo (a
// linked worktree, whose .git is a FILE, or no repo at all) or a write
// failure never fails the install itself; the hook still works, it may just
// show up as untracked in `git status`.
func antigravityGitExclude(gitRoot, relPath string) error {
	gitDir := filepath.Join(gitRoot, ".git")
	info, err := os.Stat(gitDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	excludePath := filepath.Join(gitDir, "info", "exclude")
	existing, _ := os.ReadFile(excludePath)
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == relPath {
			return nil // already present
		}
	}
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(excludePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	prefix := ""
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		prefix = "\n"
	}
	_, err = f.WriteString(prefix + relPath + "\n")
	return err
}
