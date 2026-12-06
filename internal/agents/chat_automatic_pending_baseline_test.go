package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/imagecache"
	"github.com/CommandemAI/commandem/internal/reseed"
)

type automaticPendingReceipt struct {
	PID     int      `json:"pid"`
	EOF     bool     `json:"eof"`
	Frames  []string `json:"frames"`
	WireSHA string   `json:"wire_sha256"`
}

// This child only receives actual sendTurns stdin; it never starts a provider.
func TestChatAutomaticPendingReceivingProcess(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_AUTOMATIC_PENDING_RECEIVER") != "1" {
		return
	}
	wire, err := io.ReadAll(io.LimitReader(os.Stdin, (1<<20)+1))
	if err != nil || len(wire) > 1<<20 || (len(wire) > 0 && wire[len(wire)-1] != '\n') {
		os.Exit(2)
	}
	var frames []string
	if len(wire) > 0 {
		frames = strings.Split(string(wire[:len(wire)-1]), "\n")
	}
	if len(frames) > 4 {
		os.Exit(3)
	}
	for _, frame := range frames {
		if !json.Valid([]byte(frame)) {
			os.Exit(4)
		}
	}
	receipt, err := json.Marshal(automaticPendingReceipt{
		PID: os.Getpid(), EOF: true, Frames: frames, WireSHA: automaticPendingWireSHA(wire),
	})
	if err != nil || os.WriteFile(os.Getenv("COMMANDEM_TEST_AUTOMATIC_PENDING_RECEIPT"), receipt, 0o600) != nil {
		os.Exit(5)
	}
	os.Exit(0)
}

func automaticPendingWireSHA(value []byte) string {
	sum := sha256.Sum256(value)
	const alphabet = "0123456789abcdef"
	encoded := make([]byte, len(sum)*2)
	for i, b := range sum {
		encoded[i*2], encoded[i*2+1] = alphabet[b>>4], alphabet[b&15]
	}
	return string(encoded)
}

type automaticPendingObservation struct {
	root, seedBefore, seedAfter string
	frames                      []string
	pending                     int32
}

func automaticPendingPipeline(t *testing.T, input userTurn) automaticPendingObservation {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"home", "support", "tmp", "project"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal("INSTRUMENT_INVALID: private directory:", err)
		}
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("POLARIS_HOME", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	t.Setenv("TMP", filepath.Join(root, "tmp"))
	t.Setenv("TEMP", filepath.Join(root, "tmp"))
	const session = "synthetic-meaningful-pending"
	if _, err := reseed.Append(session, "- synthetic retained context"); err != nil {
		t.Fatal("INSTRUMENT_INVALID: persist synthetic ledger:", err)
	}
	reseed.NoteBoundary(session)
	holder := &reseedHolder{}
	holder.primeFromResume(session, nil)
	seed := holder.seed
	if seed == "" || !strings.Contains(seed, "synthetic retained context") {
		t.Fatal("INSTRUMENT_INVALID: actual resume priming did not prepare context")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: test receiver executable:", err)
	}
	receiptPath := filepath.Join(root, "receiver.json")
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestChatAutomaticPendingReceivingProcess$")
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "HOME=" + filepath.Join(root, "home"),
		"COMMANDEM_HOME=" + filepath.Join(root, "support"),
		"TMPDIR=" + filepath.Join(root, "tmp"), "COMMANDEM_NO_DOTENV=1",
		"COMMANDEM_CLAUDE_BIN=/usr/bin/false", "COMMANDEM_CODEX_BIN=/usr/bin/false",
		"COMMANDEM_GEMINI_BIN=/usr/bin/false",
		"COMMANDEM_TEST_AUTOMATIC_PENDING_RECEIVER=1",
		"COMMANDEM_TEST_AUTOMATIC_PENDING_RECEIPT=" + receiptPath,
	}
	cmd.WaitDelay = time.Second
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: receiver stdin:", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		t.Fatal("INSTRUMENT_INVALID: receiver start:", err)
	}
	waited := false
	t.Cleanup(func() {
		cancel()
		_ = stdin.Close()
		if !waited {
			_ = cmd.Wait()
		}
	})
	turns := make(chan []byte, 4)
	done := make(chan struct{})
	var pending atomic.Int32
	var sent atomic.Bool
	var lock sync.Mutex
	var events []ChatEvent
	emit := func(event ChatEvent) { events = append(events, event) }
	line, err := json.Marshal(input)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: encode input:", err)
	}
	opts := ChatOpts{Project: "synthetic-pending", WorkingDir: filepath.Join(root, "project"), ResumeID: session, Mode: "plan"}
	classifyInput(ctx, bytes.NewReader(append(line, '\n')), nil, emit, &pending, turns,
		nil, opts, done, stdin, &lock, nil, nil, holder, nil, nil, nil)
	sendTurns(ctx, stdin, turns, emit, &sent, &pending, &lock, done)
	err = cmd.Wait()
	waited = true
	if err != nil || ctx.Err() != nil || !cmd.ProcessState.Success() {
		t.Fatal("INSTRUMENT_INVALID: finite receiver did not naturally join")
	}
	for _, event := range events {
		if event.Event == "error" || event.Event == "steer_failed" {
			t.Fatal("INSTRUMENT_INVALID: pipeline refused before desired semantic assertion")
		}
	}
	data, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: receiver receipt:", err)
	}
	var receipt automaticPendingReceipt
	if json.Unmarshal(data, &receipt) != nil || receipt.PID != cmd.Process.Pid || !receipt.EOF {
		t.Fatal("INSTRUMENT_INVALID: actual receiver identity/EOF receipt")
	}
	wire := ""
	if len(receipt.Frames) > 0 {
		wire = strings.Join(receipt.Frames, "\n") + "\n"
	}
	if receipt.WireSHA != automaticPendingWireSHA([]byte(wire)) || sent.Load() != (len(receipt.Frames) > 0) {
		t.Fatal("INSTRUMENT_INVALID: actual complete wire receipt mismatch")
	}
	t.Logf("AUTOMATIC_PENDING_BASELINE admitted=true receiver_joined=true frame_count=%d seed_retained=%t pending=%d wire_sha256=%s",
		len(receipt.Frames), holder.seed == seed, pending.Load(), receipt.WireSHA)
	return automaticPendingObservation{root: root, seedBefore: seed, seedAfter: holder.seed, frames: receipt.Frames, pending: pending.Load()}
}

func (observation automaticPendingObservation) singleText(t *testing.T) string {
	t.Helper()
	if len(observation.frames) != 1 || observation.seedAfter != "" || observation.pending != 1 {
		t.Fatal("INSTRUMENT_INVALID: healthy input did not deliver once and consume context")
	}
	var frame struct {
		Type    string `json:"type"`
		Message struct {
			Role    string                        `json:"role"`
			Content []struct{ Type, Text string } `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal([]byte(observation.frames[0]), &frame) != nil || frame.Type != "user" || frame.Message.Role != "user" ||
		len(frame.Message.Content) != 1 || frame.Message.Content[0].Type != "text" {
		t.Fatal("INSTRUMENT_INVALID: healthy actual user/text wire shape")
	}
	return frame.Message.Content[0].Text
}

func TestChatAutomaticPendingWhitespaceBaseline(t *testing.T) {
	got := automaticPendingPipeline(t, userTurn{Text: " \t "})
	if len(got.frames) > 0 && got.singleText(t) != got.seedBefore+" \t " {
		t.Fatal("INSTRUMENT_INVALID: non-meaningful whitespace did not traverse the exact primed input path")
	}
	if len(got.frames) != 0 || got.seedAfter != got.seedBefore || got.pending != 0 {
		t.Errorf("AUTOMATIC_PENDING_NON_MEANINGFUL_INPUT: whitespace produced %d frames, seed_retained=%t pending=%d; want zero/true/zero",
			len(got.frames), got.seedAfter == got.seedBefore, got.pending)
	}
}

func TestChatAutomaticPendingInvalidImagesBaseline(t *testing.T) {
	got := automaticPendingPipeline(t, userTurn{Images: []string{"", "not-base64"}})
	files, err := filepath.Glob(filepath.Join(imagecache.Root(), "*"))
	if err != nil || len(files) != 0 {
		t.Fatal("INSTRUMENT_INVALID: invalid attachments unexpectedly materialized")
	}
	if len(got.frames) > 0 && got.singleText(t) != got.seedBefore {
		t.Fatal("INSTRUMENT_INVALID: invalid attachments did not traverse the exact seed-only path")
	}
	if len(got.frames) != 0 || got.seedAfter != got.seedBefore || got.pending != 0 {
		t.Errorf("AUTOMATIC_PENDING_NON_MEANINGFUL_INPUT: invalid attachments produced %d frames, seed_retained=%t pending=%d; want zero/true/zero",
			len(got.frames), got.seedAfter == got.seedBefore, got.pending)
	}
}

func TestChatAutomaticPendingTextBaseline(t *testing.T) {
	const text = "Finish the next synthetic step."
	got := automaticPendingPipeline(t, userTurn{Text: text})
	if got.singleText(t) != got.seedBefore+text {
		t.Fatal("INSTRUMENT_INVALID: actual text wire differs from exact context plus genuine input")
	}
}

func TestChatAutomaticPendingValidImageBaseline(t *testing.T) {
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal("INSTRUMENT_INVALID: synthetic PNG:", err)
	}
	got := automaticPendingPipeline(t, userTurn{Images: []string{base64.StdEncoding.EncodeToString(pngBytes.Bytes())}})
	text := got.singleText(t)
	prefix := got.seedBefore + "\n\n[Attached image file(s) - please view them with your Read tool: "
	if !strings.HasPrefix(text, prefix) || !strings.HasSuffix(text, "]") {
		t.Fatal("INSTRUMENT_INVALID: valid attachment lost its actual Read instruction")
	}
	path := strings.TrimSuffix(strings.TrimPrefix(text, prefix), "]")
	// Pasted images live in the durable support-dir cache (m-4bd9e63b), not OS temp.
	dir := imagecache.Root()
	if !strings.HasPrefix(dir, filepath.Join(got.root, "support")) {
		t.Fatal("INSTRUMENT_INVALID: image cache root is outside the private support dir")
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || filepath.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatal("INSTRUMENT_INVALID: materialized attachment escaped owned temp")
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, pngBytes.Bytes()) {
		t.Fatal("INSTRUMENT_INVALID: materialized attachment bytes differ")
	}
}
