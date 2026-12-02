package capbroker

import (
	"errors"
	"strings"
	"testing"
)

// A platform without a peer implementation (the shipped peer_other.go stub
// returns errNoPeer) must refuse the peer, never skip the lineage check.
func TestPeerDenyReasonUnsupportedPlatformFailsClosed(t *testing.T) {
	for name, c := range map[string]struct{ pidErr, tblErr error }{
		"pid":   {errNoPeer, nil},
		"table": {nil, errNoPeer},
		"both":  {errNoPeer, errNoPeer},
	} {
		got := peerDenyReason(0, c.pidErr, nil, c.tblErr, 100)
		if got == "" {
			t.Errorf("%s: unsupported platform admitted the peer (fail open)", name)
		}
		if !strings.Contains(got, "not supported on this platform") {
			t.Errorf("%s: reason %q is not self-describing", name, got)
		}
	}
}

func TestPeerDenyReasonAdmitsOnlyVerifiedLineage(t *testing.T) {
	tbl := map[int]int{200: 100, 100: 1}
	if r := peerDenyReason(200, nil, tbl, nil, 100); r != "" {
		t.Errorf("verified descendant refused: %s", r)
	}
	if peerDenyReason(200, nil, tbl, nil, 999) == "" {
		t.Error("non-descendant admitted")
	}
	if peerDenyReason(0, nil, tbl, nil, 100) == "" || peerDenyReason(200, errors.New("x"), tbl, nil, 100) == "" {
		t.Error("unreadable peer admitted")
	}
}
