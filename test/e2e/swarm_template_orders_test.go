package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// Orders reach every worker of a template launch by default, are shown in the
// preview, and the team_briefs preference turns them to preview-only or off.
func TestSwarmTemplateBinaryOrders(t *testing.T) {
	t.Parallel()
	c, env, _, _ := swarmTemplateE2EFixture(t)
	raw := "name='orders-e2e'\n[caps]\nverify='true'\n" +
		"[[worker]]\nid='lead'\nproject='fixture'\ntask='Lead it'\nleader=true\nrole='super'\n" +
		"[[worker]]\nid='build'\nproject='fixture'\ntask='Build it'\n" +
		"[[edge]]\nfrom='build'\nto='lead'\nkind='reports_to'\nlabel='daily'\n"
	path := filepath.Join(c.home, "orders.toml")
	swarmTemplateE2EWrite(t, path, raw)
	run := func(args ...string) string {
		t.Helper()
		out, se, code := c.runEnv(env, args...)
		if code != 0 {
			t.Fatalf("%v code=%d stdout=%s stderr=%s", args, code, out, se)
		}
		return out
	}
	run("swarm", "template", "save", "orders-e2e", "--file", path)
	ordersOf := func() []any {
		p := swarmTemplateE2EEnvelope(t, run("swarm", "run", "orders-e2e", "--json"), "swarm_plan")
		return p["workers"].([]any)
	}
	ws := ordersOf() // default is on
	o := ws[1].(map[string]any)["orders"].(map[string]any)
	text, _ := o["text"].(string)
	if !strings.HasPrefix(text, "<commandem_orders") || !strings.Contains(o["delivery"].(string), "sent") ||
		!strings.Contains(text, "<objective>Build it</objective>") || !strings.Contains(text, "- lead | squad leader | - | lead | daily") {
		t.Fatalf("default orders wrong: %v", o)
	}
	if out := run("swarm", "run", "orders-e2e"); !strings.Contains(out, "<commandem_orders") {
		t.Fatalf("text preview must show orders:\n%s", out)
	}
	run("prefs", "team_briefs", "preview")
	o = ordersOf()[1].(map[string]any)["orders"].(map[string]any)
	if !strings.Contains(o["delivery"].(string), "preview only") {
		t.Fatalf("preview mode: %v", o)
	}
	run("prefs", "team_briefs", "off")
	if _, ok := ordersOf()[1].(map[string]any)["orders"]; ok {
		t.Fatal("off must not show orders")
	}
	if _, _, code := c.runEnv(env, "prefs", "team_briefs", "maybe"); code == 0 {
		t.Fatal("an unknown value must be refused")
	}
}
