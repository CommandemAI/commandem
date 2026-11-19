package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

func journalCLIFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "CFFIXED_USER_HOME": home, "COMMANDEM_HOME": home, "POLARIS_HOME": "", "COMMANDEM_AGENT_RUN": "", "COMMANDEM_PLUGIN": "", "COMMANDEM_CHAT_INCOGNITO": "", "COMMANDEM_PRIVACY_MODE": ""} {
		t.Setenv(k, v)
	}
	old := journalCommandWrites
	journalCommandWrites = nil
	t.Cleanup(func() { journalCommandWrites = old })
	return home
}
func journalCapture(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	registerJournalFlags(cmd.Flags())
	if e := cmd.ParseFlags(args); e != nil {
		t.Fatal(e)
	}
	out, e := os.CreateTemp(t.TempDir(), "stdout")
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	diag, e := os.CreateTemp(t.TempDir(), "stderr")
	if e != nil {
		t.Fatal(e)
	}
	defer diag.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, diag
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := cmdJournal(cmd, cmd.Flags().Args())
	read := func(f *os.File) string {
		if _, e = f.Seek(0, io.SeekStart); e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(f)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	return code, read(out), read(diag)
}
func journalAssertAbsent(t *testing.T) {
	t.Helper()
	dir := support.InspectionPath("journal")
	for _, p := range []string{dir, dir + ".birth.json", dir + ".commit.json", dir + ".quarantine"} {
		if _, e := os.Lstat(p); !os.IsNotExist(e) {
			t.Fatalf("refusal/read created journal state: %v", e)
		}
	}
}

type journalFakeWriter struct {
	present   bool
	batch     int
	events    []journal.Event
	enable    int
	repair    int
	restore   int
	dry       bool
	admission journal.SubjectAdmission
}

func (w *journalFakeWriter) Birth() (journal.BirthStamp, bool, error) {
	return journal.BirthStamp{}, w.present, nil
}
func (w *journalFakeWriter) Enable(context.Context) (journal.BirthStamp, error) {
	w.enable++
	return journal.BirthStamp{EnabledAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}, nil
}
func (w *journalFakeWriter) Repair(_ context.Context, d bool) (journal.RepairResult, error) {
	w.repair++
	w.dry = d
	return journal.RepairResult{DryRun: d, Actions: []journal.RepairAction{}}, nil
}
func (w *journalFakeWriter) RestoreBirth(_ context.Context, d bool) (journal.RepairResult, error) {
	w.restore++
	w.dry = d
	return journal.RepairResult{DryRun: d, Actions: []journal.RepairAction{}}, nil
}
func (w *journalFakeWriter) AppendBatch(ctx context.Context, es []journal.Event) ([]journal.Ref, error) {
	for _, e := range es {
		p, err := w.admission(ctx, e.Subject)
		if err != nil || p != journal.SubjectPersistent {
			return nil, errors.New("test binding refused")
		}
	}
	w.batch++
	w.events = append(w.events, es...)
	return []journal.Ref{{Segment: "2026-11.jsonl", Offset: 1}}, nil
}
func journalFakeBindings(t *testing.T, privacy map[string]string) (*journalFakeWriter, *int, *int) {
	t.Helper()
	w := &journalFakeWriter{present: true}
	guards, factories := new(int), new(int)
	journalCommandWrites = &journalCommandWriteBindings{RunPrivacy: func(id string) (string, bool) { p, ok := privacy[id]; return p, ok }, BeforeLookup: func(context.Context) error { *guards++; return nil }, NewWriter: func(a journal.SubjectAdmission) journalCommandWriter { *factories++; w.admission = a; return w }}
	oldFind := journalCommandFindRuns
	journalCommandFindRuns = func(ids []string) (map[string]*journalRunHeader, error) {
		m := map[string]*journalRunHeader{}
		for _, id := range ids {
			if _, ok := privacy[id]; !ok {
				return nil, errors.New("run not found")
			}
			m[id] = &journalRunHeader{RunID: id, Project: "Harbor Desk"}
		}
		return m, nil
	}
	t.Cleanup(func() { journalCommandFindRuns = oldFind })
	return w, guards, factories
}

func TestJournalCurrentNoProductionWriterIsBound(t *testing.T) {
	journalCLIFixture(t)
	lookups := 0
	old := journalCommandFindRuns
	journalCommandFindRuns = func([]string) (map[string]*journalRunHeader, error) {
		lookups++
		return nil, errors.New("must not reach lookup")
	}
	defer func() { journalCommandFindRuns = old }()
	for _, args := range [][]string{{"mark", "--run", "known", "--seen", "--json"}, {"enable", "--yes", "--json"}, {"verify", "--repair", "--dry-run", "--json"}, {"verify", "--restore-birth", "--yes", "--json"}} {
		code, out, diag := journalCapture(t, args...)
		if code != 1 || out != "" || !strings.Contains(diag, "privacy producer audit") {
			t.Fatalf("unreleased writer: %d %q %q", code, out, diag)
		}
		journalAssertAbsent(t)
	}
	if lookups != 0 {
		t.Fatal("unreleased writer read run source")
	}
}
func TestJournalCurrentProcessRefusalsPrecedeBindings(t *testing.T) {
	for _, tc := range []struct{ key, val, want string }{{"COMMANDEM_AGENT_RUN", "1", "unattended"}, {"COMMANDEM_PLUGIN", "1", "plugin"}, {"COMMANDEM_CHAT_INCOGNITO", "1", "suppressed"}, {"COMMANDEM_PRIVACY_MODE", "strict", "suppressed"}} {
		t.Run(tc.key, func(t *testing.T) {
			journalCLIFixture(t)
			t.Setenv(tc.key, tc.val)
			code, out, diag := journalCapture(t, "mark", "--run", "known", "--seen", "--json")
			if code != 1 || out != "" || !strings.Contains(diag, tc.want) {
				t.Fatalf("guard: %d %q %q", code, out, diag)
			}
			journalAssertAbsent(t)
		})
	}
}
func TestJournalCurrentRequiredConsumerGuardPrecedesLookup(t *testing.T) {
	journalCLIFixture(t)
	_, _, factories := journalFakeBindings(t, map[string]string{"one": "standard"})
	journalCommandWrites.BeforeLookup = func(context.Context) error { return journal.ErrTestOrigin }
	old := journalCommandFindRuns
	journalCommandFindRuns = func([]string) (map[string]*journalRunHeader, error) { t.Fatal("guard reached lookup"); return nil, nil }
	defer func() { journalCommandFindRuns = old }()
	code, out, _ := journalCapture(t, "mark", "--run", "one", "--seen", "--json")
	if code != 1 || out != "" || *factories != 0 {
		t.Fatal("consumer guard did not fail closed")
	}
	journalAssertAbsent(t)
}
func TestJournalCurrentMissingConsumerGuardRefuses(t *testing.T) {
	journalCLIFixture(t)
	_, _, factories := journalFakeBindings(t, map[string]string{"one": "standard"})
	journalCommandWrites.BeforeLookup = nil
	code, _, _ := journalCapture(t, "mark", "--run", "one", "--seen")
	if code != 1 || *factories != 0 {
		t.Fatal("incomplete binding admitted")
	}
	journalAssertAbsent(t)
}
func TestJournalCurrentSubjectPrivacyRefusesWholeBatch(t *testing.T) {
	for _, p := range []string{"incognito", "strict", "unknown", "", "future"} {
		t.Run(p, func(t *testing.T) {
			journalCLIFixture(t)
			w, _, factories := journalFakeBindings(t, map[string]string{"one": "standard", "two": p})
			code, _, _ := journalCapture(t, "mark", "--run", "one", "--run", "two", "--seen")
			if code != 1 || w.batch != 0 || *factories != 0 {
				t.Fatal("nonstandard subject reached writer")
			}
			journalAssertAbsent(t)
		})
	}
}
func TestJournalCurrentFakeBatchIsUnknownNotOwner(t *testing.T) {
	journalCLIFixture(t)
	w, guards, factories := journalFakeBindings(t, map[string]string{"one": "standard", "two": "standard", "three": "standard"})
	code, out, diag := journalCapture(t, "mark", "--run", "one", "--run", "two", "--run", "three", "--run", "one", "--seen", "--json")
	if code != 0 {
		t.Fatalf("fake receiver: %d %s", code, diag)
	}
	if *guards != 1 || *factories != 1 || w.batch != 1 || len(w.events) != 3 || w.enable != 0 {
		t.Fatal("not one deduplicated explicit-existing batch")
	}
	for _, e := range w.events {
		if e.Actor.Kind != "unknown" || e.Actor.Basis != "none" || e.Actor.Proof != nil {
			t.Fatal("owner attribution fabricated")
		}
	}
	var v struct {
		Mark journalMarkPayload `json:"journal_mark"`
	}
	if json.Unmarshal([]byte(out), &v) != nil || v.Mark.Confirmed || !strings.HasSuffix(v.Mark.Label, "(not confirmed)") {
		t.Fatal("fake response claimed confirmation")
	}
	journalAssertAbsent(t)
}
func TestJournalCurrentMarkNeverImplicitlyEnables(t *testing.T) {
	journalCLIFixture(t)
	w, _, _ := journalFakeBindings(t, map[string]string{"one": "standard"})
	w.present = false
	code, out, diag := journalCapture(t, "mark", "--run", "one", "--seen")
	if code != 1 || out != "" || !strings.Contains(diag, "not enabled") || w.batch != 0 || w.enable != 0 {
		t.Fatal("mark created cut-over implicitly")
	}
	journalAssertAbsent(t)
}
func TestJournalCurrentExplicitAdminDispatchesOnlySelectedOperation(t *testing.T) {
	journalCLIFixture(t)
	w, _, _ := journalFakeBindings(t, nil)
	if code, _, _ := journalCapture(t, "enable", "--json"); code != 2 || w.enable != 0 {
		t.Fatal("enable had no confirmation fence")
	}
	if code, _, _ := journalCapture(t, "enable", "--yes", "--json"); code != 0 || w.enable != 1 {
		t.Fatal("fake enable not dispatched")
	}
	if code, _, _ := journalCapture(t, "verify", "--repair", "--dry-run", "--json"); code != 0 || w.repair != 1 || !w.dry || w.restore != 0 {
		t.Fatal("repair preview dispatch changed")
	}
	if code, _, _ := journalCapture(t, "verify", "--restore-birth", "--yes", "--json"); code != 0 || w.restore != 1 || w.dry {
		t.Fatal("original birth restore dispatch changed")
	}
	journalAssertAbsent(t)
}
func TestJournalCurrentModeFlagsAreNotSilentlyIgnored(t *testing.T) {
	journalCLIFixture(t)
	for _, args := range [][]string{{"marks", "--seen"}, {"show", "--yes"}, {"enable", "--reason", "x", "--yes"}, {"verify", "--dry-run"}, {"verify", "--repair", "--restore-birth", "--yes"}, {"mark", "--run", "one", "--seen", "--repair"}} {
		if code, _, _ := journalCapture(t, args...); code != 2 {
			t.Fatalf("flags silently accepted: %v", args)
		}
	}
	journalAssertAbsent(t)
}
func TestJournalCurrentReadOnlyMissingStateNeverInitializes(t *testing.T) {
	journalCLIFixture(t)
	for _, action := range []string{"show", "marks", "verify"} {
		code, out, diag := journalCapture(t, action, "--json")
		if code != 0 || !json.Valid([]byte(out)) {
			t.Fatalf("read %s: %d %q %q", action, code, out, diag)
		}
		journalAssertAbsent(t)
	}
}
func TestJournalCurrentUnknownRunRefusesBeforeWriter(t *testing.T) {
	journalCLIFixture(t)
	w, _, factories := journalFakeBindings(t, map[string]string{"known": "standard"})
	code, _, diag := journalCapture(t, "mark", "--run", "missing", "--seen")
	if code != 1 || !strings.Contains(diag, "not found") || w.batch != 0 || *factories != 0 {
		t.Fatal("missing subject reached writer")
	}
	journalAssertAbsent(t)
}
func TestJournalCurrentRunHeaderParserKeepsBoundAndSchemaCeiling(t *testing.T) {
	limits := journalRunReadLimits{Bytes: 4096, RecordBytes: 1024, Records: 2}
	want := map[string]bool{"one": true}
	good := `{"schema_version":2,"runs":[{"run_id":"one","project":"Harbor Desk"}]}`
	rows, e := journalReadLiveHeaders(strings.NewReader(good), want, limits)
	if e != nil || rows["one"] == nil {
		t.Fatal("healthy requested header refused")
	}
	for _, raw := range []string{strings.Replace(good, `"schema_version":2`, `"schema_version":99`, 1), `{"runs":[{"run_id":"one"},{"run_id":"two"},{"run_id":"three"}]}`, `{"runs":[],"unknown":"` + strings.Repeat("x", 5000) + `"}`} {
		if _, e = journalReadLiveHeaders(strings.NewReader(raw), want, limits); e == nil {
			t.Fatal("bounded header reader admitted unknown/oversized shape")
		}
	}
}

// The shared entry is intentionally a real surface requirement, separate from
// direct handler/fake tests. Root must apply its two tiny Cobra edits first.
func TestJournalCurrentCobraEntryAndWriteHelpAreTruthful(t *testing.T) {
	root := newRootCmd()
	cmd, _, e := root.Find([]string{"journal"})
	if e != nil || cmd == root {
		t.Fatal("journal Cobra entry missing")
	}
	if !strings.Contains(cmd.Short, "Writes are not enabled") {
		t.Fatal("help advertises an unavailable production writer")
	}
}

type journalReadFake struct {
	events []journal.Event
	report journal.Report
}

func (f *journalReadFake) Scan(_ journal.Cursor, fn func(journal.Ref, journal.Event) bool) (journal.Cursor, journal.ScanStats, error) {
	for i, e := range f.events {
		if !fn(journal.Ref{Segment: "2026-11.jsonl", Offset: int64(i + 1)}, e) {
			break
		}
	}
	return journal.Cursor{Segment: "2026-11.jsonl", Offset: 99}, journal.ScanStats{Sources: []journal.SourceStatus{{Name: "synthetic-unreadable.jsonl", Error: "permission refused"}}}, errors.New("synthetic partial source")
}
func (f *journalReadFake) RunMarks() (map[string]journal.RunMark, time.Time, journal.ScanStats, error) {
	return map[string]journal.RunMark{"one": {Project: "Harbor Desk", RunID: "one", Label: "seen (not confirmed)"}}, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), journal.ScanStats{Sources: []journal.SourceStatus{}}, nil
}
func (f *journalReadFake) Verify() journal.Report { return f.report }
func TestJournalCurrentPartialReadPreservesNamedErrorAndEnvelope(t *testing.T) {
	journalCLIFixture(t)
	f := &journalReadFake{events: []journal.Event{{V: 2, Raw: json.RawMessage(`{"v":2,"id":"future","type":"future.fact","future_field":"synthetic"}`)}}}
	old := journalCommandSource
	journalCommandSource = func() journalCommandAPI { return f }
	defer func() { journalCommandSource = old }()
	code, out, _ := journalCapture(t, "show", "--json")
	if code != 0 {
		t.Fatal("partial read became process failure")
	}
	var v struct {
		Journal struct {
			Events []struct {
				Ref   journal.Ref    `json:"ref"`
				Event map[string]any `json:"event"`
				Newer bool           `json:"newer"`
			} `json:"events"`
			Error   string                 `json:"error"`
			Sources []journal.SourceStatus `json:"sources"`
		} `json:"journal"`
	}
	if json.Unmarshal([]byte(out), &v) != nil || len(v.Journal.Events) != 1 || v.Journal.Events[0].Event["future_field"] != "synthetic" || !v.Journal.Events[0].Newer || v.Journal.Events[0].Ref.Offset != 1 || v.Journal.Error == "" || len(v.Journal.Sources) != 1 {
		t.Fatal("partial/raw envelope contract lost")
	}
	journalAssertAbsent(t)
}
func TestJournalCurrentVerifyExitTracksSevereFinding(t *testing.T) {
	journalCLIFixture(t)
	f := &journalReadFake{}
	old := journalCommandSource
	journalCommandSource = func() journalCommandAPI { return f }
	defer func() { journalCommandSource = old }()
	if code, _, _ := journalCapture(t, "verify", "--json"); code != 0 {
		t.Fatal("clean fake report failed")
	}
	f.report = journal.Report{Findings: []journal.Finding{{Kind: "checkpoint_integrity", Count: 1, Severe: true}}}
	code, out, _ := journalCapture(t, "verify", "--json")
	if code != 1 || !strings.Contains(out, "checkpoint_integrity") {
		t.Fatal("severe finding lost its nonzero exit")
	}
	journalAssertAbsent(t)
}
