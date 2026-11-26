package reviewreceipt

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gitenvtest"
	"github.com/CommandemAI/commandem/internal/missionevidence"
	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/verifier"
)

func TestMain(m *testing.M) {
	gitenvtest.Scrub()
	os.Exit(m.Run())
}

func TestReviewLandingUsesIndependentBase(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "core.hooksPath=/dev/null"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	git("config", "user.name", "Fixture")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "commit.gpgsign", "false")
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", "--", name)
		git("commit", "-m", "add "+name)
	}
	write("present.txt", "present on the unchanged base")
	base := git("rev-parse", "HEAD")
	git("checkout", "-b", "agent/fixture")
	write("work.txt", "new deliverable")
	head := git("rev-parse", "HEAD")
	subject := LandingSubject{Project: "Fixture", Branch: "agent/fixture", Head: head, MergeBase: base, Mission: "m-0123abcd"}
	report := landingReport(subject, readyreport.RedBehavioral, "test -f present.txt")
	record := verifier.Verify(context.Background(), verifier.Request{
		Project: subject.Project,
		Subject: verifier.Subject{RepoDir: repo, BaseCommit: base, WorkCommit: head, TrunkRef: "refs/heads/main"},
		Check:   verifier.Check{Command: report.TestCommand, Binding: verifier.BindingAdHoc},
	}, verifier.Deps{})
	if record.Outcome != verifier.NotDiscriminating || len(record.Arms) != 2 || record.Arms[0].Observed != "passed" {
		t.Fatalf("independent control did not pass on its unchanged base: %+v", record)
	}

	result, err := RecordLanding(missionevidence.New(t.TempDir()), subject, &report, &record)
	if err != nil {
		t.Fatal(err)
	}
	got := result.Receipt
	if got.Grade != (Grade{Outcome: verifier.NotDiscriminating, CheckQuality: NoCheck}) || got.Source != SourceVerifier || got.VerifierRecord != record.ID || got.CheckRevision != record.Check.Revision {
		t.Errorf("independently observed base pass did not override overclaim: %+v", got)
	}
}

func TestReviewLandingRecordsMissingAndCompileOnly(t *testing.T) {
	subject := LandingSubject{
		Project: "Fixture", Branch: "agent/fixture", Head: strings.Repeat("a", 40),
		MergeBase: strings.Repeat("b", 40), Mission: "m-0123abcd",
	}
	t.Run("missing", func(t *testing.T) {
		store := missionevidence.New(t.TempDir())
		missing, err := RecordLanding(store, subject, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if missing.Receipt.Grade != (Grade{Outcome: verifier.NoCheck, CheckQuality: NoCheck}) || missing.Receipt.Source != SourceMissing || !strings.Contains(missing.Warning, "review receipt missing") {
			t.Errorf("missing review should warn and record no_check: %+v", missing)
		}
		raw, err := store.Read(missing.Link)
		if err != nil {
			t.Fatal(err)
		}
		var persisted Receipt
		if err := json.Unmarshal(raw, &persisted); err != nil || persisted != missing.Receipt || persisted.Head != subject.Head {
			t.Errorf("missing review did not round-trip for this head: %+v, %v", persisted, err)
		}
		retry, err := RecordLanding(store, subject, nil, nil)
		if err != nil || retry != missing {
			t.Errorf("identical retry = %+v, %v, want original receipt %+v", retry, err, missing)
		}
	})

	t.Run("compile-only claim", func(t *testing.T) {
		report := landingReport(subject, readyreport.RedCompileOnly, "go test ./fixture")
		record := landingRecord(subject, report, verifier.Verified, "rejected")
		compile, err := RecordLanding(missionevidence.New(t.TempDir()), subject, &report, &record)
		if err != nil {
			t.Fatal(err)
		}
		if compile.Receipt.Grade != (Grade{Outcome: verifier.NotDiscriminating, CheckQuality: CompileOnlyRed}) || compile.Receipt.Source != SourceReady || compile.Receipt.VerifierRecord != record.ID {
			t.Errorf("a normal nonzero exit did not preserve the named compile-only fallback: %+v", compile)
		}
	})
}

func TestReviewLandingRequiresExactBinding(t *testing.T) {
	subject := LandingSubject{
		Project: "Fixture", Branch: "agent/fixture", Head: strings.Repeat("a", 40),
		MergeBase: strings.Repeat("b", 40), Mission: "m-0123abcd",
	}
	report := landingReport(subject, readyreport.RedBehavioral, "go test ./fixture")
	for _, tc := range []struct {
		name  string
		alter func(*verifier.Record)
	}{
		{"different project", func(rec *verifier.Record) { rec.Project = "Other" }},
		{"different head", func(rec *verifier.Record) { rec.Subject.WorkCommit = strings.Repeat("c", 40) }},
		{"different base", func(rec *verifier.Record) { rec.Subject.BaseCommit = strings.Repeat("c", 40) }},
		{"patch subject", func(rec *verifier.Record) { rec.Subject.PatchSHA256 = strings.Repeat("c", 64) }},
		{"different command", func(rec *verifier.Record) {
			rec.Check.Revision = (verifier.Check{Command: report.TestCommand + " "}).Revision()
		}},
		{"different arm commit", func(rec *verifier.Record) { rec.Arms[0].Commit = strings.Repeat("c", 40) }},
		{"overlaid base", func(rec *verifier.Record) { rec.Arms[0].Overlaid = []string{"work_test.go"} }},
		{"infrastructure error", func(rec *verifier.Record) { rec.Arms[0].Infra = "failed to prepare" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := landingRecord(subject, report, verifier.NotDiscriminating, "passed")
			tc.alter(&record)
			result, err := RecordLanding(missionevidence.New(t.TempDir()), subject, &report, &record)
			if err != nil || result.Receipt.Source != SourceReady || result.Receipt.CheckQuality != BehavioralRed {
				t.Errorf("unusable observation did not fall back to READY: %+v, %v", result, err)
			}
		})
	}
}

func TestReviewLandingKeepsAmbiguousAndAdverseOutcomes(t *testing.T) {
	subject := LandingSubject{
		Project: "Fixture", Branch: "agent/fixture", Head: strings.Repeat("a", 40),
		MergeBase: strings.Repeat("b", 40), Mission: "m-0123abcd",
	}
	report := landingReport(subject, readyreport.RedBehavioral, "go test ./fixture")
	for _, tc := range []struct {
		name     string
		verdict  verifier.Outcome
		observed string
		want     Grade
		source   EvidenceSource
	}{
		{"ambiguous rejection", verifier.Verified, "rejected", Grade{verifier.NotDiscriminating, BehavioralRed}, SourceReady},
		{"work failed despite base pass", verifier.Failed, "passed", Grade{verifier.Failed, NoCheck}, SourceVerifier},
		{"tampered check", verifier.Tampered, "rejected", Grade{verifier.Tampered, BehavioralRed}, SourceReady},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := landingRecord(subject, report, tc.verdict, tc.observed)
			result, err := RecordLanding(missionevidence.New(t.TempDir()), subject, &report, &record)
			if err != nil || result.Receipt.Grade != tc.want || result.Receipt.Source != tc.source {
				t.Errorf("grade of %s / %s = %+v, %v", tc.verdict, tc.observed, result.Receipt, err)
			}
		})
	}
}

func landingReport(subject LandingSubject, kind readyreport.RedKind, command string) readyreport.Report {
	return readyreport.Report{
		Schema: readyreport.Schema, Branch: subject.Branch, Head: subject.Head, MergeBase: subject.MergeBase,
		Mission: subject.Mission, Files: []string{"work.txt"}, RedKind: kind, TestCommand: command,
		RedThenGreen: readyreport.RedThenGreen{RedLog: "red.log", GreenLog: "green.log"},
	}
}

func landingRecord(subject LandingSubject, report readyreport.Report, outcome verifier.Outcome, observed string) verifier.Record {
	return verifier.Record{
		ID: "ver-fixture", Schema: 1, Project: subject.Project, Outcome: outcome,
		Check:   verifier.CheckInfo{Kind: "command", Revision: (verifier.Check{Command: report.TestCommand}).Revision()},
		Subject: verifier.SubjectInfo{BaseCommit: subject.MergeBase, WorkCommit: subject.Head},
		Arms: []verifier.ArmRecord{{
			Label: "base", Commit: subject.MergeBase, Observed: observed, Ran: true, BehavioralReject: observed == "rejected",
		}},
	}
}
