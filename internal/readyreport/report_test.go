package readyreport

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func sampleReport() Report {
	return Report{
		Schema:    Schema,
		Branch:    "agent/codex-7",
		Head:      "a7123cb81069234f12e9042478e8b75e201992b3",
		MergeBase: "f88f95cc8691d39472f8b2281a61db410b140c20",
		Files:     []string{"internal/readyreport/report.go", "docs/READY report.md"},
		RedThenGreen: RedThenGreen{
			RedLog:   "evidence/ready report red.log",
			GreenLog: "evidence/ready report green.log",
		},
		Caveats: []string{"Package checks only.", "Notes can include \"quotes\".\nThe newline is preserved."},
		Mission: "m-dba62cfd",
	}
}

func TestReportRoundTrip(t *testing.T) {
	golden, err := os.ReadFile("testdata/ready.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	want := sampleReport()
	report, err := Parse(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(report, want) {
		t.Fatalf("parsed report = %#v, want %#v", report, want)
	}
	rendered, err := Render(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(rendered) != string(golden) {
		t.Fatalf("rendered report differs from golden:\n%s", rendered)
	}
}

func TestParseRejectsIncompleteReport(t *testing.T) {
	golden, err := os.ReadFile("testdata/ready.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, old, replacement, field string
	}{
		{"missing merge base", "  \"merge_base\": \"f88f95cc8691d39472f8b2281a61db410b140c20\",\n", "", "merge_base"},
		{"missing red log", "    \"red_log\": \"evidence/ready report red.log\",\n", "", "red_then_green.red_log"},
		{"blank green log", "\"evidence/ready report green.log\"", "\" \"", "red_then_green.green_log"},
		{"missing schema", "  \"schema\": \"ready.v1\",\n", "", "schema"},
		{"unknown schema", "\"ready.v1\"", "\"ready.v2\"", "schema"},
		{"blank branch", "\"agent/codex-7\"", "\"\"", "branch"},
		{"null head", "\"a7123cb81069234f12e9042478e8b75e201992b3\"", "null", "head"},
		{"empty files", "\"internal/readyreport/report.go\",\n    \"docs/READY report.md\"", "", "files"},
		{"blank file", "\"docs/READY report.md\"", "\" \"", "files[1]"},
		{"missing mission", ",\n  \"mission\": \"m-dba62cfd\"", "", "mission"},
		{"trailing document", "}\n", "}\n{}", "ready.v1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := strings.Replace(string(golden), tt.old, tt.replacement, 1)
			if input == string(golden) {
				t.Fatal("test fixture did not change")
			}
			_, err := Parse([]byte(input))
			if err == nil || !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("Parse error = %v, want an error naming %s", err, tt.field)
			}
		})
	}
}

func TestRenderRejectsIncompleteReport(t *testing.T) {
	report := sampleReport()
	report.MergeBase = ""
	rendered, err := Render(report)
	if err == nil || !strings.Contains(err.Error(), "merge_base") || len(rendered) != 0 {
		t.Fatalf("Render = %q, %v, want no output and an error naming merge_base", rendered, err)
	}
}

func TestRenderDefaultsSchemaAndEmptyCaveats(t *testing.T) {
	report := sampleReport()
	report.Schema = ""
	report.Caveats = nil
	rendered, err := Render(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), `"caveats": []`) {
		t.Fatalf("Render = %s, want an empty caveats array", rendered)
	}
	got, err := Parse(rendered)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema != Schema || len(got.Caveats) != 0 {
		t.Fatalf("Parse = %#v, want ready.v1 and no caveats", got)
	}
}
