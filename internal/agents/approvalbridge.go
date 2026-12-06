package agents

// providerApprovalBridge mirrors resume-per-turn provider approval events into
// the cross-process approvals registry. The provider adapter's in-memory
// decision channel remains authoritative: registry work is only queued beside
// the chat event, and every registry failure is ignored. This lets
// the mobile/inbox surfaces answer Codex, Gemini, local, and API-profile cards
// without making their normal in-pane approval path depend on disk or sockets.

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
)

type providerApprovalOp struct {
	event ChatEvent
	nonce string
}

type providerApprovalBridge struct {
	project    string
	incognito  bool
	expires    time.Duration
	decisions  chan<- decisionLine
	dir        string
	sock       string
	ln         net.Listener
	ops        chan providerApprovalOp
	workerDone chan struct{}

	mu     sync.Mutex
	nonces map[string]string
	seen   map[string]struct{}
	closed bool
	once   sync.Once
	// persistErr holds the last failed target write, for the caller to disclose.
	persistErr atomic.Value
}

func newProviderApprovalBridge(project string, incognito bool, timeout time.Duration,
	decisions chan<- decisionLine) (*providerApprovalBridge, error) {
	if timeout <= 0 {
		timeout = permTimeout
	}
	// Unix-domain paths are capped at roughly 104 bytes on macOS. Keep both
	// components deliberately short because TMPDIR itself is already long.
	dir, err := os.MkdirTemp("", "cpab")
	if err != nil {
		return nil, err
	}
	sock := filepath.Join(dir, "s")
	if len(sock) > 100 {
		_ = os.RemoveAll(dir)
		return nil, errors.New("provider approval socket path too long")
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	b := &providerApprovalBridge{
		project: project, incognito: incognito, expires: timeout, decisions: decisions,
		dir: dir, sock: sock, ln: ln, ops: make(chan providerApprovalOp, 64),
		workerDone: make(chan struct{}), nonces: map[string]string{}, seen: map[string]struct{}{},
	}
	go b.work()
	go b.serve()
	return b, nil
}

// observe is intentionally non-blocking: it only updates in-memory routing and
// queues best-effort disk work, so calling it next to the ChatEvent emit cannot
// make the provider's decision path depend on registry I/O.
func (b *providerApprovalBridge) observe(event ChatEvent) {
	// MCP forms require typed content and explicit Cancel; the generic grant
	// registry cannot represent them. Their in-pane decision remains authoritative.
	if b == nil || event.Elicitation != nil || event.ConfirmID == "" ||
		(event.Event != "confirm" && event.Event != "confirm_resolved") {
		return
	}
	op := providerApprovalOp{event: event}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	if event.Event == "confirm" {
		op.nonce = randomNonce()
		b.nonces[event.ConfirmID] = op.nonce
		b.seen[event.ConfirmID] = struct{}{}
		b.mu.Unlock()
		// Persist the canonical target BEFORE the caller shows the card
		// (m-88c1f9a0): a notification Allow that arrives first must find it.
		// A failed write is reported, never silently dropped.
		if err := approvals.Write(b.entryFor(op)); err != nil {
			b.persistErr.Store(err.Error())
		}
		return
	} else {
		if _, mirrored := b.seen[event.ConfirmID]; !mirrored {
			b.mu.Unlock()
			return
		}
		delete(b.nonces, event.ConfirmID)
	}
	select {
	case b.ops <- op:
	default:
		// Provider adapters cap pending approvals below this queue's capacity.
		// If that invariant ever changes, drop the mirror rather than delaying
		// the live approval path; close still removes any prior registry entry.
		delete(b.nonces, event.ConfirmID)
	}
	b.mu.Unlock()
}

func (b *providerApprovalBridge) work() {
	defer close(b.workerDone)
	for op := range b.ops {
		if op.event.Event == "confirm_resolved" {
			approvals.Remove(op.event.ConfirmID)
			continue
		}
		_ = approvals.Write(b.entryFor(op))
	}
}

// entryFor builds the registry entry that lets a remote surface (notification,
// inbox, phone) answer this card through the bridge socket.
func (b *providerApprovalBridge) entryFor(op providerApprovalOp) approvals.Entry {
	{
		kind := "gate"
		switch {
		case op.event.PolicyAsk:
			kind = "ask"
		case op.event.Floor:
			kind = "override"
		case op.event.Elevated:
			kind = "elevated"
		}
		entry := approvals.Entry{
			ID: op.event.ConfirmID, Project: b.project, Tool: op.event.Tool,
			Preview: op.event.ToolInput, Diff: op.event.Diff, Socket: b.sock,
			Nonce: op.nonce, Pattern: op.event.Pattern, Kind: kind,
			ApprovalSource: op.event.ApprovalSource, ApprovalReason: op.event.ApprovalReason,
			ExpiresAt: time.Now().Add(b.expires), PreferenceKey: approvalPreferenceKey(),
		}
		if b.incognito {
			entry.ArgsHash = HashToolArgs(entry.Preview)
			entry.Preview, entry.Diff, entry.Pattern = "", "", ""
			entry.Incognito = true
		}
		return entry
	}
}

func (b *providerApprovalBridge) serve() {
	for {
		conn, err := b.ln.Accept()
		if err != nil {
			return
		}
		go b.handleDecision(conn)
	}
}

func (b *providerApprovalBridge) handleDecision(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}
	var request struct {
		Type, ID, Decision, Reason, Nonce, Scope, Pattern, Source string
	}
	ok := json.Unmarshal(line, &request) == nil && request.Type == "decision" &&
		(request.Decision == "allow" || request.Decision == "deny")
	if ok {
		b.mu.Lock()
		want, pending := b.nonces[request.ID]
		closed := b.closed
		b.mu.Unlock()
		ok = pending && !closed &&
			(request.Decision == "deny" || (want != "" && request.Nonce == want))
	}
	if ok {
		decision := decisionLine{ConfirmID: request.ID, Decision: request.Decision,
			Reason: request.Reason, Scope: request.Scope, Pattern: request.Pattern, Source: request.Source}
		select {
		case b.decisions <- decision:
		default:
			ok = false
		}
	}
	response, _ := json.Marshal(map[string]any{"ok": ok})
	_, _ = conn.Write(append(response, '\n'))
}

func (b *providerApprovalBridge) close() {
	if b == nil {
		return
	}
	b.once.Do(func() {
		b.mu.Lock()
		b.closed = true
		ids := make([]string, 0, len(b.seen))
		for id := range b.seen {
			ids = append(ids, id)
		}
		b.nonces = map[string]string{}
		b.seen = map[string]struct{}{}
		b.mu.Unlock()
		_ = b.ln.Close()
		close(b.ops)
		<-b.workerDone
		for _, id := range ids {
			approvals.Remove(id)
		}
		_ = os.RemoveAll(b.dir)
	})
}

// takePersistError returns and clears the last failed target write.
func (b *providerApprovalBridge) takePersistError() string {
	if b == nil {
		return ""
	}
	if v, ok := b.persistErr.Swap("").(string); ok {
		return v
	}
	return ""
}
