package agents

import (
	"context"
	"strings"
	"testing"
)

// The chat proxy carries privacy on the context and exports it to every
// provider child's environment; a run a child creates stamps launchPrivacy()
// from that environment. This follows the whole chain with the parent process
// saying "standard" while the context says otherwise, to show the stored run
// and its receipt take the context's decision. PutRun has no context, so the
// environment is the only path and it must agree.
func TestRunCreatedUnderAChatContextStoresTheContextsPrivacy(t *testing.T) {
	for _, tc := range []struct{ ctxMode, want string }{
		{PrivacyIncognito, PrivacyIncognito}, {PrivacyStrict, PrivacyStrict}, {PrivacyStandard, PrivacyStandard},
	} {
		t.Run(tc.ctxMode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv(PrivacyEnv, "standard") // the parent process disagrees
			t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
			ctx := WithRun(context.Background(), "r-parent", ChatPrivacy(ChatOpts{PrivacyMode: tc.ctxMode}))
			for _, kv := range withRunIDEnv([]string{PrivacyEnv + "=standard"}, ctx) {
				if k, v, ok := strings.Cut(kv, "="); ok && k == PrivacyEnv {
					t.Setenv(PrivacyEnv, v) // what the child process starts with
				}
			}
			st, err := LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			if err := st.PutRun(&AgentRun{RunID: "r-child-" + tc.ctxMode, Project: "Ghost", Phase: Queued}); err != nil {
				t.Fatal(err)
			}
			if got := st.GetRun("r-child-" + tc.ctxMode).Privacy; got != tc.want {
				t.Fatalf("stored privacy %q, want %q", got, tc.want)
			}
			if err := AppendReceipt(Receipt{Project: "Ghost", Reason: "done", RunID: "r-child-" + tc.ctxMode}); err != nil {
				t.Fatal(err)
			}
			got, _ := RecentReceipts(1)
			if got[0].Privacy != tc.want {
				t.Fatalf("receipt privacy %q, want %q", got[0].Privacy, tc.want)
			}
		})
	}
}
