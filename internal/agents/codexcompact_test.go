package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCodexAutoCompactionUsesCompletedTurnUsage(t *testing.T) {
	for _, tc := range []struct {
		name         string
		wantRequests int
		wantNotice   string
	}{
		{"compact-high", 1, "Auto-compacting: context reached 900k tokens"},
		{"compact-low", 0, ""},
		{"compact-provider-already-did", 0, ""},
		{"compact-failed", 1, "Codex did not confirm automatic compaction"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tracePath := codexSteeringFixture(t, tc.name)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var out bytes.Buffer
			opts := ChatOpts{Project: "compact-fixture", WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}
			if err := ChatViaAgent(ctx, codexAgent{}, opts, strings.NewReader("{\"text\":\"Fixture prompt\"}\n"), &out); err != nil {
				t.Fatal(err)
			}
			trace, err := os.ReadFile(tracePath)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(trace), `"Method":"thread/compact/start"`); got != tc.wantRequests {
				t.Errorf("provider received %d compaction requests, want %d", got, tc.wantRequests)
			}
			results, notices := 0, 0
			decoder := json.NewDecoder(&out)
			for {
				var event ChatEvent
				if err := decoder.Decode(&event); err == io.EOF {
					break
				} else if err != nil {
					t.Fatal(err)
				}
				if event.Event == "result" {
					results++
				}
				if strings.HasPrefix(event.Text, "Auto-compacting:") || strings.HasPrefix(event.Text, "Codex did not confirm automatic compaction") {
					if strings.HasPrefix(event.Text, tc.wantNotice) {
						notices++
					}
				}
			}
			wantNotices := 0
			if tc.wantNotice != "" {
				wantNotices = 1
			}
			if results != 1 || notices != wantNotices {
				t.Errorf("got %d results and %d matching notices, want 1 and %d", results, notices, wantNotices)
			}
		})
	}
}
