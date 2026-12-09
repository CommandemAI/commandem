package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/missionevidence"
	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/reviewreceipt"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/verifier"
)

const fixtureReadyMission = "m-3210abcd"

func makeReadyCommit(t *testing.T, f takeLeaseFixture, wt string) readyreport.Report {
	t.Helper()
	files := []string{"ready-proof.txt"}
	writeF(t, filepath.Join(wt, files[0]), "completed\n")
	gitIn(t, wt, "add", files[0])
	gitIn(t, wt, "commit", "-m", "delivery", "-m", "Mission: "+fixtureReadyMission)
	return readyreport.Report{
		Schema: readyreport.Schema, Branch: "agent/codex-1",
		Head:      keepGit(t, wt, "rev-parse", "HEAD"),
		MergeBase: keepGit(t, f.repo, "rev-parse", "HEAD"),
		Files:     files, Mission: fixtureReadyMission,
		RedThenGreen: readyreport.RedThenGreen{RedLog: "red.log", GreenLog: "green.log"},
		RedKind:      readyreport.RedCompileOnly, TestCommand: "test -f ready-proof.txt",
	}
}

func saveReadyFixture(t *testing.T, report readyreport.Report) string {
	t.Helper()
	body, err := readyreport.Render(report)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ready.json")
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readReadyEvidence(t *testing.T, store missionevidence.Store, name string) []byte {
	t.Helper()
	link, err := missionevidence.Link(fixtureReadyMission, name)
	if err != nil {
		t.Fatal(err)
	}
	path, err := store.Resolve(link)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unsafe/missing evidence %s: %v %v", name, info, err)
	}
	body, err := store.Read(link)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func readReviewFixture(t *testing.T, store missionevidence.Store, head string) reviewreceipt.Receipt {
	t.Helper()
	var r reviewreceipt.Receipt
	if err := json.Unmarshal(readReadyEvidence(t, store, "review-"+head+".json"), &r); err != nil {
		t.Fatal(err)
	}
	if r.Schema != reviewreceipt.ReceiptSchema || r.Head != head || r.Project != "lease-fixture" || r.Mission != fixtureReadyMission {
		t.Fatalf("review subject misbound: %+v", r)
	}
	return r
}

func TestCoordinationReadyLandExactHeadAndBase(t *testing.T) {
	t.Run("fast-forward", func(t *testing.T) {
		f, wt := newWorkbenchListFixture(t)
		report := makeReadyCommit(t, f, wt)
		path := saveReadyFixture(t, report)
		out, stderr, code := f.run(t, "", nil, "workbench", "land", "codex-1", "lease-fixture", "--ready", path)
		if code != 0 || !strings.Contains(out, "landed 1 commit") || keepGit(t, f.repo, "rev-parse", "HEAD") != report.Head {
			t.Fatalf("land %d: %s%s", code, out, stderr)
		}
		store := missionevidence.New(f.state)
		got, err := readyreport.Parse(readReadyEvidence(t, store, "ready-"+report.Head+".json"))
		if err != nil || got.Head != report.Head || got.MergeBase != report.MergeBase {
			t.Fatalf("stored report = %+v, %v", got, err)
		}
		r := readReviewFixture(t, store, report.Head)
		if r.Source != reviewreceipt.SourceReady || r.MergeBase != report.MergeBase || r.CheckQuality != reviewreceipt.CompileOnlyRed {
			t.Fatalf("receipt grade could not be bound to exact source: %+v", r)
		}
	})
	t.Run("rebased head receives its own missing grade", func(t *testing.T) {
		f, wt := newWorkbenchListFixture(t)
		report := makeReadyCommit(t, f, wt)
		writeF(t, filepath.Join(f.repo, "trunk-only.txt"), "trunk\n")
		gitIn(t, f.repo, "add", "trunk-only.txt")
		gitIn(t, f.repo, "commit", "-m", "advance trunk")
		newBase := keepGit(t, f.repo, "rev-parse", "HEAD")
		path := saveReadyFixture(t, report)
		out, stderr, code := f.run(t, "", nil, "workbench", "land", "codex-1", "lease-fixture", "--ready", path)
		result := keepGit(t, f.repo, "rev-parse", "HEAD")
		if code != 0 || result == report.Head || result == newBase || !strings.Contains(stderr, "review receipt missing") {
			t.Fatalf("rebased land %d at %s: %s%s", code, result, out, stderr)
		}
		store := missionevidence.New(f.state)
		readReadyEvidence(t, store, "ready-"+report.Head+".json")
		r := readReviewFixture(t, store, result)
		if r.Source != reviewreceipt.SourceMissing || r.MergeBase != newBase {
			t.Fatalf("source report incorrectly carried to rebased commit: %+v", r)
		}
	})
}

func TestCoordinationReadyLandWarnsAndRecords(t *testing.T) {
	for _, name := range []string{"missing", "malformed", "wrong branch", "wrong head", "wrong base", "wrong Mission"} {
		t.Run(name, func(t *testing.T) {
			f, wt := newWorkbenchListFixture(t)
			report := makeReadyCommit(t, f, wt)
			head := report.Head
			args := []string{"workbench", "land", "codex-1", "lease-fixture"}
			switch name {
			case "malformed":
				path := filepath.Join(t.TempDir(), "ready.json")
				writeF(t, path, `{"schema":"ready.v1"}`)
				args = append(args, "--ready", path)
			case "wrong branch":
				report.Branch = "agent/someone-else"
				args = append(args, "--ready", saveReadyFixture(t, report))
			case "wrong head":
				report.Head = report.MergeBase
				args = append(args, "--ready", saveReadyFixture(t, report))
			case "wrong base":
				report.MergeBase = report.Head
				args = append(args, "--ready", saveReadyFixture(t, report))
			case "wrong Mission":
				report.Mission = "another-project@" + report.Mission
				args = append(args, "--ready", saveReadyFixture(t, report))
			}
			out, stderr, code := f.run(t, "", nil, args...)
			if code != 0 || !strings.Contains(stderr, "review receipt missing") || keepGit(t, f.repo, "rev-parse", "HEAD") != head {
				t.Fatalf("ungraded land %d: %s%s", code, out, stderr)
			}
			store := missionevidence.New(f.state)
			r := readReviewFixture(t, store, head)
			if r.Source != reviewreceipt.SourceMissing || r.CheckQuality != reviewreceipt.NoCheck {
				t.Fatalf("invalid evidence changed grade: %+v", r)
			}
			links, err := store.List(fixtureReadyMission)
			if err != nil || len(links) != 1 {
				t.Fatalf("invalid report should never be stored: %v, %v", links, err)
			}
		})
	}
}

func TestCoordinationReadyBeatExactOwnerAndReplay(t *testing.T) {
	f := newSquadronWorkbenchFixtureUnobserved(t)
	report := makeReadyCommit(t, f.takeLeaseFixture, f.wt)
	path := saveReadyFixture(t, report)
	caller := []string{"COMMANDEM_SESSION_ID=parent-fixture", "COMMANDEM_SQUADRON_MEMBER=builder"}
	sibling := []string{"COMMANDEM_SESSION_ID=parent-fixture", "COMMANDEM_SQUADRON_MEMBER=sibling"}
	store := missionevidence.New(f.state)
	link, err := missionevidence.Link(fixtureReadyMission, "ready-"+report.Head+".json")
	if err != nil {
		t.Fatal(err)
	}
	if out, stderr, code := f.beat(t, sibling, "--ready", path); code == 0 {
		t.Fatalf("wrong owner could beat READY: %s%s", out, stderr)
	}
	if _, err := store.Read(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrong owner wrote evidence: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if out, stderr, code := f.beat(t, caller, "--ready", path); code != 0 {
			t.Fatalf("matching beat %d: %d: %s%s", attempt, code, out, stderr)
		}
		// The beat runs inside the chat sandbox. It records the report on
		// the member and must not publish Mission evidence.
		if _, err := store.Read(link); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("sandboxed beat wrote mission evidence (attempt %d): %v", attempt, err)
		}
	}
	// READY is a state on the member and the card headline, not free text
	// (Mission m-53dd5809): the lane never reported done.
	member := f.view(t)
	if string(member["ready"]) != "true" || string(member["ready_head"]) != `"`+report.Head+`"` || string(member["status"]) == `"done"` {
		t.Fatalf("beat --ready did not make the member READY: %v", member)
	}
	replacement := report
	replacement.Caveats = []string{"different bytes for the same head"}
	if out, stderr, code := f.beat(t, caller, "--ready", saveReadyFixture(t, replacement)); code == 0 || !strings.Contains(stderr, "different bytes") {
		t.Fatalf("conflicting replay %d: %s%s", code, out, stderr)
	}
	raw, err := os.ReadFile(filepath.Join(f.state, "squadrons", f.id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "different bytes for the same head") {
		t.Fatalf("conflicting replay replaced the stored READY report: %s", raw)
	}
	if _, err := store.Read(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("conflicting replay wrote mission evidence: %v", err)
	}
	if out, stderr, code := f.run(t, "", nil, "workbench", "land", "codex-1", "lease-fixture"); code != 0 {
		t.Fatalf("land from beat report %d: %s%s", code, out, stderr)
	}
	stored, err := readyreport.Parse(readReadyEvidence(t, store, "ready-"+report.Head+".json"))
	if err != nil || len(stored.Caveats) != 0 {
		t.Fatalf("land did not publish the beat READY unchanged: %+v, %v", stored, err)
	}
	r := readReviewFixture(t, store, report.Head)
	if r.Source != reviewreceipt.SourceReady {
		t.Fatalf("land did not publish the READY the beat recorded on the member: %+v", r)
	}
}

func TestCoordinationReadyLandRefusesForgedSquadronMission(t *testing.T) {
	// The squadron file is lane-writable. A report planted there must not
	// choose the Mission when the lease and the commit name none.
	const forged = "m-aaaaaaaa"
	if forged == fixtureReadyMission {
		t.Fatal("forged Mission must differ from the fixture Mission")
	}
	f := newSquadronWorkbenchFixtureUnobserved(t)
	writeF(t, filepath.Join(f.wt, "ready-proof.txt"), "completed\n")
	gitIn(t, f.wt, "add", "ready-proof.txt")
	gitIn(t, f.wt, "commit", "-m", "delivery")
	head := keepGit(t, f.wt, "rev-parse", "HEAD")
	body := keepGit(t, f.wt, "log", "-1", "--format=%B")
	if strings.Contains(body, "Mission:") {
		t.Fatalf("commit resolved a Mission on its own: %s", body)
	}
	report := readyreport.Report{
		Schema: readyreport.Schema, Branch: "agent/codex-1",
		Head: head, MergeBase: keepGit(t, f.repo, "rev-parse", "HEAD"),
		Files: []string{"ready-proof.txt"}, Mission: forged,
		RedThenGreen: readyreport.RedThenGreen{RedLog: "red.log", GreenLog: "green.log"},
		RedKind:      readyreport.RedCompileOnly, TestCommand: "test -f ready-proof.txt",
	}
	rendered, err := readyreport.Render(report)
	if err != nil {
		t.Fatal(err)
	}
	if _, lease := f.readLease(t); lease.Mission != "" {
		t.Fatalf("lease already names a Mission: %q", lease.Mission)
	}
	err = squadron.OpenAt(filepath.Join(f.state, "squadrons")).Update(f.id, func(sq *squadron.Squadron) error {
		for i := range sq.Members {
			if sq.Members[i].ID != "builder" {
				continue
			}
			sq.Members[i].ReadyHead = head
			sq.Members[i].ReadyReport = string(rendered)
			return nil
		}
		return errors.New("builder missing")
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(f.state, "squadrons", f.id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"ready_report"`) || !strings.Contains(string(raw), forged) {
		t.Fatalf("forged report was not stored in the squadron file: %s", raw)
	}
	out, stderr, code := f.run(t, "", nil, "workbench", "land", "codex-1", "lease-fixture")
	if code != 0 || keepGit(t, f.repo, "rev-parse", "HEAD") != head {
		t.Fatalf("land %d: %s%s", code, out, stderr)
	}
	if strings.Contains(stderr, "does not match") {
		t.Fatalf("forged report did not identify this landing, so this is not the Mission gate:\n%s", stderr)
	}
	store := missionevidence.New(f.state)
	for _, mission := range []string{forged, fixtureReadyMission} {
		for _, name := range []string{"ready-" + head + ".json", "review-" + head + ".json"} {
			link, err := missionevidence.Link(mission, name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Read(link); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("land published %s for Mission %s (%v):\n%s", name, mission, err, stderr)
			}
		}
	}
	if !strings.Contains(stderr, "No durable Mission could be resolved") {
		t.Fatalf("land did not skip the forged report:\n%s", stderr)
	}
}

func TestCoordinationReadyLandUsesExactNativeVerifierRecord(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	report := makeReadyCommit(t, f, wt)
	report.TestCommand = "test -d ."
	j := &journal.Journal{
		Dir: filepath.Join(f.state, "journal"),
		AdmitSubject: func(context.Context, journal.Subject) (journal.SubjectPrivacy, error) {
			return journal.SubjectPersistent, nil
		},
	}
	if _, err := j.Enable(t.Context()); err != nil {
		t.Fatal(err)
	}
	var expectedID string
	for _, fixture := range []struct {
		command string
		actor   string
	}{
		{command: report.TestCommand, actor: "agent"},
		{command: "test -n wrong-revision"},
		{command: report.TestCommand},
	} {
		check := verifier.Check{Command: fixture.command, Binding: verifier.BindingAdHoc}
		record := verifier.Verify(t.Context(), verifier.Request{
			Project: "lease-fixture", Check: check,
			Subject: verifier.Subject{RepoDir: f.repo, BaseCommit: report.MergeBase, WorkCommit: report.Head},
		}, verifier.Deps{})
		if record.Outcome != verifier.NotDiscriminating {
			t.Fatalf("independent command must pass on unchanged base: %+v", record)
		}
		data, err := record.JournalPayload()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := j.Append(t.Context(), journal.Event{
			Type: journal.CheckRunCompleted, Payload: data,
			Actor: journal.Actor{Kind: fixture.actor},
			Subject: journal.Subject{
				Project: record.Project, Check: check.Revision(), Verification: record.ID,
			},
		}); err != nil {
			t.Fatal(err)
		}
		if fixture.command == report.TestCommand && fixture.actor == "" {
			expectedID = record.ID
		}
	}
	out, stderr, code := f.run(t, "", nil, "workbench", "land", "codex-1", "lease-fixture", "--ready", saveReadyFixture(t, report))
	if code != 0 || !strings.Contains(out, "landed 1 commit") {
		t.Fatalf("land %d: %s%s", code, out, stderr)
	}
	r := readReviewFixture(t, missionevidence.New(f.state), report.Head)
	if r.Source != reviewreceipt.SourceVerifier || r.VerifierRecord != expectedID || r.CheckQuality != reviewreceipt.NoCheck {
		t.Fatalf("native observation did not take precedence: %+v", r)
	}
}
