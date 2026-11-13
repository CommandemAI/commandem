package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readerFixture(t *testing.T) *Journal {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	j := &Journal{Dir: filepath.Join(root, "journal")}
	j.now = func() time.Time { return time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) }
	if _, err := j.Enable(context.Background()); err != nil {
		t.Fatal(err)
	}
	return j
}

// Reader-only fixture: publish synthetic records with the exact checkpoint
// protocol. This is not a claim that production Append was exercised.
func readerPublish(t *testing.T, j *Journal, es ...Event) {
	t.Helper()
	unlock, err := j.lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(j.Dir, c.Segment), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if e.V == 0 {
			e.V = Version
		}
		if e.ID == "" {
			e.ID, err = newID()
			if err != nil {
				t.Fatal(err)
			}
		}
		if e.TS.IsZero() {
			e.TS = j.clock().Add(time.Hour)
		}
		if e.Actor.Kind == "" {
			e.Actor.Kind = "unknown"
			e.Actor.Basis = "none"
		}
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(append(raw, byte(10))); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.Sync(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(j.Dir, c.Segment))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = j.publishCheckpointLocked(c.Segment, info.Size()); err != nil {
		t.Fatal(err)
	}
}
func readerMark(run, project, kind, idem string, at time.Time, reason string) Event {
	payload, _ := json.Marshal(map[string]string{"reason": reason})
	return Event{V: Version, Type: kind, Idem: idem, TS: at, Subject: Subject{Project: project, Run: run}, Payload: payload}
}
func readerCheck(run string) Event {
	payload, _ := json.Marshal(map[string]any{"id": "cr-synthetic", "run_id": run, "project": "Harbor Desk", "outcome": "verified", "limitations": []string{strings.Repeat("synthetic-", 4000)}})
	return Event{V: Version, Type: CheckRunCompleted, Subject: Subject{Project: "Harbor Desk", Run: run, Verification: "cr-synthetic"}, Payload: payload}
}
func TestReaderPrefilterAvoidsLargeCheckPayloadDecode(t *testing.T) {
	j := readerFixture(t)
	at := j.clock().Add(time.Hour)
	readerPublish(t, j, readerCheck("run-check"), readerMark("run-one", "Harbor Desk", OwnerSeen, "mark-one", at, "reviewed"))
	rows, _, st, err := j.RunMarks()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows["run-one"].RunID == "" {
		t.Fatalf("mark missing: %+v", rows)
	}
	if st.HeaderDecodes != 3 || st.PayloadDecodes != 2 {
		t.Fatalf("line reparsed or check payload decoded: %+v", st)
	}
	if st.ScannedEvents != 3 || st.Events != 1 {
		t.Fatalf("physical and logical accounting confused: %+v", st)
	}
}
func TestReaderCacheWarmHasNoSegmentOpensAndInvalidates(t *testing.T) {
	j := readerFixture(t)
	at := j.clock().Add(time.Hour)
	readerPublish(t, j, readerMark("one", "Harbor Desk", OwnerSeen, "one", at, "reviewed"))
	ops := j.fs()
	opens := 0
	ops.openRead = func(path string) (*os.File, error) { opens++; return os.Open(path) }
	j.ops = &ops
	first, _, st, err := j.RunMarks()
	if err != nil || len(first) != 1 || opens != 1 {
		t.Fatalf("cold receiver absent rows=%+v opens=%d st=%+v err=%v", first, opens, st, err)
	}
	first["one"] = RunMark{RunID: "caller-mutated"}
	opens = 0
	again, _, st, err := j.RunMarks()
	if err != nil || again["one"].RunID != "one" || opens != 0 || st.CacheHits != 1 {
		t.Fatalf("warm cache or isolation failed: rows=%+v opens=%d st=%+v err=%v", again, opens, st, err)
	}
	readerPublish(t, j, readerMark("two", "Harbor Desk", OwnerSeen, "two", at.Add(time.Hour), "reviewed"))
	opens = 0
	again, _, st, err = j.RunMarks()
	if err != nil || len(again) != 2 || opens != 1 || st.CacheHits != 0 {
		t.Fatalf("append failed to invalidate: rows=%+v opens=%d st=%+v err=%v", again, opens, st, err)
	}
	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.Dir, c.Segment)
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	oldInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := path + ".replacement"
	if err = os.WriteFile(replacement, old, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(replacement, oldInfo.ModTime(), oldInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	opens = 0
	_, _, st, err = j.RunMarks()
	if err != nil || opens != 1 || st.CacheHits != 0 {
		t.Fatalf("inode replacement failed to invalidate: opens=%d st=%+v err=%v", opens, st, err)
	}
}
func TestReaderChangingDescriptorNeverPopulatesCache(t *testing.T) {
	j := readerFixture(t)
	readerPublish(t, j, readerMark("one", "Harbor Desk", OwnerSeen, "one", j.clock().Add(time.Hour), "reviewed"))
	ops := j.fs()
	injected := false
	ops.openRead = func(path string) (*os.File, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		if !injected {
			injected = true
			w, we := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
			if we != nil {
				f.Close()
				return nil, we
			}
			_, we = w.Write([]byte{' '})
			w.Close()
			if we != nil {
				f.Close()
				return nil, we
			}
		}
		return f, nil
	}
	j.ops = &ops
	rows, _, st, err := j.RunMarks()
	if err == nil || len(rows) != 0 || st.CacheHits != 0 {
		t.Fatalf("changing source published clean cache: rows=%+v st=%+v err=%v", rows, st, err)
	}
	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Truncate(filepath.Join(j.Dir, c.Segment), c.Bytes); err != nil {
		t.Fatal(err)
	}
	ops.openRead = os.Open
	rows, _, st, err = j.RunMarks()
	if err != nil || len(rows) != 1 || st.CacheHits != 0 {
		t.Fatalf("healthy retry reused invalid cache: rows=%+v st=%+v err=%v", rows, st, err)
	}
}
func TestReaderBirthAndSegmentDeletionInvalidatesWarmCache(t *testing.T) {
	j := readerFixture(t)
	readerPublish(t, j, readerMark("one", "Harbor Desk", OwnerSeen, "one", j.clock().Add(time.Hour), "reviewed"))
	if _, _, _, err := j.RunMarks(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(j.Dir); err != nil {
		t.Fatal(err)
	}
	rows, b, _, err := j.RunMarks()
	if err == nil || b.IsZero() || len(rows) != 0 {
		t.Fatalf("deletion reused cache or lost cut-over: rows=%+v birth=%v err=%v", rows, b, err)
	}
}
func TestReaderMarkContextPrecedesTypedWinner(t *testing.T) {
	j := readerFixture(t)
	end := j.clock().Add(2 * time.Hour)
	early := readerMark("run", "Harbor Desk", OwnerDismissed, "same", end.Add(-time.Hour), "too early")
	wrong := readerMark("run", "Harbor API", OwnerDismissed, "same", end.Add(time.Hour), "wrong project")
	valid := readerMark("run", "Harbor Desk", OwnerDismissed, "same", end.Add(time.Hour), "valid")
	readerPublish(t, j, early, wrong, valid)
	rows, _, _, err := j.RunMarksForFailures([]FailureRef{{Project: "Harbor Desk", RunID: "run", EndedAt: end}})
	if err != nil {
		t.Fatal(err)
	}
	m, ok := rows[RunMarkKey{Project: "Harbor Desk", RunID: "run"}]
	if !ok || m.Reason != "valid" || m.DismissedAt == nil || m.DismissedAt.Before(end) {
		t.Fatalf("invalid first act shadowed valid later candidate: %+v", rows)
	}
	if _, ok := rows[RunMarkKey{Project: "Harbor API", RunID: "run"}]; ok {
		t.Fatal("wrong project escaped context fence")
	}
}
func TestReaderTypedWinnerUsesTypeAndFinalConfirmationPriority(t *testing.T) {
	a := scannedEvent{Ref: Ref{Segment: "2026-11.jsonl", Offset: 1}, Event: Event{Type: OwnerSeen, Idem: "shared", ID: "weak"}}
	b := a
	b.Ref.Offset = 2
	b.Event.Type = OwnerDismissed
	b.Event.ID = "dismiss"
	c := a
	c.Ref.Offset = 3
	c.Event.ID = "trusted"
	rows, n := typedWinners([]scannedEvent{a, b, c}, func(e Event) bool { return e.ID == "trusted" })
	if n != 1 || len(rows) != 2 || rows[0].Event.ID != "dismiss" || rows[1].Event.ID != "trusted" {
		t.Fatalf("typed/final priority wrong: rows=%+v duplicates=%d", rows, n)
	}
	// The pure policy seam above supplies a trusted verifier RESULT. Wire text still cannot.
	if Confirmed(Event{Actor: Actor{Proof: &Proof{Method: "touchid", Sig: "forged"}}}) {
		t.Fatal("forged proof became trusted")
	}
}
func TestReaderVerificationAlwaysRecordedWithoutCorroboration(t *testing.T) {
	j := readerFixture(t)
	forged := readerCheck("run")
	forged.Actor = Actor{Kind: "owner", Proof: &Proof{Method: "touchid", Sig: "forged"}}
	readerPublish(t, j, forged)
	rows, _, err := j.VerificationsForRun("run")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Outcome != "recorded" || rows[0].RecordedOutcome != "verified" || rows[0].Corroborated || rows[0].Label != "recorded (not confirmed)" {
		t.Fatalf("journal text became trusted grade: %+v", rows)
	}
	if !bytes.Equal(rows[0].Payload, forged.Payload) {
		t.Fatal("recorded payload was rewritten")
	}
}
func TestReaderHeaderPrefilterHandlesEscapedAndDuplicateKeys(t *testing.T) {
	opt := scanOptions{Types: map[string]bool{OwnerSeen: true}}
	lines := []string{
		`{"v":1,"id":"e-one","ts":"2026-11-01T00:00:00Z","type":"check.run_completed","type":"owner.seen","payload":{}}`,
		`{"payload":{"type":"check.run_completed"},"v":1,"id":"e-two","ts":"2026-11-01T00:00:00Z","t\u0079pe":"owner.seen"}`,
	}
	for _, raw := range lines {
		var st ScanStats
		d := decodeScanLine(rawLine{Bytes: []byte(raw), Complete: true, Size: int64(len(raw) + 1)}, opt, &st)
		if !d.valid || !d.retained || d.full.Type != OwnerSeen || st.HeaderDecodes != 1 || st.PayloadDecodes != 1 {
			t.Fatalf("prefilter falsely dropped owner event: %+v st=%+v", d, st)
		}
	}
}

func TestReaderWrongProjectFirstCannotConsumeValidKey(t *testing.T) {
	j := readerFixture(t)
	end := j.clock().Add(2 * time.Hour)
	readerPublish(t, j,
		readerMark("run", "Harbor API", OwnerDismissed, "same", end.Add(time.Hour), "wrong"),
		readerMark("run", "Harbor Desk", OwnerDismissed, "same", end.Add(2*time.Hour), "valid"))
	rows, _, _, err := j.RunMarksForFailures([]FailureRef{{Project: "Harbor Desk", RunID: "run", EndedAt: end}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[RunMarkKey{Project: "Harbor Desk", RunID: "run"}].Reason != "valid" {
		t.Fatalf("wrong project consumed key: %+v", rows)
	}
}

func TestReaderCacheBudgetAndPublicCallbackIsolation(t *testing.T) {
	j := readerFixture(t)
	readerPublish(t, j, readerMark("one", "Harbor Desk", OwnerSeen, "one", j.clock().Add(time.Hour), "reviewed"))
	if _, _, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen {
			e.Payload[0] = '!'
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	bad := false
	if _, _, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen && !json.Valid(e.Payload) {
			bad = true
		}
		return true
	}); err != nil || bad {
		t.Fatalf("caller mutation changed cached bytes: bad=%v err=%v", bad, err)
	}

	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(j.Dir, c.Segment))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < scanCacheEntries+10; i++ {
		row := scannedEvent{Event: Event{Type: OwnerSeen, Actor: Actor{Proof: &Proof{Sig: strings.Repeat("x", 1<<20)}}}}
		if scanRowBytes(row) < 1<<20 {
			t.Fatal("nested proof memory omitted from accounting")
		}
		entry := scanCacheEntry{Info: info, Limit: c.Bytes, Digest: c.SHA256, Lines: c.Lines, Rows: []scannedEvent{row}}
		rememberScanCache(j.Dir, c.Segment, strings.Repeat("scope", i+1), BirthStamp{}, entry)
	}
	readerCache.Lock()
	entries, size := len(readerCache.Entries), readerCache.Bytes
	readerCache.Unlock()
	if entries > scanCacheEntries || size > scanCacheBytes {
		t.Fatalf("cache exceeds limits: entries=%d bytes=%d", entries, size)
	}
}

func TestReaderNewerMetadataShapeStaysRaw(t *testing.T) {
	raw := []byte(`{"v":2,"id":"future-id","type":"future.fact","ts":{"new":"shape"},"subject":[],"new":{"preserve":true}}`)
	var st ScanStats
	d := decodeScanLine(rawLine{Bytes: raw, Complete: true, Size: int64(len(raw) + 1)}, scanOptions{}, &st)
	if !d.valid || !d.retained || d.full.V != 2 || !bytes.Equal(d.full.Raw, raw) {
		t.Fatalf("future envelope was rejected or rewritten: %+v", d)
	}
}

func TestReaderDeletedCurrentSegmentCannotReuseOldCache(t *testing.T) {
	j := readerFixture(t)
	j.now = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	unlock, err := j.lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = j.segmentForAppend(j.clock())
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	readerPublish(t, j, readerMark("december", "Harbor Desk", OwnerSeen, "december", j.clock().Add(time.Hour), "reviewed"))
	if _, _, _, err = j.RunMarks(); err != nil {
		t.Fatal(err)
	}
	cp, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(j.Dir, cp.Segment)); err != nil {
		t.Fatal(err)
	}
	_, b, st, err := j.RunMarks()
	if err == nil || b.IsZero() {
		t.Fatalf("current-segment deletion read healthy or lost birth: birth=%v st=%+v err=%v", b, st, err)
	}
}

func TestReaderEventsRemainLogicalAfterTypedWinner(t *testing.T) {
	j := readerFixture(t)
	at := j.clock().Add(time.Hour)
	readerPublish(t, j,
		readerMark("one", "Harbor Desk", OwnerSeen, "same", at, "first"),
		readerMark("one", "Harbor Desk", OwnerSeen, "same", at.Add(time.Hour), "duplicate"))
	n := 0
	_, st, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool { n++; return true })
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || st.Events != 2 || st.ScannedEvents != 3 || st.Duplicates != 1 {
		t.Fatalf("logical Events was repurposed: delivered=%d stats=%+v", n, st)
	}
	marks, _, st, err := j.RunMarks()
	if err != nil || len(marks) != 1 || st.Events != 1 || st.ScannedEvents != 3 || st.Duplicates != 1 {
		t.Fatalf("projection did not count final selected winner: rows=%+v stats=%+v err=%v", marks, st, err)
	}
}

func TestReaderMalformedUnrequestedJSONKeepsMarksButNamesPartialSource(t *testing.T) {
	j := readerFixture(t)
	readerPublish(t, j, readerMark("good", "Harbor Desk", OwnerSeen, "good", j.clock().Add(time.Hour), "reviewed"))
	unlock, err := j.lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := j.readCheckpoint()
	if err != nil {
		unlock()
		t.Fatal(err)
	}
	path := filepath.Join(j.Dir, c.Segment)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		unlock()
		t.Fatal(err)
	}
	raw := []byte(`{"v":1,"id":"e-malformed","ts":"2026-11-01T00:00:00Z","type":"check.run_completed","payload":{"broken":}}`)
	_, err = f.Write(append(raw, byte(10)))
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err == nil {
		err = ce
	}
	if err != nil {
		unlock()
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err == nil {
		_, err = j.publishCheckpointLocked(c.Segment, info.Size())
	}
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	marks, _, st, err := j.RunMarks()
	if err == nil || len(marks) != 1 || marks["good"].RunID != "good" || st.Invalid != 1 || st.UnexplainedInvalid != 1 {
		t.Fatalf("unrequested malformed JSON became healthy/empty: rows=%+v stats=%+v err=%v", marks, st, err)
	}
	badSource := false
	for _, source := range st.Sources {
		if source.Name == c.Segment && !source.OK && source.Error != "" {
			badSource = true
		}
	}
	if !badSource {
		t.Fatalf("partial segment not named: %+v", st.Sources)
	}
	report := j.Verify()
	if !report.HasSevere() || report.Count("invalid_unexplained") != 1 {
		t.Fatalf("Verify hid malformed physical JSON: %+v", report)
	}
}

func TestReaderMiddleSegmentDeletionRetainsGoodRowsAndNamesMissingLink(t *testing.T) {
	j := readerFixture(t)
	readerPublish(t, j, readerMark("november", "Harbor Desk", OwnerSeen, "november", j.clock().Add(time.Hour), "reviewed"))
	for _, date := range []time.Time{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)} {
		fixed := date
		j.now = func() time.Time { return fixed }
		unlock, err := j.lock(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = j.segmentForAppend(j.clock())
		unlock()
		if err != nil {
			t.Fatal(err)
		}
		run := date.Format("2006-01")
		readerPublish(t, j, readerMark(run, "Harbor Desk", OwnerSeen, run, date.Add(time.Hour), "reviewed"))
	}
	before, _, _, err := j.RunMarks()
	if err != nil || len(before) != 3 {
		t.Fatalf("three-month fixture absent: %+v %v", before, err)
	}
	ops := j.fs()
	opens := 0
	ops.openRead = func(path string) (*os.File, error) { opens++; return os.Open(path) }
	j.ops = &ops
	_, _, st, err := j.RunMarks()
	if err != nil || opens != 0 || st.CacheHits != 3 {
		t.Fatalf("unchanged warm inventory reopened segments: opens=%d st=%+v err=%v", opens, st, err)
	}
	if err = os.Remove(filepath.Join(j.Dir, "2026-12.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(sealPath(j.Dir, "2026-12")); err != nil {
		t.Fatal(err)
	}
	opens = 0
	rows, _, st, err := j.RunMarks()
	if err == nil || len(rows) != 2 || rows["november"].RunID == "" || rows["2027-01"].RunID == "" {
		t.Fatalf("middle omission became healthy or erased good rows: rows=%+v st=%+v err=%v", rows, st, err)
	}
	named := false
	for _, source := range st.Sources {
		if !source.OK && strings.Contains(source.Error, "2026-12") {
			named = true
		}
	}
	if !named || opens != 0 {
		t.Fatalf("missing predecessor unreported or needless warm segment read: opens=%d sources=%+v", opens, st.Sources)
	}
}

func TestReaderMalformedUnrequestedEnvelopeMetadataIsPartial(t *testing.T) {
	for _, metadata := range []string{`"actor":5`, `"origin":{"test":"not-a-bool"}`} {
		t.Run(metadata, func(t *testing.T) {
			j := readerFixture(t)
			readerPublish(t, j, readerMark("good", "Harbor Desk", OwnerSeen, "good", j.clock().Add(time.Hour), "reviewed"))
			raw := []byte(`{"v":1,"id":"e-invalid","ts":"2026-11-01T00:00:00Z","type":"check.run_completed","subject":{"project":"Harbor Desk","run":"bad"},` + metadata + `,"payload":{"outcome":"verified"}}`)
			readerPublish(t, j, Event{V: Version, Raw: json.RawMessage(raw)})
			rows, _, st, err := j.RunMarks()
			if err == nil || len(rows) != 1 || rows["good"].RunID == "" || st.Invalid != 1 || st.UnexplainedInvalid != 1 {
				t.Fatalf("unrequested invalid envelope became healthy: rows=%+v st=%+v err=%v", rows, st, err)
			}
		})
	}
}
