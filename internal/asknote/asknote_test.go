package asknote

import (
	"strings"
	"testing"
)

func TestValidateNamesTheField(t *testing.T) {
	long := strings.Repeat("x", MaxItemChars+1)
	cases := []struct {
		name string
		n    AskNote
		want string
	}{
		{"empty when", AskNote{}, "when is required"},
		{"long when", AskNote{When: strings.Repeat("w", MaxWhenChars+1)}, "when exceeds 200"},
		{"multiline when", AskNote{When: "a\nb"}, "when must be a single line"},
		{"too many ask_for", AskNote{When: "w", AskFor: []string{"1", "2", "3", "4", "5", "6"}}, "ask_for has 6"},
		{"long never_ask", AskNote{When: "w", NeverAsk: []string{"ok", long}}, "never_ask[1] exceeds 120"},
		{"blank ask_for", AskNote{When: "w", AskFor: []string{" "}}, "ask_for[0] is empty"},
	}
	for _, c := range cases {
		err := c.n.Validate()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want containing %q", c.name, err, c.want)
		}
	}
	ok := AskNote{When: "audits", AskFor: []string{"a"}, NeverAsk: []string{"write code"}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestOneLine(t *testing.T) {
	n := AskNote{When: "audits and second opinions", NeverAsk: []string{"write code", "run paid experiments"}}
	if got, want := n.OneLine(), "audits and second opinions; never: write code, run paid experiments"; got != want {
		t.Fatalf("got %q", got)
	}
	if got := (AskNote{When: "x"}).OneLine(); got != "x" {
		t.Fatalf("got %q", got)
	}
}
