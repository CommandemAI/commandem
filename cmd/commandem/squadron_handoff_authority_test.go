package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestSquadronHandoffBoundBoardRejectsSelfAssertedCaller(t *testing.T) {
	wbpruneHome(t)
	wbpruneRepo(t, "fixture")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_SESSION_ID", "coordinator-session")
	t.Setenv("COMMANDEM_SQUADRON_MEMBER", "coordinator")
	t.Setenv("COMMANDEM_CHAT_PREFERENCE_KEY", "coordinator-lane")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "codex@8e92a7a0-5804-4ae8-931c-09322e808cdc")
	now := time.Now()
	board := squadron.New("Bound handoff fixture", "fixture", now)
	for _, member := range []squadron.JoinInput{
		{ID: "coordinator", SessionID: "coordinator-session", Role: "coordinator"},
		{ID: "builder", SessionID: "builder-session", Role: "builder"},
	} {
		if _, err := board.Join(member, now); err != nil {
			t.Fatal(err)
		}
	}
	board.CoordinatorBinding = &squadron.CoordinatorBinding{MemberID: "coordinator", LaneKey: "coordinator-lane"}
	board.TrustedMemberLanes = map[string]string{"coordinator": "coordinator-lane", "builder": "builder-lane"}
	st := squadron.Open()
	if err := st.Create(board); err != nil {
		t.Fatal(err)
	}
	args := []string{"squadron", "handoff", "fixture", "--squadron", board.ID, "--to", "builder"}
	if code, out := execVerb(t, args...); code == 0 {
		t.Fatalf("bound handoff accepted a self-asserted caller: %s", out)
	}
	current, err := st.Load(board.ID)
	if err != nil || current.CurrentCoordinator() != "coordinator" || len(current.Handoffs) != 0 {
		t.Fatalf("refused command changed the board: %+v, %v", current, err)
	}
}

func TestSquadronJoinElevatesOnlyNewNormallyAuthenticatedMembers(t *testing.T) {
	now := time.Now()
	board := squadron.New("Bound join fixture", "fixture", now)
	if _, err := board.Join(squadron.JoinInput{ID: "coordinator"}, now); err != nil {
		t.Fatal(err)
	}
	board.CoordinatorBinding = &squadron.CoordinatorBinding{MemberID: "coordinator", LaneKey: "coord-lane"}
	board.TrustedMemberLanes = map[string]string{"coordinator": "coord-lane"}
	cases := []struct {
		id, lane, wantBinding string
		inProcess             bool
	}{
		{"coordinator", "copied-lane", "coord-lane", false},
		{"no-proof", "", "", false},
		{"in-process", "in-process-lane", "", true},
		{"fresh", "live-worker-lane", "live-worker-lane", false},
		{"same-lane-alias", "live-worker-lane", "", false},
		{"no-proof", "new-live-lane", "", false},
	}
	for _, tc := range cases {
		if _, err := joinSquadronMember(board, squadron.JoinInput{
			ID: tc.id, SessionID: "display-only", InProcess: tc.inProcess,
		}, now, func() string { return tc.lane }); err != nil {
			t.Errorf("ordinary join %q failed: %v", tc.id, err)
		}
		if board.Member(tc.id) == nil || board.TrustedMemberLanes[tc.id] != tc.wantBinding {
			t.Errorf("member %q bound to %q, want %q", tc.id, board.TrustedMemberLanes[tc.id], tc.wantBinding)
		}
	}
}

func TestSquadronHandoffAcceptsObservedCoordinatorAndRejectsFormerHolder(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("native authenticated lane observation is unavailable on this platform")
	}
	if os.Getppid() <= 1 {
		t.Skip("test runner has no observable parent")
	}
	wbpruneHome(t)
	wbpruneRepo(t, "fixture")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	now := time.Now()
	board := squadron.New("Verified handoff fixture", "fixture", now)
	st := squadron.Open()
	var lanes []map[string]any
	for i, member := range []string{"coordinator", "builder"} {
		pid := []int{os.Getppid(), os.Getpid()}[i]
		before, err := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
		if err != nil {
			t.Fatal(err)
		}
		key := member + "-lane"
		const prefix = "codex@8e92a7a0-5804-4ae8-931c-09322e808cd"
		address := prefix + strconv.Itoa(i)
		lanes = append(lanes, map[string]any{
			"agent": "codex", "project": "fixture", "session_id": member + "-session", "address": address,
			"preferenceKey": key, "pid": pid, "lstart": strings.TrimSpace(string(before)),
		})
		if _, err := board.JoinWithVerifiedLane(squadron.JoinInput{ID: member}, key, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := board.BindCoordinator("coordinator", "coordinator-lane", now); err != nil {
		t.Fatal(err)
	}
	if err := st.Create(board); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(lanes)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(support.Path("chat_processes.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"squadron", "handoff", "fixture", "--squadron", board.ID, "--to"}
	if code, out := execVerb(t, append(args, "builder")...); code != 0 {
		t.Fatalf("verified coordinator refused: code=%d output=%s", code, out)
	}
	if code, out := execVerb(t, append(args, "coordinator")...); code == 0 {
		t.Fatalf("former coordinator retained handoff authority: %s", out)
	}
	current, err := st.Load(board.ID)
	if err != nil || current.CurrentCoordinator() != "builder" || current.CoordinatorBinding.LaneKey != "builder-lane" || len(current.Handoffs) != 1 {
		t.Fatalf("expected one matching handoff and binding: %+v, %v", current, err)
	}
}
