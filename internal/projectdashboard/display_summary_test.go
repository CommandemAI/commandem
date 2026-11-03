package projectdashboard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func displaySummaryWant(prefix string, originalBytes int) string {
	return prefix + fmt.Sprintf(" … [preview; %d UTF-8 bytes total]", originalBytes)
}

func displaySummaryString(t *testing.T, value *string, want, field string) {
	t.Helper()
	if want == "" {
		if value != nil {
			t.Fatalf("%s: empty value changed null semantics", field)
		}
		return
	}
	if value == nil || *value != want {
		t.Fatalf("%s: expected exact %d-byte visible value", field, len(want))
	}
}

func TestDisplaySummaryRealSizedTrackerRetainsEightExactRows(t *testing.T) {
	in := fixtureInputs()
	for i := 0; i < 3; i++ {
		in.Lanes.Lanes = append(in.Lanes.Lanes, chatlanes.Entry{Project: text("target"), Agent: text("codex"), Address: text(fmt.Sprintf("codex@lane-%d", i)), SessionID: text(fmt.Sprintf("lane-session-%d", i)), State: "busy"})
	}
	lengths := []int{6969, 8273, 12813, 11526, 10575}
	for i, n := range lengths {
		r := agents.AgentRun{Project: "target", RunID: fmt.Sprintf("run-%d", i), SessionID: fmt.Sprintf("run-session-%d", i), Agent: "codex", Account: fmt.Sprintf("account-%d", i), Model: "synthetic-model", Task: strings.Repeat(string(rune('a'+i)), n), Phase: agents.Done}
		in.Runs = append(in.Runs, r)
		if i < 3 {
			in.Receipts = append(in.Receipts, agents.Receipt{Project: r.Project, RunID: r.RunID, SessionID: r.SessionID, Agent: r.Agent, Account: r.Account, Task: r.Task, Reason: "verified", FinishedAt: in.Now})
		}
	}
	before, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	d := Build(in)
	if d.Tracker.Status != "available" || len(d.Tracker.Rows) != 8 || d.Tracker.HasMore {
		t.Fatalf("descriptions made all eight observations unusable: status=%s rows=%d", d.Tracker.Status, len(d.Tracker.Rows))
	}
	for i := 0; i < 3; i++ {
		row := d.Tracker.Rows[i]
		if row.ID != fmt.Sprintf("codex@lane-%d", i) || row.Kind != "lane" || row.State != "busy" || row.Model != nil || row.Account != nil || row.RunID != nil || row.CurrentTask != nil || row.RecordedTask != nil {
			t.Fatalf("unmatched lane %d was inferred or changed", i)
		}
		displaySummaryString(t, row.Agent, "codex", "lane provider")
		displaySummaryString(t, row.SessionID, fmt.Sprintf("lane-session-%d", i), "lane session")
	}
	for i, r := range in.Runs {
		row := d.Tracker.Rows[i+3]
		if row.ID != r.RunID || row.Kind != "run" || row.State != string(r.Phase) || row.CurrentTask != nil {
			t.Fatalf("run %d identity/phase changed", i)
		}
		displaySummaryString(t, row.RunID, r.RunID, "run id")
		displaySummaryString(t, row.SessionID, r.SessionID, "run session")
		displaySummaryString(t, row.Agent, r.Agent, "run provider")
		displaySummaryString(t, row.Account, r.Account, "run account")
		displaySummaryString(t, row.Model, r.Model, "run model")
		want := displaySummaryWant(strings.Repeat(string(rune('a'+i)), 256), lengths[i])
		displaySummaryString(t, row.RecordedTask, want, "recorded task")
		if i < 3 {
			if row.LastCompleted == nil || row.LastCompleted.RunID != r.RunID || row.LastCompleted.Task != want || row.LastCompleted.Reason != "verified" || !row.LastCompleted.FinishedAt.Equal(in.Now) {
				t.Fatalf("run %d receipt join/disclosure changed", i)
			}
		} else if row.LastCompleted != nil {
			t.Fatalf("run %d fabricated receipt", i)
		}
	}
	for _, row := range d.Tracker.Rows {
		if row.LiveVerified || row.Actions.Steer.Available || row.Actions.Stop.Available {
			t.Fatal("preview granted delivery/liveness authority")
		}
	}
	sectionWire, err := json.Marshal(d.Tracker)
	if err != nil || len(sectionWire) > 64<<10 {
		t.Fatalf("tracker exceeds unchanged budget: %d", len(sectionWire))
	}
	wire, err := Encode(d)
	if err != nil || len(wire) > 512<<10 || !json.Valid(wire) || !utf8.Valid(wire) {
		t.Fatal("unusable bounded DTO")
	}
	if d.Project != in.Identity || d.AccountSlots.Used != nil || d.AccountSlots.Limit != nil {
		t.Fatal("identity/capacity semantics changed")
	}
	after, err := json.Marshal(in)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("projection mutated source records")
	}
}

func TestDisplaySummaryUTF8BoundaryDisclosureAndJSONRoundTrip(t *testing.T) {
	controlPrefix := strings.Repeat("c", 230) + "\x00\t\n\r\"\\\u2028\u2029"
	cases := []struct{ name, task, want string }{
		{"empty", "", ""},
		{"short-unicode", "short 界🙂", "short 界🙂"},
		{"short-controls", "\x00\t\n\r\"\\", "\x00\t\n\r\"\\"},
		{"exact-256", strings.Repeat("a", 256), strings.Repeat("a", 256)},
		{"ascii-257", strings.Repeat("a", 257), displaySummaryWant(strings.Repeat("a", 256), 257)},
		{"three-byte-cut", strings.Repeat("a", 255) + "界tail", displaySummaryWant(strings.Repeat("a", 255), 262)},
		{"three-byte-exact", strings.Repeat("a", 250) + "界界tail", displaySummaryWant(strings.Repeat("a", 250)+"界界", 260)},
		{"four-byte-cut", strings.Repeat("b", 254) + "🙂tail", displaySummaryWant(strings.Repeat("b", 254), 262)},
		{"escaped-controls", controlPrefix + strings.Repeat("d", 80), displaySummaryWant(controlPrefix+strings.Repeat("d", 14), 322)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := fixtureInputs()
			in.Runs = []agents.AgentRun{{Project: "target", RunID: "r", Agent: "codex", Account: "fixture", SessionID: "s", Model: "m", Task: tc.task, Phase: agents.Executing}}
			in.Receipts = []agents.Receipt{{Project: "target", RunID: "r", Agent: "codex", Account: "fixture", SessionID: "s", Task: tc.task, Reason: "verified", FinishedAt: in.Now}}
			d := Build(in)
			if d.Tracker.Status != "available" || len(d.Tracker.Rows) != 1 {
				t.Fatal("description refused row")
			}
			row := d.Tracker.Rows[0]
			displaySummaryString(t, row.CurrentTask, tc.want, "current task")
			displaySummaryString(t, row.RecordedTask, tc.want, "recorded task")
			if row.LastCompleted == nil || row.LastCompleted.Task != tc.want || row.LastCompleted.Reason != "verified" {
				t.Fatal("completed description/reason changed")
			}
			wire, err := Encode(d)
			if err != nil || !json.Valid(wire) || !utf8.Valid(wire) {
				t.Fatal("unsafe UTF8/JSON wire")
			}
			var round Dashboard
			if err := json.Unmarshal(wire, &round); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(mustJSON(round.Tracker), mustJSON(d.Tracker)) {
				t.Fatal("JSON round trip changed task/control bytes")
			}
			var envelope map[string]json.RawMessage
			if err := json.Unmarshal(wire, &envelope); err != nil {
				t.Fatal(err)
			}
			var tracker struct {
				Rows []map[string]json.RawMessage `json:"rows"`
			}
			if err := json.Unmarshal(envelope["tracker"], &tracker); err != nil {
				t.Fatal(err)
			}
			if len(tracker.Rows[0]) != 13 {
				t.Fatal("preview added/removed tracker wire keys")
			}
			if tc.task == "" && (string(tracker.Rows[0]["current_task"]) != "null" || string(tracker.Rows[0]["recorded_task"]) != "null") {
				t.Fatal("empty task lost null wire shape")
			}
		})
	}
}

func TestDisplaySummaryShortTaskPhaseAndReceiptSemantics(t *testing.T) {
	for _, phase := range []agents.Phase{agents.Queued, agents.Done, agents.Planning, agents.Executing} {
		t.Run(string(phase), func(t *testing.T) {
			in := fixtureInputs()
			in.Runs = []agents.AgentRun{{Project: "target", RunID: "r", Task: "short task", Phase: phase}}
			in.Receipts = []agents.Receipt{{Project: "target", RunID: "r", Task: "short completed task", Reason: "verified", FinishedAt: in.Now}}
			row := Build(in).Tracker.Rows[0]
			displaySummaryString(t, row.RecordedTask, "short task", "short recorded")
			if phase == agents.Planning || phase == agents.Executing {
				displaySummaryString(t, row.CurrentTask, "short task", "short current")
			} else if row.CurrentTask != nil {
				t.Fatal("queued/done described as executing")
			}
			if row.LastCompleted == nil || row.LastCompleted.Task != "short completed task" || row.LastCompleted.Reason != "verified" || !row.LastCompleted.FinishedAt.Equal(in.Now) {
				t.Fatal("short receipt changed")
			}
		})
	}
}

func TestDisplaySummaryExactJoinIgnoresConflictingReceiptIdentities(t *testing.T) {
	in := fixtureInputs()
	in.Lanes.Lanes = []chatlanes.Entry{{Project: text("target"), Agent: text("codex"), Address: text("codex@exact"), SessionID: text("exact-session"), State: "busy"}}
	in.Runs = []agents.AgentRun{{Project: "target", RunID: "exact-run", SessionID: "exact-session", Agent: "codex", Account: "exact-account", Model: "exact-model", Task: strings.Repeat("x", 257), Phase: agents.Executing}}
	base := agents.Receipt{Project: "target", RunID: "exact-run", SessionID: "exact-session", Agent: "codex", Account: "exact-account", Task: "correct receipt", Reason: "verified", FinishedAt: in.Now}
	for _, change := range []func(*agents.Receipt){func(r *agents.Receipt) { r.Project = "Target" }, func(r *agents.Receipt) { r.RunID = "EXACT-RUN" }, func(r *agents.Receipt) { r.SessionID = "EXACT-SESSION" }, func(r *agents.Receipt) { r.Agent = "Codex" }, func(r *agents.Receipt) { r.Account = "EXACT-ACCOUNT" }} {
		r := base
		change(&r)
		r.Task = "wrong receipt"
		r.FinishedAt = in.Now.Add(1)
		in.Receipts = append(in.Receipts, r)
	}
	in.Receipts = append(in.Receipts, base)
	d := Build(in)
	if len(d.Tracker.Rows) != 1 {
		t.Fatal("exact lane/run join split")
	}
	row := d.Tracker.Rows[0]
	if row.Kind != "lane" || row.ID != "codex@exact" || row.State != "busy" || row.LastCompleted == nil || row.LastCompleted.Task != "correct receipt" {
		t.Fatal("description changed exact receipt join")
	}
	displaySummaryString(t, row.RunID, "exact-run", "run identity")
	displaySummaryString(t, row.SessionID, "exact-session", "session identity")
	displaySummaryString(t, row.Account, "exact-account", "account identity")
	displaySummaryString(t, row.Model, "exact-model", "model identity")
	displaySummaryString(t, row.Agent, "codex", "provider identity")
	displaySummaryString(t, row.CurrentTask, displaySummaryWant(strings.Repeat("x", 256), 257), "joined current")
}

func TestDisplaySummaryNeverClipsIdentityOrReasonToFitBudget(t *testing.T) {
	if SummaryByteLimit != 64<<10 || ResponseByteLimit != 512<<10 {
		t.Fatal("public budgets changed")
	}
	t.Run("long identities retained exactly below budget", func(t *testing.T) {
		in := fixtureInputs()
		long := strings.Repeat("identity-", 400)
		in.Runs = []agents.AgentRun{{Project: "target", RunID: long + "run", SessionID: long + "session", Agent: long + "provider", Account: long + "account", Model: long + "model", Task: "small", Phase: agents.Done}}
		d := Build(in)
		if d.Tracker.Status != "available" || len(d.Tracker.Rows) != 1 {
			t.Fatal("healthy exact identities refused")
		}
		r, got := in.Runs[0], d.Tracker.Rows[0]
		if got.ID != r.RunID {
			t.Fatal("row id clipped")
		}
		displaySummaryString(t, got.RunID, r.RunID, "long run")
		displaySummaryString(t, got.SessionID, r.SessionID, "long session")
		displaySummaryString(t, got.Agent, r.Agent, "long provider")
		displaySummaryString(t, got.Account, r.Account, "long account")
		displaySummaryString(t, got.Model, r.Model, "long model")
	})
	large := strings.Repeat("i", 65<<10)
	for _, field := range []string{"run", "session", "provider", "account", "model", "address", "receipt-reason"} {
		t.Run(field, func(t *testing.T) {
			in := fixtureInputs()
			r := agents.AgentRun{Project: "target", RunID: "r", SessionID: "s", Agent: "codex", Account: "a", Model: "m", Task: "small", Phase: agents.Done}
			switch field {
			case "run":
				r.RunID = large
			case "session":
				r.SessionID = large
			case "provider":
				r.Agent = large
			case "account":
				r.Account = large
			case "model":
				r.Model = large
			case "address":
				in.Lanes.Lanes = []chatlanes.Entry{{Project: text("target"), Address: text(large)}}
			case "receipt-reason":
				in.Receipts = []agents.Receipt{{Project: "target", RunID: "r", Task: "small", Reason: "verified" + large, FinishedAt: in.Now}}
			}
			in.Runs = []agents.AgentRun{r}
			d := Build(in)
			if d.Tracker.Status != "unavailable" || len(d.Tracker.Rows) != 0 || !d.Tracker.HasMore {
				t.Fatalf("oversized %s silently clipped or budget waived", field)
			}
			wire, err := Encode(d)
			if err != nil || !json.Valid(wire) {
				t.Fatal("refusal DTO unusable")
			}
		})
	}
	for _, field := range []string{"project", "working-dir"} {
		t.Run(field, func(t *testing.T) {
			in := fixtureInputs()
			original := strings.Repeat("identity", 70000)
			if field == "project" {
				in.Identity.Name = original
			} else {
				in.Identity.WorkingDir = original
			}
			d := Build(in)
			if d.Project != in.Identity {
				t.Fatal("top-level identity clipped")
			}
			wire, err := Encode(d)
			if err == nil || len(wire) != 0 {
				t.Fatal("oversized exact identity delivered partial/success DTO")
			}
		})
	}
}
