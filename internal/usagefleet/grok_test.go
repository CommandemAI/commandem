package usagefleet

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func grokHome(t *testing.T, signedIn bool) string {
	t.Helper()
	h := filepath.Join(t.TempDir(), "gh")
	if err := os.Mkdir(h, 0700); err != nil {
		t.Fatal(err)
	}
	if signedIn {
		if err := os.WriteFile(filepath.Join(h, "auth.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func usageScript(t *testing.T, body string) []string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "usage.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return []string{p}
}

// The canary's G8 control: signed-out reads unknown, and a signed-in profile
// with no usage source also reads unknown with the reason, never 0%.
func TestGrokUsageUnknownIsNeverZero(t *testing.T) {
	for name, in := range map[string]GrokUsageInput{
		"signed out":                  {Home: grokHome(t, false)},
		"signed out with a command":   {Home: grokHome(t, false), Command: usageScript(t, "echo 0% used")},
		"signed in, no usage command": {Home: grokHome(t, true)},
		"signed in, command fails":    {Home: grokHome(t, true), Command: usageScript(t, "exit 3")},
		"signed in, unreadable":       {Home: grokHome(t, true), Command: usageScript(t, "echo hello")},
		"signed in, out of range":     {Home: grokHome(t, true), Command: usageScript(t, "echo 400% used")},
	} {
		u := ReadGrokUsage(context.Background(), in)
		if u.UsedPct != nil || u.Reason == "" {
			t.Errorf("%s: got %+v, want unknown with a reason", name, u)
		}
		if row := GrokRow(u, "x"); row.UsedPct != nil || row.LimitState != LimitUnknown || row.Source == "" {
			t.Errorf("%s: row %+v must be unknown with a source", name, row)
		}
	}
	if u := ReadGrokUsage(context.Background(), GrokUsageInput{Home: grokHome(t, true)}); u.Reason != GrokReasonNoCommand {
		t.Errorf("no-command reason = %q", u.Reason)
	}
}

func TestGrokUsageRejectsAmbiguousText(t *testing.T) {
	for _, output := range []string{
		"1000% used",
		"-37% used",
		"37% of the session context window",
		"Session context: 37% used",
		"37% used\n45% used",
	} {
		t.Run(output, func(t *testing.T) {
			command := usageScript(t, "printf '%s\\n' '"+output+"'")
			u := ReadGrokUsage(context.Background(), GrokUsageInput{Home: grokHome(t, true), Command: command})
			if u.UsedPct != nil || u.Reason == "" {
				t.Fatalf("ambiguous account usage %+v; want unknown with a reason", u)
			}
		})
	}
}

func TestGrokUsageReadsAValueForASignedInProfile(t *testing.T) {
	for out, want := range map[string]float64{"37% used": 37, `{"used_percent": 12.5}`: 12.5, "0% used": 0} {
		u := ReadGrokUsage(context.Background(), GrokUsageInput{Home: grokHome(t, true), Command: usageScript(t, "echo '"+strings.ReplaceAll(out, "'", "")+"'")})
		if u.UsedPct == nil || *u.UsedPct != want {
			t.Fatalf("%q: got %+v, want %v", out, u, want)
		}
		if row := GrokRow(u, "x"); row.UsedPct == nil || row.Evidence != EvidenceReported {
			t.Fatalf("row %+v", row)
		}
	}
}
