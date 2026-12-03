package agents

import (
	"sync"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// acpPeerImages owns the publication for one negotiated peer. The scanner
// can detect EOF while the chat is idle. Serialize its revoke against initial
// publication so a connection cannot publish true after it has disconnected.
type acpPeerImages struct {
	mu       sync.Mutex
	emit     func(ChatEvent)
	provider string
	account  string
	session  string
	enabled  bool
	ended    bool
}

func newACPPeerImages(provider, account string, emit func(ChatEvent)) *acpPeerImages {
	if emit == nil {
		return nil
	}
	if account == "" {
		account = agentaccount.DefaultName
	}
	return &acpPeerImages{emit: emit, provider: provider, account: account}
}

func (c *acpPeerImages) publish(session string, enabled bool) {
	if c == nil || session == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session != "" {
		return // A reused peer already declared this session's capability.
	}
	c.session = session
	c.enabled = enabled && !c.ended
	c.send(c.enabled)
}

func (c *acpPeerImages) revoke() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ended = true
	if c.enabled {
		c.enabled = false
		c.send(false)
	}
}

func (c *acpPeerImages) send(enabled bool) {
	c.emit(ChatEvent{
		Event: "capabilities", Ts: nowRFC(), ImagesAvailable: &enabled,
		Session: c.session, Provider: c.provider, Account: c.account,
	})
}
