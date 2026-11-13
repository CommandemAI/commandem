package localchat

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

func TestTurnReportsResolvedModelNotDefaultAlias(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "")
	var body []byte
	server := fakeServer(t, "fixture answer", &body)
	defer server.Close()
	for _, model := range []string{"", "qwen3:8b"} {
		var out bytes.Buffer
		if err := RunTurn(context.Background(), &out, TurnOpts{WorkingDir: t.TempDir(), Project: "fixture",
			Prompt: "fixture", Model: model, BaseURL: server.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		var first map[string]any
		if err := json.Unmarshal(bytes.Split(out.Bytes(), []byte("\n"))[0], &first); err != nil {
			t.Fatal(err)
		}
		want := model
		if want == "" {
			want = "test-model-7b"
		}
		if first["event"] != "session" || first["model"] != want {
			t.Fatalf("resolved model %q must be reported before text: %v", want, first)
		}
	}
}
