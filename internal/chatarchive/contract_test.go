//go:build darwin || linux

package chatarchive

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestArchiveFreshReaderAndMissingKeyContinuation(t *testing.T) {
	f := newFixture(t, 5)
	page, err := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if page.OlderCursor == "" {
		t.Fatal("first-use key publication did not produce continuation")
	}
	fresh, err := NewReader(Config{StateDir: f.state, Authorize: f.reader.authorize})
	if err != nil {
		t.Fatal(err)
	}
	next, err := fresh.ReadPage(context.Background(), f.scope, Request{Cursor: page.OlderCursor, Limit: 2})
	if err != nil || len(next.Messages) != 2 || next.Messages[0].Text != "m001" {
		t.Fatalf("fresh reader page=%+v error=%v", next, err)
	}
	if err = os.Remove(filepath.Join(f.state, keyName)); err != nil {
		t.Fatal(err)
	}
	_, err = fresh.ReadPage(context.Background(), f.scope, Request{Cursor: page.OlderCursor})
	wantCode(t, err, "invalid_cursor")
	if _, err = os.Stat(filepath.Join(f.state, keyName)); !os.IsNotExist(err) {
		t.Fatal("continuation recreated missing key")
	}
}

func TestArchiveEveryAuthorityAlternativeAndRevocationReadsNothing(t *testing.T) {
	for _, kind := range []string{"session", "working-dir", "profile-home", "project", "profile", "revoked"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t, 4)
			page, err := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 1})
			if err != nil {
				t.Fatal(err)
			}
			scope := f.scope
			switch kind {
			case "session":
				scope.SessionID = "foreign-session"
			case "working-dir":
				scope.WorkingDir += "-foreign"
			case "profile-home":
				scope.ProfileHome += "-foreign"
			case "project":
				scope.Project = "ForeignProject"
			case "profile":
				scope.Profile = "foreign-profile"
			case "revoked":
				f.reader.authorize = func(context.Context, Scope) error { return fmt.Errorf("synthetic revoked") }
			}
			reads := 0
			f.reader.observedRead = func(n int) { reads += n }
			_, err = f.reader.ReadPage(context.Background(), scope, Request{Cursor: page.OlderCursor})
			wantCode(t, err, "access_denied")
			if reads != 0 {
				t.Fatal("rejected authority consumed source bytes")
			}
			// Also prove refusal on a fresh initial request creates no state.
			f.reader.stateDir = filepath.Join(filepath.Dir(f.state), "never-created")
			_, err = f.reader.ReadPage(context.Background(), scope, Request{})
			wantCode(t, err, "access_denied")
			if _, err := os.Stat(f.reader.stateDir); !os.IsNotExist(err) {
				t.Fatal("rejected authority created key state")
			}
		})
	}
}

func TestArchiveCancellationAfterReadReleasesAdmission(t *testing.T) {
	f := newFixture(t, 3)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reads := 0
	f.reader.observedRead = func(n int) { reads += n; cancel() }
	page, err := f.reader.ReadPage(ctx, f.scope, Request{})
	wantCode(t, err, "cancelled")
	if reads == 0 || page.OldestReached || page.OlderCursor != "" {
		t.Fatal("cancellation treatment/state absent")
	}
	f.reader.observedRead = nil
	for i := 0; i < 3; i++ {
		if _, err := f.reader.ReadPage(context.Background(), f.scope, Request{}); err != nil {
			t.Fatalf("admission leaked after cancellation: %v", err)
		}
	}
}

func TestArchiveCancellationOnLastWitnessReadRefusesSuccess(t *testing.T) {
	f := newFixture(t, 3)
	baselineReads := 0
	f.reader.observedRead = func(int) { baselineReads++ }
	if _, err := f.reader.ReadPage(context.Background(), f.scope, Request{}); err != nil {
		t.Fatal(err)
	}
	if baselineReads == 0 {
		t.Fatal("baseline had no source reads")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reads, delivered := 0, false
	f.reader.observedRead = func(int) {
		reads++
		if reads == baselineReads {
			delivered = true
			cancel()
		}
	}
	page, err := f.reader.ReadPage(ctx, f.scope, Request{})
	if !delivered {
		t.Fatalf("last-read cancellation not delivered: %d of %d", reads, baselineReads)
	}
	wantCode(t, err, "cancelled")
	if page.OldestReached || page.OlderCursor != "" {
		t.Fatal("cancelled final read advertised success")
	}
}

func TestArchiveCaseAliasSchemaConflictsRefuse(t *testing.T) {
	f := newFixture(t, 0)
	cases := []string{
		fmt.Sprintf(`{"type":"user","cwd":"foreign","CWD":%q,"message":{"role":"user","content":"x"}}`, f.scope.WorkingDir),
		fmt.Sprintf(`{"type":"user","CWD":%q,"cwd":"foreign","message":{"role":"user","content":"x"}}`, f.scope.WorkingDir),
		fmt.Sprintf(`{"type":"user","sessionId":"foreign","SESSIONID":%q,"message":{"role":"user","content":"x"}}`, f.scope.SessionID),
		fmt.Sprintf(`{"type":"user","ſessionId":"foreign","sessionId":%q,"message":{"role":"user","content":"x"}}`, f.scope.SessionID),
		`{"type":"assistant","TYPE":"user","message":{"role":"user","content":"x"}}`,
		`{"type":"user","message":{"role":"assistant","ROLE":"user","content":"x"}}`,
		`{"type":"user","message":{"role":"user","content":"x","CONTENT":"y"}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"unknown","TYPE":"text","text":"x"}]}}`,
	}
	for i, raw := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if err := os.WriteFile(f.path, []byte(raw+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			page, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
			wantCode(t, err, "conflicting_schema")
			if page.OldestReached || page.OlderCursor != "" {
				t.Fatal("ambiguous schema advertised continuation")
			}
		})
	}
	t.Run("unrelated-input-fields-remain-distinct", func(t *testing.T) {
		raw := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"one","name":"Read","input":{"X":1,"x":2}}]}}` + "\n"
		if err := os.WriteFile(f.path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		page, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
		if err != nil || len(page.Messages) != 1 || !page.OldestReached {
			t.Fatalf("unique opaque input blocked: %v", err)
		}
	})
}

func TestArchiveToolCorrelationAcrossActualPages(t *testing.T) {
	f := newFixture(t, 0)
	use := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"call-synthetic","name":"Read","input":{"path":"fixture.txt"}}]}}`
	result := `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"call-synthetic","content":"synthetic result"}]}}`
	if err := os.WriteFile(f.path, []byte(use+"\n"+result+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	newer, err := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	older, err := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 1, Cursor: newer.OlderCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(newer.Messages) != 1 || len(older.Messages) != 1 || !older.OldestReached {
		t.Fatal("actual record boundaries were not paged")
	}
	a, b := older.Messages[0], newer.Messages[0]
	if a.Kind != "activity" || b.Kind != "activity" || a.Text != "" || b.Text != "" || len(a.Details) != 1 || len(b.Details) != 1 {
		t.Fatal("tool activity gained detached prompt text")
	}
	if a.Details[0].CorrelationID != b.Details[0].CorrelationID || a.Details[0].Kind != "tool_use" || b.Details[0].Kind != "tool_result" || a.ID == b.ID || older.SourceID != newer.SourceID {
		t.Fatal("source scoped tool correlation/identity lost")
	}
}

func TestArchiveIndependentLogicalAndOutputBounds(t *testing.T) {
	t.Run("records", func(t *testing.T) {
		f := newFixture(t, 1)
		f.append(t, strings.Repeat("{\"type\":\"progress\"}\n", 5))
		f.reader.limits.records = 2
		p, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
		if err != nil {
			t.Fatal(err)
		}
		if p.Work.Records != 2 || len(p.Messages) != 0 || p.State != "scan_progress" || p.OlderCursor == "" {
			t.Fatal("record bound did not retire metadata only")
		}
	})
	t.Run("consumed-bytes", func(t *testing.T) {
		f := newFixture(t, 0)
		line := f.line(strings.Repeat("x", 900))
		if err := os.WriteFile(f.path, []byte(strings.Repeat(line, 4)), 0600); err != nil {
			t.Fatal(err)
		}
		f.reader.limits.scan = int64(len(line) + 10)
		p, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Messages) != 1 || p.Work.ConsumedRecordBytes != int64(len(line)) || p.OlderCursor == "" {
			t.Fatal("consumed bound did not stop at complete record")
		}
	})
	t.Run("text", func(t *testing.T) {
		f := newFixture(t, 0)
		if err := os.WriteFile(f.path, []byte(strings.Repeat(f.line(strings.Repeat("x", 3000)), 3)), 0600); err != nil {
			t.Fatal(err)
		}
		f.reader.limits.text = 4000
		p, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Messages) != 1 || len(p.Messages[0].Text) != 3000 || p.OlderCursor == "" {
			t.Fatal("text bound did not preserve a continuation")
		}
	})
	for _, kind := range []string{"row-details", "page-details", "detail-text"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t, 0)
			raw := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"one","name":"Read","input":"` + strings.Repeat("a", 60) + `"},{"type":"tool_use","id":"two","name":"Read","input":"` + strings.Repeat("b", 60) + `"}]}}` + "\n"
			if err := os.WriteFile(f.path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "row-details":
				f.reader.limits.rowDetails = 1
			case "page-details":
				f.reader.limits.pageDetails = 1
			case "detail-text":
				f.reader.limits.detailText = 100
			}
			p, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Messages) != 1 || len(p.Messages[0].Details) != 1 || !p.Messages[0].PreviewTruncated {
				t.Fatal("detail bound not observable")
			}
		})
	}
	t.Run("encoded", func(t *testing.T) {
		f := newFixture(t, 0)
		if err := os.WriteFile(f.path, []byte(strings.Repeat(f.line(strings.Repeat("\x01", 900)), 4)), 0600); err != nil {
			t.Fatal(err)
		}
		f.reader.limits.encoded = 16384
		p, err := f.reader.ReadPage(context.Background(), f.scope, Request{})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(p)
		if len(raw) > f.reader.limits.encoded || p.Work.EncodedBytes != len(raw) || len(p.Messages) != 1 || p.OlderCursor == "" {
			t.Fatal("encoded budget did not stop escaped output")
		}
	})
}

func TestArchiveUnsafeKeyAndLockPathsNeverRewriteTargets(t *testing.T) {
	for _, kind := range []string{"key-mode", "key-directory", "key-symlink", "lock-mode", "lock-directory", "lock-symlink", "state-symlink"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t, 1)
			if err := os.Mkdir(f.state, 0700); err != nil {
				t.Fatal(err)
			}
			foreign := filepath.Join(filepath.Dir(f.state), "foreign-marker")
			if err := os.WriteFile(foreign, []byte("unchanged-synthetic-marker"), 0600); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(f.state, keyName)
			if strings.HasPrefix(kind, "lock-") {
				target = filepath.Join(f.state, "cursor-key-v1.lck")
			}
			switch kind {
			case "key-mode", "lock-mode":
				if err := os.WriteFile(target, make([]byte, 32), 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(target, 0644); err != nil {
					t.Fatal(err)
				}
			case "key-directory", "lock-directory":
				if err := os.Mkdir(target, 0600); err != nil {
					t.Fatal(err)
				}
			case "key-symlink", "lock-symlink":
				if err := os.Symlink(foreign, target); err != nil {
					t.Fatal(err)
				}
			case "state-symlink":
				if err := os.Remove(f.state); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Dir(foreign), f.state); err != nil {
					t.Fatal(err)
				}
			}
			_, err := f.reader.installationKey(true)
			wantCode(t, err, "key_unavailable")
			got, err := os.ReadFile(foreign)
			if err != nil || string(got) != "unchanged-synthetic-marker" {
				t.Fatal("unsafe key path changed target")
			}
		})
	}
}

func TestArchiveFIFOReplacesInspectedRegularLeaf(t *testing.T) {
	if marker := os.Getenv("COMMANDEM_CHATARCHIVE_FIFO_MARKER"); marker != "" {
		f := newFixture(t, 1)
		source, err := openSourceAfterInspection(f.scope, func() {
			if err := os.Remove(f.path); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(f.path, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(marker, []byte("inspected-regular-replaced-with-fifo"), 0600); err != nil {
				t.Fatal(err)
			}
		})
		if source != nil {
			source.close()
			t.Fatal("FIFO source opened as regular")
		}
		wantCode(t, err, "unsafe_source")
		return
	}
	marker := filepath.Join(t.TempDir(), "delivery")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestArchiveFIFOReplacesInspectedRegularLeaf$", "-test.v")
	cmd.Env = append(os.Environ(), "COMMANDEM_CHATARCHIVE_FIFO_MARKER="+marker)
	output, err := cmd.CombinedOutput()
	delivered, readErr := os.ReadFile(marker)
	if readErr != nil || string(delivered) != "inspected-regular-replaced-with-fifo" {
		t.Fatalf("FIFO replacement not delivered: %v", readErr)
	}
	if err != nil {
		t.Fatalf("protected open failed to settle: %v context=%v output=%s", err, ctx.Err(), output)
	}
	if cmd.ProcessState == nil || !cmd.ProcessState.Exited() || !cmd.ProcessState.Success() {
		t.Fatal("owned child not reaped successfully")
	}
}

func TestArchiveAllocationDoesNotScaleWithUntouchedSource(t *testing.T) {
	measure := func(padding int) uint64 {
		f := newFixture(t, 1)
		file, err := os.OpenFile(f.path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		metadata := "{\"type\":\"progress\",\"padding\":\"" + strings.Repeat("x", 256<<10) + "\"}\n"
		for i := 0; i < padding; i++ {
			if _, err := file.WriteString(metadata); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := file.WriteString(f.line("latest-one") + f.line("latest-two")); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.reader.installationKey(true); err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		page, err := f.reader.ReadPage(context.Background(), f.scope, Request{Limit: 2})
		runtime.ReadMemStats(&after)
		if err != nil || len(page.Messages) != 2 || page.Messages[1].Text != "latest-two" {
			t.Fatalf("measured input not delivered: %v", err)
		}
		if page.Work.BytesRead > f.reader.limits.physical {
			t.Fatal("physical budget exceeded")
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	small, large := measure(8), measure(128)
	t.Logf("ReadPage allocations only: small=%d large=%d", small, large)
	// This measured class is a first page over an untouched source tail, not an
	// adversarial peak-RSS proof. Doubling archived bulk must not read/allocate it.
	if large > small+(4<<20) || large > 16<<20 {
		t.Fatal("reader allocated with untouched archive size")
	}
}
