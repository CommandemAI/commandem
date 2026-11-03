package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A weekly-only account reports no five_hour window. A custom statusline
// template must show that window as absent ("n/a"), never as a fabricated
// 0%, while a genuinely reported 0% and a both-window account stay numeric.
func TestStatuslineWeeklyOnlyDoesNotFabricateZero(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, rateLimits, want string
	}{
		{"weekly only", `{"seven_day":{"used_percentage":40}}`, "5h=n/a 7d=40%"},
		{"both windows", `{"five_hour":{"used_percentage":12},"seven_day":{"used_percentage":40}}`, "5h=12% 7d=40%"},
		{"reported zero stays zero", `{"five_hour":{"used_percentage":0},"seven_day":{"used_percentage":40}}`, "5h=0% 7d=40%"},
		{"null percentage is absent", `{"five_hour":{"used_percentage":null},"seven_day":{"used_percentage":40}}`, "5h=n/a 7d=40%"},
		{"null window is absent", `{"five_hour":null,"seven_day":{"used_percentage":40}}`, "5h=n/a 7d=40%"},
		{"no evidence", `{}`, "5h=n/a 7d=n/a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			p := supportPath(c.home, "settings.toml")
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("statusline_format = \"{model} 5h={5h} 7d={7d}\"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			stdin := `{"model":{"display_name":"M"},"rate_limits":` + tc.rateLimits + `}`
			out, stderr, code := c.runStdin(stdin, "statusline")
			if code != 0 {
				t.Fatalf("exit %d stderr=%s", code, stderr)
			}
			if got := strings.TrimSpace(out); got != "M "+tc.want {
				t.Fatalf("statusline = %q, want %q", got, "M "+tc.want)
			}
		})
	}
}
