package agentpolicy

import "testing"

func TestPostureEvidenceNotifiesOutsideTheFiles(t *testing.T) {
	e, _, _ := newEvidence(t)
	var got []PostureCall
	e.SetNotifier(func(c PostureCall) { got = append(got, c) })
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(`{"id":"tu1"}`)); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "tu1" {
		t.Fatalf("the notifier (the in-chat copy) was not called: %v", got)
	}
}
