package pushexec

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Per-chat request authentication (security review 2026-12-09, findings 2, 3).
//
// The chat proxy makes one random secret per chat and writes it, mode 0600, in
// the chat's private scratch directory (its TMPDIR), never in the shared slot
// store. The confined agent of that chat reads it from there; no other chat's
// request can carry it. A request names its chat by key id (public) and carries
// an HMAC-SHA256 over its fields, so the secret itself never sits in the shared
// queue. The executor verifies the MAC with a constant-time compare, and only
// the proxy holding the same secret drains the request.
//
// A sibling chat cannot read the file: every chat scratch directory lives under
// one folder that each chat's sandbox floor denies reading except its own
// (agents.PrepareClaudeChatSandbox). An environment variable was rejected: it
// is inherited by every child of the agent and readable from process listings.

// AuthFileName is the secret's file name inside the chat scratch directory.
const AuthFileName = "commandem-push-auth.json"

// AuthEnv overrides the secret file's location (tests, `push --drain`).
const AuthEnv = "COMMANDEM_PUSH_AUTH"

const macContext = "commandem-push-v1"

// Auth is one chat's push key.
type Auth struct {
	KeyID  string
	Secret []byte
}

type authFile struct {
	SchemaVersion int    `json:"schema_version"`
	KeyID         string `json:"key_id"`
	Secret        string `json:"secret"`
}

// AuthPath is where this process looks for its chat's key.
func AuthPath() string {
	if p := os.Getenv(AuthEnv); p != "" {
		return p
	}
	return filepath.Join(os.TempDir(), AuthFileName)
}

// NewAuth makes a fresh key and writes it into dir (mode 0600).
func NewAuth(dir string) (Auth, string, error) {
	id := make([]byte, 8)
	sec := make([]byte, 32)
	if _, err := rand.Read(id); err != nil {
		return Auth{}, "", err
	}
	if _, err := rand.Read(sec); err != nil {
		return Auth{}, "", err
	}
	a := Auth{KeyID: hex.EncodeToString(id), Secret: sec}
	b, err := json.Marshal(authFile{SchemaVersion: SchemaVersion, KeyID: a.KeyID, Secret: hex.EncodeToString(sec)})
	if err != nil {
		return Auth{}, "", err
	}
	p := filepath.Join(dir, AuthFileName)
	// Not store.WriteAtomic: the scratch directory is outside the support
	// folder. O_EXCL: a pre-planted file or symlink there is an error.
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Auth{}, "", err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return Auth{}, "", err
	}
	if err := f.Close(); err != nil {
		return Auth{}, "", err
	}
	return a, p, nil
}

// LoadAuth reads a key file. It refuses a symlink or a file others can read.
func LoadAuth(path string) (Auth, error) {
	b, err := readRegular(path, 4096, true)
	if err != nil {
		return Auth{}, err
	}
	var f authFile
	if json.Unmarshal(b, &f) != nil || !ValidID(f.KeyID) {
		return Auth{}, errors.New("push key file is malformed")
	}
	sec, err := hex.DecodeString(f.Secret)
	if err != nil || len(sec) < 16 {
		return Auth{}, errors.New("push key file is malformed")
	}
	return Auth{KeyID: f.KeyID, Secret: sec}, nil
}

// readRegular opens path without following a symlink, checks the SAME open
// descriptor is a regular file within max bytes (and, when private, not
// group/other accessible), and reads from that descriptor.
func readRegular(path string, max int64, private bool) ([]byte, error) {
	f, err := openNoFollow(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if fi.Size() > max {
		return nil, errors.New("file too large")
	}
	if private && fi.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("file is readable by others")
	}
	return io.ReadAll(io.LimitReader(f, max+1))
}

func (a Auth) mac(q queued) string {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte(strings.Join([]string{macContext, q.KeyID, q.ID, q.Project, q.Remote, q.Branch, q.Requester.Agent, q.Requester.Lane, q.Created}, "\x00")))
	return hex.EncodeToString(m.Sum(nil))
}

// verify is a constant-time check of q.MAC under this key.
func (a Auth) verify(q queued) bool {
	want, err1 := hex.DecodeString(a.mac(q))
	got, err2 := hex.DecodeString(q.MAC)
	return err1 == nil && err2 == nil && hmac.Equal(want, got)
}
