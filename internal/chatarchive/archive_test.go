//go:build darwin || linux

package chatarchive

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

type fixture struct {
	reader     *Reader
	scope      Scope
	path       string
	state      string
	authorized int
}

func newFixture(t *testing.T, records int) *fixture {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	home := filepath.Join(root, "profile")
	work := filepath.Join(root, "project")
	for _, p := range []string{home, work} {
		if e = os.Mkdir(p, 0o700); e != nil {
			t.Fatal(e)
		}
	}
	f := &fixture{state: filepath.Join(root, "archive-state"), scope: Scope{Project: "SyntheticProject", WorkingDir: work, Provider: "claude", Profile: "default", ProfileHome: home, SessionID: "synthetic-session", TrustedPrivacy: "standard", RequestedPrivacy: "standard", PolicyVersion: "v1"}}
	dir := filepath.Join(home, "projects", claudesrc.EncodePath(work))
	if e = os.MkdirAll(dir, 0o700); e != nil {
		t.Fatal(e)
	}
	f.path = filepath.Join(dir, f.scope.SessionID+".jsonl")
	f.reader, e = NewReader(Config{StateDir: f.state, Authorize: func(ctx context.Context, scope Scope) error {
		f.authorized++
		if scope.Project != f.scope.Project || scope.Profile != f.scope.Profile || scope.SessionID != f.scope.SessionID || scope.ProfileHome != f.scope.ProfileHome || scope.WorkingDir != f.scope.WorkingDir {
			return errors.New("synthetic scope refused")
		}
		return nil
	}})
	if e != nil {
		t.Fatal(e)
	}
	var lines []string
	for i := 0; i < records; i++ {
		lines = append(lines, f.line(fmt.Sprintf("m%03d", i)))
	}
	if e = os.WriteFile(f.path, []byte(strings.Join(lines, "")), 0o600); e != nil {
		t.Fatal(e)
	}
	return f
}
func (f *fixture) line(text string) string {
	raw, _ := json.Marshal(map[string]any{"type": "user", "cwd": f.scope.WorkingDir, "sessionId": f.scope.SessionID, "message": map[string]any{"role": "user", "content": text}})
	return string(raw) + "\n"
}
func (f *fixture) append(t *testing.T, raw string) {
	t.Helper()
	file, e := os.OpenFile(f.path, os.O_APPEND|os.O_WRONLY, 0)
	if e != nil {
		t.Fatal(e)
	}
	_, e = file.WriteString(raw)
	ce := file.Close()
	if e != nil {
		t.Fatal(e)
	}
	if ce != nil {
		t.Fatal(ce)
	}
}
func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var f *Failure
	if !errors.As(err, &f) || f.Code != code {
		t.Fatalf("failure code=%v want=%s", err, code)
	}
}
func texts(rows []Message) []string {
	var result []string
	for _, row := range rows {
		result = append(result, row.Text)
	}
	return result
}

func TestArchiveShortWalkTrueOldestAndDistinctRepeatedRows(t *testing.T) {
	f := newFixture(t, 5)
	var all []Message
	cursor := ""
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		page, e := f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: cursor, Limit: 2})
		if e != nil {
			t.Fatal(e)
		}
		if page.Mode != "archive" || page.Codec != Codec || page.Consistency != Consistency {
			t.Fatal("wrong representation")
		}
		all = append(page.Messages, all...)
		if page.OldestReached {
			if page.OlderCursor != "" || page.State != "oldest_reached" {
				t.Fatal("invalid oldest state")
			}
			break
		}
		if page.OlderCursor == "" || seen[page.OlderCursor] {
			t.Fatal("cursor made no progress")
		}
		seen[page.OlderCursor] = true
		cursor = page.OlderCursor
	}
	if got := strings.Join(texts(all), ","); got != "m000,m001,m002,m003,m004" {
		t.Fatalf("walk=%s", got)
	}
	if f.authorized != 3 {
		t.Fatalf("fresh authorization calls=%d want3", f.authorized)
	}
	if e := os.WriteFile(f.path, []byte(f.line("repeat")+f.line("repeat")), 0o600); e != nil {
		t.Fatal(e)
	}
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{})
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Messages) != 2 || p.Messages[0].ID == p.Messages[1].ID {
		t.Fatal("same text at different raw spans collapsed")
	}
}

func TestArchiveAppendCeilingAndIDsSurviveFreshInitialRead(t *testing.T) {
	f := newFixture(t, 5)
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 2})
	if e != nil {
		t.Fatal(e)
	}
	firstIDs := map[string]string{}
	for _, m := range p.Messages {
		firstIDs[m.Text] = m.ID
	}
	all := p.Messages
	cursor := p.OlderCursor
	appended := 0
	for i := 0; i < 8 && cursor != ""; i++ {
		f.append(t, f.line(fmt.Sprintf("append%03d", appended)))
		appended++
		p, e = f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: cursor, Limit: 2})
		if e != nil {
			t.Fatal(e)
		}
		all = append(p.Messages, all...)
		cursor = p.OlderCursor
	}
	if got := strings.Join(texts(all), ","); got != "m000,m001,m002,m003,m004" {
		t.Fatalf("initial ceiling moved: %s", got)
	}
	fresh, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 100})
	if e != nil {
		t.Fatal(e)
	}
	if len(fresh.Messages) != 5+appended {
		t.Fatal("fresh initial read did not see actual appends")
	}
	for _, m := range fresh.Messages {
		if old, ok := firstIDs[m.Text]; ok && old != m.ID {
			t.Fatal("new ceiling changed an unchanged row identity")
		}
	}
}

func TestArchiveBeyondLegacyScanFloorUsesBoundedProgress(t *testing.T) {
	f := newFixture(t, 0)
	f.append(t, f.line("m000"))
	filler, _ := json.Marshal(map[string]any{"type": "progress", "padding": strings.Repeat("x", 256<<10)})
	for i := 0; i < 65; i++ {
		f.append(t, string(filler)+"\n")
	}
	f.append(t, f.line("m001"))
	info, e := os.Stat(f.path)
	if e != nil || info.Size() <= 16<<20 {
		t.Fatal("large-file treatment absent")
	}
	cursor := ""
	var all []Message
	progress := 0
	for i := 0; i < 32; i++ {
		p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: cursor, Limit: 2})
		if e != nil {
			t.Fatal(e)
		}
		if p.Work.BytesRead > f.reader.limits.physical || p.Work.ConsumedRecordBytes > f.reader.limits.scan {
			t.Fatal("actual work exceeded bounds")
		}
		if p.State == "scan_progress" {
			progress++
		}
		all = append(p.Messages, all...)
		if p.OldestReached {
			if strings.Join(texts(all), ",") != "m000,m001" || progress == 0 {
				t.Fatal("oldest sentinel/progress missing")
			}
			return
		}
		if p.OlderCursor == "" || p.OlderCursor == cursor {
			t.Fatal("nonterminal scan did not advance")
		}
		cursor = p.OlderCursor
	}
	t.Fatal("bounded synthetic walk did not terminate")
}

func TestArchivePrivacyAndCancellationPrecedeStateAndSource(t *testing.T) {
	for _, mode := range []string{"incognito", "strict", "invalid", ""} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, 2)
			scope := f.scope
			scope.RequestedPrivacy = mode
			_, e := f.reader.ReadPage(context.Background(), scope, Request{})
			wantCode(t, e, "privacy_denied")
			if f.authorized != 0 {
				t.Fatal("privacy denial reached source authorizer")
			}
			if _, e = os.Stat(f.state); !os.IsNotExist(e) {
				t.Fatal("denied request created key state")
			}
			scope = f.scope
			scope.TrustedPrivacy = mode
			_, e = f.reader.ReadPage(context.Background(), scope, Request{})
			wantCode(t, e, "privacy_denied")
		})
	}
	f := newFixture(t, 2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e := f.reader.ReadPage(ctx, f.scope, Request{})
	wantCode(t, e, "cancelled")
	if f.authorized != 0 {
		t.Fatal("cancelled request reached authorizer")
	}
	if _, e = os.Stat(f.state); !os.IsNotExist(e) {
		t.Fatal("cancelled request created state")
	}
}

func TestArchiveEveryPageReauthorizesAndCursorCannotWidenScope(t *testing.T) {
	f := newFixture(t, 5)
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 2})
	if e != nil {
		t.Fatal(e)
	}
	scope := f.scope
	scope.Project = "OtherProject"
	_, e = f.reader.ReadPage(context.Background(), scope, Request{Cursor: p.OlderCursor})
	wantCode(t, e, "access_denied")
	scope = f.scope
	scope.Profile = "OtherProfile"
	_, e = f.reader.ReadPage(context.Background(), scope, Request{Cursor: p.OlderCursor})
	wantCode(t, e, "access_denied")
	scope = f.scope
	scope.PolicyVersion = "new-policy"
	_, e = f.reader.ReadPage(context.Background(), scope, Request{Cursor: p.OlderCursor})
	wantCode(t, e, "invalid_cursor")
	scope = f.scope
	scope.Provider = "codex"
	_, e = f.reader.ReadPage(context.Background(), scope, Request{})
	wantCode(t, e, "unsupported_codec")
	if f.authorized != 5 {
		t.Fatalf("authorization not performed on every request: %d", f.authorized)
	}
}

func TestArchiveForgedExpiredWrongPurposeAndBoundsTokensRefuse(t *testing.T) {
	f := newFixture(t, 5)
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 2})
	if e != nil {
		t.Fatal(e)
	}
	for _, token := range []string{"ca1.AAAA", p.OlderCursor[:len(p.OlderCursor)-3] + "AAA", strings.Repeat("x", 5000)} {
		_, e = f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: token})
		if e == nil {
			t.Fatal("forged token accepted")
		}
	}
	key, e := f.reader.installationKey(false)
	if e != nil {
		t.Fatal(e)
	}
	state, e := f.reader.decodeCursor(key, p.OlderCursor, scopeDigest(key, f.scope))
	if e != nil {
		t.Fatal(e)
	}
	bad := state
	bad.Purpose = "wrong-purpose"
	token, e := f.reader.encodeCursor(key, bad)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: token})
	wantCode(t, e, "invalid_cursor")
	bad = state
	bad.Next = bad.Ceiling + 1
	token, e = f.reader.encodeCursor(key, bad)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: token})
	wantCode(t, e, "invalid_cursor")
	f.reader.now = func() time.Time { return time.Unix(state.Expires, 0) }
	_, e = f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: p.OlderCursor})
	wantCode(t, e, "expired_cursor")
}

func TestArchiveReplacementTruncationAndWitnessRewriteAreStale(t *testing.T) {
	for _, kind := range []string{"replace", "truncate", "rewrite-restored-mtime"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t, 5)
			p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 2})
			if e != nil {
				t.Fatal(e)
			}
			old, e := os.Stat(f.path)
			if e != nil {
				t.Fatal(e)
			}
			switch kind {
			case "replace":
				tmp := f.path + ".replacement"
				if e = os.WriteFile(tmp, []byte(f.line("replacement")), 0o600); e != nil {
					t.Fatal(e)
				}
				if e = os.Rename(tmp, f.path); e != nil {
					t.Fatal(e)
				}
			case "truncate":
				if e = os.Truncate(f.path, 1); e != nil {
					t.Fatal(e)
				}
			case "rewrite-restored-mtime":
				raw, e := os.ReadFile(f.path)
				if e != nil {
					t.Fatal(e)
				}
				raw = []byte(strings.Replace(string(raw), "m000", "x000", 1))
				if e = os.WriteFile(f.path, raw, 0o600); e != nil {
					t.Fatal(e)
				}
				if e = os.Chtimes(f.path, old.ModTime(), old.ModTime()); e != nil {
					t.Fatal(e)
				}
			}
			_, e = f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: p.OlderCursor})
			wantCode(t, e, "stale_source")
		})
	}
}

func TestArchiveTornTailMalformedAndOversizedNeverMeanEOF(t *testing.T) {
	f := newFixture(t, 2)
	f.append(t, `{"type":"user"`)
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{})
	wantCode(t, e, "incomplete_tail")
	if p.OldestReached || !p.TailPending || !p.RestartRequired || len(p.Messages) != 2 {
		t.Fatal("incomplete tail state or qualified prefix rows lost")
	}
	f = newFixture(t, 0)
	if e = os.WriteFile(f.path, []byte("not-json\n"+f.line("later")), 0o600); e != nil {
		t.Fatal(e)
	}
	p, e = f.reader.ReadPage(context.Background(), f.scope, Request{})
	wantCode(t, e, "malformed_record")
	if p.OldestReached || len(p.Messages) != 1 {
		t.Fatal("blocked source lied about completion")
	}
	f = newFixture(t, 1)
	f.append(t, strings.Repeat("x", (1<<20)+1)+"\n")
	_, e = f.reader.ReadPage(context.Background(), f.scope, Request{})
	wantCode(t, e, "record_oversized")
}

func TestArchiveReadAccountingHasRealOppositeBudgetOutcome(t *testing.T) {
	f := newFixture(t, 3)
	actual := 0
	f.reader.observedRead = func(n int) { actual += n }
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{})
	if e != nil {
		t.Fatal(e)
	}
	if p.Work.BytesRead != int64(actual) || actual == 0 {
		t.Fatal("read counter is not connected to actual ReaderAt delivery")
	}
	encoded, e := json.Marshal(p)
	if e != nil {
		t.Fatal(e)
	}
	if p.Work.EncodedBytes != len(encoded) {
		t.Fatal("encoded work counter is not exact")
	}
	f.reader.limits.physical = 1
	_, e = f.reader.ReadPage(context.Background(), f.scope, Request{})
	wantCode(t, e, "read_budget")
}

func TestArchiveSymlinkAndFIFORefuseWithoutSourceReads(t *testing.T) {
	for _, kind := range []string{"leaf-symlink", "directory-symlink", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t, 2)
			if e := os.Remove(f.path); e != nil {
				t.Fatal(e)
			}
			switch kind {
			case "leaf-symlink":
				other := filepath.Join(filepath.Dir(f.path), "other.jsonl")
				if e := os.WriteFile(other, []byte(f.line("foreign")), 0o600); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink("other.jsonl", f.path); e != nil {
					t.Fatal(e)
				}
			case "directory-symlink":
				dir := filepath.Dir(f.path)
				moved := dir + "-other"
				if e := os.Rename(dir, moved); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(moved, dir); e != nil {
					t.Fatal(e)
				}
			case "fifo":
				if e := syscall.Mkfifo(f.path, 0o600); e != nil {
					t.Fatal(e)
				}
			}
			reads := 0
			f.reader.observedRead = func(n int) { reads += n }
			_, e := f.reader.ReadPage(context.Background(), f.scope, Request{})
			wantCode(t, e, "unsafe_source")
			if reads != 0 {
				t.Fatal("unsafe source bytes were consumed")
			}
		})
	}
}

func TestArchiveConcurrentKeyFirstWinnerAndCorruptKeyRefusal(t *testing.T) {
	f := newFixture(t, 1)
	type result struct {
		key [32]byte
		err error
	}
	results := make(chan result, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); key, e := f.reader.installationKey(true); results <- result{key, e} }()
	}
	wg.Wait()
	close(results)
	var winner [32]byte
	success := false
	for result := range results {
		if result.err != nil {
			wantCode(t, result.err, "key_busy")
			continue
		}
		if success && !hmac.Equal(winner[:], result.key[:]) {
			t.Fatal("successful initializers disagreed about key")
		}
		winner = result.key
		success = true
	}
	if !success {
		t.Fatal("no key initializer completed")
	}
	info, e := os.Stat(filepath.Join(f.state, keyName))
	if e != nil || info.Mode().Perm() != 0o600 || info.Size() != 32 {
		t.Fatal("key publication permissions/size wrong")
	}
	if e = os.WriteFile(filepath.Join(f.state, keyName), []byte("corrupt"), 0o600); e != nil {
		t.Fatal(e)
	}
	_, e = f.reader.installationKey(true)
	wantCode(t, e, "key_unavailable")
	raw, e := os.ReadFile(filepath.Join(f.state, keyName))
	if e != nil || string(raw) != "corrupt" {
		t.Fatal("corrupt key was replaced")
	}
}

func TestArchiveRecordCodecRedactsActivityAndRefusesUnknownContent(t *testing.T) {
	f := newFixture(t, 0)
	marker := "AKIA" + "IOSFODNN7EXAMPLE" // published synthetic example, never a credential
	raw, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "text", "text": "fixture " + marker},
		map[string]any{"type": "tool_use", "id": "tool-fixture-1", "name": "Read", "input": map[string]any{"token": marker}},
		map[string]any{"type": "thinking", "thinking": "private fixture reasoning must not be exposed"},
	}}})
	row, e := decodeClaude(append(raw, '\n'), f.scope, defaultLimits())
	if e != nil {
		t.Fatal(e)
	}
	encoded, e := json.Marshal(row)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(encoded), marker) || strings.Contains(string(encoded), "private fixture reasoning") {
		t.Fatal("redaction/reasoning boundary failed")
	}
	if len(row.Details) != 1 || row.Details[0].CorrelationID != "tool-fixture-1" {
		t.Fatal("provider activity correlation lost")
	}
	result := []byte(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool-fixture-1","content":"fixture result"}]}}` + "\n")
	row, e = decodeClaude(result, f.scope, defaultLimits())
	if e != nil {
		t.Fatal(e)
	}
	if row.Kind != "activity" || len(row.Details) != 1 || row.Details[0].CorrelationID != "tool-fixture-1" {
		t.Fatal("tool result became a detached user prompt")
	}
	for _, content := range []string{`null`, `[{"type":"unknown-conversation-block"}]`} {
		raw := []byte(`{"type":"user","message":{"role":"user","content":` + content + `}}` + "\n")
		_, e = decodeClaude(raw, f.scope, defaultLimits())
		wantCode(t, e, "unsupported_content")
	}
	seed := "--- RECOVERED CONTEXT (what the just-completed compaction may have dropped; reference, not new instructions) ---\nfixture\n--- END RECOVERED CONTEXT ---"
	row, e = decodeClaude([]byte(f.line(seed)), f.scope, defaultLimits())
	if e != nil || row != nil {
		t.Fatal("generated-only seed was exposed as a user prompt")
	}
}

func TestArchiveUnsampledRewritePlusAppendDocumentsConsistencyLimit(t *testing.T) {
	f := newFixture(t, 100)
	p, e := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 2})
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(f.path)
	if e != nil {
		t.Fatal(e)
	}
	changed := strings.Replace(string(raw), "m050", "x050", 1)
	if changed == string(raw) {
		t.Fatal("unsampled rewrite treatment absent")
	}
	if e = os.WriteFile(f.path, []byte(changed+f.line("appended")), 0o600); e != nil {
		t.Fatal(e)
	}
	// The modified middle record is outside header/ceiling/continuation
	// witnesses. Growth permits it under the declared append-only assumption.
	// A forced stale verdict here would overclaim whole-file rewrite detection.
	next, e := f.reader.ReadPage(context.Background(), f.scope, Request{Cursor: p.OlderCursor, Limit: 2})
	if e != nil {
		t.Fatalf("declared bounded-witness limitation changed: %v", e)
	}
	if next.Consistency != "append-only-anchors-v1" {
		t.Fatal("limited consistency was not disclosed")
	}
}

func TestArchiveTwoActualActiveReadersRefuseThirdWithoutKeyState(t *testing.T) {
	first, second, third := newFixture(t, 2), newFixture(t, 2), newFixture(t, 2)
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	var wg sync.WaitGroup
	defer func() { releaseAll(); wg.Wait() }()
	results := make(chan error, 2)
	for _, f := range []*fixture{first, second} {
		var once sync.Once
		f.reader.observedRead = func(n int) { once.Do(func() { entered <- struct{}{}; <-release }) }
		wg.Add(1)
		go func(f *fixture) {
			defer wg.Done()
			_, e := f.reader.ReadPage(context.Background(), f.scope, Request{})
			results <- e
		}(f)
	}
	delivered := 0
	deadline := time.NewTimer(5 * time.Second)
	for delivered < 2 {
		select {
		case <-entered:
			delivered++
		case <-deadline.C:
			releaseAll()
			wg.Wait()
			t.Fatal("two real source reads were not delivered before admission assertion")
		}
	}
	deadline.Stop()
	_, e := third.reader.ReadPage(context.Background(), third.scope, Request{})
	wantCode(t, e, "read_busy")
	if _, e = os.Stat(third.state); !os.IsNotExist(e) {
		t.Error("refused third read created key state")
	}
	releaseAll()
	wg.Wait()
	close(results)
	for e := range results {
		if e != nil {
			t.Fatal(e)
		}
	}
}

func TestArchiveInCallSameSizeMutationRefuses(t *testing.T) {
	f := newFixture(t, 100)
	before, err := os.Stat(f.path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(raw), "m050", "x050", 1)
	if changed == string(raw) || len(changed) != len(raw) {
		t.Fatal("bad mutation fixture")
	}
	calls, delivered := 0, false
	f.reader.observedRead = func(_ int) {
		calls++
		// These short records require exactly tail/header/ceiling reads before
		// traversal. Mutate on traversal's first actual read, after initial checks.
		if calls != 4 {
			return
		}
		file, err := os.OpenFile(f.path, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = file.WriteAt([]byte(changed), 0)
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("mutation write=%v close=%v", err, closeErr)
		}
		stamp := before.ModTime().Add(2 * time.Second)
		if err := os.Chtimes(f.path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		delivered = true
	}
	page, err := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 100})
	if !delivered {
		t.Fatal("in-call mutation not delivered")
	}
	wantCode(t, err, "stale_source")
	if page.OldestReached || page.OlderCursor != "" || page.State != "blocked" {
		t.Fatal("changed source advertised successful page")
	}
}

func TestArchiveDuplicateAndDeepJSONRefuse(t *testing.T) {
	cases := []string{
		`{"type":"assistant","type":"user","message":{"role":"user","content":"x"}}`,
		`{"type":"user","cwd":"foreign","cwd":"","message":{"role":"user","content":"x"}}`,
		`{"type":"user","sessionId":"foreign","sessionId":"","message":{"role":"user","content":"x"}}`,
		`{"type":"user","message":{"role":"assistant","role":"user","content":"x"}}`,
		`{"type":"user","message":{"role":"user","content":"x","content":"y"}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"text","type":"text","text":"x"}]}}`,
	}
	for i, raw := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f := newFixture(t, 0)
			if err := os.WriteFile(f.path, []byte(raw+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			page, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
			wantCode(t, err, "conflicting_schema")
			if page.OldestReached || page.OlderCursor != "" {
				t.Fatal("duplicate schema advertised progress")
			}
		})
	}
	f := newFixture(t, 0)
	raw := `{"type":"progress","extra":` + strings.Repeat("[", 66) + `0` + strings.Repeat("]", 66) + `}
`
	if err := os.WriteFile(f.path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
	wantCode(t, err, "json_structure_limit")
}
