package privacyreceipt

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// The bound only closes invalid/broken helper runs; no elapsed-time assertion
// distinguishes the before/after behavior. The two pipe barriers do that.
const receiptSaltHelperBound = 60 * time.Second

type receiptSaltMessage struct {
	Phase  string `json:"phase"`
	Digest string `json:"digest,omitempty"`
	Error  bool   `json:"error,omitempty"`
}

type receiptSaltEntropyBarrier struct{ fill byte }

func (r receiptSaltEntropyBarrier) Read(p []byte) (int, error) {
	if len(p) != 32 {
		return 0, fmt.Errorf("invalid entropy request size")
	}
	if err := json.NewEncoder(os.Stdout).Encode(receiptSaltMessage{Phase: "entropy-ready"}); err != nil {
		return 0, err
	}
	var release [1]byte
	if _, err := io.ReadFull(os.Stdin, release[:]); err != nil {
		return 0, err
	}
	for i := range p {
		p[i] = r.fill
	}
	return len(p), nil
}

// This helper is inert in normal package runs. Its subprocesses call the same
// real public API as production; only process-local entropy is controlled.
func TestPrivacyReceiptSaltProcessHelper(t *testing.T) {
	mode := os.Getenv("COMMANDEM_RECEIPT_SALT_HELPER")
	if mode == "" {
		return
	}
	if mode != "digest" && mode != "empty" {
		t.Fatal("INVALID helper mode")
	}
	if os.Getenv("COMMANDEM_PRIVACY_RECEIPT_HOME") == "" {
		t.Fatal("INVALID helper receipt root")
	}
	seed := os.Getenv("COMMANDEM_RECEIPT_SALT_SEED")
	if len(seed) != 1 {
		t.Fatal("INVALID helper seed identity")
	}
	rand.Reader = receiptSaltEntropyBarrier{fill: seed[0]}
	findings := []privacy.Finding{{Category: "operator", Kind: "configured_pattern", Path: "synthetic.txt", Line: 1}}
	if mode == "empty" {
		findings = nil
	}
	values, err := DigestFindings(findings)
	result := receiptSaltMessage{Phase: "result", Error: err != nil}
	if len(values) == 1 {
		result.Digest = values[0]
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		t.Fatal("INVALID helper result transport")
	}
}

type receiptSaltChild struct {
	cmd      *exec.Cmd
	input    io.WriteCloser
	messages *json.Decoder
	stderr   bytes.Buffer
	waited   bool
}

func startReceiptSaltChild(t *testing.T, ctx context.Context, root, mode, seed string) *receiptSaltChild {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("INVALID executable lookup")
	}
	child := &receiptSaltChild{}
	child.cmd = exec.CommandContext(ctx, executable, "-test.run=^TestPrivacyReceiptSaltProcessHelper$")
	// Do not inherit credential selectors or the owner's home. No actual provider
	// is called, and all possible receipt/support writes are owned fixture paths.
	child.cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(root, "home"), "TMPDIR=" + os.Getenv("TMPDIR"), "COMMANDEM_HOME=" + filepath.Join(root, "support", "commandem"), "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "COMMANDEM_PRIVACY_RECEIPT_HOME=" + filepath.Join(root, "receipts"), "COMMANDEM_RECEIPT_SALT_HELPER=" + mode, "COMMANDEM_RECEIPT_SALT_SEED=" + seed}
	child.cmd.Stderr = &child.stderr
	child.input, err = child.cmd.StdinPipe()
	if err != nil {
		t.Fatal("INVALID helper input pipe")
	}
	output, err := child.cmd.StdoutPipe()
	if err != nil {
		t.Fatal("INVALID helper output pipe")
	}
	child.messages = json.NewDecoder(bufio.NewReader(output))
	if err := child.cmd.Start(); err != nil {
		t.Fatal("INVALID helper start")
	}
	t.Cleanup(func() {
		_ = child.input.Close()
		if !child.waited {
			_ = child.cmd.Process.Kill() // only this exact owned helper
			_ = child.cmd.Wait()
			child.waited = true
		}
	})
	return child
}

func (c *receiptSaltChild) read(t *testing.T, phase string) receiptSaltMessage {
	t.Helper()
	var value receiptSaltMessage
	if err := c.messages.Decode(&value); err != nil {
		t.Fatalf("INVALID helper message while awaiting %s", phase)
	}
	if value.Phase != phase {
		if phase == "result" && value.Phase == "entropy-ready" {
			t.Fatal("salt initialization was requested despite an existing or empty-input contract")
		}
		t.Fatalf("INVALID helper phase %q, want %q", value.Phase, phase)
	}
	return value
}

func (c *receiptSaltChild) release(t *testing.T) {
	t.Helper()
	if _, err := c.input.Write([]byte{1}); err != nil {
		t.Fatal("INVALID entropy release")
	}
	_ = c.input.Close()
}

func (c *receiptSaltChild) finish(t *testing.T) string {
	t.Helper()
	value := c.read(t, "result")
	err := c.cmd.Wait()
	c.waited = true
	if err != nil {
		t.Fatal("INVALID helper terminal")
	}
	if value.Error {
		t.Fatal("DigestFindings failed in owned helper")
	}
	return value.Digest
}

func TestPrivacyReceiptSaltFirstWritersAgree(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), receiptSaltHelperBound)
	defer cancel()
	root := t.TempDir()
	first := startReceiptSaltChild(t, ctx, root, "digest", "A")
	second := startReceiptSaltChild(t, ctx, root, "digest", "B")
	first.read(t, "entropy-ready")
	second.read(t, "entropy-ready") // both real API reads already observed missing
	first.release(t)
	one := first.finish(t) // join before the second write: no .tmp collision
	second.release(t)
	two := second.finish(t)
	persisted := startReceiptSaltChild(t, ctx, root, "digest", "C").finish(t)
	if one == "" || two == "" || persisted == "" {
		t.Fatal("INVALID helper finding delivery")
	}
	t.Logf("first_writers_equal=%t first_matches_persisted=%t second_matches_persisted=%t", one == two, one == persisted, two == persisted)
	if one != two || one != persisted {
		t.Error("one installation returned different finding digests across first writers")
	}
}

func TestPrivacyReceiptSaltExistingAndEmptyRemainHealthy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), receiptSaltHelperBound)
	defer cancel()
	t.Run("existing", func(t *testing.T) {
		root := t.TempDir()
		p := filepath.Join(root, "receipts", "privacy_receipt_salt")
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal("INVALID salt fixture directory")
		}
		known := bytes.Repeat([]byte{23}, 32)
		if err := os.WriteFile(p, known, 0600); err != nil {
			t.Fatal("INVALID existing salt fixture")
		}
		one := startReceiptSaltChild(t, ctx, root, "digest", "A").finish(t)
		two := startReceiptSaltChild(t, ctx, root, "digest", "B").finish(t)
		after, err := os.ReadFile(p)
		if err != nil || one == "" || one != two || sha256.Sum256(after) != sha256.Sum256(known) {
			t.Fatal("existing salt or digest was changed")
		}
	})
	t.Run("empty", func(t *testing.T) {
		root := t.TempDir()
		value := startReceiptSaltChild(t, ctx, root, "empty", "A").finish(t)
		if value != "" {
			t.Fatal("empty findings returned a digest")
		}
		if _, err := os.Stat(filepath.Join(root, "receipts", "privacy_receipt_salt")); !os.IsNotExist(err) {
			t.Fatal("empty findings touched salt state")
		}
	})
	t.Run("distinct-installations", func(t *testing.T) {
		one := startReceiptSaltChild(t, ctx, t.TempDir(), "digest", "A")
		two := startReceiptSaltChild(t, ctx, t.TempDir(), "digest", "B")
		one.read(t, "entropy-ready")
		two.read(t, "entropy-ready")
		one.release(t)
		a := one.finish(t)
		two.release(t)
		b := two.finish(t)
		if a == "" || b == "" || a == b {
			t.Fatal("distinct synthetic installations lost digest separation")
		}
	})
}

// A newly required fail-closed coordination condition, separate from the
// genuine two-first-writer lost update above. The old API does not consult a
// salt lock and therefore publishes despite this deliberately unavailable lock.
func TestPrivacyReceiptSaltUnavailableLockDoesNotPublish(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), receiptSaltHelperBound)
	defer cancel()
	root := t.TempDir()
	saltPath := filepath.Join(root, "receipts", "privacy_receipt_salt")
	if err := os.MkdirAll(saltPath+".lck", 0700); err != nil {
		t.Fatal("INVALID unavailable-lock fixture")
	}
	child := startReceiptSaltChild(t, ctx, root, "digest", "A")
	child.read(t, "entropy-ready")
	child.release(t)
	result := child.read(t, "result")
	err := child.cmd.Wait()
	child.waited = true
	if err != nil {
		t.Fatal("INVALID unavailable-lock helper terminal")
	}
	_, saltErr := os.Stat(saltPath)
	published := saltErr == nil
	t.Logf("coordination_error_reported=%t salt_published=%t", result.Error, published)
	if !result.Error || !os.IsNotExist(saltErr) {
		t.Error("salt initialization published or succeeded without required coordination")
	}
}
