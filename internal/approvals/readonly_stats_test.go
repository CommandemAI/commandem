package approvals

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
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
