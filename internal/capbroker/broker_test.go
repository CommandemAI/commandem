package capbroker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
)

// A caller whose lineage does NOT reach the run supervisor is denied over the
// real socket -- the deny branch the re-audit noted had zero coverage, and the
// path a concurrent run's stolen-token request takes. supervisorPID 999999 is a
// non-ancestor of the test process, so a normal (held-open) call must deny, and
// the exact command must NOT execute. Darwin-only (peer pid is unreadable off it).
func TestBrokerLineageDeniesForeignCaller(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("lineage check needs LOCAL_PEERPID (darwin)")
	}
	isolate(t)
	marker := filepath.Join(t.TempDir(), "should-not-run")
	runID := testRunID(t, "rl")
	g := &Grant{Pattern: marsh("touch", marker), RunID: runID, Uses: 5}
	b, err := New(runID, "P", t.TempDir(), []*Grant{g}, 999999) // non-ancestor supervisor
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, kv := range b.Env() {
		if i := strings.IndexByte(kv, '='); i > 0 {
			t.Setenv(kv[:i], kv[i+1:])
		}
	}
	var out, errw bytes.Buffer
	_, cerr := Call([]string{"touch", marker}, &out, &errw)
	if cerr == nil || !strings.Contains(cerr.Error(), "not part of this run") {
		t.Errorf("a foreign-lineage caller must be denied, got err=%v", cerr)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("the brokered command executed despite a foreign-lineage caller")
	}
}

func isolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
}

// testRunID keeps the production invariant that a run ID owns one socket while
// preventing two independently executing copies of this package's tests from
// unlinking each other's fixed-name socket. The absolute TempDir is unique
// across test processes; hashing keeps the Unix socket path bounded.
func testRunID(t *testing.T, prefix string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(t.TempDir()))
	return prefix + "-" + hex.EncodeToString(sum[:6])
}

// The broker's end-to-end: an authorized argv runs (mediated) and streams
// output; an unauthorized one denies; the token gates; nothing persists.
func TestBrokerAuthorizedExecAndDeny(t *testing.T) {
	isolate(t)
	// A grant for exactly `echo hello` (a harmless stand-in for a floor cmd).
	runID := testRunID(t, "r1")
	g := &Grant{Pattern: marsh("echo", "hello"), RunID: runID, Uses: 2, Factor: "passphrase"}
	b, err := New(runID, "P", t.TempDir(), []*Grant{g}, os.Getpid()) // test process is its own supervisor -> lineage admits self
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	// Point the client at this broker.
	for _, kv := range b.Env() {
		if i := bytes.IndexByte([]byte(kv), '='); i > 0 {
			t.Setenv(kv[:i], kv[i+1:])
		}
	}

	// Authorized: runs, exit 0, output streamed.
	var out, errw bytes.Buffer
	exit, cerr := Call([]string{"echo", "hello"}, &out, &errw)
	if cerr != nil || exit != 0 {
		t.Fatalf("authorized exec: exit=%d err=%v", exit, cerr)
	}
	if got := out.String(); got != "hello\n" {
		t.Errorf("mediated output = %q, want hello", got)
	}

	// Unauthorized argv (different token) denies.
	out.Reset()
	_, cerr = Call([]string{"echo", "goodbye"}, &out, &errw)
	if cerr == nil {
		t.Error("an unauthorized argv must be denied")
	}

	// Uses metered: the grant had 2 uses, one consumed; a third authorized
	// call after exhausting must deny.
	_, _ = Call([]string{"echo", "hello"}, &out, &errw) // use 2
	_, cerr = Call([]string{"echo", "hello"}, &out, &errw)
	if cerr == nil {
		t.Error("a grant past its use count must deny")
	}
}

func TestBrokerBadTokenDenies(t *testing.T) {
	isolate(t)
	runID := testRunID(t, "r2")
	b, _ := New(runID, "P", t.TempDir(), []*Grant{{Pattern: marsh("echo", "x"), RunID: runID, Uses: 1}}, os.Getpid())
	defer b.Close()
	t.Setenv("COMMANDEM_CAP_SOCK", b.sock)
	t.Setenv("COMMANDEM_CAP_TOKEN", "not-the-token")
	var out, errw bytes.Buffer
	if _, err := Call([]string{"echo", "x"}, &out, &errw); err == nil {
		t.Error("a bad routing token must deny")
	}
}

// Design attack #7: no grant artifact exists on disk. After a run, the support
// dir holds only the socket dir (removed on Close) and the audit ledger --
// never a grant with its pattern/uses/deadline.
func TestBrokerNeverPersistsGrants(t *testing.T) {
	isolate(t)
	home := os.Getenv("COMMANDEM_HOME")
	runID := testRunID(t, "r3")
	b, _ := New(runID, "P", t.TempDir(), []*Grant{{Pattern: marsh("aws", "s3", "sync", "a", "b"), RunID: runID, Uses: 5, Deadline: time.Now().Add(time.Hour)}}, os.Getpid())
	b.Close()
	// Walk the support dir; no file may contain the pattern's tokens.
	found := false
	_ = filepath.Walk(home, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		data, _ := os.ReadFile(p)
		// The audit ledger legitimately names the pattern in a "minted" event;
		// that is a RECEIPT, not a grant artifact. What must NOT exist is the
		// uses/deadline counter state that could be forged/replayed.
		if bytes.Contains(data, []byte(`"uses"`)) || bytes.Contains(data, []byte(`"deadline"`)) ||
			bytes.Contains(data, []byte(`"BoundConfigHashes"`)) {
			found = true
		}
		return nil
	})
	if found {
		t.Error("grant counter/deadline state was persisted -- design attack #7 reopened")
	}
}

func TestUngrantableExecPublishesNonAuthorizingApproval(t *testing.T) {
	isolate(t)
	runID := testRunID(t, "run-page")
	b, err := New(runID, "Commandem", t.TempDir(), nil, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, kv := range b.Env() {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}

	argv := []string{"git", "push", "origin", "main", strings.Repeat("z", 300) + "UNPERSISTED_TAIL"}
	_, callErr := Call(argv, &bytes.Buffer{}, &bytes.Buffer{})
	if callErr == nil || !strings.Contains(callErr.Error(), "pending cap-") {
		t.Fatalf("ungranted call error = %v", callErr)
	}
	entries, err := approvals.List()
	if err != nil || len(entries) != 1 {
		t.Fatalf("approval entries = %+v, %v", entries, err)
	}
	e := entries[0]
	if e.Kind != "cap" || e.RunID != runID || e.Project != "Commandem" ||
		e.ArgvHash == "" || e.ExpiresAt.IsZero() {
		t.Fatalf("cap projection = %+v", e)
	}
	if e.Socket != b.sock || e.Nonce == "" || e.Nonce == b.token || e.Pattern != "" {
		t.Fatalf("projection lost safe decision routing or persisted exec authority: %+v", e)
	}
	if len(e.Preview) > pendingPreviewBytes+len("…") || strings.Contains(e.Preview, "UNPERSISTED_TAIL") {
		t.Fatalf("preview was not bounded: len=%d %q", len(e.Preview), e.Preview)
	}
	raw, err := os.ReadFile(filepath.Join(approvals.Dir(), e.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(b.token)) || bytes.Contains(raw, []byte(strings.Join(argv, "\x00"))) {
		t.Fatalf("approval file persisted broker authority or exact argv: %s", raw)
	}
	var persisted map[string]any
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"grant", "factor", "uses", "token", "signature"} {
		if _, ok := persisted[forbidden]; ok {
			t.Fatalf("approval file contains forbidden authority field %q: %s", forbidden, raw)
		}
	}

	// The same exact retry reuses the deterministic request instead of
	// creating a second card.
	_, _ = Call(argv, &bytes.Buffer{}, &bytes.Buffer{})
	entries, err = approvals.List()
	if err != nil || len(entries) != 1 || entries[0].ID != e.ID {
		t.Fatalf("retry duplicated request: %+v, %v", entries, err)
	}
	b.Close()
	if _, ok, err := approvals.Get(e.ID); err != nil || ok {
		t.Fatalf("broker close left pending card: ok=%v err=%v", ok, err)
	}
}

func sendBrokerDecision(t *testing.T, b *Broker, id, decision, nonce string) (bool, string) {
	t.Helper()
	var after uint64
	for _, progress := range b.RequestDiagnostics().Requests {
		after = max(after, progress.Sequence)
	}
	c, err := net.DialTimeout("unix", b.sock, time.Second)
	if err != nil {
		reportDecisionFailure(t, b, decisionFailureDial)
		t.Fatal(err)
	}
	defer c.Close()
	awaitBrokerDecisionDecode(t, b, after)
	return sendBrokerDecisionOnConnection(t, b, c, id, decision, nonce)
}

// These fixtures own one connection at a time. Observe that newly accepted
// request reaching decode before starting the unchanged one-second wire budget;
// the broker's production deadline still bounds peer/process snapshot work.
func awaitBrokerDecisionDecode(t *testing.T, b *Broker, after uint64) {
	t.Helper()
	deadline := time.Now().Add(requestPhaseDeadline)
	for {
		progress := b.RequestDiagnostics()
		if !progress.Enabled {
			t.Fatal("instrument_invalid: decision fixture needs broker diagnostics")
		}
		for _, request := range progress.Requests {
			if request.Sequence == after+1 && (request.Stage == "decode" || request.Stage == "action" || request.Stage == "write") {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("instrument_invalid: new decision request did not reach decode within its request-phase budget; content-free progress: %+v", progress)
		}
		time.Sleep(time.Millisecond)
	}
}

// Keep the same encoder/deadline path available to a deterministic closed-wire
// test. The ordinary helper still dials the real broker socket above.
func sendBrokerDecisionOnConnection(t *testing.T, b *Broker, c net.Conn, id, decision, nonce string) (bool, string) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(time.Second))
	if err := json.NewEncoder(c).Encode(request{
		Type: "decision", ID: id, Decision: decision, Nonce: nonce,
	}); err != nil {
		reportDecisionFailure(t, b, decisionFailureWrite)
		t.Fatal(err)
	}
	var ack struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(c).Decode(&ack); err != nil {
		reportDecisionFailure(t, b, decisionFailureRead)
		t.Fatalf("decision acknowledgement: %v; content-free progress: %+v", err, b.RequestDiagnostics())
	}
	return ack.OK, ack.Error
}

func TestPendingAllowNeedsCeremonyThenMintsExactSingleUseGrant(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	runID := testRunID(t, "run-allow")
	b := decisionBrokerForTest(t, runID, "Commandem", dir, os.Getpid())
	defer b.Close()
	argv := []string{"git", "push", "origin", "main"}
	p, err := b.publishPending(argv, b.now())
	if err != nil {
		t.Fatal(err)
	}
	e, ok, err := approvals.Get(p.ID)
	if err != nil || !ok {
		t.Fatalf("pending entry = %+v ok=%v err=%v", e, ok, err)
	}
	ceremonies := 0
	b.authorize = func(card Card) (*Grant, error) {
		ceremonies++
		if card.Pattern != strings.Join(argv, "\x00") || card.Uses != 1 || card.RunID != runID {
			t.Fatalf("ceremony card widened request: %+v", card)
		}
		return mkGrant(card, "touchid"), nil
	}
	allowed, detail := sendBrokerDecision(t, b, p.ID, "allow", e.Nonce)
	if !allowed || detail != "" || ceremonies != 1 {
		t.Fatalf("allow ack=%v detail=%q ceremonies=%d", allowed, detail, ceremonies)
	}
	if _, ok, _ := approvals.Get(p.ID); ok {
		t.Fatal("successful ceremony left the pending card on disk")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.grants) != 1 || b.grants[0].Uses != 1 || b.grants[0].Factor != "touchid" ||
		!b.grants[0].Deadline.Equal(p.ExpiresAt) ||
		!Match(b.grants[0].Pattern, argv) || Match(b.grants[0].Pattern, []string{"git", "push", "origin", "other"}) {
		t.Fatalf("minted grant = %+v", b.grants)
	}
}

func TestPendingDecisionDenyFailureAndStaleNonceFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name     string
		decision string
		nonce    string
		authErr  error
		wantOK   bool
		kept     bool
	}{
		{name: "deny", decision: "deny", wantOK: true},
		{name: "factor declined", decision: "allow", authErr: errors.New("declined")},
		{name: "stale nonce", decision: "allow", nonce: "wrong", kept: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			runID := testRunID(t, "run-"+tc.name)
			b := decisionBrokerForTest(t, runID, "Commandem", t.TempDir(), os.Getpid())
			defer b.Close()
			p, err := b.publishPending([]string{"git", "push", "origin", "main"}, b.now())
			if err != nil {
				t.Fatal(err)
			}
			e, _, _ := approvals.Get(p.ID)
			b.authorize = func(card Card) (*Grant, error) {
				if tc.authErr != nil {
					return nil, tc.authErr
				}
				return mkGrant(card, "touchid"), nil
			}
			nonce := e.Nonce
			if tc.nonce != "" {
				nonce = tc.nonce
			}
			got, _ := sendBrokerDecision(t, b, p.ID, tc.decision, nonce)
			if got != tc.wantOK {
				t.Fatalf("decision ok=%v, want %v", got, tc.wantOK)
			}
			_, kept, _ := approvals.Get(p.ID)
			if kept != tc.kept {
				t.Fatalf("pending kept=%v, want %v", kept, tc.kept)
			}
			b.mu.Lock()
			grantCount := len(b.grants)
			b.mu.Unlock()
			if grantCount != 0 {
				t.Fatalf("failed decision minted %d grant(s)", grantCount)
			}
		})
	}
}

// This uses the existing real-socket helper and compiles before any phase-wait
// treatment. The optional injection is provided only by a private Go overlay;
// ordinary package tests never delay production or invoke a biometric prompt.
func TestPendingDecisionPhaseBudgetBoundaries(t *testing.T) {
	phase := os.Getenv("COMMANDEM_TEST_BROKER_PHASE")
	if phase != "" && phase != "snapshot" && phase != "action" && phase != "stale_nonce" {
		t.Fatal("instrument_invalid: unknown private broker phase")
	}
	for _, tc := range []struct {
		name         string
		decision     string
		wrongNonce   bool
		declined     bool
		wantOK       bool
		wantPending  bool
		wantGrants   int
		wantCeremony int32
	}{
		{name: "allow", decision: "allow", wantOK: true, wantGrants: 1, wantCeremony: 1},
		{name: "deny", decision: "deny", wantOK: true},
		{name: "factor_declined", decision: "allow", declined: true, wantCeremony: 1},
		{name: "stale_nonce", decision: "allow", wrongNonce: true, wantPending: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			runID := testRunID(t, "phase-budget")
			b := decisionBrokerForTest(t, runID, "PhaseFixture", t.TempDir(), os.Getpid())
			t.Cleanup(b.Close)
			if phase != "" {
				trace := filepath.Join(t.TempDir(), "phase-events.jsonl")
				t.Setenv("COMMANDEM_TEST_BROKER_TRACE", trace)
				t.Cleanup(func() { verifyBrokerPhaseInjection(t, b, phase, trace) })
			}
			argv := []string{"git", "push", "origin", "main"}
			pending, err := b.publishPending(argv, b.now())
			if err != nil {
				t.Fatal(err)
			}
			entry, found, err := approvals.Get(pending.ID)
			if err != nil || !found {
				t.Fatal("instrument_invalid: pending fixture was not delivered")
			}
			var ceremonies atomic.Int32
			b.authorize = func(card Card) (*Grant, error) {
				ceremonies.Add(1)
				if card.Pattern != strings.Join(argv, "\x00") || card.Uses != 1 || card.RunID != runID {
					return nil, errors.New("instrument_invalid: ceremony request changed")
				}
				if tc.declined {
					return nil, errors.New("fixture factor declined")
				}
				return mkGrant(card, "touchid"), nil
			}
			nonce := entry.Nonce
			if tc.wrongNonce {
				nonce = "wrong"
			}
			t.Logf("phase_request: decision=%s wrong_nonce=%v injected_phase=%s", tc.decision, tc.wrongNonce, phase)
			ack, detail := sendBrokerDecision(t, b, pending.ID, tc.decision, nonce)
			_, kept, pendingErr := approvals.Get(pending.ID)
			b.mu.Lock()
			grants := append([]*Grant(nil), b.grants...)
			b.mu.Unlock()
			t.Logf("phase_outcome: ack=%v pending=%v grants=%d ceremonies=%d progress=%+v", ack, kept, len(grants), ceremonies.Load(), b.RequestDiagnostics())
			if ack != tc.wantOK || kept != tc.wantPending || len(grants) != tc.wantGrants ||
				ceremonies.Load() != tc.wantCeremony || pendingErr != nil {
				t.Errorf("decision boundary: ack=%v pending=%v grants=%d ceremonies=%d; want %v/%v/%d/%d", ack, kept, len(grants), ceremonies.Load(), tc.wantOK, tc.wantPending, tc.wantGrants, tc.wantCeremony)
			}
			if tc.wantOK && detail != "" {
				t.Error("successful decision carried an unexpected diagnostic")
			}
			if len(grants) == 1 && (grants[0].Uses != 1 || grants[0].Factor != "touchid" ||
				!grants[0].Deadline.Equal(pending.ExpiresAt) || !Match(grants[0].Pattern, argv) ||
				Match(grants[0].Pattern, []string{"git", "push", "origin", "other"})) {
				t.Error("decision boundary: minted grant was not exact and single-use")
			}
		})
	}
}

// An injection marker alone is not delivery proof: require its matching end
// and a completed real broker request. The log contract is content-free.
func verifyBrokerPhaseInjection(t *testing.T, b *Broker, phase, path string) {
	t.Helper()
	type event struct {
		Phase           string `json:"phase"`
		Edge            string `json:"edge"`
		RequestedMicros int64  `json:"requested_us"`
		ElapsedMicros   int64  `json:"elapsed_us"`
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		raw, err := os.ReadFile(path)
		var events []event
		if err == nil && len(raw) <= 4096 {
			for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
				var e event
				if json.Unmarshal(line, &e) != nil {
					events = nil
					break
				}
				events = append(events, e)
			}
		}
		progress := b.RequestDiagnostics()
		finished := len(progress.Requests) == 1 && progress.Requests[0].Finished && progress.Dropped == 0
		delivered := len(events) == 2 && events[0].Phase == phase && events[0].Edge == "begin" &&
			events[0].RequestedMicros == 1200000 && events[1].Phase == phase && events[1].Edge == "end" &&
			events[1].RequestedMicros == 1200000 && events[1].ElapsedMicros >= 1100000
		if phase == "stale_nonce" {
			delivered = len(events) == 1 && events[0].Phase == phase && events[0].Edge == "mutation_applied"
		}
		if delivered && finished {
			t.Logf("phase_injection_delivered: phase=%s events=%+v progress=%+v", phase, events, progress)
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("instrument_invalid: phase=%s delivered=%v finished=%v events=%+v progress=%+v", phase, delivered, finished, events, progress)
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func TestPendingDecisionExpiryFailsClosedAndRemovesCard(t *testing.T) {
	isolate(t)
	runID := testRunID(t, "run-expire")
	b := decisionBrokerForTest(t, runID, "Commandem", t.TempDir(), os.Getpid())
	defer b.Close()
	now := time.Date(2026, 9, 26, 8, 0, 0, 0, time.UTC)
	b.now = func() time.Time { return now }
	p, err := b.publishPending([]string{"git", "push", "origin", "main"}, now)
	if err != nil {
		t.Fatal(err)
	}
	e, _, _ := approvals.Get(p.ID)
	now = p.ExpiresAt
	ok, detail := sendBrokerDecision(t, b, p.ID, "allow", e.Nonce)
	if ok || !strings.Contains(detail, "stale, expired") {
		t.Fatalf("expired decision ok=%v detail=%q", ok, detail)
	}
	if _, exists, _ := approvals.Get(p.ID); exists {
		t.Fatal("expired decision left the card visible")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.grants) != 0 {
		t.Fatalf("expired decision minted grants: %+v", b.grants)
	}
}

func TestPendingPageCooldownBudgetAndExactRetry(t *testing.T) {
	isolate(t)
	runID := testRunID(t, "run-budget")
	b, err := New(runID, "Commandem", t.TempDir(), nil, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	// approvals.List reconciles expiry against the real wall clock. Keep this
	// broker clock relative to the test run so the cards do not begin expiring
	// once the calendar passes a fixed fixture timestamp.
	now := time.Now().UTC().Truncate(time.Second)
	b.now = func() time.Time { return now }

	first := []string{"git", "push", "origin", "main"}
	p1, err := b.publishPending(first, now)
	if err != nil {
		t.Fatal(err)
	}
	// An exact retry returns the existing card and spends neither another page
	// nor the cooldown. This is the normal agent retry while an owner decides.
	again, err := b.publishPending(first, now.Add(time.Second))
	if err != nil || again.ID != p1.ID || b.pageCount != 1 {
		t.Fatalf("exact retry = %+v err=%v pages=%d", again, err, b.pageCount)
	}
	if _, err := b.publishPending([]string{"git", "push", "origin", "release"}, now.Add(time.Second)); err == nil || !strings.Contains(err.Error(), "cooldown active") {
		t.Fatalf("distinct request inside cooldown = %v", err)
	}

	now = now.Add(defaultPageCooldown)
	if _, err := b.publishPending([]string{"git", "push", "origin", "release"}, now); err != nil {
		t.Fatal(err)
	}
	now = now.Add(defaultPageCooldown)
	if _, err := b.publishPending([]string{"git", "push", "origin", "stable"}, now); err != nil {
		t.Fatal(err)
	}
	now = now.Add(defaultPageCooldown)
	if _, err := b.publishPending([]string{"git", "push", "origin", "fourth"}, now); err == nil || !strings.Contains(err.Error(), "page budget exhausted (3 per run)") {
		t.Fatalf("fourth page = %v", err)
	}
	entries, err := approvals.List()
	if err != nil || len(entries) != defaultPageBudget {
		t.Fatalf("visible pages = %d, want %d (err=%v)", len(entries), defaultPageBudget, err)
	}
}

func TestDriftExhaustsGrantAndRepagesImmediately(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	input := filepath.Join(dir, "config")
	if err := os.WriteFile(input, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	argv := []string{"git", "push", "origin", "main"}
	runID := testRunID(t, "run-drift")
	g := &Grant{
		Pattern: strings.Join(argv, "\x00"), RunID: runID, WorkDir: dir,
		Uses: 1, Factor: "touchid", BoundConfigHashes: SampleInputs(dir, input),
	}
	b, err := New(runID, "Commandem", dir, []*Grant{g}, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, kv := range b.Env() {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}
	if err := os.WriteFile(input, []byte("after"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, callErr := Call(argv, &bytes.Buffer{}, &bytes.Buffer{})
	if callErr == nil || !strings.Contains(callErr.Error(), "config drift since approval") ||
		!strings.Contains(callErr.Error(), "pending cap-") {
		t.Fatalf("drift call = %v", callErr)
	}
	if g.Uses != 0 {
		t.Fatalf("drifted grant retained %d use(s)", g.Uses)
	}
	entries, err := approvals.List()
	if err != nil || len(entries) != 1 || entries[0].Kind != "cap" {
		t.Fatalf("drift re-page entries = %+v err=%v", entries, err)
	}
}

func TestPagedGrantExecutesOnceEndToEnd(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	runID := testRunID(t, "run-once")
	remote := filepath.Join(t.TempDir(), "remote.git")
	runGit := func(workdir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = workdir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit(dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "proof.txt"), []byte("one use\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(dir, "add", "proof.txt")
	runGit(dir, "-c", "user.name=Commandem Test", "-c", "user.email=test@users.noreply.github.com", "commit", "-qm", "proof")
	runGit(t.TempDir(), "init", "--bare", "-q", remote)

	b := decisionBrokerForTest(t, runID, "Commandem", dir, os.Getpid())
	defer b.Close()
	for _, kv := range b.Env() {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}
	// The page cooldown is irrelevant to this one-use assertion. Disable it on
	// this test broker instead of racing a mutable fake clock against the socket
	// server's final audit event.
	b.mu.Lock()
	b.pageCooldown = 0
	b.mu.Unlock()
	argv := []string{"git", "push", remote, "HEAD:refs/heads/main"}
	if _, err := Call(argv, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "pending cap-") {
		t.Fatalf("initial ungranted call = %v", err)
	}
	entries, _ := approvals.List()
	if len(entries) != 1 {
		t.Fatalf("initial page entries = %+v", entries)
	}
	b.authorize = func(card Card) (*Grant, error) { return mkGrant(card, "touchid"), nil }
	if ok, detail := sendBrokerDecision(t, b, entries[0].ID, "allow", entries[0].Nonce); !ok {
		t.Fatalf("allow detail = %q", detail)
	}
	var out, errw bytes.Buffer
	if exit, err := Call(argv, &out, &errw); err != nil || exit != 0 {
		t.Fatalf("approved retry exit=%d err=%v stdout=%q stderr=%q", exit, err, out.String(), errw.String())
	}
	// A second execution cannot reuse the exhausted grant and returns to the
	// approval path instead.
	if _, err := Call(argv, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "pending cap-") {
		t.Fatalf("second execution reused one-use grant: %v", err)
	}
}

func TestRoutingAndExecutionTokensAreNotInterchangeable(t *testing.T) {
	isolate(t)
	runID := testRunID(t, "run-hostile")
	b := decisionBrokerForTest(t, runID, "Commandem", t.TempDir(), os.Getpid())
	defer b.Close()
	p, err := b.publishPending([]string{"git", "push", "origin", "main"}, b.now())
	if err != nil {
		t.Fatal(err)
	}
	e, _, _ := approvals.Get(p.ID)
	if ok, _ := sendBrokerDecision(t, b, p.ID, "allow", b.token); ok {
		t.Fatal("the child-visible broker token authorized a human decision")
	}
	t.Setenv("COMMANDEM_CAP_SOCK", b.sock)
	t.Setenv("COMMANDEM_CAP_TOKEN", e.Nonce)
	if _, err := Call(p.Argv, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "bad broker token") {
		t.Fatalf("decision routing nonce worked as an execution token: %v", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.grants) != 0 {
		t.Fatalf("hostile token swaps minted grants: %+v", b.grants)
	}
}

// brokerForExec starts a broker whose seeded grant allows exactly `pwd`.
func brokerForExec(t *testing.T, workDir, grantWorkDir string) *Broker {
	t.Helper()
	runID := testRunID(t, "run-dir")
	g := &Grant{Pattern: marsh("pwd"), RunID: runID, WorkDir: grantWorkDir, Uses: 5, Factor: "passphrase"}
	b, err := New(runID, "P", workDir, []*Grant{g}, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	for _, kv := range b.Env() {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}
	return b
}

// The approved workDir, not the broker process's cwd, is where a brokered
// command runs (trigger: the approval card shows workDir but execMediated never
// set cmd.Dir).
func TestBrokeredExecRunsInApprovedWorkDir(t *testing.T) {
	isolate(t)
	approved := t.TempDir()
	elsewhere := t.TempDir()
	t.Chdir(elsewhere) // the broker process's own cwd must NOT be used
	brokerForExec(t, approved, approved)
	var out, errw bytes.Buffer
	exit, err := Call([]string{"pwd"}, &out, &errw)
	if err != nil || exit != 0 {
		t.Fatalf("exit=%d err=%v stderr=%q", exit, err, errw.String())
	}
	want, _ := filepath.EvalSymlinks(approved)
	got, _ := filepath.EvalSymlinks(strings.TrimSpace(out.String()))
	if got != want {
		t.Fatalf("brokered command ran in %q, want approved workDir %q (test cwd %q)", got, want, elsewhere)
	}
}

// A workDir that is empty, gone, not a directory, or different from the one the
// grant was approved for is refused (audited) rather than run in the broker's cwd.
func TestBrokeredExecRefusesUnusableWorkDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "afile")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	cases := []struct{ name, work, grant, want string }{
		{"empty", "", "", "work directory"},
		{"missing", gone, gone, "no longer exists"},
		{"not a dir", file, file, "not a directory"},
		{"mismatch", t.TempDir(), t.TempDir(), "differs from the approved"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			isolate(t)
			t.Chdir(t.TempDir())
			b := brokerForExec(t, c.work, c.grant)
			var out bytes.Buffer
			_, err := Call([]string{"pwd"}, &out, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want containing %q (out %q)", err, c.want, out.String())
			}
			if out.Len() != 0 {
				t.Fatalf("command ran despite refusal: %q", out.String())
			}
			b.mu.Lock()
			uses := b.grants[0].Uses
			b.mu.Unlock()
			if uses != 5 {
				t.Fatalf("refused call consumed a use: %d left", uses)
			}
		})
	}
}

// A worktree (.git is a FILE) runs in the worktree dir itself.
func TestBrokeredExecRunsInWorktree(t *testing.T) {
	isolate(t)
	main := t.TempDir()
	wt := filepath.Join(t.TempDir(), "wt")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@users.noreply.github.com"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git(main, "init", "-q")
	git(main, "commit", "-q", "--allow-empty", "-m", "x")
	git(main, "worktree", "add", "-q", "--detach", wt)
	t.Chdir(main)
	brokerForExec(t, wt, wt)
	var out bytes.Buffer
	if exit, err := Call([]string{"pwd"}, &out, &bytes.Buffer{}); err != nil || exit != 0 {
		t.Fatalf("exit=%d err=%v", exit, err)
	}
	want, _ := filepath.EvalSymlinks(wt)
	got, _ := filepath.EvalSymlinks(strings.TrimSpace(out.String()))
	if got != want {
		t.Fatalf("ran in %q, want worktree %q", got, want)
	}
}
