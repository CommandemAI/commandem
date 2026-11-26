package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/teambrief"
)

// The orders verb reads stored Orders by id, by member and by squadron plus
// member, lists them, and reports a text that no longer matches its id.
func TestOrdersVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	text, err := teambrief.Render(teambrief.Brief{SchemaVersion: teambrief.SchemaVersion, Objective: "Build it",
		Gates: []teambrief.Gate{}, Comms: teambrief.Comms{Channel: "announce", Format: "report.v1"}}, teambrief.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := teambrief.TextID(text)
	write := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stored, _ := json.Marshal(teambrief.Stored{SchemaVersion: 1, ID: id, CreatedAt: "2026-11-26T10:00:00Z", Text: text, Project: "fixture"})
	write(supportPath(c.home, "team_briefs", id+".json"), string(stored))
	write(supportPath(c.home, "squadrons", "sq-aaaaaaaa.json"),
		`{"schema_version":1,"id":"sq-aaaaaaaa","title":"t","project":"fixture","created_at":"2026-11-26T10:00:00Z","members":[`+
			`{"id":"w-1","role":"builder","brief_id":"`+id+`","joined_at":"2026-11-26T10:00:00Z","last_beat_at":"2026-11-26T10:00:00Z"},`+
			`{"id":"w-2","role":"reviewer","joined_at":"2026-11-26T10:00:00Z","last_beat_at":"2026-11-26T10:00:00Z"}]}`)

	show := func(args ...string) map[string]any {
		t.Helper()
		out, se, code := c.run(append([]string{"orders", "show"}, append(args, "--json")...)...)
		if code != 0 {
			t.Fatalf("%v: code=%d %s", args, code, se)
		}
		var top map[string]json.RawMessage
		if json.Unmarshal([]byte(out), &top) != nil || len(top) != 1 || top["orders"] == nil {
			t.Fatalf("want exactly the key orders: %s", out)
		}
		var v map[string]any
		_ = json.Unmarshal(top["orders"], &v)
		return v
	}
	for _, args := range [][]string{{id}, {"w-1"}, {"sq-aaaaaaaa", "w-1"}} {
		v := show(args...)
		if v["id"] != id || v["text"] != text || v["verified"] != true {
			t.Fatalf("%v: %v", args, v)
		}
		if m := v["members"].([]any); len(m) != 1 || m[0].(map[string]any)["member"] != "w-1" {
			t.Fatalf("%v holders: %v", args, v["members"])
		}
	}
	if out, _, code := c.run("orders", "show", id); code != 0 || !strings.Contains(out, "<objective>Build it</objective>") {
		t.Fatalf("text show: %d %s", code, out)
	}
	out, _, code := c.run("orders", "ls", "--json")
	var ls struct {
		List []struct{ ID string } `json:"orders_list"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &ls) != nil || len(ls.List) != 1 || ls.List[0].ID != id {
		t.Fatalf("ls: %d %s", code, out)
	}
	for _, bad := range [][]string{{"show", "w-2"}, {"show", "nobody"}, {"show", "tb-000000000000"}, {"show"}, {"nope"}} {
		o, se, code := c.run(append([]string{"orders"}, bad...)...)
		if code == 0 || o != "" || !strings.HasPrefix(se, "commandem: ") {
			t.Fatalf("%v must fail cleanly: code=%d out=%q err=%q", bad, code, o, se)
		}
	}
	// A stored text edited after the fact no longer matches its id.
	tampered, _ := json.Marshal(teambrief.Stored{SchemaVersion: 1, ID: id, Text: strings.Replace(text, "Build it", "Build that", 1)})
	write(supportPath(c.home, "team_briefs", id+".json"), string(tampered))
	if v := show(id); v["verified"] != false {
		t.Fatalf("tampered text must read verified=false: %v", v)
	}
}
