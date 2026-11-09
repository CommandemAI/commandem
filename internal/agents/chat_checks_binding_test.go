package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatchecks"
)

func seedChatCheckBinding(t *testing.T, provider string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	id := "1234567890abcdef12345678"
	v := chatchecks.Scope{SchemaVersion: 1, ID: id, Project: "P", Provider: provider, Account: "default", MissionRef: "P@m-12345678"}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(chatchecks.Default().Root, id, "scope.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return id
}
func TestChatChecksClaudeRecorderBindsOnlySuccessfulActualSession(t *testing.T) {
	id := seedChatCheckBinding(t, "claude")
	r := newSessionRoadmapRecorder("P", "claude", "default")
	r.checkScopeID = id
	r.enqueue("")
	r.complete("failed", false)
	v, err := chatchecks.Default().Load(id)
	if err != nil || v.SessionID != "" {
		t.Fatal("failed turn acquired a check binding")
	}
	r.enqueue("")
	r.complete("actual-success", true)
	v, err = chatchecks.Default().Load(id)
	if err != nil || v.SessionID != "actual-success" || v.FirstSuccessfulTurn == nil {
		t.Fatalf("successful proxy result not bound: %+v %v", v, err)
	}
}
func TestChatChecksOtherProviderUsesTheActualProxyResult(t *testing.T) {
	f := &fakeAgent{}
	id := seedChatCheckBinding(t, f.Name())
	var out strings.Builder
	err := ChatViaAgent(context.Background(), f, ChatOpts{Project: "P", WorkingDir: t.TempDir(), Account: "default", CheckScopeID: id}, strings.NewReader("{\"text\":\"fixture\"}\n"), &out)
	if err != nil {
		t.Fatal(err)
	}
	v, err := chatchecks.Default().Load(id)
	if err != nil || v.SessionID != "S1" || v.FirstSuccessfulTurn == nil {
		t.Fatalf("real fake-provider pipeline did not bind its session: %+v %v", v, err)
	}
}
