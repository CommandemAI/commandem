package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --port 0 binds this machine on a free port and reports the real address,
// so a desktop wrapper never races another process for a fixed port.
func TestWebPortZeroBindsLoopbackAndReportsAddress(t *testing.T) {
	plan, err := planWebPort("", false, "0", fakeIfaces("100.101.102.103/32"))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Addrs) != 1 || plan.Addrs[0] != "127.0.0.1:0" {
		t.Fatalf("plan = %v, want only 127.0.0.1:0 (no Tailscale bind on a random port)", plan.Addrs)
	}
	lns, err := plan.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer lns[0].Close()
	file := filepath.Join(t.TempDir(), "addr")
	var out bytes.Buffer
	if err := reportWebBound(lns, file, &out); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file)
	addr := strings.TrimSpace(string(got))
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" || port == "0" || port == "" {
		t.Fatalf("addr-file = %q, want 127.0.0.1:<real port>", addr)
	}
	if addr != lns[0].Addr().String() {
		t.Fatalf("addr-file %q != bound %q", addr, lns[0].Addr())
	}
	if !strings.Contains(out.String(), "commandem: bound "+addr) {
		t.Fatalf("stderr = %q, want the bound line", out.String())
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o600 {
		t.Fatalf("addr-file mode = %v, want 0600", fi.Mode().Perm())
	}
	if c, err := net.Dial("tcp", addr); err != nil {
		t.Fatalf("reported address is not the listener: %v", err)
	} else {
		c.Close()
	}
}

func TestWebPortRefusesConflictsAndBadValues(t *testing.T) {
	cases := []struct {
		listen string
		lan    bool
		port   string
	}{
		{"127.0.0.1:9000", false, "0"},
		{"", true, "0"},
		{"", false, "abc"},
		{"", false, "70000"},
		{"", false, "-1"},
	}
	for _, c := range cases {
		if _, err := planWebPort(c.listen, c.lan, c.port, fakeIfaces()); err == nil {
			t.Errorf("planWebPort(%q, %v, %q) accepted, want refusal", c.listen, c.lan, c.port)
		}
	}
	plan, err := planWebPort("", false, "", fakeIfaces())
	if err != nil || plan.Addrs[0] != "127.0.0.1:"+webPort {
		t.Fatalf("empty --port must keep the default port, got %v %v", plan.Addrs, err)
	}
}
