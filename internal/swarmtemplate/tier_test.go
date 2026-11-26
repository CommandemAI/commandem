package swarmtemplate

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTierParsesOnRoutingAndWorker(t *testing.T) {
	tpl, err := Parse([]byte("name='t'\n[routing]\ntier='worker'\n[[worker]]\nproject='a'\ntask='x'\ntier='super'\n[[worker]]\nproject='a'\ntask='y'\n"))
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Routing.Tier != "worker" || tpl.Workers[0].Tier != "super" || tpl.Workers[1].Tier != "" {
		t.Fatalf("tiers not parsed: %+v %+v", tpl.Routing, tpl.Workers)
	}
	p, err := Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	if !strings.Contains(string(b), `"tier":"super"`) || !strings.Contains(string(b), `"tier":"worker"`) {
		t.Fatalf("plan json lost tier: %s", b)
	}
}

func TestUnknownTierRefusedWithField(t *testing.T) {
	_, err := Parse([]byte("name='t'\n[[worker]]\nproject='a'\ntask='x'\ntier='mighty'\n"))
	if err == nil || !strings.Contains(err.Error(), "worker 1") || !strings.Contains(err.Error(), `"mighty"`) {
		t.Fatalf("want a refusal naming worker 1 and the value, got %v", err)
	}
	_, err = Parse([]byte("name='t'\n[routing]\ntier='mighty'\n[[worker]]\nproject='a'\ntask='x'\n"))
	if err == nil || !strings.Contains(err.Error(), "routing") {
		t.Fatalf("want a refusal naming routing, got %v", err)
	}
}

func TestTierPlaceholderRendersAndIsChecked(t *testing.T) {
	src := "name='t'\n[params]\nlevel={default='trivial'}\n[[worker]]\nproject='a'\ntask='x'\ntier='{{level}}'\n"
	tpl, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Render(tpl, nil)
	if err != nil || p.Workers[0].Tier != "trivial" {
		t.Fatalf("placeholder: %v %+v", err, p)
	}
	if _, err := Render(tpl, map[string]string{"level": "mighty"}); err == nil || !strings.Contains(err.Error(), "tier") {
		t.Fatalf("rendered bad tier must be refused: %v", err)
	}
}

func TestNoTierTemplateIsUnchanged(t *testing.T) {
	tpl, err := Parse([]byte(noEdgeSrc))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := Render(tpl, nil)
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "tier") {
		t.Fatalf("tier leaked into a template without one: %s", b)
	}
}
