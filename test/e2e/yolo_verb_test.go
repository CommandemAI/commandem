package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// Mission m-9f0d252a: the owner's YOLO verb. status and off work anywhere
// (off only tightens); on is refused inside an agent run or a plugin and
// otherwise only points at the app, where the owner turns it on.
func TestYOLOVerb(t *testing.T) {
	c := newCLI(t)
	out, stderr, code := c.run("yolo", "status", "--json")
	if code != 0 {
		t.Fatalf("yolo status: exit=%d stderr=%s", code, stderr)
	}
	var st struct {
		YOLO struct {
			Grants []map[string]any `json:"grants"`
		} `json:"yolo"`
	}
	if err := json.Unmarshal([]byte(out), &st); err != nil || st.YOLO.Grants == nil {
		t.Fatalf("yolo status --json shape: %v %q", err, out)
	}
	out, stderr, code = c.run("yolo", "off", "--json")
	if code != 0 || !strings.Contains(out, `"ended"`) {
		t.Fatalf("yolo off: exit=%d out=%q stderr=%s", code, out, stderr)
	}
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		out, stderr, code = c.runEnv([]string{env}, "yolo", "on")
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
			t.Fatalf("yolo on under %s must refuse: exit=%d out=%q stderr=%q", env, code, out, stderr)
		}
	}
	out, _, code = c.run("yolo", "on", "--json")
	if code != 0 || !strings.Contains(out, `"confirm_in_app"`) || !strings.Contains(out, "Access menu") {
		t.Fatalf("yolo on must say where to turn it on in the app: exit=%d out=%q", code, out)
	}
}
