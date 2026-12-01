package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestWebAdmiralRoutesRealBinary drives GET /api/admiral and POST
// /api/admiral/say on the compiled `commandem web` (Mission m-5ff993a5): the
// lane report carries ids and flags only, a say stages a device note (never an
// owner note) for @admiral, and the gates refuse what they must.
func TestWebAdmiralRoutesRealBinary(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private named staging supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "admiral-web-fixture"
	const address = "claude@33333333-3333-4333-8333-333333333333"
	const session = "77777777-6666-4555-8444-333333333333"
	support := filepath.Join(c.home, "admiral-web-support")
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1"}
	if _, stderr, code := c.runEnv(env, "add", c.gitRepo(project)); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), `[
		{"pid":8201,"lstart":"Sun Oct 25 00:00:00 2026","project":"`+project+`","agent":"claude","preferenceKey":"`+project+`\u0001admiral","address":"`+address+`","session_id":"`+session+`","state":"busy"}
	]`)

	token := "an-e2e-admiral-token-with-thirty-two-plus-chars"
	tokenPath := filepath.Join(c.home, "web.tok")
	if err := os.WriteFile(tokenPath, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	addr := freeLoopbackAddr(t)
	cmd := exec.Command(binPath, "web", "--listen", addr, "--token-file", tokenPath, "--allow-dispatch")
	cmd.Env = append(baseEnv(c.home), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill web: %v", err)
		}
		<-done
	}()
	waitForWebReady(t, addr, 10*time.Second)

	do := func(method, path, tok, body string) (int, string) {
		req, _ := http.NewRequest(method, "http://"+addr+path, strings.NewReader(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	// Before the Admiral chat registers: reported as such, and a say is refused.
	code, body := do("GET", "/api/admiral", token, "")
	if code != 200 || !strings.Contains(body, `"registered":false`) {
		t.Fatalf("unregistered GET = %d %s", code, body)
	}
	if code, body = do("POST", "/api/admiral/say", token, `{"text":"hello"}`); code != http.StatusConflict {
		t.Fatalf("say before registration = %d %s, want 409", code, body)
	}
	if out, stderr, code := c.runEnv(env, "admiral", "register", "--chat", address, "--json"); code != 0 {
		t.Fatalf("register: %d %s %s", code, out, stderr)
	}

	code, body = do("GET", "/api/admiral", token, "")
	var lane struct {
		Registered bool   `json:"registered"`
		Live       bool   `json:"live"`
		Busy       bool   `json:"busy"`
		SessionID  string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(body), &lane); err != nil || code != 200 || !lane.Registered || !lane.Live || !lane.Busy || lane.SessionID != session {
		t.Fatalf("registered GET = %d %s", code, body)
	}
	if code, _ = do("GET", "/api/admiral", "", ""); code != http.StatusUnauthorized {
		t.Errorf("unauthenticated GET = %d, want 401", code)
	}

	code, body = do("POST", "/api/admiral/say", token, `{"text":"status please"}`)
	var say struct {
		OK bool   `json:"ok"`
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &say); err != nil || code != 200 || !say.OK || say.ID == "" || strings.Contains(body, "status please") {
		t.Fatalf("say = %d %s", code, body)
	}
	raw, err := os.ReadFile(filepath.Join(support, "announce_named", say.ID+".json"))
	if err != nil {
		t.Fatalf("staged note missing: %v", err)
	}
	var rec map[string]any
	_ = json.Unmarshal(raw, &rec)
	if rec["from_owner"] == true || rec["from"] != nil {
		t.Errorf("a phone say must stage a device note, not an owner or agent note: %s", raw)
	}
	if msg, _ := rec["message"].(string); !strings.Contains(msg, "status please") || !strings.HasPrefix(msg, "Via paired device: ") {
		t.Errorf("message = %q", msg)
	}
	if code, _ = do("POST", "/api/admiral/say", token, `{"text":""}`); code != http.StatusBadRequest {
		t.Errorf("empty say = %d, want 400", code)
	}
	if code, _ = do("POST", "/api/admiral/say", "", `{"text":"x"}`); code != http.StatusUnauthorized {
		t.Errorf("unauthenticated say = %d, want 401", code)
	}
}
