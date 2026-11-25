package main

import (
	"bytes"
	"context"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountDeployCLI(t *testing.T) {
	args := accountArgs(t)
	fs := flag.NewFlagSet("account", flag.ContinueOnError)
	opts := accountFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	t.Run("loopback required", func(t *testing.T) {
		o := *opts
		o.listen, o.behindProxy, o.proxyIPHeader = "0.0.0.0:0", true, "CF-Connecting-IP"
		o.tlsCert, o.tlsKey = "", ""
		s, _, err := buildAccount(o)
		if s != nil {
			s.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Fatalf("expected loopback refusal, got %v", err)
		}
	})
	t.Run("help", func(t *testing.T) {
		var out bytes.Buffer
		_ = runAccount(context.Background(), []string{"--help"}, &out, nil)
		fs.VisitAll(func(f *flag.Flag) {
			env := accountEnvPrefix + strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
			if !strings.Contains(out.String(), env) {
				t.Errorf("help missing %s", env)
			}
		})
	})
	t.Run("association and readiness", func(t *testing.T) {
		path := writeFile(t, t.TempDir(), "association.txt", "fixture association", 0o644)
		err := fs.Parse([]string{"--apple-domain-association-file", path})
		if err != nil {
			t.Fatal(err)
		}
		o := *opts
		o.sessionKeyFile = writeFile(t, t.TempDir(), "session", strings.Repeat("s", 40), 0o600)
		s, _, err := buildAccount(o)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		get := func(path string, code int, body string) {
			t.Helper()
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != code || !strings.Contains(w.Body.String(), body) {
				t.Fatalf("%s: %d, %q", path, w.Code, w.Body.String())
			}
		}
		const association = "/.well-known/apple-developer-domain-association.txt"
		get(association, 200, "fixture association")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		get(association, 404, "")
		get("/healthz", 200, "ok")
		if err := os.WriteFile(o.sessionKeyFile, []byte("invalid"), 0o600); err != nil {
			t.Fatal(err)
		}
		get("/healthz", 503, "signing material")
	})
	t.Run("backup while locked", func(t *testing.T) {
		o := *opts
		o.dataDir = filepath.Join(t.TempDir(), "live")
		s, _, err := buildAccount(o)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if other, _, err := buildAccount(o); err == nil {
			other.Close()
			t.Fatal("second server obtained the data directory lock")
		} else if !strings.Contains(err.Error(), "holds") {
			t.Fatalf("second server did not hit the lock: %v", err)
		}
		archive := filepath.Join(t.TempDir(), "live.tar.gz")
		if err := run([]string{"backup", "--data-dir", o.dataDir, "--out", archive}, io.Discard); err != nil {
			t.Fatal(err)
		}
		restored := filepath.Join(t.TempDir(), "restored")
		if err := run([]string{"restore", "--in", archive, "--data-dir", restored}, io.Discard); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(restored, "audit", "audit.jsonl")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("systemd unit", func(t *testing.T) {
		raw, err := os.ReadFile("deploy/account/commandem-account.service")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"ExecStart=/usr/local/bin/commandem-server account", "ProtectSystem=strict", "RuntimeDirectory=commandem-account", "User=commandem-account"} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("unit missing %s", want)
			}
		}
	})
}
