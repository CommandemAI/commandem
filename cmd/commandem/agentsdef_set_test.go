package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

func TestParseAgentSetPatchAcceptsTextBoolAndLists(t *testing.T) {
	patch, err := parseAgentSetPatch([]byte(`{"description":"d","permissions.allow_web":true,"tools.allow":["read"],"persona.role":""}`))
	if err != nil {
		t.Fatal(err)
	}
	want := agentdef.ScalarPatch{"description": "d", "permissions.allow_web": true, "tools.allow": []string{"read"}, "persona.role": ""}
	if !reflect.DeepEqual(patch, want) {
		t.Fatalf("got %#v", patch)
	}
	// An empty list stays an empty list (clears the capability allowlist).
	empty, err := parseAgentSetPatch([]byte(`{"tools.allow":[]}`))
	if err != nil || !reflect.DeepEqual(empty["tools.allow"], []string{}) {
		t.Fatalf("empty list: %#v %v", empty, err)
	}
}

func TestParseAgentSetPatchRefusals(t *testing.T) {
	for in, want := range map[string]string{
		`[]`:                          "JSON object",
		`{"description":3}`:           "must be text",
		`{"description":true}`:        "wrong kind",
		`{"tools.allow":"read"}`:      "wrong kind",
		`{"tools.allow":[1]}`:         "must be text",
		`{"managed.raw":"x"}`:         "not a field the editor can change",
		`{"description":"a"} {"b":1}`: "single JSON object",
		`{"description":null}`:        "must be text",
	} {
		if _, err := parseAgentSetPatch([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err=%v want %q", in, err, want)
		}
	}
}

func TestPlainPatchErrorSpeaksPlainly(t *testing.T) {
	for err, want := range map[error]string{
		errors.New("agent edit requires the structural format editor: multiline TOML requires the format editor"):                           "multi-line",
		errors.New("agent edit requires the structural format editor: targeted comment or hash-bearing binding requires the format editor"): "comment",
		errors.New("x: scalar patch cannot preserve this source form: unsupported agent field type: unknown agent capability \"teleport\""): `unknown agent capability "teleport"`,
	} {
		if got := plainPatchError(err); !strings.Contains(got, want) || strings.Contains(got, "structural format editor") {
			t.Errorf("%v -> %q", err, got)
		}
	}
	if got := plainPatchError(agentdef.ErrNewerSchema); !strings.Contains(got, "newer version") {
		t.Errorf("newer schema: %q", got)
	}
}
