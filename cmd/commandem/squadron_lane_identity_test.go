package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestSquadronLaneIdentityDoesNotFollowReusedAddress(t *testing.T) {
	var member squadron.Member
	if err := json.Unmarshal([]byte(`{"id":"worker","lane_key":"worker-lane","chat_address":"codex@old","session_id":"old-session"}`), &member); err != nil {
		t.Fatal(err)
	}
	var lanes []chatlanes.Entry
	if err := json.Unmarshal([]byte(`[
		{"pid":11,"lstart":"old-birth","preferenceKey":"other-lane","address":"codex@old","session_id":"old-session"},
		{"pid":22,"lstart":"new-birth","preferenceKey":"worker-lane","address":"codex@22222222-2222-4222-8222-222222222222","session_id":"new-session"}
	]`), &lanes); err != nil {
		t.Fatal(err)
	}
	pid, ok := squadronSessionProcess(lanes, member, func(int) bool { return true }, func(pid int) string {
		if pid == 22 {
			return "new-birth"
		}
		return "old-birth"
	})
	if !ok || pid != 22 {
		t.Fatalf("resolved member process = %d, %v; want relaunched lane pid 22", pid, ok)
	}
}

func TestSquadronLegacyCoordinatorDoesNotRouteUnresolvedAddress(t *testing.T) {
	wbpruneHome(t)
	now := time.Now()
	board := squadron.New("Lane identity", "fixture", now)
	if _, err := board.Join(squadron.JoinInput{ID: "lead", ChatAddress: "codex@11111111-1111-4111-8111-111111111111"}, now); err != nil {
		t.Fatal(err)
	}
	board.Coordinator = "lead"
	address, _, why := squadronLeadAddress(board)
	if address != "" || why == "" {
		t.Fatalf("unresolved legacy lead routed to %q, reason %q", address, why)
	}
}

func squadronRouteFixtureRow(t *testing.T, project, key, address string, pid int) map[string]any {
	t.Helper()
	start, err := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"project": project, "agent": "codex", "preferenceKey": key,
		"address": address, "pid": pid, "lstart": strings.TrimSpace(string(start))}
}

func writeSquadronRouteRows(t *testing.T, rows ...map[string]any) {
	t.Helper()
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(support.Path("chat_processes.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeSquadronRouteFixture(t *testing.T, project, key, address string) {
	t.Helper()
	writeSquadronRouteRows(t, squadronRouteFixtureRow(t, project, key, address, os.Getpid()))
}

func TestSquadronLaneIdentityRoutesCoordinatorAfterRelaunch(t *testing.T) {
	swarmTestHome(t)
	now := time.Now()
	board := squadron.New("Lane identity", "fixture", now)
	const old = "codex@11111111-1111-4111-8111-111111111111"
	const current = "codex@22222222-2222-4222-8222-222222222222"
	board.Coordinator = "lead"
	if _, err := board.Join(squadron.JoinInput{ID: "lead", LaneKey: "lead-key", ChatAddress: old}, now); err != nil {
		t.Fatal(err)
	}
	writeSquadronRouteFixture(t, "fixture", "lead-key", current)
	if got, _, why := squadronLeadAddress(board); got != current || why != "" {
		t.Fatalf("relaunched coordinator route = %q (%s), want %q", got, why, current)
	}
	writeSquadronRouteFixture(t, "other-project", "lead-key", current)
	if got, _, why := squadronLeadAddress(board); got != "" || !strings.Contains(why, "another project") {
		t.Fatalf("cross-project coordinator route = %q (%s)", got, why)
	}
}

func TestSquadronLaneIdentityLeadEnrollmentAcceptsWorkerBeat(t *testing.T) {
	wbpruneHome(t)
	wbpruneRepo(t, "fixture")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	const lead = "codex@11111111-1111-4111-8111-111111111111"
	const worker = "codex@22222222-2222-4222-8222-222222222222"
	const relaunched = "codex@33333333-3333-4333-8333-333333333333"
	now := time.Now()
	board := squadron.New("Lane identity", "fixture", now)
	board.Coordinator = "lead"
	if _, err := board.JoinWithVerifiedLane(squadron.JoinInput{ID: "lead"}, "lead-key", now); err != nil {
		t.Fatal(err)
	}
	if err := board.BindCoordinator("lead", "lead-key", now); err != nil {
		t.Fatal(err)
	}
	st := squadron.Open()
	if err := st.Create(board); err != nil {
		t.Fatal(err)
	}
	writeSquadronRouteRows(t,
		squadronRouteFixtureRow(t, "fixture", "lead-key", lead, os.Getppid()),
		squadronRouteFixtureRow(t, "fixture", "worker-key", worker, os.Getpid()))
	join := []string{"squadron", "join", "fixture", "--squadron", board.ID, "--as", "worker", "--lane-key"}
	if code, out := execVerb(t, append(join, "lead-key")...); code == 0 || !strings.Contains(out, "other lane's key") {
		t.Fatalf("lead-key enrollment returned %d: %s", code, out)
	}
	if code, out := execVerb(t, append(join, "worker-key")...); code != 0 {
		t.Fatalf("worker enrollment returned %d: %s", code, out)
	}
	beat := []string{"squadron", "beat", "fixture", "--squadron", board.ID, "--as", "worker"}
	if code, out := execVerb(t, beat...); code == 0 || !strings.Contains(out, "worker-key") {
		t.Fatalf("lead impersonation beat returned %d: %s", code, out)
	}
	writeSquadronRouteRows(t, squadronRouteFixtureRow(t, "fixture", "worker-key", relaunched, os.Getppid()))
	if code, out := execVerb(t, beat...); code != 0 {
		t.Fatalf("worker beat returned %d: %s", code, out)
	}
	got, err := st.Load(board.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := got.Member("worker")
	if m == nil || m.LaneKey != "worker-key" || m.ChatAddress != relaunched || m.FirstBeatAt == nil {
		t.Fatalf("worker beat did not follow durable identity: %+v", m)
	}
}
