package journal

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

// Synthetic fixture data is explicitly declared persistent. This helper must
// never be used as a production run-privacy resolver.
func ownedSubjectAdmission(ctx context.Context, s Subject) (SubjectPrivacy, error) {
	if err := ctx.Err(); err != nil {
		return SubjectPrivacyUnknown, err
	}
	if (s.Project != "Harbor" && s.Project != "Harbor Desk") || (s.Run == "" && s.Verification == "") {
		return SubjectPrivacyUnknown, nil
	}
	return SubjectPersistent, nil
}
func TestAuditSubjectPrivacyInNeutralProcessRefusesBeforeFilesystem(t *testing.T) {
	for _, name := range []string{"nil", "unknown", "private", "error"} {
		t.Run(name, func(t *testing.T) {
			j := fixture(t)
			var got []Refusal
			j.RefusalSink = func(r Refusal) { got = append(got, r) }
			switch name {
			case "nil":
				j.AdmitSubject = nil
			case "unknown":
				j.AdmitSubject = func(context.Context, Subject) (SubjectPrivacy, error) { return SubjectPrivacyUnknown, nil }
			case "private":
				j.AdmitSubject = func(context.Context, Subject) (SubjectPrivacy, error) { return SubjectPrivate, nil }
			case "error":
				j.AdmitSubject = func(context.Context, Subject) (SubjectPrivacy, error) {
					return SubjectPrivacyUnknown, errors.New("synthetic private metadata value must not reach logs")
				}
			}
			ops := j.fs()
			ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("subject refusal reached journal filesystem"); return nil }
			j.ops = &ops
			_, err := j.Append(context.Background(), event(t))
			if err == nil {
				t.Fatal("neutral process persisted an unadmitted subject")
			}
			if name == "private" && !errors.Is(err, ErrSuppressedIncognito) {
				t.Error("subject privacy suppression lost typed status")
			}
			if name != "private" && !errors.Is(err, ErrSubjectPrivacyUnknown) {
				t.Error("unknown subject classification lost typed status")
			}
			if len(got) != 1 {
				t.Fatalf("refusal records=%d want1", len(got))
			}
			want := "privacy_unknown"
			if name == "private" {
				want = "private_subject"
			}
			if got[0].Code != want || got[0].Operation != "append" {
				t.Errorf("wrong structured refusal: %+v", got[0])
			}
		})
	}
}
func TestAuditMixedSubjectBatchRefusesAllBeforeFilesystem(t *testing.T) {
	j := fixture(t)
	first, second := event(t), event(t)
	calls := 0
	j.AdmitSubject = func(_ context.Context, s Subject) (SubjectPrivacy, error) {
		calls++
		if s.Run == second.Subject.Run {
			return SubjectPrivate, nil
		}
		return SubjectPersistent, nil
	}
	j.RefusalSink = func(Refusal) {}
	ops := j.fs()
	ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("mixed refused batch reached filesystem"); return nil }
	j.ops = &ops
	_, err := j.AppendBatch(context.Background(), []Event{first, second})
	if !errors.Is(err, ErrSuppressedIncognito) || calls != 2 {
		t.Errorf("mixed subject discriminator was not delivered: calls=%d err=%v", calls, err)
	}
}
func TestAuditPersistentSubjectIsAllowedAndDoesNotRecordRefusal(t *testing.T) {
	j := enabledFixture(t)
	j.AdmitSubject = ownedSubjectAdmission
	count := 0
	j.RefusalSink = func(Refusal) { count++ }
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Error("healthy append reported a refusal")
	}
}
func TestAuditSubjectResolverCancellationRefusesBeforeFilesystem(t *testing.T) {
	j := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	j.AdmitSubject = func(context.Context, Subject) (SubjectPrivacy, error) { cancel(); return SubjectPersistent, nil }
	j.RefusalSink = func(Refusal) {}
	ops := j.fs()
	ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("cancelled resolver reached filesystem"); return nil }
	j.ops = &ops
	_, err := j.Append(ctx, event(t))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("subject cancellation was ignored: %v", err)
	}
}
func TestAuditRefusalContainsNoSubjectOrPayload(t *testing.T) {
	j := fixture(t)
	e := event(t)
	e.Subject.Run = "synthetic-sensitive-run"
	e.Subject.Project = "synthetic-sensitive-project"
	e.Type = "unknown"
	e.Payload = []byte(`{"reason":"synthetic sensitive prose"}`)
	var got []Refusal
	j.RefusalSink = func(r Refusal) { got = append(got, r) }
	_, err := j.Append(context.Background(), e)
	if err == nil || len(got) != 1 {
		t.Fatal("refusal not recorded exactly once")
	}
	if got[0].Operation != "append" || got[0].Code != "invalid_event" {
		t.Errorf("refusal must carry only fixed operation/code: %+v", got)
	}
	if strings.Contains(got[0].Code, "sensitive") {
		t.Fatal("refusal diagnostic leaked subject content")
	}
}
