package findings_test

import (
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef/findings"
)

// Exercise the exported boundary, not a copied JSON decoder. A successful
// prefix must never hide a second document or malformed trailing bytes.
func TestParseRequiresExactlyOneJSONDocument(t *testing.T) {
	const report = `[{"file":"internal/fixture.go","line":7,"grade":"confirmed","detail":"private reproducible fixture"}]`
	want := []findings.Finding{{File: "internal/fixture.go", Line: 7, Grade: findings.GradeConfirmed, Detail: "private reproducible fixture"}}
	for _, tc := range []struct {
		name  string
		data  string
		valid bool
	}{
		{"one-array", report, true},
		{"json-whitespace-only", " \t\r\n" + report + "\n\t\r ", true},
		{"second-array", report + "\n[]", false},
		{"second-object", report + " {}", false},
		{"second-string", report + ` "extra"`, false},
		{"second-number", report + " 17", false},
		{"second-boolean", report + " true", false},
		{"second-null", report + " null", false},
		{"malformed-trailing-object", report + " {", false},
		{"trailing-non-json", report + " not-json", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := findings.Parse([]byte(tc.data))
			if tc.valid {
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("valid one-document report changed: got=%+v err=%v", got, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("TRAILING_DOCUMENT_ACCEPTED accepted_findings=%d", len(got))
			}
			if len(got) != 0 {
				t.Fatalf("rejected report exposed accepted prefix findings=%d err=%v", len(got), err)
			}
		})
	}
}
