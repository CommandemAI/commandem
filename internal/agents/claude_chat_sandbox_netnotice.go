package agents

import (
	"strings"
	"sync"
)

// netDenialSink turns refused egress hosts into one chat notice per host
// (sandbox review 2026-12-09, finding 5). Before, a refusal only wrote an
// audit row and the chat saw a bare connection error. The proxy can refuse
// before the chat has an emitter, so early denials are buffered until attach.
// A denial is a disclosed one-line reason, never an approval card.
type netDenialSink struct {
	mu      sync.Mutex
	seen    map[string]bool
	pending []string
	emit    func(string)
}

func newNetDenialSink() *netDenialSink { return &netDenialSink{seen: map[string]bool{}} }

// claudeChatDenialNotice is the one-line disclosed reason for a refused host.
func claudeChatDenialNotice(host string) string {
	return "Network: the sandbox refused a connection to " + host + " (not on this chat's allow list)."
}

// deny records one refused host; repeats of a host are dropped.
func (s *netDenialSink) deny(host string) {
	if s == nil || host == "" {
		return
	}
	s.mu.Lock()
	if s.seen[host] {
		s.mu.Unlock()
		return
	}
	s.seen[host] = true
	emit := s.emit
	if emit == nil {
		s.pending = append(s.pending, host)
	}
	s.mu.Unlock()
	if emit != nil {
		emit(claudeChatDenialNotice(host))
	}
}

// attach starts delivering notices, first the buffered ones.
func (s *netDenialSink) attach(emit func(string)) {
	if s == nil || emit == nil {
		return
	}
	s.mu.Lock()
	pending := s.pending
	s.pending, s.emit = nil, emit
	s.mu.Unlock()
	for _, host := range pending {
		emit(claudeChatDenialNotice(host))
	}
}

// claudeChatSupportNotice says what the support-folder grant exposes
// (finding 6): the lane stores by name, and what stays out of reach.
func claudeChatSupportNotice(p claudeChatSandbox) string {
	if len(p.supportStores) == 0 {
		return "Commandem support folder: not writable."
	}
	return "Commandem support folder: writable only for the lane stores (" + strings.Join(p.supportStores, ", ") +
		"); policy, settings, approvals, agent accounts and other accounts' homes stay unwritable."
}
