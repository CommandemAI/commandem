package squadron

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The native tab preference key may separate a project and tab ID with SOH.
const originTabSeparator = '\x01'

// OriginChatMove records the previous and new routes for a change of origin.
type OriginChatMove struct {
	FromAddress string `json:"from_address,omitempty"`
	FromTab     string `json:"from_tab,omitempty"`
	ToTab       string `json:"to_tab"`
	ToLabel     string `json:"to_label"`
}

// RebindOrigin changes the authoritative stable chat route. Invoke it in
// Store.Update so a move and its previous-route notice commit together.
func (s *Squadron) RebindOrigin(tab, label, address string, now time.Time) error {
	if s.Closed() {
		return ErrClosed
	}
	if tab == "" || !validOriginRoute(tab, true) {
		return errors.New("invalid stable origin chat key")
	}
	if !validOriginRoute(address, false) {
		return errors.New("invalid origin chat address")
	}
	if !validOriginText(label) {
		return errors.New("invalid origin chat label")
	}
	if s.OriginChatTab == tab {
		return nil
	}
	if s.OriginChatTab == "" && s.OriginChat != "" && s.OriginChat == address {
		return s.UpgradeOrigin(address, tab)
	}
	fromAddress, fromTab := s.OriginChat, s.OriginChatTab
	s.OriginChat, s.OriginChatTab = address, tab
	if fromAddress == "" && fromTab == "" {
		return nil
	}

	label = truncate(strings.TrimSpace(label), MaxReasonBytes)
	if label == "" {
		label = "the selected chat"
	}
	move := &OriginChatMove{ToTab: tab, ToLabel: label}
	// A legacy record may have accepted values that cannot safely route an
	// update. Preserve exact identities on the notice only if they are valid.
	if validOriginRoute(fromAddress, false) {
		move.FromAddress = fromAddress
	}
	if validOriginRoute(fromTab, true) {
		move.FromTab = fromTab
	}
	s.AddEvent(now, EventOriginChatMove, "", "Squadron updates moved to "+label+".")
	s.Events[len(s.Events)-1].OriginMove = move
	return nil
}

// UpgradeOrigin adds a stable key on a safe write from the exact legacy
// origin address, without emitting a move. Existing stable routes win.
func (s *Squadron) UpgradeOrigin(address, tab string) error {
	if s.OriginChatTab != "" || address == "" || tab == "" || s.OriginChat != address {
		return nil
	}
	if s.Closed() {
		return ErrClosed
	}
	if !validOriginRoute(tab, true) {
		return errors.New("invalid stable origin chat key")
	}
	if !validOriginRoute(address, false) {
		return errors.New("invalid origin chat address")
	}
	s.OriginChatTab = tab
	return nil
}

func validOriginRoute(value string, tab bool) bool {
	if len(value) > maxFieldBytes {
		return false
	}
	if tab {
		// A stable tab key is project + one or more \x01-separated parts
		// (a secondary-pane chat has two separators); every part must be
		// non-empty and free of control characters.
		for _, part := range strings.Split(value, string(originTabSeparator)) {
			if part == "" || !validOriginText(part) {
				return false
			}
		}
		return true
	}
	return validOriginText(value)
}

func validOriginText(value string) bool {
	return utf8.ValidString(value) && strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	}) == -1
}
