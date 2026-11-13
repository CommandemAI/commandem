package journal

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestAuditOwnerPayloadIsContentFreeAtPackageBoundary(t *testing.T) {
	for name, payload := range map[string]string{
		"prompt":    `{"reason":"reviewed","prompt":"synthetic private prose"}`,
		"diff":      `{"diff":"synthetic diff"}`,
		"output":    `{"output":"synthetic output"}`,
		"session":   `{"session_id":"synthetic-session"}`,
		"nested":    `{"reason":{"text":"reviewed"}}`,
		"null":      `{"reason":null}`,
		"duplicate": `{"reason":"first","reason":"second"}`,
		"long":      `{"reason":"` + strings.Repeat("x", 201) + `"}`,
		"multiline": `{"reason":"line one\nline two"}`,
	} {
		t.Run(name, func(t *testing.T) {
			j := fixture(t)
			e := event(t)
			e.Payload = json.RawMessage(payload)
			_, err := j.Append(context.Background(), e)
			if !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("owner payload escaped package admission: %v", err)
			}
			if len(contents(t, j.segmentPath())) != 0 {
				t.Fatal("refused owner payload persisted bytes")
			}
		})
	}
}
func TestAuditOwnerReasonRedactsEvenWhenDisplayRedactionIsDisabled(t *testing.T) {
	j := enabledFixture(t)
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	synthetic := strings.Join([]string{"sk", "ant", strings.Repeat("x", 24)}, "-")
	e := event(t)
	e.Payload, _ = json.Marshal(map[string]string{"reason": synthetic})
	if _, err := j.Append(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	b := contents(t, j.segmentPath())
	if strings.Contains(string(b), synthetic) || !strings.Contains(string(b), "[redacted:anthropic-key]") {
		t.Fatal("package persisted unredacted synthetic credential")
	}
}
func TestAuditOwnerPlainReasonAndEmptyPayloadRemainAllowed(t *testing.T) {
	for _, payload := range []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"reason":"superseded by a retry"}`)} {
		j := enabledFixture(t)
		e := event(t)
		e.Payload = payload
		if _, err := j.Append(context.Background(), e); err != nil {
			t.Fatalf("healthy plain owner payload refused: %v", err)
		}
	}
}
