package egressproxy

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestAllowedMatcher(t *testing.T) {
	p := &Proxy{allow: normalizeHosts([]string{"api.anthropic.com", ".example.com"})}
	yes := []string{"api.anthropic.com", "API.ANTHROPIC.COM", "api.anthropic.com.", "a.example.com", "deep.sub.example.com", "example.com"}
	no := []string{"evil.com", "api.anthropic.com.evil.com", "notexample.com", "github.com", "anthropic.com"}
	for _, h := range yes {
		if !p.allowed(h) {
			t.Errorf("allowed(%q) = false, want true", h)
		}
	}
	for _, h := range no {
		if p.allowed(h) {
			t.Errorf("allowed(%q) = true, want false", h)
		}
	}
}

// TestConnectTunnelsAllowedHost proves the allowed path: a CONNECT to a host on
// the allow-list is tunnelled to the real upstream (a local echo server here).
func TestConnectTunnelsAllowedHost(t *testing.T) {
	// Fake upstream: echoes a line.
	up, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	go func() {
		c, err := up.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		line, _ := bufio.NewReader(c).ReadString('\n')
		c.Write([]byte("echo:" + line))
	}()

	// Proxy allowing 127.0.0.1 (the upstream host).
	p, err := New([]string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	conn, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", up.Addr(), up.Addr())
	br := bufio.NewReader(conn)
	status, _ := br.ReadString('\n')
	if !strings.Contains(status, "200") {
		t.Fatalf("CONNECT allowed host: status = %q, want 200", status)
	}
	// Consume the blank line after the status.
	br.ReadString('\n')
	// Now the tunnel is open: send a line, expect the upstream echo.
	conn.Write([]byte("hello\n"))
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	got, _ := io.ReadAll(br)
	if !strings.Contains(string(got), "echo:hello") {
		t.Errorf("tunnel echo = %q, want to contain echo:hello", got)
	}
}

// TestConnectRefusesDeniedHost proves the security case: a CONNECT to a host NOT
// on the allow-list is refused with 403 before any dial, and counted.
func TestConnectRefusesDeniedHost(t *testing.T) {
	p, err := New([]string{"api.anthropic.com"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	conn, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// evil.com:443 is not allowed -> must be refused, never dialled.
	fmt.Fprintf(conn, "CONNECT evil.com:443 HTTP/1.1\r\nHost: evil.com:443\r\n\r\n")
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	status, _ := bufio.NewReader(conn).ReadString('\n')
	if !strings.Contains(status, "403") {
		t.Errorf("CONNECT denied host: status = %q, want 403", status)
	}
	if p.DeniedCount() != 1 {
		t.Errorf("DeniedCount = %d, want 1", p.DeniedCount())
	}
}

// TestPlainHTTPDeniedHostRefused ensures a plain-HTTP proxy request to a
// non-allowed host is refused (no passthrough hole).
func TestPlainHTTPDeniedHostRefused(t *testing.T) {
	p, err := New([]string{"api.anthropic.com"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	conn, _ := net.Dial("tcp", p.Addr())
	defer conn.Close()
	fmt.Fprintf(conn, "GET http://evil.com/x HTTP/1.1\r\nHost: evil.com\r\n\r\n")
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	status, _ := bufio.NewReader(conn).ReadString('\n')
	if !strings.Contains(status, "403") {
		t.Errorf("plain HTTP denied host: status = %q, want 403", status)
	}
}

// A proxy with a credential admits only clients that present it, so another
// process (or another chat's confined agent scanning loopback ports) cannot
// borrow this chat's allow list.
func TestProxyCredentialRequired(t *testing.T) {
	up, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	go func() {
		for {
			c, err := up.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	p, err := NewWithOptions(Options{Allow: []string{"127.0.0.1"}, Credential: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	status := func(header string) string {
		conn, err := net.Dial("tcp", p.Addr())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n%s\r\n", up.Addr(), up.Addr(), header)
		line, _ := bufio.NewReader(conn).ReadString('\n')
		return line
	}
	if got := status(""); !strings.Contains(got, "407") {
		t.Errorf("no credential: %q, want 407", got)
	}
	bad := "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("commandem:wrong")) + "\r\n"
	if got := status(bad); !strings.Contains(got, "407") {
		t.Errorf("wrong credential: %q, want 407", got)
	}
	good := "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("commandem:s3cret")) + "\r\n"
	if got := status(good); !strings.Contains(got, "200") {
		t.Errorf("right credential: %q, want 200", got)
	}
}
