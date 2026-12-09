package laneid

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestResolveKeyUsesOneVerifiedAddressableLane(t *testing.T) {
	const workbench = "Fixture-codex-2"
	const key = workbench + "|tab:coordinator"
	const current = "codex@11111111-1111-4111-8111-111111111111"
	const old = "codex@22222222-2222-4222-8222-222222222222"
	row := func(pid int64, birth, preferenceKey, address string) chatlanes.Entry {
		project := workbench
		return chatlanes.Entry{PID: &pid, Lstart: &birth, Project: &project, PreferenceKey: &preferenceKey, Address: &address}
	}
	live := row(101, "live birth", workbench+"\x01tab:coordinator", current)
	stale := row(101, "old birth", workbench+"\x01tab:coordinator", old)
	processMatches := func(pid int, birth string) bool {
		return (pid == 101 || pid == 102) && birth == "live birth"
	}
	for _, tc := range []struct {
		name string
		rows []chatlanes.Entry
		want string
	}{
		{name: "relaunch address", rows: []chatlanes.Entry{stale, live}, want: current},
		{name: "stale only", rows: []chatlanes.Entry{stale}},
		{name: "duplicate key", rows: []chatlanes.Entry{live, row(102, "live birth", key, old)}},
		{name: "duplicate key without address", rows: []chatlanes.Entry{live, row(102, "live birth", key, "")}},
		{name: "conflicting identity for same process", rows: []chatlanes.Entry{live, row(101, "live birth", "another-project|tab:builder", old)}},
		{name: "address shared by different live keys", rows: []chatlanes.Entry{live, row(102, "live birth", "another-project|tab:builder", current)}},
		{name: "invalid address", rows: []chatlanes.Entry{row(101, "live birth", key, "codex")}},
		{name: "wrong key", rows: []chatlanes.Entry{row(101, "live birth", "other|tab:coordinator", current)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ResolveKey(key, tc.rows, processMatches)
			if tc.want == "" {
				if ok || got.Address != nil {
					t.Fatalf("wanted unresolved lane, got %+v, %v", got, ok)
				}
				return
			}
			if !ok || got.Address == nil || *got.Address != tc.want {
				t.Fatalf("wanted %q, got %+v, %v", tc.want, got, ok)
			}
		})
	}
}

// A lane running under a sandbox that denies /bin/ps must still resolve its
// own live key (and its @name) from the kernel process table.
func TestResolveLiveLaneKeyWithoutPS(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("kernel process table is the darwin path")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("COMMANDEM_HOME", dir)
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	pid := int64(os.Getpid())
	birth := darwinProcessBirth(os.Getpid())
	if birth == "" {
		t.Fatal("no kernel birth for own pid")
	}
	key := "Fixture\x01tab:33"
	address := "claude@11111111-1111-4111-8111-111111111111"
	b, err := json.Marshal([]chatlanes.Entry{{PID: &pid, Lstart: &birth, PreferenceKey: &key, Address: &address}})
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "chat_processes.json"), b, 0600)
	}
	if err != nil {
		t.Fatal(err)
	}
	old := psBinary
	psBinary = filepath.Join(dir, "no-such-ps")
	defer func() { psBinary = old }()
	got, ok := ResolveLiveLaneKey(NormalizeKey(key))
	if !ok || got.Address == nil || *got.Address != address {
		t.Fatalf("live key did not resolve without ps: %+v, %v", got, ok)
	}
	wrong := "wrong birth"
	b, _ = json.Marshal([]chatlanes.Entry{{PID: &pid, Lstart: &wrong, PreferenceKey: &key, Address: &address}})
	if err := os.WriteFile(filepath.Join(dir, "chat_processes.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if got, ok := ResolveLiveLaneKey(NormalizeKey(key)); ok {
		t.Fatalf("stale birth resolved: %+v", got)
	}
}

func TestResolveLiveLaneKeyIgnoresPathProcessImpostor(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("requires the system process table")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("COMMANDEM_HOME", dir)
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	pid := int64(os.Getpid())
	birth := darwinProcessBirth(os.Getpid())
	if birth == "" {
		cmd := exec.Command("/bin/ps", "-p", strconv.FormatInt(pid, 10), "-o", "lstart=")
		cmd.Env = []string{"LC_ALL=C"}
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		birth = strings.TrimSpace(string(out))
	}
	key := "Fixture-codex-2\x01tab:coordinator"
	address := "codex@11111111-1111-4111-8111-111111111111"
	fake := filepath.Join(dir, "ps")
	marker := filepath.Join(dir, "impostor-ran")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf invoked > \"${0%/*}/impostor-ran\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	// The impostor fails if used. The real process table remains reachable
	// under a fixed path.
	t.Setenv("PATH", dir)
	writeLane := func(birth string) {
		t.Helper()
		b, err := json.Marshal([]chatlanes.Entry{{PID: &pid, Lstart: &birth, PreferenceKey: &key, Address: &address}})
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, "chat_processes.json"), b, 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	writeLane(birth)
	got, ok := ResolveLiveLaneKey(NormalizeKey(key))
	if !ok || got.Address == nil || *got.Address != address {
		t.Fatalf("real process identity was not resolved with an impostor on PATH: %+v, %v", got, ok)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("impostor ran: %v", err)
	}
	writeLane("wrong process birth")
	if got, ok := ResolveLiveLaneKey(NormalizeKey(key)); ok || got.Address != nil {
		t.Fatalf("stale PID resolved: %+v, %v", got, ok)
	}
}

func TestResolveKeyReadsBareAndTabZeroAsOneKey(t *testing.T) {
	const addr = "claude@11111111-1111-4111-8111-111111111111"
	const other = "claude@22222222-2222-4222-8222-222222222222"
	row := func(pid int64, preference, address, state string) chatlanes.Entry {
		project, birth := "Commandem", "live birth"
		return chatlanes.Entry{PID: &pid, Lstart: &birth, Project: &project, PreferenceKey: &preference, Address: &address, State: state}
	}
	live := func(int, string) bool { return true }
	for _, lane := range []string{"Commandem", "Commandem\x01tab:0"} {
		for _, key := range []string{"Commandem", "Commandem|tab:0", "Commandem\x01tab:0"} {
			got, ok := ResolveKey(key, []chatlanes.Entry{row(1, lane, addr, "idle")}, live)
			if !ok || got.Address == nil || *got.Address != addr {
				t.Errorf("ledger %q, key %q did not resolve: %+v %v", lane, key, got, ok)
			}
		}
	}
	if _, ok := ResolveKey("Commandem\x01tab:1", []chatlanes.Entry{row(1, "Commandem", addr, "idle")}, live); ok {
		t.Error("tab 1 resolved to the primary tab")
	}
	// Two live rows, one old-form and one new-form, are one ambiguous key.
	r := ResolveKeyDetailed("Commandem", []chatlanes.Entry{row(1, "Commandem", addr, "idle"), row(2, "Commandem\x01tab:0", other, "")}, live)
	if r.OK || r.Reason != ReasonAmbiguous || len(r.Candidates) != 2 {
		t.Fatalf("want ambiguous with 2 candidates: %+v", r)
	}
	if off := ResolveKeyDetailed("Commandem", nil, live); off.OK || off.Reason != ReasonOffline {
		t.Fatalf("want offline: %+v", off)
	}
}
