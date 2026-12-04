package safeerr

import (
	"errors"
	"io/fs"
	"os"
	"testing"
)

func TestReportNeverReturnsErrorText(t *testing.T) {
	_, err := os.Open("/Users/someone/secret/file.json")
	if err == nil {
		t.Skip("fixture path exists")
	}
	if got := Report("read config", err, "Could not read the configuration."); got != "Could not read the configuration." {
		t.Fatalf("Report returned %q", got)
	}
	if got := Report("x", errors.New("token sk-abcdefghijklmnop"), "safe"); got != "safe" || got == "" {
		t.Fatalf("Report returned %q", got)
	}
	if got := Report("x", nil, "safe"); got != "safe" {
		t.Fatalf("nil error: %q", got)
	}
	_ = fs.ErrNotExist
}

func TestCleanPassesPeopleTextAndBlocksLeaks(t *testing.T) {
	if got := Clean("Your usage limit is reached; try again later.", "fallback"); got != "Your usage limit is reached; try again later." {
		t.Fatalf("clean text was replaced: %q", got)
	}
	for _, bad := range []string{
		"open /Users/someone/x: no such file or directory",
		"exit status 1",
		"unexpected end of JSON input",
		"Bearer abcdefgh12345678",
		"",
	} {
		if got := Clean(bad, "fallback"); got != "fallback" {
			t.Errorf("Clean(%q) = %q, want fallback", bad, got)
		}
	}
}
