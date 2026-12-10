package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func namedCLIRequireSuccess(t *testing.T, actual bool, args ...string) chatLanesCommandResult {
	t.Helper()
	r := chatLanesRun(t, actual, args...)
	if r.code != 0 {
		t.Fatalf("announce command refused: args=%q exit=%d stderr=%q", args, r.code, r.stderr)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("announce command did not return clean JSON: args=%q stdout=%q", args, r.stdout)
	}
	return r
}

func namedCLIRegistry(t *testing.T, f chatLanesFixture) []struct {
	Name          string `json:"name"`
	Project       string `json:"project"`
	PreferenceKey string `json:"preference_key"`
	LaneKey       string `json:"lane_key"`
} {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.support, "announce_names.json"))
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		SchemaVersion int `json:"schema_version"`
		Bindings      []struct {
			Name          string `json:"name"`
			Project       string `json:"project"`
			PreferenceKey string `json:"preference_key"`
			LaneKey       string `json:"lane_key"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.SchemaVersion != 2 || envelope.Bindings == nil {
		t.Fatalf("invalid durable name registry: parse=%v schema=%d", err, envelope.SchemaVersion)
	}
	return envelope.Bindings
}

func TestAnnounceNameSetSelectsFullLedgerTabAndIsIdempotent(t *testing.T) {
	f := namedBaselineFixture(t)
	path := filepath.Join(f.support, "announce_names.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	namedBaselineLedger(t, f, namedBaselineAddressA)
	result := namedCLIRequireSuccess(t, false, "announce", "name", "set", "alpha", namedBaselineAddressA, "--json")
	var setOutput struct {
		SchemaVersion int `json:"schema_version"`
		Binding       struct {
			Name          string `json:"name"`
			Project       string `json:"project"`
			PreferenceKey string `json:"preference_key"`
		} `json:"binding"`
	}
	if err := json.Unmarshal([]byte(result.stdout), &setOutput); err != nil || setOutput.SchemaVersion != 1 || setOutput.Binding.Name != "alpha" || setOutput.Binding.Project != namedBaselineProject || setOutput.Binding.PreferenceKey != namedBaselineKey {
		t.Fatalf("name set must describe its exact durable binding: parse=%v output=%+v", err, setOutput)
	}
	bindings := namedCLIRegistry(t, f)
	if len(bindings) != 1 || bindings[0].Name != "alpha" || bindings[0].Project != namedBaselineProject || bindings[0].PreferenceKey != namedBaselineKey || bindings[0].LaneKey != namedBaselineKey {
		t.Fatalf("name set lost the full ledger tab binding: %+v", bindings)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	namedCLIRequireSuccess(t, false, "announce", "name", "set", "alpha", namedBaselineAddressA, "--json")
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("setting the same exact binding must be byte-idempotent")
	}
}

func TestAnnounceNameSetRefusesInvalidNamesWithoutChangingBinding(t *testing.T) {
	for _, name := range []string{"Alpha", "@alpha", "al_pha", "", strings.Repeat("a", 49)} {
		t.Run(name, func(t *testing.T) {
			f := namedBaselineFixture(t)
			namedBaselineLedger(t, f, namedBaselineAddressA)
			before := chatLanesTree(t, f.home)
			r := chatLanesRun(t, false, "announce", "name", "set", name, namedBaselineAddressA, "--json")
			if r.code == 0 {
				t.Fatal("invalid durable name was accepted")
			}
			chatLanesTreeUnchanged(t, f.home, before)
		})
	}
}

func TestAnnounceNameSetRefusesAmbiguousOrIncompleteLedger(t *testing.T) {
	for _, role := range []string{"ambiguous", "missing-preference-key", "missing-project", "missing-address", "unknown-address"} {
		t.Run(role, func(t *testing.T) {
			f := namedBaselineFixture(t)
			row := map[string]any{"pid": 4101, "lstart": "Sun Oct 25 00:00:00 2026", "project": namedBaselineProject, "agent": "codex", "preferenceKey": namedBaselineKey, "address": namedBaselineAddressA}
			rows := []map[string]any{row}
			switch role {
			case "ambiguous":
				rows = append(rows, map[string]any{"pid": 4102, "lstart": "Sun Oct 25 00:01:00 2026", "project": namedBaselineProject, "agent": "codex", "preferenceKey": namedBaselineProject + "\x01tab-two", "address": namedBaselineAddressA})
			case "missing-preference-key":
				delete(row, "preferenceKey")
			case "missing-project":
				delete(row, "project")
			case "missing-address":
				delete(row, "address")
			case "unknown-address":
				row["address"] = namedBaselineAddressB
			}
			raw, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			chatLanesWrite(t, f.ledger, raw)
			before := chatLanesTree(t, f.home)
			r := chatLanesRun(t, false, "announce", "name", "set", "beta", namedBaselineAddressA, "--json")
			if r.code == 0 {
				t.Fatalf("%s ledger selector must refuse, not guess a tab", role)
			}
			chatLanesTreeUnchanged(t, f.home, before)
		})
	}
}

func TestAnnounceNameSetCannotRebindExistingAlias(t *testing.T) {
	f := namedBaselineFixture(t)
	raw, err := json.Marshal([]map[string]any{{"pid": 4102, "lstart": "Sun Oct 25 00:01:00 2026", "project": namedBaselineProject, "agent": "codex", "preferenceKey": namedBaselineProject + "\x01tab-two", "address": namedBaselineAddressB}})
	if err != nil {
		t.Fatal(err)
	}
	chatLanesWrite(t, f.ledger, raw)
	path := filepath.Join(f.support, "announce_names.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := chatLanesRun(t, false, "announce", "name", "set", "alpha", namedBaselineAddressB, "--json")
	if r.code == 0 {
		t.Fatal("an existing durable name must not be silently rebound")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("refused name rebind changed the original binding")
	}
}

func TestAnnounceNameListActualExecuteIsReadOnly(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, "")
	before := chatLanesTree(t, f.home)
	r := namedCLIRequireSuccess(t, true, "announce", "name", "ls", "--json")
	var envelope struct {
		SchemaVersion int `json:"schema_version"`
		Bindings      []struct {
			Name          string `json:"name"`
			Project       string `json:"project"`
			PreferenceKey string `json:"preference_key"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &envelope); err != nil || envelope.SchemaVersion != 1 || len(envelope.Bindings) != 1 || envelope.Bindings[0].Name != "alpha" || envelope.Bindings[0].Project != namedBaselineProject || envelope.Bindings[0].PreferenceKey != namedBaselineKey {
		t.Fatalf("name list lost offline durable binding: parse=%v result=%+v", err, envelope)
	}
	chatLanesTreeUnchanged(t, f.home, before)
}

func TestAnnounceNameListDuplicateAliasRefusesReadOnly(t *testing.T) {
	f := namedBaselineFixture(t)
	path := filepath.Join(f.support, "announce_names.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	var bindings []json.RawMessage
	if err := json.Unmarshal(value["bindings"], &bindings); err != nil {
		t.Fatal(err)
	}
	value["bindings"], err = json.Marshal(append(bindings, bindings[0]))
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	chatLanesWrite(t, path, raw)
	before := chatLanesTree(t, f.home)
	r := chatLanesRun(t, true, "announce", "name", "ls", "--json")
	if r.code == 0 {
		t.Fatal("duplicate stored aliases must refuse inspection rather than collapse")
	}
	chatLanesTreeUnchanged(t, f.home, before)
}

func TestAnnounceNameListActualExecuteRefusesGlobalWorkspaceSelection(t *testing.T) {
	f := namedBaselineFixture(t)
	before := chatLanesTree(t, f.home)
	r := chatLanesRun(t, true, "--all-workspaces", "announce", "name", "ls", "--json")
	if r.code == 0 {
		t.Fatal("name inspection must refuse global workspace selection")
	}
	chatLanesTreeUnchanged(t, f.home, before)
}

func TestAnnounceNameListActualExecuteRefusesAncestorFlagsBeforeStartup(t *testing.T) {
	for _, flags := range [][]string{{"--all"}, {"--all=false"}, {"--to", "codex"}, {"--options", "synthetic"}, {"--n", "1"}, {"--unknown-name-fixture"}} {
		t.Run(strings.Join(flags, "-"), func(t *testing.T) {
			f := namedBaselineFixture(t)
			before := chatLanesTree(t, f.home)
			args := append([]string{"announce"}, flags...)
			args = append(args, "name", "ls", "--json")
			r := chatLanesRun(t, true, args...)
			if r.code == 0 {
				t.Fatal("name inspection must refuse ancestor flags before ordinary startup")
			}
			chatLanesTreeUnchanged(t, f.home, before)
		})
	}
}

func TestAnnounceNamedImplicitProjectStagesOnlyCapturedBinding(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressA)
	r := namedCLIRequireSuccess(t, false, "announce", "--to", "@alpha", "--from", "claude", "--yes", "--json", "SYNTHETIC_IMPLICIT_PROJECT")
	var output struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &output); err != nil || len(output.IDs) != 1 {
		t.Fatalf("implicit named staging did not return one id: parse=%v result=%+v", err, output)
	}
	namedBaselineStored(t, f, output.IDs[0], "SYNTHETIC_IMPLICIT_PROJECT")
}

func TestAnnounceNamedTextReportsStoredNoteAndExactReceipt(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressA)
	r := chatLanesRun(t, false, "announce", "--to", "@alpha", "--from", "claude", "--yes", "SYNTHETIC_STORED_STATUS")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("expected success output on stdout only, exit = %d, stderr = %q", r.code, r.stderr)
	}
	const prefix = "Stored note "
	line, _, _ := strings.Cut(r.stdout, "\n")
	id, _, found := strings.Cut(strings.TrimPrefix(line, prefix), " for @alpha")
	if !strings.HasPrefix(line, prefix) || !found || id == "" {
		t.Fatalf("expected a stored note for @alpha, got %q", r.stdout)
	}
	for _, want := range []string{"Queued for delivery to @alpha", "commandem announce --receipt " + id} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("stdout lacks %q: %q", want, r.stdout)
		}
	}
	receipt := namedCLIRequireSuccess(t, false, "announce", "--receipt", id, "--json")
	var result struct {
		Receipt struct {
			ID      string `json:"id"`
			Outcome string `json:"outcome"`
		} `json:"receipt"`
	}
	if err := json.Unmarshal([]byte(receipt.stdout), &result); err != nil || result.Receipt.ID != id || result.Receipt.Outcome != "stored" {
		t.Fatalf("printed receipt did not resolve to stored: %v, %q", err, receipt.stdout)
	}
}

func TestAnnounceNamedRefusesBroadcastDraftAndProjectMismatch(t *testing.T) {
	cases := [][]string{
		{"--all"}, {"--all=false"}, {"--group", "synthetic-group"},
		{"--tag", "synthetic-tag"}, {"--projects", namedBaselineProject},
		{"--draft"},
	}
	for _, flags := range cases {
		t.Run(strings.Join(flags, "-"), func(t *testing.T) {
			f := namedBaselineFixture(t)
			namedBaselineLedger(t, f, "")
			before := chatLanesTree(t, f.home)
			args := []string{"announce", "--to", "@alpha", "--from", "claude", "--yes", "--json"}
			args = append(args, flags...)
			args = append(args, namedBaselineProject, "SYNTHETIC_REFUSED_NOTE")
			if r := chatLanesRun(t, false, args...); r.code == 0 {
				t.Fatal("named targeting accepted incompatible selection or draft fallback")
			}
			// A refusal leaves one content-free history row and nothing else.
			after := chatLanesTree(t, f.home)
			for key := range after {
				if strings.Contains(key, "announce_refusals") {
					delete(after, key)
					continue
				}
				if node := after[key]; node.Mode.IsDir() {
					node.Modified = before[key].Modified // the new row bumps its directory's mtime only
					after[key] = node
				}
			}
			if !reflect.DeepEqual(before, after) {
				t.Error("a refused named announce changed state beyond one refusal row")
			}
		})
	}
	t.Run("explicit-project-mismatch", func(t *testing.T) {
		f := namedBaselineFixture(t)
		registerForTest(t, "other-fixture", f.home)
		namedBaselineLedger(t, f, "")
		before := chatLanesTree(t, f.home)
		if r := chatLanesRun(t, false, "announce", "--to", "@alpha", "--from", "claude", "--yes", "--json", "other-fixture", "SYNTHETIC_WRONG_PROJECT"); r.code == 0 {
			t.Fatal("explicit project must match the name's captured project")
		}
		chatLanesTreeUnchanged(t, f.home, before)
	})
}

func TestAnnounceNamedDryRunCreatesNoPendingNote(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, "")
	before := chatLanesTree(t, f.home)
	r := namedCLIRequireSuccess(t, false, "announce", "--to", "@alpha", "--from", "claude", "--dry-run", "--json", namedBaselineProject, "SYNTHETIC_DRY_RUN")
	var value map[string]json.RawMessage
	if err := json.Unmarshal([]byte(r.stdout), &value); err != nil || string(value["dry_run"]) != "true" {
		t.Fatal("named dry-run JSON must disclose dry_run true")
	}
	chatLanesTreeUnchanged(t, f.home, before)
}

func TestAnnounceNamedHistoryStoredOmitsPayload(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressA)
	message := "SYNTHETIC_PRIVATE_MAILBOX_PAYLOAD"
	id := namedBaselineStage(t, message)
	namedBaselineStored(t, f, id, message)
	before := chatLanesTree(t, f.home)
	r := namedCLIRequireSuccess(t, false, "announce", "--history", "--json")
	var envelope struct {
		Receipts []map[string]json.RawMessage `json:"receipts"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &envelope); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, receipt := range envelope.Receipts {
		var receiptID, outcome string
		if err := json.Unmarshal(receipt["id"], &receiptID); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(receipt["outcome"], &outcome); err != nil {
			t.Fatal(err)
		}
		if receiptID == id && outcome == "stored" {
			found = true
		}
	}
	if !found || strings.Contains(r.stdout, message) || strings.Contains(r.stdout, `"message"`) || strings.Contains(r.stdout, `"options"`) {
		t.Fatal("stored receipt must be inspectable without exposing note or option payloads")
	}
	chatLanesTreeUnchanged(t, f.home, before)
}

func TestAnnounceLanesNamesAreAdditiveAndExactTabScoped(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressB)
	before := chatLanesTree(t, f.home)
	r := namedCLIRequireSuccess(t, true, "announce", "--lanes", "--json")
	var envelope struct {
		Lanes []struct {
			Project       string   `json:"project"`
			PreferenceKey string   `json:"preferenceKey"`
			Address       string   `json:"address"`
			Names         []string `json:"names"`
		} `json:"lanes"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &envelope); err != nil || len(envelope.Lanes) != 2 {
		t.Fatalf("lanes envelope: parse=%v result=%+v", err, envelope)
	}
	// The restart fixture reuses the old address for an unrelated tab.
	// Only the original tab keeps the name, regardless of ledger row order.
	byAddress := make(map[string]int)
	for i, lane := range envelope.Lanes {
		byAddress[lane.Address] = i
	}
	current, currentOK := byAddress[namedBaselineAddressB]
	reused, reusedOK := byAddress[namedBaselineAddressA]
	if !currentOK || !reusedOK {
		t.Fatalf("expected current and reused addresses: %+v", envelope.Lanes)
	}
	lane, decoy := envelope.Lanes[current], envelope.Lanes[reused]
	if lane.Project != namedBaselineProject || lane.PreferenceKey != namedBaselineKey || len(lane.Names) != 1 || lane.Names[0] != "alpha" {
		t.Fatalf("exact tab lost its registered name: %+v", lane)
	}
	if decoy.Project != namedBaselineProject || decoy.PreferenceKey != namedBaselineProject+"\x01other-tab" || len(decoy.Names) != 0 {
		t.Fatalf("the reused address acquired another tab's name: %+v", decoy)
	}
	chatLanesTreeUnchanged(t, f.home, before)
}

func TestAnnounceNameEnsureRenameCLI(t *testing.T) {
	chatLanesCLIIsolate(t)
	namedCLIRequireSuccess(t, true, "announce", "name", "ensure", "Harbor", "codex", "Harbor", "--json")
	namedCLIRequireSuccess(t, true, "announce", "name", "rename", "harbor-codex", "harbor-main", "--json")
	r := chatLanesRun(t, true, "announce", "name", "rename", "harbor-main", "Bad Name", "--json")
	if r.code == 0 || !strings.Contains(r.stderr, "lowercase") {
		t.Fatalf("invalid rename: %+v", r)
	}
}
