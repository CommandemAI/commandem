package main

// TestRealStreamOutputValidatesAgainstContractSchema is the stream-protocol
// sibling of contract_schema_test.go's
// TestRealHandlerOutputValidatesAgainstContractSchema: it drives the REAL
// `commandem stream` emission code (stream.Encoder + marshalProjectsWithBucket,
// the exact functions streamTickOptions calls) rather than a hand-written
// fixture, decodes the NDJSON lines it produces, and validates each against
// its generated contract/schema/stream_*.v1.json -- proving what the server
// actually emits conforms, not just that a fixture is schema-shaped.

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/stream"
)

func TestRealStreamOutputValidatesAgainstContractSchema(t *testing.T) {
	schemas := map[string][]byte{}
	for _, spec := range contract.Payloads() {
		data, err := contract.GenerateSchema(spec)
		if err != nil {
			t.Fatal(err)
		}
		schemas[spec.ID] = data
	}
	validate := func(t *testing.T, payload string, line []byte) {
		t.Helper()
		var instance any
		if err := json.Unmarshal(line, &instance); err != nil {
			t.Fatalf("%s: emitted line is not valid JSON: %v (%s)", payload, err, line)
		}
		schemaBytes, ok := schemas[payload]
		if !ok {
			t.Fatalf("no generated schema registered for payload %q", payload)
		}
		if err := validateAgainstContractSchema(instance, schemaBytes); err != nil {
			t.Fatalf("live %s output failed its generated schema: %v\nline: %s", payload, err, line)
		}
	}

	var buf bytes.Buffer
	enc := stream.NewEncoder(&buf)

	enc.Hello()

	checkOK := false
	attn := project.Project{
		Name: "Commandem", WorkingDir: "/tmp/commandem", IsPeriodic: true,
		CheckOK: &checkOK,
		CheckResults: []project.CheckResult{
			{Name: "go vet", OK: false, Msg: "exit status 1"},
		},
	}
	idle := project.Project{Name: "research-notes", WorkingDir: "/tmp/research-notes"}
	now := time.Now()
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	projBytes := marshalProjectsWithBucket([]project.Project{attn, idle}, state, now)
	enc.SnapshotFull(json.RawMessage(projBytes), false,
		[]fleetAttnItem{{Run: "homelab:1", Node: "homelab", Project: "Pathem", Phase: "failed", Reason: "failed"}},
		[]smartGroupMembership{{Name: "needs-review", Expr: "dirty", Matches: []string{"Commandem"}}})

	enc.AttentionEnter("Commandem")
	enc.AttentionLeave("Commandem")
	enc.Error("state load failed; acks/snoozes disabled until fixed: unexpected end of JSON input")

	if err := enc.Err(); err != nil {
		t.Fatalf("encoder: %v", err)
	}

	lines := bytes.Split(bytes.TrimRight(buf.Bytes(), "\n"), []byte("\n"))
	wantEvents := []string{"hello", "snapshot", "attention_enter", "attention_leave", "error"}
	wantPayloads := []string{"stream_hello", "stream_snapshot", "stream_attention_enter", "stream_attention_leave", "stream_error"}
	if len(lines) != len(wantEvents) {
		t.Fatalf("emitted %d lines, want %d: %s", len(lines), len(wantEvents), buf.String())
	}
	for i, line := range lines {
		var envelope struct {
			Event string `json:"event"`
		}
		if err := json.Unmarshal(line, &envelope); err != nil {
			t.Fatalf("line %d: %v", i, err)
		}
		if envelope.Event != wantEvents[i] {
			t.Fatalf("line %d event = %q, want %q", i, envelope.Event, wantEvents[i])
		}
		t.Run(wantPayloads[i], func(t *testing.T) {
			validate(t, wantPayloads[i], line)
		})
	}
}
