package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestSquadronBindOwnerConfirmation(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("live lane observation is unavailable")
	}
	wbpruneHome(t)
	wbpruneRepo(t, "fixture")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")

	now := time.Now()
	board := squadron.New("Owner bind fixture", "fixture", now)
	if _, err := board.Join(squadron.JoinInput{ID: "chosen", Agent: "codex"}, now); err != nil {
		t.Fatal(err)
	}
	st := squadron.Open()
	if err := st.Create(board); err != nil {
		t.Fatal(err)
	}

	const key = "fixture|chosen"
	setLiveLane := func(pid int) {
		t.Helper()
		ps := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
		ps.Env = []string{"LC_ALL=C"}
		rawBirth, err := ps.Output()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal([]map[string]any{{
			"agent": "codex", "session_id": "fixture-chosen", "address": "codex@33333333-3333-4333-8333-333333333333",
			"preferenceKey": key, "pid": pid, "lstart": strings.TrimSpace(string(rawBirth)),
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(support.Path("chat_processes.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setLiveLane(os.Getpid())

	args := []string{"squadron", "bind", "fixture", "--squadron", board.ID, "--to", "chosen", "--lane-key", key, "--json"}
	preview := func() string {
		t.Helper()
		code, out := execVerb(t, args...)
		var envelope struct {
			Binding struct {
				Confirmation string `json:"confirmation"`
			} `json:"binding"`
		}
		if err := json.Unmarshal([]byte(out), &envelope); code != 0 || err != nil || len(envelope.Binding.Confirmation) != 64 {
			t.Fatalf("preview: exit=%d err=%v output=%q", code, err, out)
		}
		return envelope.Binding.Confirmation
	}
	stale := preview()
	if err := st.Update(board.ID, func(s *squadron.Squadron) error { s.Title = "Changed after preview"; return nil }); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, append(args, "--confirm", stale)...); code == 0 || !strings.Contains(out, "preview the binding again") {
		t.Fatalf("stale bind: exit=%d output=%q", code, out)
	}
	fresh := preview()
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, out := execVerb(t, append(args, "--confirm", fresh)...); code == 0 || !strings.Contains(out, "refused") {
		t.Fatalf("unattended bind: exit=%d output=%q", code, out)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	setLiveLane(os.Getppid())
	if code, out := execVerb(t, append(args, "--confirm", fresh)...); code == 0 || !strings.Contains(out, "refused from a chat lane") {
		t.Fatalf("chat bind: exit=%d output=%q", code, out)
	}
	setLiveLane(os.Getpid())
	if code, out := execVerb(t, append(args, "--confirm", fresh)...); code != 0 {
		t.Fatalf("confirmed bind: exit=%d output=%q", code, out)
	}
	if code, out := execVerb(t, append(args, "--confirm", fresh)...); code == 0 || !strings.Contains(out, "preview the binding again") {
		t.Fatalf("replayed bind: exit=%d output=%q", code, out)
	}
}
