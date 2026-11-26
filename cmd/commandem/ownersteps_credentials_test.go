package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRoadmapOwnerStepCredentialBoundary(t *testing.T) {
	aws := "AKIA" + strings.Repeat("Z", 16)
	github := "ghp_" + strings.Repeat("g", 36)
	openai := "sk-" + "proj-" + strings.Repeat("x", 24)
	password := "tiny" + "secret"
	pem := "-----BEGIN " + "PRIVATE KEY-----\n" + "c3ludGhldGlj\n" + "-----END " + "PRIVATE KEY-----"
	for _, tc := range []struct {
		name, note, payload, location string
	}{
		{"AWS field", typedCredentialNote("Access key", aws, "copy", "The lane verifies access."), aws, "field 1"},
		{"GitHub prose", "Use this credential " + github, github, "note prose"},
		{"OpenAI next", typedCredentialNote("Client ID", "demo-client-123", "inline", "Use "+openai), openai, "what_happens_next"},
		{"private key", "Credential for filing:\n" + pem, pem, "note prose"},
		{"typed private key", typedCredentialNote("Key", pem, "copy", "The lane verifies access."), pem, "field 1"},
		{"password field", typedCredentialNote("Database password", password, "copy", "The lane verifies access."), password, "field 1"},
		{"password prose", "Password: " + password, password, "note prose"},
		{"credential label", typedCredentialNote(aws, "value", "copy", "The lane verifies access."), aws, "field 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			alpha, _ := ownerStepFixture(t)
			t.Setenv("COMMANDEM_NO_REDACT", "1")
			code, out, stderr := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--expect-id", alpha,
				"--add-task", "Test credential boundary", "--task-state", "ask", "--task-note", tc.note)
			if code == 0 || !strings.Contains(stderr, tc.location) || !strings.Contains(stderr, "password manager") || !strings.Contains(stderr, "0600") {
				t.Errorf("filing exit %d lacked positional refusal and safe storage guidance", code)
			}
			for _, line := range strings.Split(tc.payload, "\n") {
				if strings.Contains(out, line) || strings.Contains(stderr, line) {
					t.Error("filing echoed part of the prohibited payload")
				}
			}
			if q := queueSteps(t).AdmiralSteps; q.Count != 0 {
				t.Errorf("filing changed the owner queue, count %d", q.Count)
			}
		})
	}

	t.Run("safe references", func(t *testing.T) {
		alpha, _ := ownerStepFixture(t)
		for _, field := range []struct{ label, value, kind string }{
			{"Apple signing key", "/local/Signing Keys/AuthKey_FIXTURE.p8", "path"},
			{"Client ID", "01234567-89ab-cdef-0123-456789abcdef", "inline"},
		} {
			addOwnerStep(t, "stepalpha", alpha, "Point to the signing reference", typedCredentialNote(field.label, field.value, field.kind, "The lane checks the reference."))
		}
		if q := queueSteps(t).AdmiralSteps; q.Count != 2 {
			t.Errorf("safe references produced %d steps, want 2", q.Count)
		}
	})
}

func typedCredentialNote(label, value, kind, next string) string {
	data, _ := json.Marshal(map[string]any{
		"fields":            []map[string]string{{"label": label, "value": value, "kind": kind}},
		"what_happens_next": next,
	})
	return "```owner-step\n" + string(data) + "\n```"
}
