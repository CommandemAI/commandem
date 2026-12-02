package e2e

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// startWeb runs the real `commandem web` with extra flags on a loopback port
// and returns its address once /healthz answers.
func startWeb(t *testing.T, c *cli, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "web.tok")
	if err := os.WriteFile(tokenPath, []byte("a-sixteen-char-plus-test-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	addr := freeLoopbackAddr(t)
	args := append([]string{"web", "--listen", addr, "--token-file", tokenPath}, extra...)
	cmd := exec.Command(binPath, args...)
	cmd.Env = baseEnv(c.home)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start web: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill web: %v", err)
		}
		<-done
	})
	waitForWebReady(t, addr, 10*time.Second)
	return addr
}

// watchRequest is a Connect server-stream call written by hand (envelope
// framing, JSON codec) so the e2e case needs no client library: the wire is
// what a non-Go client sees.
func watchRequest(ctx context.Context, t *testing.T, addr string) *http.Request {
	t.Helper()
	body := []byte("{}")
	env := make([]byte, 5, 5+len(body))
	binary.BigEndian.PutUint32(env[1:], uint32(len(body)))
	env = append(env, body...)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+addr+"/commandem.events.v1.EventsService/Watch", bytes.NewReader(env))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("Authorization", "Bearer a-sixteen-char-plus-test-token")
	return req
}

func TestWebEventsFlagServesTheStream(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	off := startWeb(t, c)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp, err := http.DefaultClient.Do(watchRequest(ctx, t, off))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("web without --events: status %d, want 404", resp.StatusCode)
	}

	on := startWeb(t, c, "--events")
	resp, err = http.DefaultClient.Do(watchRequest(ctx, t, on))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("web --events: status %d, want 200", resp.StatusCode)
	}
	hdr := make([]byte, 5)
	if _, err := io.ReadFull(resp.Body, hdr); err != nil {
		t.Fatalf("read first envelope header: %v", err)
	}
	msg := make([]byte, binary.BigEndian.Uint32(hdr[1:]))
	if _, err := io.ReadFull(resp.Body, msg); err != nil {
		t.Fatalf("read first envelope: %v", err)
	}
	var ev struct {
		Hello struct {
			SchemaVersion int    `json:"schemaVersion"`
			Epoch         string `json:"epoch"`
		} `json:"hello"`
	}
	if err := json.Unmarshal(msg, &ev); err != nil {
		t.Fatalf("first event %q: %v", msg, err)
	}
	if ev.Hello.SchemaVersion != 1 || ev.Hello.Epoch == "" {
		t.Fatalf("first event is not a hello: %s", msg)
	}
}
