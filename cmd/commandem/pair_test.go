package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// pair --json emits the pairing contract as JSON (for a GUI to render its own
// QR) instead of the ANSI QR. Assert the shape + that the payload is the
// commandem://pair deep link the iOS app parses.
func TestPairJSONShape(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(newWebServer(webConfig{Rate: webDefaultRate}))
	defer server.Close()
	cmd := &cobra.Command{}
	cmd.Flags().Bool("list", false, "")
	cmd.Flags().String("revoke", "", "")
	cmd.Flags().String("name", "iPhone", "")
	cmd.Flags().String("url", server.URL, "")
	cmd.Flags().Bool("json", true, "")

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	rc := cmdPair(cmd, nil)
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)

	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	for _, k := range []string{"url", "code", "payload", "expires_at", "ttl_seconds"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q in %v", k, m)
		}
	}
	if m["url"] != server.URL {
		t.Errorf("url = %v", m["url"])
	}
	if pl, _ := m["payload"].(string); !strings.HasPrefix(pl, "commandem://pair?u=") {
		t.Errorf("payload = %v, want commandem://pair deep link", m["payload"])
	}
	if code, _ := m["code"].(string); code == "" {
		t.Error("code is empty")
	}
}

// --web encodes an https:// URL (the one a plain phone camera, not just the
// iOS app, can open -- docs/design-web-client.md section 4.2) instead of
// the default commandem:// deep link, and it must point at "/pair" on the
// advertised server so the web client's magic-link handler (web/src/state/
// pairing.ts) has a real path to read `?c=` from.
func TestPairWebFlagEncodesHTTPSPairPathPayload(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(newWebServer(webConfig{Rate: webDefaultRate}))
	defer server.Close()
	cmd := &cobra.Command{}
	cmd.Flags().Bool("list", false, "")
	cmd.Flags().String("revoke", "", "")
	cmd.Flags().String("name", "iPhone", "")
	cmd.Flags().String("url", server.URL, "")
	cmd.Flags().Bool("json", true, "")
	cmd.Flags().Bool("show-url", false, "")
	cmd.Flags().String("scope", "", "")
	cmd.Flags().Bool("web", true, "")

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	rc := cmdPair(cmd, nil)
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)

	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	payload, _ := m["payload"].(string)
	wantPrefix := server.URL + "/pair?c="
	if !strings.HasPrefix(payload, wantPrefix) {
		t.Errorf("payload = %q, want prefix %q", payload, wantPrefix)
	}
	if strings.Contains(payload, "commandem://") {
		t.Errorf("payload = %q, --web must not encode the commandem:// deep link", payload)
	}
	if webFlag, ok := m["web"].(bool); !ok || !webFlag {
		t.Errorf(`m["web"] = %v, want true`, m["web"])
	}
}

// The owner asked for a more generous pairing window after a code expired
// mid-pairing (2026-10-13): 2 minutes -> 5 minutes. The menubar countdown
// reads ttl_seconds rather than hardcoding it, so this is the one place the
// contract value is pinned.
func TestPairTTLIsFiveMinutes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(newWebServer(webConfig{Rate: webDefaultRate}))
	defer server.Close()
	cmd := &cobra.Command{}
	cmd.Flags().Bool("list", false, "")
	cmd.Flags().String("revoke", "", "")
	cmd.Flags().String("name", "iPhone", "")
	cmd.Flags().String("url", server.URL, "")
	cmd.Flags().Bool("json", true, "")

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	rc := cmdPair(cmd, nil)
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)

	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	ttl, ok := m["ttl_seconds"].(float64)
	if !ok {
		t.Fatalf("ttl_seconds missing or not a number in %v", m)
	}
	if int(ttl) != 300 {
		t.Errorf("ttl_seconds = %v, want 300 (5 minutes)", ttl)
	}
}

func TestPairRefusesWrongOwnerBeforeDisclosingCode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wrongOwner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"pairing state mismatch"}`, http.StatusConflict)
	}))
	defer wrongOwner.Close()

	cmd := &cobra.Command{}
	cmd.Flags().Bool("list", false, "")
	cmd.Flags().String("revoke", "", "")
	cmd.Flags().String("name", "iPhone", "")
	cmd.Flags().String("url", wrongOwner.URL, "")
	cmd.Flags().Bool("json", true, "")
	cmd.Flags().Bool("show-url", false, "")

	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, _ := os.Pipe()
	errR, errW, _ := os.Pipe()
	os.Stdout, os.Stderr = outW, errW
	rc := cmdPair(cmd, nil)
	_ = outW.Close()
	_ = errW.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	out, _ := io.ReadAll(outR)
	errOut, _ := io.ReadAll(errR)

	if rc != 1 {
		t.Fatalf("cmdPair rc = %d, want 1", rc)
	}
	if len(out) != 0 {
		t.Fatalf("wrong-owner pair disclosed output: %s", out)
	}
	if !strings.Contains(string(errOut), "uses different Commandem state") ||
		!strings.Contains(string(errOut), "another service may own this address") {
		t.Fatalf("wrong-owner error lacks cause/action: %s", errOut)
	}
	if _, err := os.Stat(pairingPath()); !os.IsNotExist(err) {
		t.Fatalf("undisclosed pairing state survived failed preflight: %v", err)
	}
}

func TestPairRefusesAbsentServerWithCausalError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cmd := &cobra.Command{}
	cmd.Flags().Bool("list", false, "")
	cmd.Flags().String("revoke", "", "")
	cmd.Flags().String("name", "iPhone", "")
	cmd.Flags().String("url", "http://127.0.0.1:1", "")
	cmd.Flags().Bool("json", true, "")
	cmd.Flags().Bool("show-url", false, "")

	oldErr := os.Stderr
	errR, errW, _ := os.Pipe()
	os.Stderr = errW
	rc := cmdPair(cmd, nil)
	_ = errW.Close()
	os.Stderr = oldErr
	errOut, _ := io.ReadAll(errR)

	if rc != 1 {
		t.Fatalf("cmdPair rc = %d, want 1", rc)
	}
	if !strings.Contains(string(errOut), "is unreachable") ||
		!strings.Contains(string(errOut), "start Commandem's phone server") {
		t.Fatalf("absent-server error lacks cause/action: %s", errOut)
	}
}
