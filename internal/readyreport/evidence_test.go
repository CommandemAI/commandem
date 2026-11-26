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

func TestRedKindCanonicalAndReceiptSpellings(t *testing.T) {
	for _, tc := range []struct {
		canonical, alias RedKind
		command          string
	}{
		{RedBehavioral, "behavioral_red", "go test ./example"},
		{RedCompileOnly, "compile_only_red", "go test ./example"},
		{RedNone, "no_check", ""},
	} {
		for _, kind := range []RedKind{tc.canonical, tc.alias} {
			t.Run(string(kind), func(t *testing.T) {
				report := sampleReport()
				report.RedKind, report.TestCommand = tc.canonical, tc.command
				data, err := Render(report)
				if err != nil {
					t.Fatal(err)
				}
				wire := bytes.Replace(data, []byte(`"red_kind": "`+string(tc.canonical)+`"`), []byte(`"red_kind": "`+string(kind)+`"`), 1)
				got, err := Parse(wire)
				if err != nil || got.RedKind != tc.canonical || got.TestCommand != tc.command {
					t.Fatalf("Parse(%q) = %q, %q, %v; want %q, %q", kind, got.RedKind, got.TestCommand, err, tc.canonical, tc.command)
				}

				report.RedKind = kind
				rendered, err := Render(report)
				if err != nil || !bytes.Equal(rendered, data) {
					t.Fatalf("Render(%q) = %s, %v; want canonical report", kind, rendered, err)
				}
			})
		}
	}
}

func TestUnknownRedKindListsCanonicalChoices(t *testing.T) {
	report := sampleReport()
	report.RedKind = "unrecognized"
	_, err := Render(report)
	if err == nil || !strings.Contains(err.Error(), "behavioral, compile_only, none") {
		t.Fatalf("Render error = %v, want the allowed red_kind choices", err)
	}
}
