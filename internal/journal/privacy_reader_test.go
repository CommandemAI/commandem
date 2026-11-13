package journal

import (
	"context"
	"errors"
	"testing"
)

func TestAuditPrivacyReaderOnlyExplicitStandardAdmits(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		found       bool
		want        SubjectPrivacy
	}{
		{"standard", "standard", true, SubjectPersistent},
		{"incognito", "incognito", true, SubjectPrivate},
		{"strict", "strict", true, SubjectPrivate},
		{"unknown", "unknown", true, SubjectPrivacyUnknown},
		{"legacy-empty", "", true, SubjectPrivacyUnknown},
		{"unrecognized", "public", true, SubjectPrivacyUnknown},
		{"missing", "standard", false, SubjectPrivacyUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			admit := SubjectAdmissionFromRunPrivacy(func(id string) (string, bool) {
				calls++
				if id != "owned-run" {
					t.Error("reader received wrong bound subject id")
				}
				return tc.value, tc.found
			})
			got, err := admit(context.Background(), Subject{Project: "Harbor Desk", Run: "owned-run"})
			if got != tc.want || err != nil || calls != 1 {
				t.Errorf("classification got=%v err=%v calls=%d want=%v", got, err, calls, tc.want)
			}
		})
	}
}
func TestAuditPrivacyReaderMissingBindingsAndCancellationFailClosed(t *testing.T) {
	s := Subject{Project: "Harbor Desk", Run: "owned-run"}
	got, err := SubjectAdmissionFromRunPrivacy(nil)(context.Background(), s)
	if got != SubjectPrivacyUnknown || err != nil {
		t.Error("nil reader was upgraded")
	}
	calls := 0
	admit := SubjectAdmissionFromRunPrivacy(func(string) (string, bool) { calls++; return "standard", true })
	got, err = admit(context.Background(), Subject{Project: "Harbor Desk", Verification: "verification-without-run"})
	if got != SubjectPrivacyUnknown || err != nil || calls != 0 {
		t.Error("missing bound run was guessed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err = admit(ctx, s)
	if got != SubjectPrivacyUnknown || !errors.Is(err, context.Canceled) || calls != 0 {
		t.Error("cancelled reader still ran")
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	admit = SubjectAdmissionFromRunPrivacy(func(string) (string, bool) { cancel(); return "standard", true })
	got, err = admit(ctx, s)
	if got != SubjectPrivacyUnknown || !errors.Is(err, context.Canceled) {
		t.Error("classification ignored cancellation during reader")
	}
}
