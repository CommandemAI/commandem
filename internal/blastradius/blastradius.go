// Package blastradius answers "who else calls this?" for a changed symbol by
// being a minimal Language Server Protocol CLIENT, not by building a
// proprietary code graph. It is the "route, never rebuild" answer to
// CodeRabbit-style change-stack / blast-radius analysis (mission 631, see
// the 631 language server blast radius design note (internal)): every language already
// ships a purpose-built server that answers textDocument/references, so
// commandem drives one (gopls for the Go pilot) rather than parsing every
// language's AST itself.
//
// Scope + honest limits (kept in code so a caller can't overstate the result):
//   - LSP references find STATIC/LEXICAL callers. Dynamic dispatch, reflection,
//     and configuration-wired handlers are missed -- the same class of miss any
//     static tool has. The returned caller list is a FLOOR on blast radius, not
//     a ceiling.
//   - Go/gopls only, for now. Other languages get no callers (the caller must
//     omit the field, never emit an empty list, so "no callers computed" never
//     reads as "provably zero callers").
//   - One short-lived server session per query batch. No daemon, no persistent
//     index.
package blastradius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Reference is one caller site of a changed symbol. All fields are strings on
// purpose: the shape crosses commandem's --json contract (folded into
// StructuredReview), and a 1-based display line + relative path + source
// snippet is stable and human-readable, with no 0-vs-1 indexing ambiguity on
// the wire. Line is the 1-based line number rendered as text (e.g. "42").
type Reference struct {
	File    string `json:"file"`
	Line    string `json:"line"`
	Snippet string `json:"snippet,omitempty"`
}

// goplsBinEnv overrides the resolved gopls binary (the deterministic seam that
// keeps the integration test hermetic and lets a non-standard install be
// pinned), mirroring COMMANDEM_CLAUDE_BIN / COMMANDEM_GENERATE_HELPER.
const goplsBinEnv = "COMMANDEM_GOPLS_BIN"

// goplsPath resolves gopls: an explicit override, then $PATH, then the
// conventional ~/go/bin/gopls install (which is frequently NOT on a GUI
// process's PATH -- the same reason claudebin checks a known location before
// $PATH). Returns "" when none resolves.
func goplsPath() string {
	if v := strings.TrimSpace(os.Getenv(goplsBinEnv)); v != "" {
		if _, err := os.Stat(v); err == nil {
			return v
		}
	}
	if p, err := exec.LookPath("gopls"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		cand := filepath.Join(home, "go", "bin", "gopls")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return ""
}

// Available reports whether a Go language server can be spawned. It only checks
// that the binary resolves (a cheap stat / PATH lookup, no spawn), so it stays
// safe to call on a render/status path and deterministic under `go test`.
func Available() bool { return goplsPath() != "" }

// IsGoProject reports whether dir looks like a Go module root (a go.mod at the
// top). The pilot targets whole-module gopls sessions rooted here; nested
// modules are out of scope for the pilot.
func IsGoProject(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

// Session is a live gopls process plus the JSON-RPC transport, already through
// the initialize handshake and rooted at a project dir. Query references with
// References, then always Close (a clean shutdown+exit, never a bare kill --
// some servers persist an index cache keyed by a clean shutdown).
type Session struct {
	s    *session
	proc *exec.Cmd
	dir  string
}

// Start spawns gopls, roots it at projectDir, and completes the LSP
// initialize/initialized handshake. ctx bounds the handshake AND is watched for
// the process's lifetime -- if ctx is cancelled the process is killed, which
// unblocks any in-flight read.
func Start(ctx context.Context, projectDir string) (*Session, error) {
	bin := goplsPath()
	if bin == "" {
		return nil, errors.New("blastradius: gopls not found (install golang.org/x/tools/gopls, or set " + goplsBinEnv + ")")
	}
	abs, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, "serve")
	cmd.Dir = abs
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = nil // gopls logs are noise for a one-shot query
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("blastradius: start gopls: %w", err)
	}

	sess := &Session{s: newSession(stdout, stdin), proc: cmd, dir: abs}

	// Kill the process if ctx is cancelled so a hung server never wedges us.
	go func() {
		<-ctx.Done()
		_ = cmd.Process.Kill()
	}()

	if err := sess.initialize(ctx, abs); err != nil {
		sess.hardStop()
		return nil, err
	}
	return sess, nil
}

func (sess *Session) initialize(ctx context.Context, root string) error {
	params := map[string]any{
		"processId": os.Getpid(),
		"rootUri":   pathToURI(root),
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"references": map[string]any{},
			},
		},
		"workspaceFolders": []map[string]any{
			{"uri": pathToURI(root), "name": filepath.Base(root)},
		},
	}
	if _, err := sess.s.call(ctx, "initialize", params); err != nil {
		return fmt.Errorf("blastradius: initialize: %w", err)
	}
	if err := sess.s.notify("initialized", map[string]any{}); err != nil {
		return fmt.Errorf("blastradius: initialized: %w", err)
	}
	return nil
}

// References returns the caller sites of the symbol at file:line:col, where
// file is relative to the session's project dir, and line/col are 0-based (LSP
// coordinates). The declaration itself is excluded (includeDeclaration:false),
// so the result is "who references this," not "where is it." Paths in the
// result are project-relative; snippets are read best-effort from disk.
func (sess *Session) References(ctx context.Context, file string, line, col int) ([]Reference, error) {
	abs := file
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(sess.dir, file)
	}
	text, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("blastradius: read %s: %w", file, err)
	}
	uri := pathToURI(abs)
	// gopls resolves references from on-disk package state, but the LSP spec
	// wants the target document opened; didOpen keeps us spec-correct and
	// pins the version we query.
	if err := sess.s.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri": uri, "languageId": "go", "version": 1, "text": string(text),
		},
	}); err != nil {
		return nil, err
	}
	raw, err := sess.s.call(ctx, "textDocument/references", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     position{Line: line, Character: col},
		"context":      map[string]any{"includeDeclaration": false},
	})
	if err != nil {
		return nil, err
	}
	var locs []location
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &locs); err != nil {
			return nil, fmt.Errorf("blastradius: decode references: %w", err)
		}
	}
	return sess.locationsToReferences(locs), nil
}

func (sess *Session) locationsToReferences(locs []location) []Reference {
	refs := make([]Reference, 0, len(locs))
	seen := map[string]bool{}
	for _, l := range locs {
		p := uriToPath(l.URI)
		if p == "" {
			continue
		}
		rel := p
		if r, err := filepath.Rel(sess.dir, p); err == nil && !strings.HasPrefix(r, "..") {
			rel = r
		}
		line := l.Range.Start.Line + 1 // LSP 0-based -> 1-based display
		key := rel + ":" + strconv.Itoa(line)
		if seen[key] {
			continue
		}
		seen[key] = true
		refs = append(refs, Reference{
			File:    filepath.ToSlash(rel),
			Line:    strconv.Itoa(line),
			Snippet: readLineSnippet(p, line),
		})
	}
	return refs
}

// Close shuts the server down cleanly: shutdown request, exit notification,
// then wait (bounded) for the process, killing it only if it fails to exit.
func (sess *Session) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = sess.s.call(ctx, "shutdown", nil)
	_ = sess.s.notify("exit", nil)
	if sess.proc == nil {
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- sess.proc.Wait() }()
	select {
	case <-done:
		return nil
	case <-time.After(3 * time.Second):
		return sess.hardStop()
	}
}

func (sess *Session) hardStop() error {
	if sess.proc == nil || sess.proc.Process == nil {
		return nil
	}
	err := sess.proc.Process.Kill()
	_, _ = sess.proc.Process.Wait()
	return err
}

// References is the one-shot convenience: start a session, run a single query,
// shut it down. Prefer Start + a batch of References calls when querying many
// symbols (one server startup, not N).
func References(ctx context.Context, projectDir, file string, line, col int) ([]Reference, error) {
	sess, err := Start(ctx, projectDir)
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	return sess.References(ctx, file, line, col)
}

// CallersForDiff is the high-level entry the review verb uses: given a unified
// git diff of a Go project, it finds every changed function/method definition
// (via ChangedGoSymbols), spins up ONE gopls session, and returns the caller
// sites keyed by the RELATIVE FILE the changed symbol is defined in (so a
// caller grouping the change set by file can attach a blast radius per group).
// References defined within the changed files themselves are kept -- they are
// real callers -- but the definition site is excluded by includeDeclaration.
//
// It is best-effort: a per-symbol query error is skipped (that symbol simply
// contributes no callers), not fatal, so one un-resolvable position never
// blanks the whole result.
func CallersForDiff(ctx context.Context, projectDir, diff string) (map[string][]Reference, error) {
	syms := ChangedGoSymbols(projectDir, diff)
	if len(syms) == 0 {
		return nil, nil
	}
	sess, err := Start(ctx, projectDir)
	if err != nil {
		return nil, err
	}
	defer sess.Close()

	out := map[string][]Reference{}
	for _, sym := range syms {
		refs, err := sess.References(ctx, sym.File, sym.DefLine, sym.DefCol)
		if err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err() // whole session is gone; stop
			}
			continue // this symbol just yields nothing
		}
		out[filepath.ToSlash(sym.File)] = mergeRefs(out[filepath.ToSlash(sym.File)], refs)
	}
	return out, nil
}

func mergeRefs(dst, add []Reference) []Reference {
	seen := map[string]bool{}
	for _, r := range dst {
		seen[r.File+":"+r.Line] = true
	}
	for _, r := range add {
		if !seen[r.File+":"+r.Line] {
			seen[r.File+":"+r.Line] = true
			dst = append(dst, r)
		}
	}
	return dst
}

// ----- path <-> file URI (LSP uses file:// URIs) -----------------------

func pathToURI(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "file://" + p
}

func uriToPath(uri string) string {
	if !strings.HasPrefix(uri, "file://") {
		return ""
	}
	p := strings.TrimPrefix(uri, "file://")
	// file:///abs -> /abs; strip an authority if any editor emitted one.
	if strings.HasPrefix(p, "/") {
		return filepath.FromSlash(p)
	}
	if i := strings.IndexByte(p, '/'); i >= 0 {
		return filepath.FromSlash(p[i:])
	}
	return ""
}

// readLineSnippet returns the trimmed source at the given 1-based line, bounded
// so a pathological line can't be pulled whole into the review output.
func readLineSnippet(absPath string, line int) string {
	if line <= 0 {
		return ""
	}
	b, err := os.ReadFile(absPath)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(b), "\n")
	if line > len(lines) {
		return ""
	}
	s := strings.TrimSpace(lines[line-1])
	const cap = 160
	if len(s) > cap {
		s = s[:cap] + "..."
	}
	return s
}
