package capbroker

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	g := &Grant{Pattern: marsh("touch", marker), RunID: "rl", Uses: 5}
	b, err := New("rl", "P", t.TempDir(), []*Grant{g}, 999999) // non-ancestor supervisor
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
	t.Setenv("COMMANDEM_HOME", t.TempDir())
}

// The broker's end-to-end: an authorized argv runs (mediated) and streams
// output; an unauthorized one denies; the token gates; nothing persists.
func TestBrokerAuthorizedExecAndDeny(t *testing.T) {
	isolate(t)
	// A grant for exactly `echo hello` (a harmless stand-in for a floor cmd).
	g := &Grant{Pattern: marsh("echo", "hello"), RunID: "r1", Uses: 2, Factor: "passphrase"}
	b, err := New("r1", "P", t.TempDir(), []*Grant{g}, os.Getpid()) // test process is its own supervisor -> lineage admits self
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
	b, _ := New("r2", "P", t.TempDir(), []*Grant{{Pattern: marsh("echo", "x"), RunID: "r2", Uses: 1}}, os.Getpid())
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
	b, _ := New("r3", "P", t.TempDir(), []*Grant{{Pattern: marsh("aws", "s3", "sync", "a", "b"), RunID: "r3", Uses: 5, Deadline: time.Now().Add(time.Hour)}}, os.Getpid())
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
	b, err := New("run-page", "Commandem", t.TempDir(), nil, os.Getpid())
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
	if e.Kind != "cap" || e.RunID != "run-page" || e.Project != "Commandem" ||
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
	c, err := net.DialTimeout("unix", b.sock, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Second))
	if err := json.NewEncoder(c).Encode(request{
		Type: "decision", ID: id, Decision: decision, Nonce: nonce,
	}); err != nil {
		t.Fatal(err)
	}
	var ack struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(c).Decode(&ack); err != nil {
		t.Fatal(err)
	}
	return ack.OK, ack.Error
}

func TestPendingAllowNeedsCeremonyThenMintsExactSingleUseGrant(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	b, err := New("run-allow", "Commandem", dir, nil, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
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
		if card.Pattern != strings.Join(argv, "\x00") || card.Uses != 1 || card.RunID != "run-allow" {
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
			b, err := New("run-"+tc.name, "Commandem", t.TempDir(), nil, os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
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

func TestPendingDecisionExpiryFailsClosedAndRemovesCard(t *testing.T) {
	isolate(t)
	b, err := New("run-expire", "Commandem", t.TempDir(), nil, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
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
