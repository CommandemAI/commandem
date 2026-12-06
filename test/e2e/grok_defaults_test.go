package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// grokTurn runs one fake-grok chat turn with the given extra args/env and
// answers every confirm card with decision. It returns stderr, the error
// message (if any), whether a result arrived, and the confirm count.
func grokTurn(t *testing.T, c *cli, effectPath, decision string, extraArgs, extraEnv []string) (stderr, errMsg string, gotResult bool, confirms int) {
	t.Helper()
	return grokTurnShape(t, c, effectPath, decision, extraArgs, extraEnv, false)
}

// grokTurnShape optionally makes the fake peer speak real Grok Build's
// permission shape (kind + backticked title, no locations/content).
func grokTurnShape(t *testing.T, c *cli, effectPath, decision string, extraArgs, extraEnv []string, realShape bool) (stderr, errMsg string, gotResult bool, confirms int) {
	t.Helper()
	shape := "0"
	if realShape {
		shape = "1"
	}
	c.gitRepo("grok-defaults")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(c.home, "grok-e2e-fixture")
	writeF(t, wrapper, "#!/bin/sh\nCOMMANDEM_E2E_GROK_FIXTURE=1 COMMANDEM_E2E_GROK_EFFECT_PATH="+
		shellQuoteE2E(effectPath)+" COMMANDEM_E2E_GROK_REAL_SHAPE="+shape+" exec "+shellQuoteE2E(exe)+" -test.run=^TestGrokACPE2EFixture$\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	args := append([]string{"chat", "grok-defaults", "--agent", "grok", "--approve"}, extraArgs...)
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = append(append(baseEnv(c.home), "COMMANDEM_GROK_BIN="+wrapper), extraEnv...)
	input, _ := cmd.StdinPipe()
	output, _ := cmd.StdoutPipe()
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); input.Close() })
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var e struct {
			Event, Message string
			ConfirmID      string `json:"confirm_id"`
		}
		if json.Unmarshal(scanner.Bytes(), &e) != nil {
			t.Fatalf("non-JSON stdout line %q", scanner.Text())
		}
		switch e.Event {
		case "ready":
			_, _ = input.Write([]byte("{\"text\":\"turn\"}\n"))
		case "confirm":
			confirms++
			_, _ = input.Write([]byte(`{"confirm_id":"` + e.ConfirmID + `","decision":"` + decision + `"}` + "\n"))
		case "result":
			gotResult = true
			input.Close()
		case "error":
			errMsg = e.Message
			input.Close()
		}
	}
	_ = cmd.Wait()
	return errBuf.String(), errMsg, gotResult, confirms
}

// Default flags + the app's COMMANDEM_CHAT_* env (autonomy full, elevation,
// override) must select Grok's one qualified posture and say so, not refuse.
func TestGrokChatDefaultsSelectQualifiedPosture(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	effect := filepath.Join(c.home, "Code", "grok-defaults", "effect.txt")
	stderr, errMsg, ok, confirms := grokTurn(t, c, effect, "allow", nil, []string{
		"COMMANDEM_CHAT_AUTONOMY=full", "COMMANDEM_CHAT_ALLOW_ELEVATED=1", "COMMANDEM_CHAT_ALLOW_OVERRIDE=1",
	})
	if errMsg != "" || !ok || confirms != 1 {
		t.Fatalf("defaults must reach a gated turn: err=%q result=%v confirms=%d stderr=%s", errMsg, ok, confirms, stderr)
	}
	if !strings.Contains(stderr, "grok: using default mode, standard autonomy") {
		t.Fatalf("stderr must say the posture was selected automatically: %s", stderr)
	}
}

// An EXPLICIT unqualified flag still refuses.
func TestGrokChatExplicitUnqualifiedFlagStillRefuses(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--mode", "bypassPermissions"}, {"--autonomy", "full"}, {"--allow-elevated"}} {
		c := newCLI(t)
		_, errMsg, ok, _ := grokTurn(t, c, filepath.Join(c.home, "Code", "grok-defaults", "effect.txt"), "deny", args, nil)
		// 04da1aede reworded the mode refusal ("... native modes that can
		// bypass the ACP approval gate are unavailable"); the refusal itself
		// is what this test guards.
		if ok || !(strings.Contains(errMsg, "not qualified") || strings.Contains(errMsg, "unavailable")) {
			t.Fatalf("%v must still refuse as unqualified: ok=%v err=%q", args, ok, errMsg)
		}
	}
}
