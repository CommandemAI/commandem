package expseal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

type fixture struct {
	root, study, sealed, anchor string
	base                        string
}

// newFixture builds a 3-unit study: one observed, one failed with a failed
// attempt (and a checkout holding a local commit, a worktree change and an
// untracked file), and one planned unit that never started.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{root: root, study: filepath.Join(root, "research-archive", "study-x"), sealed: filepath.Join(root, "sealed"), anchor: filepath.Join(root, "anchors")}
	s := f.study
	write(t, filepath.Join(s, "PREREGISTRATION.md"), "# prereg\n")
	write(t, filepath.Join(s, "RESULTS.md"), "# results\n")
	write(t, filepath.Join(s, "plan.json"), `{"model":"m-1","study_ceiling_usd":5,"cells":[{"id":"u-observed","arm":"treatment"},{"id":"u-failed","arm":"treatment"},{"id":"u-notstarted","arm":"control","kind":"positive_control"}]}`)
	write(t, filepath.Join(s, "u-observed", "request.json"), `{"q":1}`)
	write(t, filepath.Join(s, "u-observed", "started.json"), `{}`)
	write(t, filepath.Join(s, "u-observed", "sample.json"), `{}`)
	write(t, filepath.Join(s, "u-observed", "result.json"), `{"status":"observed","claimed":true}`)
	write(t, filepath.Join(s, "u-observed", "session-1.jsonl"), "{}\n")
	write(t, filepath.Join(s, "u-failed", "request.json"), `{"q":2}`)
	write(t, filepath.Join(s, "u-failed", "started.json"), `{}`)
	write(t, filepath.Join(s, "u-failed", "result.infra-1.json"), `{"status":"infrastructure_failure","error":"boom"}`)
	write(t, filepath.Join(s, "u-failed", "stderr.infra-1.txt"), "boom\n")
	// checkout of the failed unit
	repo := filepath.Join(s, "u-failed", "repo")
	run(t, s, "init", "-q", repo)
	write(t, filepath.Join(repo, "a.txt"), "one\n")
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-q", "-m", "base")
	f.base = run(t, repo, "rev-parse", "HEAD")
	run(t, repo, "remote", "add", "origin", "https://user:secret@example.invalid/o/r.git")
	write(t, filepath.Join(repo, "b.txt"), "local commit\n")
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-q", "-m", "harness scaffold")
	write(t, filepath.Join(repo, "a.txt"), "one\ntwo\n")
	write(t, filepath.Join(repo, "untracked.txt"), "left behind\n")
	write(t, filepath.Join(s, "u-failed", "result.json"), fmt.Sprintf(`{"status":"failed","base_commit":%q,"repo":"o/r"}`, f.base))
	old(t, s)
	return f
}

// old backdates every file so the recent-edit guard does not fire.
func old(t *testing.T, root string) {
	t.Helper()
	past := time.Now().Add(-90 * 24 * time.Hour)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type()&fs.ModeSymlink == 0 {
			_ = os.Chtimes(p, past, past)
		}
		return nil
	})
}

func (f *fixture) opts(apply bool) Options {
	return Options{StudyPath: f.study, SealedRoot: f.sealed, AnchorDir: f.anchor, Apply: apply, SealerCommit: "testcommit", SmallStudyBytes: 1, Now: time.Now()}
}

func (f *fixture) seal(t *testing.T) string {
	t.Helper()
	rep, err := Run(f.opts(true))
	if err != nil {
		t.Fatalf("seal: %v refusals=%v", err, rep.Refusals)
	}
	return filepath.Join(f.sealed, "study-x")
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	m := map[string]string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		fi, _ := d.Info()
		desc := fmt.Sprintf("%v %d %d", fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		if fi.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			s := sha256.Sum256(b)
			desc += hex.EncodeToString(s[:])
		}
		m[p] = desc
		return nil
	})
	return m
}

func codes(r *VerifyResult) []string {
	var c []string
	for _, f := range r.Failures {
		c = append(c, f.Code)
	}
	sort.Strings(c)
	return c
}

func hasCode(r *VerifyResult, code string) bool {
	for _, f := range r.Failures {
		if f.Code == code {
			return true
		}
	}
	return false
}

func verifyOK(t *testing.T, f *fixture, dir string) *VerifyResult {
	t.Helper()
	r, err := Verify(dir, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDryRunWritesNothing(t *testing.T) {
	f := newFixture(t)
	before := snapshot(t, f.root)
	rep, err := Run(f.opts(false))
	if err != nil {
		t.Fatalf("dry run: %v %v", err, rep.Refusals)
	}
	if after := snapshot(t, f.root); !reflect.DeepEqual(before, after) {
		for k, v := range after {
			if before[k] != v {
				t.Errorf("changed: %s\n  before %q\n  after  %q", k, before[k], v)
			}
		}
		for k := range before {
			if _, ok := after[k]; !ok {
				t.Errorf("removed: %s", k)
			}
		}
		t.Fatal("dry run changed the tree")
	}
	if rep.Applied || rep.WouldDrop.Paths != 1 || rep.WouldDrop.List[0].Class != "checkout" {
		t.Fatalf("unexpected report: applied=%v drop=%+v", rep.Applied, rep.WouldDrop)
	}
}

func TestCensusKeepsFailuresCountable(t *testing.T) {
	f := newFixture(t)
	rep, err := Run(f.opts(false))
	if err != nil {
		t.Fatal(err)
	}
	c := rep.Units
	want := map[string]int{"observed": 1, "failed": 1, "infrastructure_failure": 1, "not_started": 1}
	if c.Planned != 3 || c.Attempts != 4 || c.DenominatorSource != "plan" || !reflect.DeepEqual(c.ByState, want) {
		t.Fatalf("census = %+v", c)
	}
	if c.TranscriptsPresent != 1 || c.TranscriptsMissing != 3 {
		t.Fatalf("transcripts = %+v", c)
	}
}

func TestGreenSealVerifies(t *testing.T) {
	f := newFixture(t)
	dir := f.seal(t)
	r := verifyOK(t, f, dir)
	if !r.OK {
		t.Fatalf("green seal failed verify: %+v", r.Failures)
	}
	// the checkout was captured as patches, with credentials stripped from the remote
	b, _ := os.ReadFile(filepath.Join(dir, "checkouts.jsonl"))
	var row CheckoutRow
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(b))), &row); err != nil {
		t.Fatal(err)
	}
	if row.Remote == nil || strings.Contains(row.Remote.URL, "secret") || row.Remote.Verified {
		t.Fatalf("remote = %+v", row.Remote)
	}
	if row.Local == nil || row.Local.Count != 1 || row.Worktree.Count != 1 || row.Untracked.Count != 1 || row.BaseCommit != f.base {
		t.Fatalf("row = %+v %+v %+v", row.Local, row.Worktree, row.Untracked)
	}
	patch, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(row.Local.Patch)))
	if !strings.Contains(string(patch), "local commit") {
		t.Fatalf("local.patch lacks the local commit: %s", patch)
	}
	if _, err := os.Stat(filepath.Join(f.study, "u-failed", "repo", "a.txt")); err != nil {
		t.Fatal("seal removed source files")
	}
}

func TestRed1TamperedKeptFile(t *testing.T) {
	f := newFixture(t)
	dir := f.seal(t)
	p := filepath.Join(dir, "kept", "u-observed", "result.json")
	b, _ := os.ReadFile(p)
	b[len(b)-3] ^= 1
	_ = os.WriteFile(p, b, 0o600)
	r := verifyOK(t, f, dir)
	if r.OK || !hasCode(r, "hash_mismatch") {
		t.Fatalf("tamper not detected: %v", codes(r))
	}
	if !strings.Contains(r.Failures[0].Message, "kept/u-observed/result.json") {
		t.Fatalf("message does not name the path: %q", r.Failures[0].Message)
	}
}

func TestRed2MissingUnitRow(t *testing.T) {
	f := newFixture(t)
	dir := f.seal(t)
	p := filepath.Join(dir, "units.jsonl")
	b, _ := os.ReadFile(p)
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if !strings.Contains(l, `"state":"infrastructure_failure"`) {
			keep = append(keep, l)
		}
	}
	if len(keep) != 3 {
		t.Fatalf("fixture has %d rows after removal", len(keep))
	}
	_ = os.WriteFile(p, []byte(strings.Join(keep, "\n")+"\n"), 0o600)
	r := verifyOK(t, f, dir)
	for _, want := range []string{"units_mismatch", "orphan_evidence", "count_mismatch"} {
		if !hasCode(r, want) {
			t.Errorf("missing %s in %v", want, codes(r))
		}
	}
	if r.OK {
		t.Fatal("verify passed with a unit row removed")
	}
}

func TestRed3ErasedFailureRecordFailsAgainstAnchor(t *testing.T) {
	f := newFixture(t)
	dir := f.seal(t)
	// erase the failed unit entirely: rows, files, manifest lines, then recompute SEAL.json
	_ = os.RemoveAll(filepath.Join(dir, "kept", "u-failed"))
	ub, _ := os.ReadFile(filepath.Join(dir, "units.jsonl"))
	var rows []UnitRow
	for _, l := range strings.Split(strings.TrimSpace(string(ub)), "\n") {
		var r UnitRow
		_ = json.Unmarshal([]byte(l), &r)
		if r.Unit != "u-failed" {
			rows = append(rows, r)
		}
	}
	nb := jsonl(rows)
	_ = os.WriteFile(filepath.Join(dir, "units.jsonl"), nb, 0o600)
	mb, _ := os.ReadFile(filepath.Join(dir, "MANIFEST.sha256"))
	var ml []string
	for _, l := range strings.Split(strings.TrimSpace(string(mb)), "\n") {
		if !strings.Contains(l, "kept/u-failed/") && !strings.Contains(l, "kept/_checkouts/") {
			ml = append(ml, l)
		}
	}
	// checkouts.jsonl and the dropped list still name the checkout; also remove the patches
	_ = os.RemoveAll(filepath.Join(dir, "kept", "_checkouts"))
	nm := []byte(strings.Join(ml, "\n") + "\n")
	_ = os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), nm, 0o600)
	sraw, _ := os.ReadFile(filepath.Join(dir, "SEAL.json"))
	var sm SealMeta
	_ = json.Unmarshal(sraw, &sm)
	sm.UnitsSHA256, sm.ManifestSHA256 = sha(nb), sha(nm)
	c := census(rows, sm.DenominatorSrc)
	sm.Counts = SealCounts{Planned: c.Planned, Attempts: c.Attempts, ByState: c.ByState}
	sm.PlannedIDsSHA256 = plannedIDsSHA(rows, sm.DenominatorSrc)
	out, _ := json.MarshalIndent(sm, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "SEAL.json"), out, 0o600)

	r := verifyOK(t, f, dir)
	if r.OK || !hasCode(r, "anchor_mismatch") {
		t.Fatalf("erasure with a recomputed SEAL.json was not caught by the anchor: %v", codes(r))
	}
}

func TestRed4AddedFileAndRed5MissingPatch(t *testing.T) {
	f := newFixture(t)
	dir := f.seal(t)
	_ = os.WriteFile(filepath.Join(dir, "kept", "extra.txt"), []byte("x"), 0o600)
	if r := verifyOK(t, f, dir); !hasCode(r, "file_unlisted") {
		t.Fatalf("added file not detected: %v", codes(r))
	}
	_ = os.Remove(filepath.Join(dir, "kept", "extra.txt"))
	_ = os.Remove(filepath.Join(dir, "kept", "_checkouts", "u-failed__repo", "worktree.patch"))
	if r := verifyOK(t, f, dir); !hasCode(r, "file_missing") {
		t.Fatalf("missing patch not detected: %v", codes(r))
	}
}

func TestVerifyIgnoresNothingWhenAnchorMissing(t *testing.T) {
	f := newFixture(t)
	dir := f.seal(t)
	_ = os.Remove(filepath.Join(f.anchor, "study-x.seal.json"))
	if r := verifyOK(t, f, dir); r.OK || !hasCode(r, "anchor_missing") {
		t.Fatalf("missing anchor passed: %v", codes(r))
	}
}

func TestUncapturedLocalCommitRefuses(t *testing.T) {
	f := newFixture(t)
	// the unit record names a base commit the checkout does not hold
	write(t, filepath.Join(f.study, "u-failed", "result.json"), `{"status":"failed","base_commit":"0123456789012345678901234567890123456789","repo":"o/r"}`)
	old(t, f.study)
	rep, err := Run(f.opts(true))
	if err != ErrRefused {
		t.Fatalf("err = %v", err)
	}
	if !containsAny(rep.Refusals, "u-failed/repo", "not present in the checkout") {
		t.Fatalf("refusals = %v", rep.Refusals)
	}
	if _, e := os.Stat(f.sealed); e == nil {
		entries, _ := os.ReadDir(f.sealed)
		if len(entries) > 0 {
			t.Fatalf("a refused seal wrote %v", entries)
		}
	}
}

func TestUntrackedOverCapRefuses(t *testing.T) {
	f := newFixture(t)
	o := f.opts(false)
	o.UntrackedCap = 4
	rep, err := Run(o)
	if err != ErrRefused || !containsAny(rep.Refusals, "exceed the") {
		t.Fatalf("err=%v refusals=%v", err, rep.Refusals)
	}
}

func TestCredentialShapedNeverOpened(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	f := newFixture(t)
	secret := filepath.Join(f.study, "commandem-home", "auth.json")
	write(t, secret, "SECRET-DO-NOT-READ")
	token := filepath.Join(f.study, "u-observed", "web-dispatch-token")
	write(t, token, "SECRET-TOKEN")
	dirSecret := filepath.Join(f.study, "terminal-credentials")
	write(t, filepath.Join(dirSecret, "x"), "SECRET")
	old(t, f.study)
	for _, p := range []string{secret, token} {
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dirSecret, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dirSecret, 0o755)
	dir := f.seal(t)
	var names []string
	for _, e := range mustRead(t, filepath.Join(dir, "EXCLUDED.jsonl")) {
		var x Excluded
		_ = json.Unmarshal([]byte(e), &x)
		if x.Reason != "excluded: credential-shaped" {
			t.Errorf("reason = %q", x.Reason)
		}
		names = append(names, x.Path)
	}
	sort.Strings(names)
	want := []string{"commandem-home/auth.json", "terminal-credentials", "u-observed/web-dispatch-token"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("excluded = %v", names)
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "SECRET") {
				t.Errorf("%s contains secret bytes", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dirSecret, 0o755)
	if r := verifyOK(t, f, dir); !r.OK {
		t.Fatalf("verify: %v", r.Failures)
	}
}

func mustRead(t *testing.T, p string) []string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func TestRecentGuard(t *testing.T) {
	f := newFixture(t)
	write(t, filepath.Join(f.study, "RESULTS.md"), "# fresh\n")
	rep, err := Run(f.opts(false))
	if err != ErrRefused || !containsAny(rep.Refusals, "RESULTS.md", "guard") {
		t.Fatalf("err=%v %v", err, rep.Refusals)
	}
	o := f.opts(false)
	o.IncludeRecent = true
	if _, err := Run(o); err != nil {
		t.Fatalf("--include-recent should lift the guard: %v", err)
	}
}

func TestMissingPreregNeedsAckAndReason(t *testing.T) {
	f := newFixture(t)
	_ = os.Remove(filepath.Join(f.study, "PREREGISTRATION.md"))
	if _, err := Run(f.opts(false)); err != ErrRefused {
		t.Fatal("missing prereg must refuse")
	}
	o := f.opts(false)
	o.AckMissing = []string{"prereg"}
	if _, err := Run(o); err != ErrRefused {
		t.Fatal("ack without a reason must refuse")
	}
	o.Reason = "predates the practice"
	o.Apply = true
	if rep, err := Run(o); err != nil {
		t.Fatalf("%v %v", err, rep.Refusals)
	}
	r := verifyOK(t, f, filepath.Join(f.sealed, "study-x"))
	if !r.OK || !reflect.DeepEqual(r.AckedGaps, []string{"prereg"}) {
		t.Fatalf("%+v", r)
	}
}

func TestSealIsImmutableAndDropIsNotEnabled(t *testing.T) {
	f := newFixture(t)
	f.seal(t)
	if _, err := Run(f.opts(true)); err != ErrRefused {
		t.Fatalf("second seal: %v", err)
	}
	if Drop("x") != ErrDropNotEnabled {
		t.Fatal("drop must refuse")
	}
}

func TestSmallStudyKeptWhole(t *testing.T) {
	f := newFixture(t)
	o := f.opts(true)
	o.SmallStudyBytes = 200 << 20
	rep, err := Run(o)
	if err != nil {
		t.Fatalf("%v %v", err, rep.Refusals)
	}
	if !rep.KeptWhole || rep.WouldDrop.Paths != 0 {
		t.Fatalf("report = %+v", rep.WouldDrop)
	}
	dir := filepath.Join(f.sealed, "study-x")
	if _, err := os.Stat(filepath.Join(dir, "kept", "u-failed", "repo", ".git", "HEAD")); err != nil {
		t.Fatal("whole-kept study lost its checkout")
	}
	if r := verifyOK(t, f, dir); !r.OK {
		t.Fatalf("%v", r.Failures)
	}
}

func containsAny(list []string, subs ...string) bool {
	for _, l := range list {
		ok := true
		for _, s := range subs {
			if !strings.Contains(l, s) {
				ok = false
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestCredentialShapedNames(t *testing.T) {
	for _, n := range []string{"auth.json", "web-dispatch-token", "Login Data For Account", "credential-source.json", "personal.toml", "privacy_receipt_salt", ".env.local", "x.pem"} {
		if !IsCredentialShaped(n) {
			t.Errorf("%s should be credential-shaped", n)
		}
	}
	for _, n := range []string{"result.json", "plan.json", "stdout.txt", "token_usage.json"} {
		if IsCredentialShaped(n) {
			t.Errorf("%s must stay a kept record", n)
		}
	}
}
