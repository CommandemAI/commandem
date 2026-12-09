// Package proxyaddr decides which client address a request came from when
// a server may sit behind a reverse proxy or a local tunnel. The account
// service and the team server share it, so their rules cannot drift.
//
// The rule: without a proxy, the client is the TCP peer and every
// forwarding header is ignored. Behind a proxy, the one configured header
// is believed only when the peer is a trusted proxy: a loopback address
// (a tunnel such as cloudflared on the same host), or an address inside a
// configured trusted network (a platform proxy on another host). The header
// must hold exactly one address with no zone. Anything else gives the zero
// address, which callers refuse rather than key on.
package proxyaddr

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Rule says how to find a request's client address.
type Rule struct {
	BehindProxy bool
	Header      string
	// Trusted lists proxy networks, besides loopback, whose Header value is
	// believed. Empty means loopback only.
	Trusted []netip.Prefix
}

// Peer is the TCP peer address of r.
func Peer(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, _ := netip.ParseAddr(host)
	return peer
}

// Client returns r's client address under the rule, or the zero address
// when a proxy is configured but r did not come through a trusted one with
// exactly one usable address in the header.
func (rule Rule) Client(r *http.Request) netip.Addr {
	peer := Peer(r)
	if !rule.BehindProxy {
		return peer
	}
	values := r.Header.Values(rule.Header)
	if !rule.TrustsPeer(peer) || len(values) != 1 {
		return netip.Addr{}
	}
	addr, _ := netip.ParseAddr(strings.TrimSpace(values[0]))
	if addr.Zone() != "" {
		return netip.Addr{}
	}
	return addr.Unmap()
}

// TrustsPeer reports whether peer is a proxy whose header is believed: a
// loopback address, or one inside a trusted network.
func (rule Rule) TrustsPeer(peer netip.Addr) bool {
	peer = peer.Unmap()
	if peer.IsLoopback() {
		return true
	}
	for _, network := range rule.Trusted {
		if network.Contains(peer) {
			return true
		}
	}
	return false
}

// ParseTrusted reads trusted proxy networks: CIDR prefixes or single
// addresses. Empty entries are skipped. A network that covers every address
// is refused, since it would believe a header from anyone.
func ParseTrusted(entries []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		var network netip.Prefix
		if strings.Contains(entry, "/") {
			p, err := netip.ParsePrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("trusted proxy %q is not an address or a network such as 10.0.0.0/8", raw)
			}
			network = p.Masked()
		} else {
			addr, err := netip.ParseAddr(entry)
			if err != nil || addr.Zone() != "" {
				return nil, fmt.Errorf("trusted proxy %q is not an address or a network such as 10.0.0.0/8", raw)
			}
			addr = addr.Unmap()
			network = netip.PrefixFrom(addr, addr.BitLen())
		}
		if network.Addr().Is4In6() && network.Bits() >= 96 {
			// Only a prefix of /96 or longer keeps the whole mapped marker.
			network = netip.PrefixFrom(network.Addr().Unmap(), network.Bits()-96)
		}
		// Checked after unmapping: ::ffff:0.0.0.0/96 is 0.0.0.0/0.
		if network.Bits() == 0 {
			return nil, fmt.Errorf("trusted proxy %q covers every address; name your proxy's own network", raw)
		}
		out = append(out, network)
	}
	return out, nil
}
