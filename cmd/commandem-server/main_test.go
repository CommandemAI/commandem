package main

import (
	"bytes"
	"errors"
	"flag"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/workflowingress"
)

func TestHelpAndStartupSayPreview(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"-h"}, &out); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("-h returned %v", err)
	}
	if !strings.Contains(out.String(), "PREVIEW") || !strings.Contains(out.String(), binaryName) {
		t.Fatalf("help lacks PREVIEW or the name:\n%s", out.String())
	}
	if line := startupLine(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}); !strings.Contains(line, "PREVIEW") {
		t.Fatalf("startup line lacks PREVIEW: %s", line)
	}
}

func TestNonLoopbackListenIsRefused(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:7380", ":7380", "[::]:7380", "100.101.102.103:7380", "192.168.1.5:7380", "localhost:7380", "127.0.0.1"} {
		err := serve(addr, "unused", "", workflowingress.Config{})
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Errorf("listen %q: got %v, want a loopback refusal", addr, err)
		}
	}
}

func TestSecretFileModeCheck(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, mode os.FileMode, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
		os.Chmod(p, mode)
		return p
	}
	if _, err := readSecretFile(write("ok", 0o600, "secret\n")); err != nil {
		t.Errorf("0600 file refused: %v", err)
	}
	for name, mode := range map[string]os.FileMode{"group": 0o640, "world": 0o644, "other": 0o604} {
		if _, err := readSecretFile(write(name, mode, "secret")); err == nil {
			t.Errorf("mode %v accepted", mode)
		}
	}
	if _, err := readSecretFile(write("big", 0o600, strings.Repeat("x", 5000))); err == nil {
		t.Error("oversized file accepted")
	}
	link := filepath.Join(dir, "link")
	os.Symlink(filepath.Join(dir, "ok"), link)
	if _, err := readSecretFile(link); err == nil {
		t.Error("symlink accepted")
	}
	if _, err := readSecretFile(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing file accepted")
	}
	// A loopback listen with a world-readable key must still fail before serving.
	err := serve("127.0.0.1:0", filepath.Join(dir, "world"), "", workflowingress.Config{})
	if err == nil || !strings.Contains(err.Error(), "source key") {
		t.Errorf("serve with 0644 key: %v", err)
	}
}
