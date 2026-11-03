package swarmtemplate

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

const noDefinitionTemplate = `name = "audit-team"
description = "plain roster"

[caps]
max_turns = 25
max_budget_usd = 7
fanout = 3
verify = "go test ./..."

[routing]
effort = "high"

[[worker]]
project = "Commandem"
task = "Audit it"
agent = "claude"
`

// Golden: a template without the new key keeps its exact parse, rendered JSON
// and revision (the store's revision is sha256 of the bytes, which Parse never
// touches; asserted here so a future re-encode in Parse would trip it).
func TestNoDefinitionKeepsParseAndRevision(t *testing.T) {
	data := []byte(noDefinitionTemplate)
	tpl, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	want := &Template{
		Name: "audit-team", Description: "plain roster",
		Caps:    Caps{MaxTurns: int64(25), MaxBudgetUSD: int64(7), Fanout: int64(3), Verify: "go test ./..."},
		Routing: Routing{Effort: "high"},
		Workers: []Worker{{Project: "Commandem", Task: "Audit it", Agent: "claude"}},
	}
	if !reflect.DeepEqual(tpl, want) {
		t.Fatalf("parse changed:\n got %#v\nwant %#v", tpl, want)
	}
	plan, err := Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(plan)
	if strings.Contains(string(b), "definition") {
		t.Fatalf("plan JSON gained a definition key: %s", b)
	}
	const wantJSON = `{"name":"audit-team","description":"plain roster","caps":{"max_turns":25,"max_budget_usd":7,"fanout":3,"verify":"go test ./..."},"targets":{},"task":{},"routing":{"effort":"high"},"workers":[{"project":"Commandem","task":"Audit it","agent":"claude"}]}`
	if string(b) != wantJSON {
		t.Fatalf("plan JSON changed:\n got %s\nwant %s", b, wantJSON)
	}
	v := versionOf("audit-team", 1, data, time.Unix(0, 0))
	if v.Revision != fmt.Sprintf("%x", sha256.Sum256(data)) {
		t.Fatalf("revision is not the byte hash")
	}
}

func TestDefinitionParsesOnWorkerAndRouting(t *testing.T) {
	tpl, err := Parse([]byte(`name = "x"
[routing]
definition = "library:worker@2"
[[worker]]
project = "A"
task = "t"
definition = "project:bug-hunter-auditor"
[[worker]]
project = "B"
task = "t"
`))
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Routing.Definition != "library:worker@2" || tpl.Workers[0].Definition != "project:bug-hunter-auditor" || tpl.Workers[1].Definition != "" {
		t.Fatalf("definition not parsed: %#v", tpl)
	}
	p, err := Render(tpl, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.WorkerDefinition(0) != "project:bug-hunter-auditor" || p.WorkerDefinition(1) != "library:worker@2" || p.WorkerDefinition(9) != "" {
		t.Fatalf("effective definition wrong: %q %q", p.WorkerDefinition(0), p.WorkerDefinition(1))
	}
}

func TestDefinitionRefusals(t *testing.T) {
	worker := func(def string) string {
		return "name = \"x\"\n[[worker]]\nproject = \"A\"\ntask = \"t\"\ndefinition = \"" + def + "\"\n"
	}
	cases := map[string]string{
		"pinned project":    worker("project:x@2"),
		"bad source":        worker("remote:x"),
		"uppercase slug":    worker("library:Bad"),
		"zero version":      worker("library:x@0"),
		"leading zero ver":  worker("library:x@01"),
		"empty slug":        worker("library:"),
		"trailing junk":     worker("library:x@2 "),
		"routing malformed": "name = \"x\"\n[routing]\ndefinition = \"nope\"\n[[worker]]\nproject = \"A\"\ntask = \"t\"\n",
		"loadout (worker)":  "name = \"x\"\n[routing]\nloadout = \"l\"\n[[worker]]\nproject = \"A\"\ntask = \"t\"\ndefinition = \"library:x\"\n",
		"loadout (routing)": "name = \"x\"\n[routing]\nloadout = \"l\"\ndefinition = \"library:x\"\n[[worker]]\nproject = \"A\"\ntask = \"t\"\n",
		"decompose":         "name = \"x\"\n[routing]\ndefinition = \"library:x\"\n[targets]\nprojects = [\"A\"]\n[task]\ndecompose = true\n",
	}
	for name, src := range cases {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected refusal", name)
		}
	}
	for _, ok := range []string{"project:x", "library:x", "library:x@1", "library:a-b-1@12"} {
		if _, err := Parse([]byte(worker(ok))); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
}

func TestDefinitionParameterSubstitution(t *testing.T) {
	tpl, err := Parse([]byte(`name = "x"
[params.who]
default = "auditor"
[routing]
definition = "library:{{who}}@2"
[[worker]]
project = "A"
task = "t"
definition = "project:{{who}}"
`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Render(tpl, map[string]string{"who": "spec-extractor"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Routing.Definition != "library:spec-extractor@2" || p.Workers[0].Definition != "project:spec-extractor" {
		t.Fatalf("not substituted: %#v", p)
	}
	if tpl.Routing.Definition != "library:{{who}}@2" {
		t.Fatalf("source template mutated")
	}
	// A substituted value that breaks the grammar is refused at render.
	if _, err := Render(tpl, map[string]string{"who": "Bad Slug"}); err == nil {
		t.Fatal("expected render refusal for malformed substituted ref")
	}
	// Substitution cannot smuggle a definition next to a loadout either.
	lo, err := Parse([]byte(`name = "x"
[params.l]
default = ""
[routing]
loadout = "{{l}}"
[[worker]]
project = "A"
task = "t"
definition = "library:x"
`))
	if err == nil {
		if _, err = Render(lo, nil); err == nil {
			t.Fatal("expected loadout+definition refusal")
		}
	}
}

// Review blocker 1: a declared definition slot that is empty (literally or
// after parameter substitution) must refuse, never silently drop the
// definition.
func TestEmptyDefinitionSlotRefused(t *testing.T) {
	for name, src := range map[string]string{
		"literal worker":   "name='x'\n[[worker]]\nproject='A'\ntask='t'\ndefinition=''\n",
		"literal routing":  "name='x'\n[routing]\ndefinition=''\n[[worker]]\nproject='A'\ntask='t'\n",
		"worker param":     "name='x'\n[params]\nd={default=''}\n[[worker]]\nproject='A'\ntask='t'\ndefinition='{{d}}'\n",
		"routing param":    "name='x'\n[params]\nd={default=''}\n[routing]\ndefinition='{{d}}'\n[[worker]]\nproject='A'\ntask='t'\n",
		"mixed per worker": "name='x'\n[params]\nd={default=''}\n[[worker]]\nproject='A'\ntask='t'\ndefinition='project:ok'\n[[worker]]\nproject='B'\ntask='t'\ndefinition='{{d}}'\n",
	} {
		tpl, err := Parse([]byte(src))
		if err == nil {
			_, err = Render(tpl, nil)
		}
		if err == nil || !strings.Contains(err.Error(), "definition slot is empty") {
			t.Fatalf("%s: want 'definition slot is empty', got %v", name, err)
		}
	}
	// A filled parameter still works.
	tpl, err := Parse([]byte("name='x'\n[params]\nd={default='project:ok'}\n[[worker]]\nproject='A'\ntask='t'\ndefinition='{{d}}'\n"))
	if err != nil {
		t.Fatal(err)
	}
	if p, err := Render(tpl, nil); err != nil || p.WorkerDefinition(0) != "project:ok" {
		t.Fatalf("%v %v", p, err)
	}
}
