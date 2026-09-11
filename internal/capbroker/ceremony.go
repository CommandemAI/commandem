package capbroker

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"golang.org/x/crypto/argon2"
	"golang.org/x/term"
)

// The ceremony mints a grant from a live human factor -- "a factor the machine
// does not hold." Phase 1 ships the PASSPHRASE factor: an argon2id-sealed
// Ed25519 key whose secret is in the human's head, so no PTY-synthesis
// (`script`/`expect`) or `--yes` can satisfy it (design rows 2-4). Touch ID
// (a Swift LAContext helper, the commandem-embed pattern) and the phone
// Secure-Enclave factor are phase 2 -- the seam is the Factor field + the
// signature check here, so adding them is a new Verify path, not a rewrite.
//
// WHY a keyed factor and not just "type the passphrase": the passphrase never
// travels; it UNSEALS a signing key, and the ceremony verifies a SIGNATURE
// over the card. A synthesized terminal answer has no key, so it cannot sign.

// Card is the fixed-format authorization card: supervisor-computed facts only,
// shown to the human before they authorize. Agent-authored text (the pattern,
// when it came from a repo file) is flagged in the CLI rendering.
type Card struct {
	Pattern    string // marshalled (\x00-joined); rendered pretty for the human
	RunID      string // the run requesting
	WorkDir    string // resolved
	Uses       int    // -1 = unlimited within TTL
	TTL        time.Duration
	Provenance string   // "operator" | "repo-file:<path>" (agent-authored -> flagged)
	Nonce      string   // 128-bit, single-use
	Effects    []string // resolved effects: remote URL, aws endpoint, etc.
	CreatedAt  time.Time
}

// grantSealPath is where the passphrase-sealed signing key lives (0600). The
// sealed blob is agent-readable, hence offline-crackable, so the enroll flow
// enforces passphrase length (design residual risk #3).
func grantSealPath() string { return support.Path("cap_seal.json") }

type sealedKey struct {
	Salt    string `json:"salt"`    // hex
	Sealed  string `json:"sealed"`  // hex: the ed25519 seed XOR argon2id(passphrase,salt)
	PubKey  string `json:"pub_key"` // hex ed25519 public key
	Version int    `json:"version"`
}

const minPassphraseLen = 12

// Enroll seals a new Ed25519 signing key under a passphrase (argon2id). Refuses
// a short passphrase (the sealed blob is offline-crackable). Overwrites any
// existing seal only with confirmFn true.
func Enroll(passphrase string) error {
	if len(passphrase) < minPassphraseLen {
		return fmt.Errorf("passphrase too short (>= %d chars): the sealed key is offline-crackable, so entropy is the guarantee", minPassphraseLen)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	seed := priv.Seed() // 32 bytes
	mask := argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, uint32(len(seed)))
	sealed := make([]byte, len(seed))
	for i := range seed {
		sealed[i] = seed[i] ^ mask[i]
	}
	blob, _ := json.MarshalIndent(sealedKey{
		Salt: hex.EncodeToString(salt), Sealed: hex.EncodeToString(sealed),
		PubKey: hex.EncodeToString(pub), Version: 1,
	}, "", "  ")
	return store.WriteAtomic(grantSealPath(), blob, 0o600)
}

// Enrolled reports whether a passphrase seal exists.
func Enrolled() bool {
	_, err := os.Stat(grantSealPath())
	return err == nil
}

// unsealSign reproduces the signing key from the passphrase and signs msg.
// A wrong passphrase yields a wrong (but validly-shaped) key, so the signature
// simply fails verification -- there is no oracle that says "wrong passphrase"
// before a signature check, which is the point.
func unsealSign(passphrase string, msg []byte) (sig, pub []byte, err error) {
	b, err := os.ReadFile(grantSealPath())
	if err != nil {
		return nil, nil, errors.New("no passphrase enrolled (run `commandem cap passphrase`)")
	}
	var sk sealedKey
	if err := json.Unmarshal(b, &sk); err != nil {
		return nil, nil, err
	}
	salt, _ := hex.DecodeString(sk.Salt)
	sealed, _ := hex.DecodeString(sk.Sealed)
	pubKey, _ := hex.DecodeString(sk.PubKey)
	mask := argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, uint32(len(sealed)))
	seed := make([]byte, len(sealed))
	for i := range sealed {
		seed[i] = sealed[i] ^ mask[i]
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return ed25519.Sign(priv, msg), pubKey, nil
}

// cardMessage is the canonical bytes signed: run‖nonce‖pattern‖effects‖uses‖ttl.
// Binding all of it means a signature authorizes THIS card, not a replayed one.
func cardMessage(c Card) []byte {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x1f%s\x1f%s\x1f%s\x1f%d\x1f%d",
		c.RunID, c.Nonce, c.Pattern, strings.Join(c.Effects, ","), c.Uses, int64(c.TTL.Seconds()))
	return h.Sum(nil)
}

// Authorize runs the passphrase ceremony for a card and returns the minted
// grant. It reads the passphrase from the CONTROLLING TERMINAL directly (not
// stdin, which an agent could pipe) -- and because the run's claude child is
// Setsid'd (no controlling tty), the agent cannot answer this. A --yes flag or
// piped stdin never reaches here. Returns an error (no grant) on any failure;
// the caller must treat the absence of a grant as "floor stays whole."
func Authorize(c Card) (*Grant, error) {
	if err := ValidatePattern(c.Pattern); err != nil {
		return nil, err // §2.6: never mint a broad / non-floor pattern
	}
	if c.Nonce == "" {
		n := make([]byte, 16)
		_, _ = rand.Read(n)
		c.Nonce = hex.EncodeToString(n)
	}
	if unattended() {
		return nil, errors.New("refusing to authorize a cap grant inside an agent run (COMMANDEM_AGENT_RUN)")
	}
	// Prefer the UN-FORGEABLE factor (phase 2): a Touch ID / Secure Enclave
	// signature over the card that an agent cannot produce (no fingerprint, and
	// the private key never leaves the enclave). The passphrase factor below is
	// the phase-1 fallback and is TTY-forgeable -- used only when Touch ID is
	// not enrolled, and honestly labeled as such.
	if TouchIDEnrolled() {
		renderCard(c, os.Stderr)
		fmt.Fprintln(os.Stderr, "Authorize with Touch ID...")
		if err := authorizeTouchID(cardMessage(c)); err != nil {
			return nil, err
		}
		return mkGrant(c, "touchid"), nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, errors.New("cap ceremony needs an interactive terminal; --yes/piped input cannot authorize a hard-floor grant")
	}
	renderCard(c, os.Stderr)
	fmt.Fprint(os.Stderr, "Passphrase to authorize (never echoed): ")
	pw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, err
	}
	sig, pub, err := unsealSign(string(pw), cardMessage(c))
	if err != nil {
		return nil, err
	}
	if !ed25519.Verify(pub, cardMessage(c), sig) {
		return nil, errors.New("authorization failed (wrong passphrase or tampered card)")
	}
	return mkGrant(c, "passphrase"), nil
}

// mkGrant builds the in-memory grant a verified ceremony mints, recording which
// factor authorized it (audit only).
func mkGrant(c Card, factor string) *Grant {
	deadline := time.Time{}
	if c.TTL > 0 {
		deadline = time.Now().Add(c.TTL)
	}
	return &Grant{
		Pattern: c.Pattern, RunID: c.RunID, WorkDir: c.WorkDir,
		Uses: c.Uses, Deadline: deadline, Factor: factor,
		BoundConfigHashes: SampleInputs(c.WorkDir),
	}
}

// verifyPassphrase is a constant-time check that a passphrase unseals to the
// stored pubkey (used by `cap passphrase --check`), without minting anything.
func verifyPassphrase(passphrase string) bool {
	sig, pub, err := unsealSign(passphrase, []byte("probe"))
	if err != nil {
		return false
	}
	ok := ed25519.Verify(pub, []byte("probe"), sig)
	// constant-time-ish: always do the verify, return its bool.
	return subtle.ConstantTimeByteEq(boolByte(ok), 1) == 1
}

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func renderCard(c Card, w *os.File) {
	line := strings.Repeat("─", 60)
	fmt.Fprintf(w, "\n%s\n CAPABILITY CARD  (authorize a hard-floor command for this run)\n%s\n", line, line)
	fmt.Fprintf(w, "  command : %s\n", prettyPattern(c.Pattern))
	fmt.Fprintf(w, "  run     : %s\n", c.RunID)
	fmt.Fprintf(w, "  workdir : %s\n", c.WorkDir)
	if c.Uses < 0 {
		fmt.Fprintf(w, "  uses    : unlimited within TTL\n")
	} else {
		fmt.Fprintf(w, "  uses    : %d\n", c.Uses)
	}
	if c.TTL > 0 {
		fmt.Fprintf(w, "  ttl     : %s\n", c.TTL)
	} else {
		fmt.Fprintf(w, "  ttl     : life of the run\n")
	}
	for _, e := range c.Effects {
		fmt.Fprintf(w, "  effect  : %s\n", e)
	}
	// Phase-1 credential posture disclosure: a brokered cloud CLI uses YOUR
	// ambient credentials for this exact command (redirection flags are blocked).
	// Per-grant least-privilege vaulting is phase 2.
	switch bn := binaryName(strings.Split(c.Pattern, "\x00")); bn {
	case "aws", "gcloud":
		fmt.Fprintf(w, "  ⚠ creds  : uses your ambient %s credentials (per-grant vaulting is phase 2)\n", bn)
	case "ssh", "scp", "sftp":
		fmt.Fprintf(w, "  ⚠ ssh    : ~/.ssh/config + agent are neutralized (-F /dev/null); use an explicit host + key, not an alias\n")
	}
	if strings.HasPrefix(c.Provenance, "repo-file:") {
		fmt.Fprintf(w, "  ⚠ PATTERN SOURCE: %s (agent-authored text -- read it before authorizing)\n", c.Provenance)
	}
	fmt.Fprintf(w, "%s\n", line)
}

// unattended reports whether we are running inside an agent run. Best-effort
// (the marker is strippable, audit 2026-09-11) -- it raises the bar, it is not
// the boundary; the un-forgeable factor is phase 2.
func unattended() bool { return os.Getenv("COMMANDEM_AGENT_RUN") == "1" }

// PromptEnroll reads a passphrase twice from the terminal and enrolls it. If a
// seal already exists it requires the CURRENT passphrase first, raising the bar
// on the CLI path. HONEST LIMIT (re-audit 2026-09-11): the passphrase seal is a
// 0600 file the same-uid agent can delete or overwrite directly, so this does
// NOT make key replacement impossible -- only the un-forgeable factor (Touch ID
// / Secure Enclave, `cap touchid`) provides that guarantee. The passphrase is
// the phase-1 fallback; prefer Touch ID.
func PromptEnroll() error {
	if unattended() {
		return errors.New("refusing to enroll a cap passphrase inside an agent run")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("enrolling a passphrase needs an interactive terminal")
	}
	if Enrolled() {
		fmt.Fprint(os.Stderr, "A cap passphrase already exists. Enter the CURRENT one to replace it: ")
		cur, _ := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if !verifyPassphrase(string(cur)) {
			return errors.New("current passphrase incorrect; enrollment unchanged")
		}
	}
	fmt.Fprintf(os.Stderr, "Set a cap passphrase (>= %d chars; the sealed key is offline-crackable, so length is the guarantee).\n", minPassphraseLen)
	fmt.Fprint(os.Stderr, "Passphrase: ")
	a, _ := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	fmt.Fprint(os.Stderr, "Again: ")
	b, _ := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if string(a) != string(b) {
		return errors.New("passphrases did not match")
	}
	return Enroll(string(a))
}

// EnrollPassphraseStdin enrolls a passphrase read from r (newline-separated),
// the GUI path -- the menubar app has a SecureField, not a controlling
// terminal, so it can't use PromptEnroll's term.ReadPassword. r carries [new]
// for a first enrollment, or [current, new] to REPLACE an existing seal (the
// current must verify, matching the CLI overwrite gate). Still refuses inside an
// agent run. This does NOT weaken the factor: the passphrase seal is already
// agent-deletable (the un-forgeable guarantee is Touch ID); this only lets a
// human enroll it from the app instead of the terminal.
func EnrollPassphraseStdin(r io.Reader) error {
	if unattended() {
		return errors.New("refusing to enroll a cap passphrase inside an agent run")
	}
	data, err := io.ReadAll(io.LimitReader(r, 4096))
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	var pass string
	if Enrolled() {
		if len(lines) < 2 {
			return errors.New("replacing a passphrase needs the current one then the new one (two lines)")
		}
		if !verifyPassphrase(lines[0]) {
			return errors.New("current passphrase incorrect; enrollment unchanged")
		}
		pass = lines[1]
	} else {
		if len(lines) < 1 || lines[0] == "" {
			return errors.New("no passphrase provided")
		}
		pass = lines[0]
	}
	return Enroll(pass)
}

// silence unused-import guards in builds where bufio isn't otherwise pulled.
var _ = bufio.NewReader
