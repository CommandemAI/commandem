//go:build !windows

package e2e

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatProviderErrorClass(t *testing.T) {
	for _, tc := range []struct{ provider, override, event, class string }{
		{"claude", "COMMANDEM_CLAUDE_BIN", `{"type":"result","subtype":"success","is_error":true,"result":"API Error: 401 Unauthorized","session_id":"fixture"}`, "sign_in"},
		{"codex", "COMMANDEM_CODEX_BIN", `{"type":"turn.failed","error":{"message":"connection reset by peer"}}`, "connection"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			c := newCLI(t)
			project := filepath.Join(c.home, "fixture")
			if err := os.Mkdir(project, 0700); err != nil {
				t.Fatal(err)
			}
			writeF(t, filepath.Join(project, "commandem.toml"), "name = \"fixture\"\n")
			if _, stderr, code := c.run("add", project); code != 0 {
				t.Fatal(stderr)
			}
			fake := filepath.Join(c.home, tc.provider)
			script := "#!/bin/sh\ncase \"$1\" in --version) echo fixture; exit 0;; esac\n" +
				"if [ \"$1\" != exec ]; then IFS= read -r request || exit 2; fi\n" +
				"printf '%s\\n' '" + tc.event + "'\n"
			if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", tc.provider, "--mode", "default", "--no-seed", "fixture")
			cmd.Dir = project
			cmd.Env = append(baseEnv(c.home), tc.override+"="+fake)
			cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("chat: %v, output: %s", err, out)
			}
			sc := bufio.NewScanner(strings.NewReader(string(out)))
			for sc.Scan() {
				var event struct {
					Event      string
					ErrorClass string `json:"error_class"`
				}
				if err := json.Unmarshal(sc.Bytes(), &event); err != nil {
					t.Fatal(err)
				}
				if event.Event == "error" && event.ErrorClass == tc.class {
					return
				}
			}
			t.Fatalf("expected error_class=%s, got %s", tc.class, out)
		})
	}
}
