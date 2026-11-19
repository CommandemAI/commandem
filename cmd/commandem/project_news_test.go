package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
)

// The opposite deliberately releases this fixture's lease inside the writer;
// the same actual shared reader then admits the duplicate. This proves the
// observer discriminates collection closure from output closure.
func TestProjectNewsSharedReadHoldsLeaseThroughOutput(t *testing.T) {
	for _, earlyRelease := range []bool{false, true} {
		name := "production"
		if earlyRelease {
			name = "private_early_release_opposite"
		}
		t.Run(name, func(t *testing.T) {
			newsFixture(t, "write-active", "write-distinct")
			guard := &projectNewsAdmission{active: map[string]bool{}}
			runtime := projectNewsRuntime{admission: guard, gather: func(context.Context, registry.ProjectConfig, int) ([]activity.Event, error) { return nil, nil }}
			entered := make(chan struct{})
			release := make(chan struct{})
			done := make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			joined := false
			defer func() {
				unblock()
				if !joined {
					select {
					case <-done:
					case <-time.After(3 * time.Second):
						t.Error("owned output goroutine not joined")
					}
				}
			}()
			go func() {
				defer close(done)
				serveProjectNews(context.Background(), "write-active", 5, projectNewsFilter{}, runtime, func(status int, _ string, _ []byte) {
					if status != 200 {
						panic("fixture initial collection failed")
					}
					if earlyRelease {
						guard.release("write-active")
					}
					close(entered)
					<-release
				})
			}()
			select {
			case <-entered:
				t.Log("actual owned synchronous output entered")
			case <-time.After(3 * time.Second):
				t.Fatal("output delivery missing")
			}
			status := 0
			var body []byte
			serveProjectNews(context.Background(), "write-active", 5, projectNewsFilter{}, runtime, func(s int, _ string, b []byte) { status = s; body = b })
			if earlyRelease {
				if status != 200 {
					t.Fatalf("opposite failed to discriminate early release: %d", status)
				}
			} else {
				var errBody contract.ProjectNewsUnavailable
				_ = json.Unmarshal(body, &errBody)
				if status != 503 || errBody.ReasonCode != "busy" {
					t.Fatalf("lease released before output closure: %d %s", status, body)
				}
			}
			distinct := 0
			serveProjectNews(context.Background(), "write-distinct", 5, projectNewsFilter{}, runtime, func(s int, _ string, _ []byte) { distinct = s })
			if distinct != http.StatusOK {
				t.Fatal("distinct healthy below-global project not admitted")
			}
			unblock()
			select {
			case <-done:
				joined = true
			case <-time.After(3 * time.Second):
				t.Fatal("output did not close after explicit release")
			}
			final := 0
			serveProjectNews(context.Background(), "write-active", 5, projectNewsFilter{}, runtime, func(s int, _ string, _ []byte) { final = s })
			if final != 200 {
				t.Fatal("healthy post-output opposite not admitted")
			}
			guard.mu.Lock()
			remaining := len(guard.active)
			guard.mu.Unlock()
			if remaining != 0 {
				t.Fatal("fixture leases remained", remaining)
			}
		})
	}
}
