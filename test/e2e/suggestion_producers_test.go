package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func TestSmartReplyActualGenerationBranchEvidence(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("reply-evidence")
	fakeDir := filepath.Join(c.home, "fake-bin")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fake := `#!/bin/sh
/usr/bin/printf '%s\n' "$@" >> "$HOME/reply-treatment.log"
/bin/cat > "$HOME/reply-input.log"
if [ "$REPLY_TEST_FAILURE" = 1 ]; then exit 1; fi
/usr/bin/printf 'Add regression tests\nReview the diff\n'
`
	if err := os.WriteFile(filepath.Join(fakeDir, "claude"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, input, model, path   string
		failed, modelCalled, known bool
	}{
		{"options", "Choose:\n```options\nAdd tests\nRefactor first\n```", "claude", "deterministic", false, false, true},
		{"model", "What next for REPLY_CONTEXT_CANARY?", "claude", "generated_model", false, true, false},
		{"failed-model-fallback", "Want me to run the probe?", "claude", "deterministic", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			os.Remove(filepath.Join(c.home, "reply-treatment.log"))
			os.Remove(filepath.Join(c.home, "reply-input.log"))
			cmd := exec.Command(binPath, "suggest", "reply-evidence", "--reply", "--json", "--model", tc.model)
			cmd.Env = []string{"HOME=" + c.home, "PATH=" + fakeDir + ":/usr/bin:/bin",
				"COMMANDEM_CLAUDE_BIN=" + filepath.Join(fakeDir, "claude")}
			if tc.failed {
				cmd.Env = append(cmd.Env, "REPLY_TEST_FAILURE=1")
			}
			cmd.Stdin = strings.NewReader(tc.input)
			var out, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("CLI failed: %v %s", err, stderr.String())
			}
			var got struct {
				Suggestions []struct {
					Text string `json:"text"`
				} `json:"suggestions"`
				Generation struct {
					Path        string `json:"generation_path"`
					ElapsedMS   *int64 `json:"elapsed_ms"`
					CostKnown   bool   `json:"cost_known"`
					TokensKnown bool   `json:"tokens_known"`
					Cost        *int64 `json:"cost_micros"`
				} `json:"generation"`
			}
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			g := got.Generation
			if g.Path != tc.path || g.ElapsedMS == nil || *g.ElapsedMS < 0 || g.CostKnown != tc.known || g.TokensKnown != tc.known {
				t.Fatalf("branch evidence: %+v", g)
			}
			if tc.known && (g.Cost == nil || *g.Cost != 0) {
				t.Fatal("deterministic extraction must prove zero cost")
			}
			if !tc.known && g.Cost != nil {
				t.Fatal("unknown model billing became zero")
			}
			if len(got.Suggestions) == 0 {
				t.Fatal("treatment did not deliver candidates")
			}
			_, callErr := os.Stat(filepath.Join(c.home, "reply-treatment.log"))
			if tc.modelCalled != (callErr == nil) {
				t.Fatalf("model call treatment mismatch: %v", callErr)
			}
			if tc.modelCalled {
				input, err := os.ReadFile(filepath.Join(c.home, "reply-input.log"))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(input), tc.input) {
					t.Fatal("fake process did not receive the real assistant input")
				}
			}
			meta, _ := json.Marshal(g)
			if strings.Contains(string(meta), "REPLY_CONTEXT_CANARY") {
				t.Fatal("content entered generation metadata")
			}
		})
	}
}

func TestSuggestionMetricsReadsProducerFamiliesAndResolvedEligibility(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	store := filepath.Join(c.home, "event-home")
	if err := os.MkdirAll(store, 0o700); err != nil {
		t.Fatal(err)
	}
	var bytesBefore []byte
	for _, family := range []string{"model_effort", "prompt_quality", "matrix_context", "transition", "smart_reply"} {
		path := "deterministic"
		if family == "matrix_context" {
			path = "matrix"
		}
		if family == "transition" {
			path = "transition_plan"
		}
		for _, stage := range []string{"eligible", "generated", "impressed", "inserted", "sent"} {
			e := interactionevents.Event{
				SchemaVersion: 1, ID: family, Family: "suggestion", Stage: stage,
				ObservedAt: time.Now().UTC(), Attempt: 1, Producer: "macos_app", Redaction: "content-free",
				ImpressionID: family, SuggestionKind: family, GenerationPath: path,
				PrivacyMode: "standard", Surface: "chat", Source: "fixture", ProjectID: "fixture",
			}
			if stage == "eligible" && family == "smart_reply" {
				e.GenerationPath = "unknown"
			}
			if stage != "eligible" && stage != "generated" {
				e.SuggestionID, e.Rank = family+"-candidate", 1
			}
			if stage == "generated" {
				e.CandidateCount = 1
				e.ElapsedMS = 25
			}
			if err := e.Validate(); err != nil {
				t.Fatal(err)
			}
			line, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			bytesBefore = append(bytesBefore, append(line, '\n')...)
		}
	}
	journal := filepath.Join(store, "interaction_events.jsonl")
	if err := os.WriteFile(journal, bytesBefore, 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + store}, "metrics", "--family", "suggestion", "--json")
	if code != 0 {
		t.Fatalf("metrics exit%d: %s", code, stderr)
	}
	var payload struct {
		Metrics interactionevents.Report `json:"metrics"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	report := payload.Metrics
	if report.Suggestions == nil || len(report.Suggestions.Groups) != 5 {
		t.Fatalf("missing family groups: %s", out)
	}
	for _, group := range report.Suggestions.Groups {
		if group.EligibleRequests != 1 || group.GeneratedRequests != 1 || group.Impressions != 1 || group.Insertions != 1 || group.Sent != 1 {
			t.Fatalf("incomplete real CLI funnel: %+v", group)
		}
	}
	after, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytesBefore, after) {
		t.Fatal("aggregate rewrote producer evidence")
	}
}
