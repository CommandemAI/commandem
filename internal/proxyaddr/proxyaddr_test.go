package proxyaddr

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func req(peer string, header map[string][]string) *httptestRequest {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = peer
	for k, vs := range header {
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	return (*httptestRequest)(r)
}

func TestClientAddressRule(t *testing.T) {
	trusted, err := ParseTrusted([]string{"10.0.0.0/8", "172.17.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	h := "CF-Connecting-IP"
	cases := []struct {
		name   string
		rule   Rule
		peer   string
		header map[string][]string
		want   string // "" means the zero address
	}{
		{"no proxy: the peer", Rule{}, "203.0.113.5:1", nil, "203.0.113.5"},
		{"no proxy: a forwarding header is ignored", Rule{Header: h}, "203.0.113.5:1", map[string][]string{h: {"198.51.100.7"}, "X-Forwarded-For": {"198.51.100.8"}}, "203.0.113.5"},
		{"loopback proxy: its header", Rule{BehindProxy: true, Header: h}, "127.0.0.1:1", map[string][]string{h: {"198.51.100.7"}}, "198.51.100.7"},
		{"IPv6 loopback proxy", Rule{BehindProxy: true, Header: h}, "[::1]:1", map[string][]string{h: {"2001:db8::1"}}, "2001:db8::1"},
		{"mapped loopback proxy", Rule{BehindProxy: true, Header: h}, "[::ffff:127.0.0.1]:1", map[string][]string{h: {"::ffff:198.51.100.7"}}, "198.51.100.7"},
		{"peer outside the list: spoofed header refused", Rule{BehindProxy: true, Header: h, Trusted: trusted}, "203.0.113.5:1", map[string][]string{h: {"198.51.100.7"}}, ""},
		{"peer outside the list: X-Forwarded-For refused", Rule{BehindProxy: true, Header: h, Trusted: trusted}, "203.0.113.5:1", map[string][]string{"X-Forwarded-For": {"198.51.100.7"}}, ""},
		{"peer inside a trusted network", Rule{BehindProxy: true, Header: h, Trusted: trusted}, "10.1.2.3:1", map[string][]string{h: {"198.51.100.7"}}, "198.51.100.7"},
		{"peer equal to a trusted address", Rule{BehindProxy: true, Header: h, Trusted: trusted}, "172.17.0.1:1", map[string][]string{h: {"198.51.100.7"}}, "198.51.100.7"},
		{"remote proxy without a list: refused", Rule{BehindProxy: true, Header: h}, "10.1.2.3:1", map[string][]string{h: {"198.51.100.7"}}, ""},
		{"two header values: refused", Rule{BehindProxy: true, Header: h}, "127.0.0.1:1", map[string][]string{h: {"198.51.100.7", "198.51.100.8"}}, ""},
		{"a list in one value: refused", Rule{BehindProxy: true, Header: h}, "127.0.0.1:1", map[string][]string{h: {"10.9.9.9, 198.51.100.7"}}, ""},
		{"no header: refused", Rule{BehindProxy: true, Header: h}, "127.0.0.1:1", nil, ""},
		{"zoned address: refused", Rule{BehindProxy: true, Header: h}, "127.0.0.1:1", map[string][]string{h: {"fe80::1%en0"}}, ""},
		{"spaces trimmed", Rule{BehindProxy: true, Header: h}, "127.0.0.1:1", map[string][]string{h: {" 198.51.100.7 "}}, "198.51.100.7"},
	}
	for _, c := range cases {
		got := c.rule.Client(req(c.peer, c.header).r())
		want := netip.Addr{}
		if c.want != "" {
			want = netip.MustParseAddr(c.want)
		}
		if got != want {
			t.Errorf("%s: got %v, want %v", c.name, got, want)
		}
	}
}

func TestParseTrusted(t *testing.T) {
	got, err := ParseTrusted([]string{" 10.0.0.0/8 ", "172.17.0.1", "2001:db8::/32", "", "::ffff:10.1.0.0/112"})
	if err != nil || len(got) != 4 || got[1] != netip.MustParsePrefix("172.17.0.1/32") || got[3] != netip.MustParsePrefix("10.1.0.0/16") {
		t.Fatalf("parse: %v %v", got, err)
	}
	for _, bad := range []string{"0.0.0.0/0", "::/0", "::ffff:0.0.0.0/96", "::ffff:0:0/96", "not-an-address", "10.0.0.0/33", "fe80::1%en0"} {
		if _, err := ParseTrusted([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
