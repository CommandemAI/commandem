package readyreport

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestEvidenceRoundTrip(t *testing.T) {
	data, err := Render(sampleReport())
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	fields["red_kind"] = json.RawMessage(`"compile_only"`)
	fields["test_command"] = json.RawMessage(`"go test ./internal/reviewreceipt -run TestGrade"`)
	data, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := Render(report)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(rendered, []byte(`"red_kind": "compile_only"`)) ||
		!bytes.Contains(rendered, []byte(`"test_command": "go test ./internal/reviewreceipt -run TestGrade"`)) {
		t.Fatalf("READY lost the evidence classification or exact command:\n%s", rendered)
	}
}

func TestEvidenceRejectsInvalidMetadata(t *testing.T) {
	data, err := Render(sampleReport())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, fields, want string }{
		{"unsupported kind", `"red_kind":"passed_before_change","test_command":"go test ./..."`, "red_kind"},
		{"missing exact command", `"red_kind":"behavioral"`, "test_command"},
		{"blank command", `"red_kind":"compile_only","test_command":" "`, "test_command"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := append([]byte("{"+tc.fields+","), data[1:]...)
			if _, err := Parse(input); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse error = %v, want error naming %s", err, tc.want)
			}
		})
	}
}
