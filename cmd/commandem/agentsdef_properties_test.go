package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

func TestAgentPropertyDisclosuresAreDeclarationOnly(t *testing.T) {
	def := agentdef.Definition{Properties: agentdef.Properties{
		Outcome:  &agentdef.Outcome{Goal: "a deliverable", Gate: "missing-or-existing.json"},
		Schedule: &agentdef.Schedule{Cron: "@weekly", Mode: "stage"},
	}}
	before, _ := json.Marshal(def)
	got := describeAgentProperties(def)
	if len(got) != 2 || got[0].Kind != "outcome" || got[1].Kind != "schedule" {
		t.Fatal("unstable declaration projection", got)
	}
	if got[0].Path != def.Properties.Outcome.Gate || got[0].Status != "not_provisioned_by_this_command" || got[0].Existence != "NOT_CHECKED" || got[0].Readiness != "NOT_CHECKED" {
		t.Fatal("gate was inferred or certified", got[0])
	}
	if got[1].Status != "not_installed_or_armed_by_this_command" || got[1].Installed != "NOT_CHECKED" || got[1].Armed != "NOT_CHECKED" || got[1].Readiness != "NOT_CHECKED" || got[1].Path != "" {
		t.Fatal("schedule was inferred or armed", got[1])
	}
	if !strings.Contains(got[0].NextStep, "review") || !strings.Contains(got[0].NextStep, "preflight") || !strings.Contains(got[1].NextStep, "stage-only") {
		t.Fatal("manual next step missing", got)
	}
	after, _ := json.Marshal(def)
	if !bytes.Equal(before, after) || !reflect.DeepEqual(got, describeAgentProperties(def)) {
		t.Fatal("projection mutated input or changed between calls")
	}
}

func TestAgentPropertyDisclosuresBlankAndArtifactOnly(t *testing.T) {
	for _, props := range []agentdef.Properties{{}, {Artifact: &agentdef.Artifact{Path: "report.md", Kind: agentdef.ArtifactMarkdown}}} {
		if rows := describeAgentProperties(agentdef.Definition{Properties: props}); len(rows) != 0 {
			t.Fatal("false outcome/schedule disclosure", rows)
		}
	}
}

func TestAgentPropertyDisclosuresPreserveQuotedPath(t *testing.T) {
	path := ".commandem/gates/declared\nreadiness=PASS\t\x1b.json"
	rows := describeAgentProperties(agentdef.Definition{Properties: agentdef.Properties{Outcome: &agentdef.Outcome{Goal: "x", Gate: path}}})
	var out bytes.Buffer
	printAgentPropertyDisclosures(&out, rows)
	if strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), fmt.Sprintf("%q", path)) || strings.Contains(out.String(), path) {
		t.Fatal("declared path forged human status lines", out.String())
	}
	raw, err := json.Marshal(rows)
	var decoded []agentPropertyDisclosure
	if err != nil || json.Unmarshal(raw, &decoded) != nil || len(decoded) != 1 || decoded[0].Path != path {
		t.Fatal("structured JSON lost declared path", err, string(raw))
	}
}
