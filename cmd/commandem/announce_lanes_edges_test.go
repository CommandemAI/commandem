package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestAnnounceLanesMissingDiffersFromEmpty(t *testing.T) {
	for _, name := range []string{"missing", "empty"} {
		t.Run(name, func(t *testing.T) {
			f := chatLanesCLIIsolate(t)
			status := "missing"
			if name == "empty" {
				status = "available"
				f.seed(t, "[]")
			}
			before := chatLanesTree(t, f.home)
			defer chatLanesTreeUnchanged(t, f.home, before)
			snapshot := chatLanesDecode(t, chatLanesRun(t, false, "announce", "--lanes", "--json"), status)
			if len(snapshot.Lanes) != 0 {
				t.Errorf("%s source synthesized lanes", name)
			}
			if name == "missing" {
				if _, err := os.Stat(f.support); !os.IsNotExist(err) {
					t.Errorf("missing inspection created support directory: %v", err)
				}
			}
		})
	}
}

func TestAnnounceLanesMixedRowsKeepGoodSiblingsAndUnknowns(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	f.seed(t, `[
 {"pid":6101,"lstart":"Thu Oct 15 10:00:00 2026","project":"fixture-good","agent":"codex"},
 "PRIVATE_INVALID_ROW_VALUE",
 {"pid":"PRIVATE_INVALID_PID","lstart":false,"project":"fixture-bad-fields","agent":{"PRIVATE_INVALID_AGENT":true},"ownerPid":"PRIVATE_INVALID_OWNER","ownerLstart":[],"preferenceKey":7,"address":"PRIVATE_INVALID_ADDRESS","session_id":11,"state":"PRIVATE_INVALID_STATE","last_turn_end":"PRIVATE_INVALID_TIME","preview":{"PRIVATE_INVALID_PREVIEW":true}}
 ]`)
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	result := chatLanesRun(t, false, "announce", "--lanes", "--json")
	snapshot := chatLanesDecode(t, result, "available")
	var good, bad map[string]json.RawMessage
	for _, row := range snapshot.Lanes {
		var project string
		_ = json.Unmarshal(row["project"], &project)
		if project == "fixture-good" {
			good = row
		}
		if project == "fixture-bad-fields" {
			bad = row
		}
	}
	if good == nil || bad == nil {
		t.Fatalf("malformed source blanked good or recoverable object siblings: rows=%d", len(snapshot.Lanes))
	}
	chatLanesInt(t, good, "pid", 6101)
	if chatLanesString(t, good, "state") != "unknown" || chatLanesString(t, bad, "state") != "unknown" {
		t.Error("unknown/malformed state was inferred")
	}
	for _, key := range []string{"pid", "lstart", "agent", "ownerPid", "ownerLstart", "preferenceKey", "address", "session_id", "last_turn_end", "preview"} {
		chatLanesNull(t, bad, key)
	}
	if len(snapshot.Warnings) == 0 {
		t.Fatal("mixed malformed source was silently accepted")
	}
	warningJSON, _ := json.Marshal(snapshot.Warnings)
	for _, field := range []string{"pid", "address", "state", "last_turn_end"} {
		if !bytes.Contains(warningJSON, []byte(field)) {
			t.Errorf("malformed known field %s lacks field-only warning", field)
		}
	}
	if strings.Contains(result.stdout+result.stderr, "PRIVATE_INVALID_") {
		t.Error("raw invalid input values leaked into snapshot or diagnostics")
	}
}

func TestAnnounceLanesFatalJSONHasCleanStdoutAndPreservesInput(t *testing.T) {
	for _, name := range []string{"syntax", "object-root", "null-root", "oversize", "too-many-rows", "directory-source"} {
		t.Run(name, func(t *testing.T) {
			f := chatLanesCLIIsolate(t)
			raw := ""
			switch name {
			case "syntax":
				raw = `[{"PRIVATE_FATAL_SOURCE_VALUE":`
			case "object-root":
				raw = `{"PRIVATE_FATAL_SOURCE_VALUE":true}`
			case "null-root":
				raw = `null`
			case "oversize":
				raw = strings.Repeat(" ", 4*1024*1024) + "[]"
			case "too-many-rows":
				raw = "[" + strings.Repeat("{},", 4096) + "{}]"
			case "directory-source":
				chatLanesWrite(t, filepath.Join(f.ledger, "untouched"), []byte("PRIVATE_FATAL_SOURCE_VALUE"))
			}
			if name != "directory-source" {
				f.seed(t, raw)
			}
			before := chatLanesTree(t, f.home)
			defer chatLanesTreeUnchanged(t, f.home, before)
			result := chatLanesRun(t, false, "announce", "--lanes", "--json")
			if result.code == 0 {
				t.Error("fatal ledger failure was presented as success")
			}
			if strings.TrimSpace(result.stdout) != "" {
				t.Error("fatal JSON inspection emitted stdout (including an invalid snapshot)")
			}
			diagnostic := strings.ToLower(result.stderr)
			if !strings.Contains(diagnostic, "commandem:") || !strings.Contains(diagnostic, "lane") || (!strings.Contains(diagnostic, "invalid") && !strings.Contains(diagnostic, "read")) {
				t.Errorf("fatal source lacks visible fixed ledger diagnostic: stderr=%q returned=%q", result.stderr, result.commandError)
			}
			if strings.Contains(result.stdout+result.stderr, "PRIVATE_FATAL_SOURCE_VALUE") {
				t.Error("fatal diagnostic exposed input contents")
			}
		})
	}
}

func TestAnnounceLanesRejectsIncompatibleArgumentsWithoutWrites(t *testing.T) {
	cases := [][]string{
		{"lanes-fixture", "PRIVATE_POSITIONAL_NOTE"}, {"--all"}, {"--all=false"}, {"--group", "group-fixture"}, {"--group="},
		{"--tag", "tag-fixture"}, {"--tag="}, {"--projects", "lanes-fixture"}, {"--projects="}, {"--history"}, {"--history=false"},
		{"-n", "20"}, {"--draft"}, {"--draft=false"}, {"--dry-run"}, {"--dry-run=false"}, {"--yes"}, {"--yes=false"},
		{"--to", "codex"}, {"--to="}, {"--from", "claude"}, {"--from="}, {"--options", "yes|no"}, {"--options="},
	}
	for i, extra := range cases {
		t.Run(fmt.Sprintf("combination-%02d", i), func(t *testing.T) {
			f := chatLanesCLIIsolate(t)
			f.seed(t, chatLanesLegacyFixture)
			chatLanesWrite(t, filepath.Join(f.support, "projects", "lanes-fixture.toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "lanes-fixture", f.home)))
			before := chatLanesTree(t, f.home)
			defer chatLanesTreeUnchanged(t, f.home, before)
			args := append([]string{"announce", "--lanes", "--json"}, extra...)
			result := chatLanesRun(t, false, args...)
			if result.code == 0 || strings.TrimSpace(result.stdout) != "" {
				t.Errorf("incompatible read-mode invocation not refused cleanly: extra=%v code=%d", extra, result.code)
			}
			diagnostic := strings.ToLower(result.stderr + result.commandError)
			if !strings.Contains(diagnostic, "lanes") || (!strings.Contains(diagnostic, "flag") && !strings.Contains(diagnostic, "argument") && !strings.Contains(diagnostic, "only") && !strings.Contains(diagnostic, "combin") && !strings.Contains(diagnostic, "incompat") && !strings.Contains(diagnostic, "project")) {
				t.Errorf("incompatibility lacks mode/argument diagnostic: %q", diagnostic)
			}
		})
	}
}

func TestAnnounceLanesHumanLabelsUnknownsAndBoundsPreview(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	const longPrefix = "LONG_PREVIEW_"
	entries := []map[string]any{
		{"pid": 7101, "lstart": "Thu Oct 15 10:00:00 2026", "project": "fixture-human-unknown", "agent": "codex"},
		{"pid": 7102, "project": "fixture-human-clean", "agent": "claude", "state": "idle", "preview": "SANITIZE_A\nSANITIZE_B\rSANITIZE_C\tSANITIZE_D\x1bSANITIZE_END"},
		{"pid": 7103, "project": "fixture-human-long", "agent": "claude", "state": "busy", "preview": longPrefix + strings.Repeat("λ", 350) + "PRIVATE_TRUNCATED_TAIL"},
	}

	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	f.seed(t, string(raw))
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	result := chatLanesRun(t, false, "announce", "--lanes")
	if result.code != 0 {
		t.Fatalf("human read failed: code=%d returned=%q stderr=%s", result.code, result.commandError, result.stderr)
	}
	lower := strings.ToLower(result.stdout)
	for _, word := range []string{"ledger", "snapshot", "unknown", "idle", "busy", "fixture-human-unknown"} {
		if !strings.Contains(lower, word) {
			t.Errorf("human snapshot lacks %q", word)
		}
	}
	if !strings.Contains(lower, "not verified live") {
		t.Error("human snapshot lacks observed-only/live-verification limit")
	}
	var sanitizeLine string
	for _, line := range strings.Split(result.stdout, "\n") {
		if strings.Contains(line, "SANITIZE_A") {
			sanitizeLine = line
			break
		}
	}
	for _, marker := range []string{"SANITIZE_A", "SANITIZE_B", "SANITIZE_C", "SANITIZE_D", "SANITIZE_END"} {
		if !strings.Contains(sanitizeLine, marker) {
			t.Errorf("preview was not rendered on one line: missing %s", marker)
		}
	}
	if start := strings.Index(sanitizeLine, "SANITIZE_A"); start >= 0 {
		end := strings.Index(sanitizeLine, "SANITIZE_END")
		if end >= start {
			for _, r := range sanitizeLine[start : end+len("SANITIZE_END")] {
				if unicode.IsControl(r) {
					t.Error("human preview retained a control character")
				}
			}
		}
	}
	if strings.Contains(result.stdout, "PRIVATE_TRUNCATED_TAIL") {
		t.Error("human preview exceeded the bounded prefix")
	}
	start := strings.Index(result.stdout, longPrefix)
	if start < 0 {
		t.Fatal("bounded preview marker absent")
	}
	tail := []rune(result.stdout[start+len(longPrefix):])
	n := 0
	for n < len(tail) && tail[n] == 'λ' {
		n++
	}
	end := n
	if end < len(tail) && tail[end] == '…' {
		end++
	} else if end+2 < len(tail) && string(tail[end:end+3]) == "..." {
		end += 3
	}
	if n == 0 || utf8.RuneCountInString(longPrefix)+end > 240 {
		t.Errorf("human preview rune bound failed: prefix+visible=%d lambda_count=%d", utf8.RuneCountInString(longPrefix)+end, n)
	}
}

func TestAnnounceLanesExecuteAllowsReadAcrossSenderAndAuthorityMarkers(t *testing.T) {
	for _, markers := range [][2]string{{"", ""}, {"1", ""}, {"", "1"}, {"1", "1"}} {
		t.Run(fmt.Sprintf("agent-%s-plugin-%s", markers[0], markers[1]), func(t *testing.T) {
			f := chatLanesCLIIsolate(t)
			f.seed(t, chatLanesLegacyFixture)
			t.Setenv("COMMANDEM_AGENT_RUN", markers[0])
			t.Setenv("COMMANDEM_PLUGIN", markers[1])
			before := chatLanesTree(t, f.home)
			defer chatLanesTreeUnchanged(t, f.home, before)
			snapshot := chatLanesDecode(t, chatLanesRun(t, true, "announce", "--lanes", "--json"), "available")
			if len(snapshot.Lanes) != 2 {
				t.Error("execute did not read the private ledger")
			}
		})
	}
}

func chatLanesLegacyOnly(t *testing.T, f chatLanesFixture) chatLanesFixture {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	f.support = filepath.Join(f.home, "Library", "Application Support", "polaris")
	f.ledger = filepath.Join(f.support, "chat_processes.json")
	f.seed(t, chatLanesLegacyFixture)
	return f
}
func TestAnnounceLanesExecuteInspectsLegacySupportWithoutMigration(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("legacy Polaris-to-Commandem support migration is macOS-specific")
	}
	f := chatLanesLegacyOnly(t, chatLanesCLIIsolate(t))
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	snapshot := chatLanesDecode(t, chatLanesRun(t, true, "announce", "--lanes", "--json"), "available")
	if len(snapshot.Lanes) != 2 {
		t.Error("legacy-only source not read")
	}
	if _, err := os.Stat(f.support); err != nil {
		t.Errorf("legacy support moved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.home, "Library", "Application Support", "commandem")); !os.IsNotExist(err) {
		t.Errorf("inspection created/renamed canonical support directory: %v", err)
	}
}

func TestAnnounceLanesExecuteParseErrorsAvoidStartupWrites(t *testing.T) {
	cases := [][]string{{"--unknown-lanes-fixture", "--lanes", "--json"}, {"--lanes=bogus", "--json"}, {"--lanes=bogus", "--lanes=false", "--json"}}
	for i, extra := range cases {
		t.Run(fmt.Sprintf("parse-error-%d", i), func(t *testing.T) {
			f := chatLanesCLIIsolate(t)
			if runtime.GOOS == "darwin" {
				f = chatLanesLegacyOnly(t, f)
			} else {
				f.seed(t, chatLanesLegacyFixture)
			}
			before := chatLanesTree(t, f.home)
			defer chatLanesTreeUnchanged(t, f.home, before)
			result := chatLanesRun(t, true, append([]string{"announce"}, extra...)...)
			if result.code == 0 || strings.TrimSpace(result.stdout) != "" {
				t.Error("invalid selected inspection did not refuse with clean stdout")
			}
			diagnostic := strings.ToLower(result.stderr)
			if i == 0 {
				if !strings.Contains(diagnostic, "invalid flags") || !strings.Contains(diagnostic, "lanes") {
					t.Errorf("unknown-before-selector lacks fixed invalid-mode diagnostic: %q", diagnostic)
				}
			} else if !strings.Contains(diagnostic, "invalid") || !strings.Contains(diagnostic, "lanes") {
				t.Errorf("malformed boolean selector was not parsed/refused: %q", diagnostic)
			}
		})
	}
}

func TestAnnounceLanesFalseOrValueTextRetainsOrdinaryGates(t *testing.T) {
	cases := [][]string{
		{"announce", "--lanes=false", "lanes-fixture", "ordinary note", "--yes", "--json"},
		{"announce", "--lanes", "--lanes=false", "lanes-fixture", "ordinary note", "--yes", "--json"},
		{"announce", "--options", "--lanes", "lanes-fixture", "ordinary note", "--yes", "--json"},
		{"announce", "--yes", "--json", "lanes-fixture", "--", "ordinary note", "--lanes"},
	}
	for _, authority := range []string{"agent", "plugin"} {
		for i, args := range cases {
			t.Run(fmt.Sprintf("%s-case-%d", authority, i), func(t *testing.T) {
				f := chatLanesCLIIsolate(t)
				f.seed(t, chatLanesLegacyFixture)
				t.Setenv("COMMANDEM_CHAT_AGENT", "")
				t.Setenv("COMMANDEM_CHAT_ADDRESS", "")
				t.Setenv("COMMANDEM_CHAT_PROJECT", "")
				if authority == "agent" {
					t.Setenv("COMMANDEM_AGENT_RUN", "1")
				} else {
					t.Setenv("COMMANDEM_PLUGIN", "1")
				}
				chatLanesWrite(t, filepath.Join(f.support, "projects", "lanes-fixture.toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "lanes-fixture", f.home)))
				announcePath, receiptPath := filepath.Join(f.support, "announce"), filepath.Join(f.support, "announce_receipts")
				beforeAnnounce, beforeReceipts := chatLanesTree(t, announcePath), chatLanesTree(t, receiptPath)
				ledgerBefore, err := os.ReadFile(f.ledger)
				if err != nil {
					t.Fatal(err)
				}
				result := chatLanesRun(t, true, args...)
				if result.code == 0 || !strings.Contains(strings.ToLower(result.stderr), "refused") {
					t.Errorf("ordinary announce authority gate bypassed: code=%d stderr=%q", result.code, result.stderr)
				}
				chatLanesTreeUnchanged(t, announcePath, beforeAnnounce)
				chatLanesTreeUnchanged(t, receiptPath, beforeReceipts)
				ledgerAfter, err := os.ReadFile(f.ledger)
				if err != nil || !bytes.Equal(ledgerBefore, ledgerAfter) {
					t.Error("ordinary refusal changed ledger")
				}
				// Ordinary startup may write preferences. Do not grade this false mode as
				// a read-only startup path; only the inherited send gate/no-note invariant.
			})
		}
	}
}
