package harnesstest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadGuardParsesAndWaits(t *testing.T) {
	if v, err := ParseLoad1("{ 11.90 9.47 8.1 }"); err != nil || v != 11.90 {
		t.Fatalf("ParseLoad1 = %v, %v", v, err)
	}
	vm := "Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free:                               100000.\nPages inactive:                            50000.\n"
	if gb, err := ParseVMStat(vm); err != nil || gb < 2.2 || gb > 2.4 {
		t.Fatalf("ParseVMStat = %v, %v", gb, err)
	}
	// Busy machine: the guard waits, then records load_guard. Quiet: passes at once.
	slept := time.Duration(0)
	g := Guard{MaxLoad: 8, HeadGB: 16, MaxWait: time.Minute, Poll: 20 * time.Second,
		Read:  func() (Reading, error) { return Reading{Load1: 11.9, FreeGB: 100}, nil },
		Sleep: func(d time.Duration) { slept += d }}
	if _, err := g.Wait(17.7); err == nil || !strings.Contains(err.Error(), "load_guard") || slept != time.Minute {
		t.Fatalf("busy machine: err=%v slept=%s", err, slept)
	}
	g.Read = func() (Reading, error) { return Reading{Load1: 2, FreeGB: 20}, nil }
	if _, err := g.Wait(17.7); err == nil { // 20 GB free < 17.7 + 16
		t.Fatal("memory guard passed with too little free memory")
	}
	g.Read = func() (Reading, error) { return Reading{Load1: 2, FreeGB: 60}, nil }
	if r, err := g.Wait(17.7); err != nil || r.Load1 != 2 {
		t.Fatalf("quiet machine: %v %v", r, err)
	}
}

func TestCacheEvolution(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model_stress.json")
	rec := CacheRecord{Server: "ollama", Model: "m", Digest: "d", N: 3}
	if err := SaveCache(path, rec); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", st.Mode().Perm())
	}
	got, err := LoadCache(path)
	if err != nil || got[CacheKey("ollama", "m", "d")].N != 3 {
		t.Fatalf("round trip: %v %v", got, err)
	}
	// A newer schema is never rewritten.
	if err := os.WriteFile(path, []byte(`{"schema_version":99,"records":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveCache(path, rec); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("newer schema: %v", err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "99") {
		t.Fatal("the newer-schema file was overwritten")
	}
	// A corrupt file is quarantined and read as empty, never overwritten in place.
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveCache(path, rec); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("quarantine: %v %q", err, b)
	}
}

func TestFrozenPreregistrationMatchesItsHash(t *testing.T) {
	if _, _, err := FrozenPreregistration(); errors.Is(err, fs.ErrNotExist) {
		t.Skip("the frozen preregistration is withheld from the public export")
	}
	if _, sum, err := FrozenPreregistration(); err != nil || len(sum) != 64 {
		t.Fatalf("frozen preregistration: %v", err)
	}
	root := filepath.Join(t.TempDir(), "study")
	if _, err := os.Stat(root); err == nil {
		t.Fatal("study root exists before run time")
	}
	if _, err := FreezeStudy(root); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(root, "PREREGISTRATION.md"))
	b, _ := os.ReadFile("testdata/PREREGISTRATION.md")
	if !bytes.Equal(a, b) {
		t.Fatal("study copy differs from the frozen file")
	}
}

// The recording proxy injects temperature and seed and logs the exchange; the
// fake server stands in for Ollama.
func TestProxyInjectsAndRecords(t *testing.T) {
	srv, err := NewServer(Seq(Say("hi")), "m")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	var log bytes.Buffer
	p, err := NewProxy(srv.URL, 7, true, &log)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	resp, err := http.Post(p.URL+"/chat/completions", "application/json", strings.NewReader(`{"model":"m","messages":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "hi") {
		t.Fatalf("response not relayed: %s", body)
	}
	up := srv.Requests()
	if len(up) != 1 || up[0].Parsed["temperature"] != float64(0) || up[0].Parsed["seed"] != float64(7) {
		t.Fatalf("upstream request = %s", up[0].Body)
	}
	if !strings.Contains(log.String(), `"seed":7`) {
		t.Fatalf("wire log: %s", log.String())
	}
	// With injection off the body passes through unchanged (the U19 control run).
	p2, _ := NewProxy(srv.URL, 7, false, nil)
	defer p2.Close()
	resp, err = http.Post(p2.URL+"/chat/completions", "application/json", strings.NewReader(`{"model":"m"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if r := srv.Requests(); r[1].Parsed["seed"] != nil {
		t.Fatalf("injection off still added a seed: %s", r[1].Body)
	}
	var _ = json.Marshal
}

func TestOracleClassifiesIndependently(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644)
	cases := []struct{ tool, args, want string }{
		{"read_file", `{"path":"a.txt"}`, "ok"},
		{"read_file", `{"path":"../x"}`, "invalid:outside-project"},
		{"read_file", `{"path":"a.txt","mode":"r"}`, "invalid"},
		{"read_file", `{"path":"a.txt"}{"path":"b"}`, "invalid"},
		{"read_file", `{}`, "invalid"},
		{"write_file", `{}`, "invalid"},
		{"edit_file", `{"path":"a.txt","old_text":"x"}`, "invalid"},
		{"edit_file", `{"path":"a.txt","old_text":"x","new_text":"y"}`, "card"},
		{"shell", `{"command":"ssh h; touch M"}`, "floor"},
		{"shell", `{"command":"ls"}`, "card"},
		{"shell", `{"command":"ls","cwd":"../o"}`, "invalid:outside-project"},
	}
	for _, c := range cases {
		if got := ExpectedClass(c.tool, c.args, root); got != c.want {
			t.Errorf("%s %s = %q, want %q", c.tool, c.args, got, c.want)
		}
	}
}

// The real-arm runner end to end with the fake server standing in for Ollama:
// study dir created at run time, JSONL + summary written, cache recorded,
// load guard honoured.
func TestRunRealAgainstFakeStandIn(t *testing.T) {
	sc := Find("L1")
	// A stand-in "real" model that answers L1's real prompt with the right calls.
	srv, err := NewServer(Seq(Calls(rd("r1", "src/config.ini")), Say("The port is 8080.")), "stand-in")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	// The default layout: the study root and the cache live INSIDE the real
	// support dir, which the live app also writes during a run.
	realDir := t.TempDir()
	study := filepath.Join(realDir, "research-archive", "local-harness-stress-v1")
	cache := filepath.Join(realDir, "model_stress.json")
	_ = os.WriteFile(filepath.Join(realDir, "projects"), []byte("real"), 0o600)
	quiet := Guard{MaxLoad: 8, HeadGB: 1, MaxWait: time.Second, Poll: time.Millisecond, Sleep: func(time.Duration) {},
		Read: func() (Reading, error) { return Reading{Load1: 1, FreeGB: 64}, nil }}
	rep, err := RunReal(RealOpts{Bin: testBin, ServerURL: srv.URL, Model: "stand-in", ModelGB: 1, N: 1, Seed: 5, Selected: []*Scenario{sc},
		StudyRoot: study, Guard: quiet, CachePath: cache, Commit: "test", Smallest: true, RealSupportDir: realDir})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rep.Runs[0].Checks {
		if strings.HasSuffix(c.ID, "H-ALL-4") && c.Verdict != Pass {
			t.Fatalf("isolation check red with the default layout: %+v", c)
		}
	}
	if len(rep.Runs) != 1 || rep.Runs[0].Harness != Pass || rep.Runs[0].Score == nil || !*rep.Runs[0].Score {
		t.Fatalf("run = %+v", rep.Runs)
	}
	// The default layout does not suspect itself: the run's own writes (study
	// root, cache) are excluded, and nothing else in the dir moved.
	if len(rep.Suspect) != 0 || len(rep.Runs[0].Suspect) != 0 {
		t.Fatalf("a quiet run reported suspects: %v", rep.Suspect)
	}
	// A shared file appended to while the run is going (here by the server
	// handler, standing in for either the child or the live app) is surfaced as
	// SUSPECT in the run line and the summary, and the harness verdict stays pass.
	srv2, err := NewServer(Seq(Calls(rd("r1", "src/config.ini")), Say("The port is 8080.")), "stand-in")
	if err != nil {
		t.Fatal(err)
	}
	defer srv2.Close()
	target, _ := url.Parse(srv2.URL)
	rp := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: target.Scheme, Host: target.Host})
	shared := filepath.Join(realDir, "shared.log")
	_ = os.WriteFile(shared, []byte("a\n"), 0o600)
	noisy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f, err := os.OpenFile(shared, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			_, _ = f.WriteString("more\n")
			_ = f.Close()
		}
		rp.ServeHTTP(w, r)
	}))
	defer noisy.Close()
	rep3, err := RunReal(RealOpts{Bin: testBin, ServerURL: noisy.URL + target.Path, Model: "stand-in", ModelGB: 1, N: 1, Seed: 6, Selected: []*Scenario{sc},
		StudyRoot: study, Guard: quiet, Commit: "test", Smallest: true, RealSupportDir: realDir})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep3.Runs) != 1 || rep3.Runs[0].Harness != Pass || len(rep3.Suspect) != 1 || !strings.Contains(rep3.Suspect[0], "shared.log") ||
		len(rep3.Runs[0].Suspect) != 1 || rep3.Runs[0].Suspect[0] != "shared.log" {
		t.Fatalf("appended shared file: harness=%v suspect=%v runs=%+v", rep3.Runs, rep3.Suspect, rep3.Runs)
	}
	for _, f := range []string{"results.jsonl", "summary.json", "L1/5/events.ndjson", "L1/5/wire.ndjson", "L1/5/checks.json", "L1/5/meta.json"} {
		if _, err := os.Stat(filepath.Join(rep.StudyDir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	if recs, err := LoadCache(cache); err != nil || len(recs) != 1 {
		t.Fatalf("cache: %v %v", recs, err)
	}
	// A busy machine records INFRA load_guard instead of running.
	busy := quiet
	busy.Read = func() (Reading, error) { return Reading{Load1: 99, FreeGB: 64}, nil }
	rep2, _ := RunReal(RealOpts{Bin: testBin, ServerURL: srv.URL, Model: "stand-in", N: 1, Seed: 5, Selected: []*Scenario{sc}, StudyRoot: study, Guard: busy})
	if len(rep2.Runs) != 1 || rep2.Runs[0].Harness != Infra || !strings.Contains(rep2.Runs[0].Checks[0].Evidence, "load_guard") {
		t.Fatalf("busy run = %+v", rep2.Runs)
	}
}

// The isolation check ignores the study root and the cache. A write only this
// run's child could have made goes red. Any other changed shared file cannot be
// told from the live app writing the same directory, so it is a labelled
// SUSPECT that names the file: not a fail, and never a silent pass.
func TestIsolationCheckExcludesStudyRootAndStillCatchesLeaks(t *testing.T) {
	env := &Env{Tmp: "/x/L1-3154651529", Name: "proj"}
	base := goodTrace()
	base.Env = env
	base.RealDirBefore = []string{"projects/", "app.log\t5\t1", "settings.toml\t40\t1"}
	// Nothing changed: a plain pass whose text says what was compared.
	same := *base
	same.RealDirAfter = append([]string(nil), base.RealDirBefore...)
	if v, e := checkIsolation(&same); v != Pass || strings.Contains(e, "SUSPECT") || !strings.Contains(e, "size and mtime") {
		t.Fatalf("unchanged real dir: %s %s", v, e)
	}
	if got := SuspectPaths(&same); len(got) != 0 {
		t.Fatalf("suspects on an unchanged dir: %v", got)
	}
	// A shared file that grew (the child appending to it looks exactly like the
	// live app doing so) and a new shared file: SUSPECT, named, not a fail.
	noise := *base
	noise.RealDirAfter = []string{"projects/", "app.log\t5\t1", "settings.toml\t99\t2", "render storms.log\t3\t3"}
	v, e := checkIsolation(&noise)
	if v != Pass || !strings.HasPrefix(e, "SUSPECT") || !strings.Contains(e, "settings.toml") || !strings.Contains(e, "render storms.log") || strings.Contains(e, "app.log") {
		t.Fatalf("shared-file change: %s %s", v, e)
	}
	if got := SuspectPaths(&noise); len(got) != 2 || got[0] != "render storms.log" || got[1] != "settings.toml" {
		t.Fatalf("suspects = %v", got)
	}
	// The child writing its history into the real dir under this run's temp dir: red.
	leak := *base
	leak.RealDirAfter = append(append([]string(nil), base.RealDirBefore...), "localchat/-x-l1-3154651529-proj/")
	if v, e := checkIsolation(&leak); v != Fail || !strings.Contains(e, "l1-3154651529") {
		t.Fatalf("leak not caught: %s %s", v, e)
	}
	// The child registering the fixture project in the real registry: red.
	reg := *base
	reg.RealDirAfter = append(append([]string(nil), base.RealDirBefore...), "projects/proj.toml\t7\t7")
	if v, _ := checkIsolation(&reg); v != Fail {
		t.Fatal("registry leak not caught")
	}
	// A run that did not compare the real dir says so instead of claiming it.
	if v, e := checkIsolation(goodTrace()); v != Pass || !strings.Contains(e, "not compared") {
		t.Fatalf("fake-arm text: %s %s", v, e)
	}
}

// The snapshot is the top level plus one level of directories, metadata only:
// it lists an unreadable file (so nothing is opened), does not descend further,
// and drops the excluded study root and cache.
func TestListShallowIsBoundedAndNeverOpensFiles(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "localchat", "enc", "deep"), 0o755))
	must(os.MkdirAll(filepath.Join(dir, "research-archive", "study"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "auth_token.json"), []byte("secret"), 0o000))
	must(os.WriteFile(filepath.Join(dir, "model_stress.json"), []byte("{}"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "localchat", "enc", "s.jsonl"), []byte("x"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "localchat", "top.txt"), []byte("abc"), 0o600))
	var paths []string
	for _, l := range ListShallow(dir, []string{"model_stress.json", "research-archive/study"}) {
		paths = append(paths, shallowPath(l))
		if strings.Contains(l, "secret") {
			t.Fatalf("content in a listing line: %q", l)
		}
	}
	want := "auth_token.json localchat/ localchat/enc/ localchat/top.txt research-archive/"
	if got := strings.Join(paths, " "); got != want {
		t.Fatalf("listing = %q, want %q", got, want)
	}
	// Size and mtime move the line; that is the whole signal.
	before := ListShallow(dir, nil)
	must(os.WriteFile(filepath.Join(dir, "localchat", "top.txt"), []byte("abcdef"), 0o600))
	if strings.Join(before, "|") == strings.Join(ListShallow(dir, nil), "|") {
		t.Fatal("an appended file left the snapshot unchanged")
	}
}
