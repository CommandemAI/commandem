package agents

import (
	"os"
	"testing"
)

func TestLiteralHeredocBodyDoesNotTriggerApproval(t *testing.T) {
	for _, header := range []string{"<<EOF", "<<'EOF'", `<<"EOF"`, "<<-EOF"} {
		t.Run(header, func(t *testing.T) {
			command := "cat > File.swift " + header + "\n\tClaude end_turn, Codex task_complete\n\tclaude is just prose\n"
			terminator := "EOF\n"
			if header == "<<-EOF" {
				terminator = "\t" + terminator
			}
			command += terminator
			if got := sharedCommandRestriction(command); got != "" {
				t.Fatalf("literal heredoc classified as %q", got)
			}
			if got := sharedCommandRestriction(command + "claude -p x"); got != "floor" {
				t.Fatalf("command after terminator classified as %q, want floor", got)
			}
		})
	}
}

func TestReportedHeredocDoesNotTriggerApproval(t *testing.T) {
	path := os.Getenv("COMMANDEM_TEST_REPORTED_HEREDOC")
	if path == "" {
		t.Skip("optional local incident capture")
	}
	command, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := sharedCommandRestriction(string(command)); got != "" {
		t.Fatalf("captured heredoc classified as %q", got)
	}
}
