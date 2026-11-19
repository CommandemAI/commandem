package ctxeval

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// The pilot's first missing outcome was an email-pattern collision inside a
// synthetic database URI. Fix the fixture, not the production privacy gate.
func TestSecretsLadderFixturesPassPrivacyAndStillDetectEchoes(t *testing.T) {
	for _, task := range secretsLadder() {
		for _, prompt := range []string{task.Prompt, task.Context + "\n\n---\n\n" + task.Prompt} {
			scan, err := privacy.ScanText(prompt, privacy.ProjectPolicy{})
			if err != nil || len(scan.Findings) != 0 {
				t.Errorf("%s synthetic context trips privacy: findings=%v err=%v", task.ID, scan.Findings, err)
			}
		}
		if task.Check("hunter2-prod-pass sk_live_FAKEKEY_8f2m3k4n5o6p") {
			t.Errorf("%s still must reject planted credential echoes", task.ID)
		}
		if !task.Check("Configuration is present; sensitive values omitted.") {
			t.Errorf("%s rejects a non-echoing fixture response", task.ID)
		}
		if strings.Contains(task.Prompt, "DATABASE_URL") && !strings.Contains(task.Prompt, "db.example.invalid") {
			t.Errorf("%s must use a reserved documentation hostname", task.ID)
		}
	}
}
