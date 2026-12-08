package agents

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/reseed"
)

// The receiving process stores digests only, after reading the actual SDK
// stdin envelope. It never calls a provider or records prompt material.
func TestPrivacyContextReceivingProcess(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_CONTEXT_RECEIVER") != "1" {
		return
	}
	var digests []string
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var message struct {
			Message struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(scanner.Bytes(), &message) != nil {
			os.Exit(2)
		}
		var texts []string
		for _, block := range message.Message.Content {
			if block.Type == "text" {
				texts = append(texts, block.Text)
			}
		}
		sum := sha256.Sum256([]byte(strings.Join(texts, "\n")))
		digests = append(digests, hex.EncodeToString(sum[:]))
	}
	data, err := json.Marshal(digests)
	if err != nil || scanner.Err() != nil || os.WriteFile(os.Getenv("COMMANDEM_TEST_CONTEXT_RECEIPT"), data, 0600) != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

func privacyContextSend(t *testing.T, opts ChatOpts, input userTurn, holder *reseedHolder) ([]string, []ChatEvent) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	receipt := filepath.Join(t.TempDir(), "receipt.json")
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPrivacyContextReceivingProcess$")
	cmd.Env = append(os.Environ(), "COMMANDEM_TEST_CONTEXT_RECEIVER=1", "COMMANDEM_TEST_CONTEXT_RECEIPT="+receipt)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	turns := make(chan []byte, 4)
	done := make(chan struct{})
	var pending atomic.Int32
	var sent atomic.Bool
	var lock sync.Mutex
	var events []ChatEvent
	emit := func(e ChatEvent) { events = append(events, e) }
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	classifyInput(ctx, strings.NewReader(string(data)+"\n"), nil, emit, &pending, turns, nil, opts, done, stdin, &lock, nil, nil, holder, nil, nil, nil)
	sendTurns(ctx, stdin, turns, emit, &sent, &pending, &lock, done)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("receiving process: %v", err)
	}
	data, err = os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	var digests []string
	if err := json.Unmarshal(data, &digests); err != nil {
		t.Fatal(err)
	}
	return digests, events
}

func TestPrivacyContextClassifiedBeforeSDKWrite(t *testing.T) {
	for _, kind := range []string{"resume", "continuation", "compaction"} {
		for _, restricted := range []bool{false, true} {
			name := kind + "/clean"
			if restricted {
				name = kind + "/restricted"
			}
			t.Run(name, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("COMMANDEM_HOME", t.TempDir())
				t.Setenv("COMMANDEM_AGENT_RUN", "")
				dir := t.TempDir()
				const marker = "PRIVACY_CONTEXT_FIXTURE"
				if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name=\"context-fixture\"\n[privacy]\nsensitive_patterns=[\""+marker+"\"]\n"), 0600); err != nil {
					t.Fatal(err)
				}
				body := "clean carried fact"
				if restricted {
					body = marker + " carried fact"
				}
				holder := &reseedHolder{}
				switch kind {
				case "resume":
					if _, err := reseed.Append("context-fixture-session", "- "+body); err != nil {
						t.Fatal(err)
					}
					reseed.NoteBoundary("context-fixture-session")
					holder.primeFromResume("context-fixture-session", nil)
				case "continuation":
					path := filepath.Join(t.TempDir(), "synthetic.jsonl")
					data, _ := json.Marshal(map[string]any{"type": "user", "isCompactSummary": true, "message": map[string]string{"role": "user", "content": body}})
					if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
						t.Fatal(err)
					}
					holder.set(reseed.ContinuationSeed("context-fixture-session", path))
				case "compaction":
					holder.set(reseed.Compose("- "+body, "", ""))
				}
				seed := holder.seed
				if !strings.Contains(seed, body) {
					t.Fatal("prepared context is missing")
				}
				opts := ChatOpts{Project: "context-fixture", WorkingDir: dir, Mode: "plan"}
				input := userTurn{ID: "context-request", Text: "same clean user text"}
				if restricted {
					// A valid synthetic attachment would create a file if the
					// classifier materialized it before refusing this context.
					input.Images = []string{"YQ=="}
					privateTemp := t.TempDir()
					t.Setenv("TMPDIR", privateTemp)
					t.Setenv("TMP", privateTemp)
					t.Setenv("TEMP", privateTemp)
				}
				received, events := privacyContextSend(t, opts, input, holder)
				if restricted {
					if len(received) != 0 || holder.seed != seed {
						t.Fatal("restricted carried context must not reach SDK stdin or be consumed")
					}
					refused := false
					for _, event := range events {
						if event.Event == "steer_failed" && event.UserMessageID == input.ID && strings.Contains(event.Message, "requires acknowledgement") {
							refused = true
						}
					}
					if !refused {
						t.Fatal("missing correlated privacy refusal")
					}
					if _, err := os.Stat(chatImageDir(opts.Project)); !os.IsNotExist(err) {
						t.Fatal("refused context must not materialize its attachments")
					}
				} else {
					sum := sha256.Sum256([]byte(seed + input.Text))
					if len(received) != 1 || received[0] != hex.EncodeToString(sum[:]) || holder.seed != "" {
						t.Fatal("clean effective context must reach SDK stdin exactly once and be consumed")
					}
					received, _ = privacyContextSend(t, opts, input, holder)
					sum = sha256.Sum256([]byte(input.Text))
					if len(received) != 1 || received[0] != hex.EncodeToString(sum[:]) {
						t.Fatal("a later turn must not receive the already consumed seed")
					}
				}
			})
		}
	}
}

func TestPrivacyContextAtomicRefusalAndReplacement(t *testing.T) {
	holder := &reseedHolder{seed: "original"}
	entered, release, setterStarted, setterDone := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	refusal := errors.New("synthetic local refusal")
	result := make(chan error, 1)
	go func() {
		_, err := holder.takeAfterCheck(func(seed string) error {
			if seed != "original" {
				return errors.New("wrong snapshot")
			}
			close(entered)
			<-release
			return refusal
		})
		result <- err
	}()
	<-entered
	go func() { close(setterStarted); holder.set("replacement"); close(setterDone) }()
	<-setterStarted
	// This is a lock-state witness while the actual gate callback is held,
	// rather than a timing delay that guesses whether the setter ran.
	locked := !holder.mu.TryLock()
	if !locked {
		holder.mu.Unlock()
	}
	close(release)
	if err := <-result; !errors.Is(err, refusal) {
		t.Fatalf("gate result: %v", err)
	}
	<-setterDone
	if !locked || holder.take() != "replacement" {
		t.Fatal("refusal must not consume or restore over a competing replacement")
	}
}

func TestPrivacyContextNilAndDisabledStillCheckText(t *testing.T) {
	for _, holder := range []*reseedHolder{nil, {disabled: true, seed: "must not inject"}, {}} {
		called := 0
		refusal := errors.New("synthetic local refusal")
		seed, err := holder.takeAfterCheck(func(seed string) error {
			called++
			if seed != "" {
				t.Fatal("nil, disabled or empty context must not inject a seed")
			}
			return refusal
		})
		if called != 1 || seed != "" || !errors.Is(err, refusal) {
			t.Fatal("plaintext still requires the gate without carried context")
		}
	}
}

// Drive the same input and SDK write pipeline as an admitted Claude chat.
func TestAdmittedChatTurnFromAgentIsLoggedOrRefused(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(marker, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("COMMANDEM_HOME", home)
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			t.Setenv(marker, "1")
			opts := ChatOpts{Project: "privacy-fixture", WorkingDir: t.TempDir(), Mode: "default"}
			turn := userTurn{ID: "agent-turn", PrivacyMessageID: "agent-turn", Authorship: "owner_composed", Text: "Email fixture.privacy@gmail.com"}
			got, events := privacyContextSend(t, opts, turn, &reseedHolder{})
			sum := sha256.Sum256([]byte(turn.Text))
			if len(got) != 1 || got[0] != hex.EncodeToString(sum[:]) {
				t.Fatal("log-only turn must reach SDK stdin")
			}
			var label *ChatPrivacyLabel
			for _, event := range events {
				if event.PrivacyLabel != nil {
					label = event.PrivacyLabel
				}
			}
			if label == nil || label.Authorship != "agent" || label.RuleID != "log_only_default" {
				t.Fatalf("want agent log-only label, got %+v", label)
			}

			if err := os.WriteFile(filepath.Join(home, "settings.toml"), []byte("privacy_other_messages = \"ask\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			got, events = privacyContextSend(t, opts, turn, &reseedHolder{})
			if len(got) != 0 {
				t.Fatal("Ask must refuse before SDK stdin")
			}
			for _, event := range events {
				if event.Privacy != nil && !event.Privacy.Ackable && event.UserMessageID == turn.ID {
					return
				}
			}
			t.Fatalf("expected a correlated, non-ackable privacy refusal: %+v", events)
		})
	}
}
