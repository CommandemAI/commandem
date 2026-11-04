package approvals

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestListReadOnlyStatsCountsWhatItCouldNotSee(t *testing.T) {
	d := t.TempDir()
	pid := strconv.Itoa(os.Getpid())
	write := func(n, b string) {
		if err := os.WriteFile(filepath.Join(d, n), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("ok.json", `{"id":"ok","project":"p","tool":"Bash","owner_pid":`+pid+`}`)
	write("bad.json", `{not json`)
	write("big.json", `{"id":"big","tool":"`+strings.Repeat("x", maxApprovalFileBytes+10)+`"}`)
	write("started.json", `{"id":"st","project":"p","tool":"Bash","owner_pid":`+pid+`,"proc_started":"some lstart"}`)
	old := psStart
	defer func() { psStart = old }()
	psStart = func(ctx context.Context, pid int) (string, error) { return "", errors.New("ps failed") }
	got, st, err := ListReadOnlyStats(d)
	if err != nil {
		t.Fatal(err)
	}
	if st.Unreadable != 2 || st.PSFailed != 1 || !st.Incomplete() {
		t.Fatalf("stats=%+v", st)
	}
	ids := map[string]bool{}
	for _, e := range got {
		ids[e.ID] = true
	}
	if !ids["ok"] || !ids["st"] {
		t.Fatalf("an entry whose owner cannot be disproven is shown, not hidden: %v", ids)
	}
}

func TestListReadOnlyStatsBoundsFileCount(t *testing.T) {
	d := t.TempDir()
	for i := 0; i < maxApprovalFiles+5; i++ {
		_ = os.WriteFile(filepath.Join(d, "f"+strconv.Itoa(i)+".json"), []byte(`{"id":"x`+strconv.Itoa(i)+`","tool":"Bash","owner_pid":`+strconv.Itoa(os.Getpid())+`}`), 0o600)
	}
	_, st, _ := ListReadOnlyStats(d)
	if !st.CountCapped || !st.Incomplete() {
		t.Fatalf("stats=%+v", st)
	}
}

func TestListReadOnlyStatsCleanDirIsComplete(t *testing.T) {
	_, st, err := ListReadOnlyStats(t.TempDir())
	if err != nil || st.Incomplete() {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestListReadOnlyStatsHasOneOverallPSDeadline(t *testing.T) {
	d := t.TempDir()
	pid := strconv.Itoa(os.Getpid())
	for i := 0; i < 60; i++ {
		_ = os.WriteFile(filepath.Join(d, "e"+strconv.Itoa(i)+".json"), []byte(`{"id":"e`+strconv.Itoa(i)+`","project":"p","tool":"Bash","owner_pid":`+pid+`,"proc_started":"s"}`), 0o600)
	}
	oldPS, oldOverall := psStart, psOverall
	defer func() { psStart, psOverall = oldPS, oldOverall }()
	psOverall = 150 * time.Millisecond
	psStart = func(ctx context.Context, _ int) (string, error) { <-ctx.Done(); return "", ctx.Err() }
	t0 := time.Now()
	got, st, err := ListReadOnlyStats(d)
	if err != nil {
		t.Fatal(err)
	}
	if el := time.Since(t0); el > 2*time.Second {
		t.Fatalf("60 entries took %v; one overall deadline must bound all ps checks", el)
	}
	if st.PSFailed != 60 || len(got) != 60 || !st.Incomplete() {
		t.Fatalf("every unchecked entry is kept and counted: got=%d stats=%+v", len(got), st)
	}
}
