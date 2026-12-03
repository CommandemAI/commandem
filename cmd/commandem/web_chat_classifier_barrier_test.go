package main

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

type classifierBarrierWriter struct {
	*httptest.ResponseRecorder
	active  chan struct{}
	release chan struct{}
}

func (w *classifierBarrierWriter) Write(payload []byte) (int, error) {
	if bytes.Contains(payload, []byte(`"privacy_label":`)) {
		close(w.active)
		<-w.release
		// This classifier can outlive ServeHTTP on the broken path. Keep the
		// synthetic notice from writing to the recorder after that return.
		return len(payload), nil
	}
	return w.ResponseRecorder.Write(payload)
}

// Flushing is irrelevant to the in-process recorder, and the held callback
// must not mutate it after the handler has returned.
func (*classifierBarrierWriter) Flush() {}

func TestWebChatDisconnectDoesNotOutrunAdmittedClassifier(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	const owner = "fixture-classifier-barrier"
	t.Setenv("COMMANDEM_APPROVAL_CONVERSATION", owner)
	if err := os.WriteFile(filepath.Join(home, "settings.toml"), []byte("privacy_other_messages = \"label\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(home, "project")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "classifier-project", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nIFS= read -r _\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	server := newTestWebServer(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "POST", "/api/chat",
		strings.NewReader(`{"project":"classifier-project","message":"Use this synthetic address jane.doe@gmail.com","idempotency_key":"classifier-fixture"}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Authorization", "Bearer test-web-token")
	req.Header.Set("Content-Type", "application/json")
	writer := &classifierBarrierWriter{
		ResponseRecorder: httptest.NewRecorder(), active: make(chan struct{}), release: make(chan struct{}),
	}
	var once sync.Once
	release := func() { once.Do(func() { close(writer.release) }) }
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.ServeHTTP(writer, req)
	}()
	defer func() {
		cancel()
		release()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("fake provider handler did not return during cleanup")
		}
	}()

	select {
	case <-writer.active:
	case <-done:
		t.Fatal("handler returned before the classifier privacy-label barrier")
	case <-time.After(5 * time.Second):
		t.Fatal("classifier never reached the privacy-label barrier")
	}
	manifest := support.Path("context_manifests", owner, "1.json")
	if _, err := os.Stat(manifest); !os.IsNotExist(err) {
		t.Fatalf("classifier wrote a context manifest before the barrier: %v", err)
	}
	cancel()

	select {
	case <-done:
		// Restore the already admitted classifier only once ServeHTTP returns.
		// The observable manifest proves it still reaches a support-store write.
		release()
		deadline := time.Now().Add(5 * time.Second)
		trace := support.Path("chat_events.log")
		for time.Now().Before(deadline) {
			data, err := os.ReadFile(trace)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			// This trace is the final classifier write for our single turn.
			// Observe it before removing the fixture's support directory.
			if bytes.Contains(data, []byte(`conversation="fixture-classifier-barrier" stage=input_accepted`)) {
				if _, err := os.Stat(manifest); err != nil {
					t.Fatalf("classifier progressed without writing its context manifest: %v", err)
				}
				t.Fatal("HTTP handler returned while the admitted classifier was paused, then the classifier wrote its context manifest")
			}
			time.Sleep(10 * time.Millisecond)
		}
	case <-time.After(time.Second):
		release()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("handler did not finish after the admitted classifier was released")
		}
	}
}
