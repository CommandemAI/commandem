package main

// Encrypted backup container and key storage for `commandem backup --encrypt`.
//
// Container layout (all integers big endian):
//
//	header : magic "CMDBKUP1" | version(1) | mode(1) | keyID(8) | archiveID(16)
//	         mode 2 (passphrase) adds: salt(16) | iterations(4)
//	frames : flag(1) | ctLen(4) | nonce(12) | ciphertext(ctLen)   (repeated)
//
// Each frame is AES-256-GCM sealed with its own random nonce. The additional
// data binds the whole header (which carries a fresh random archive ID, so a
// frame cannot be spliced in from another archive made with the same key),
// the frame index and the final flag, so
// reordering, dropping, duplicating or truncating frames fails authentication,
// and a stream that ends without a frame carrying flag=1 is refused. The
// plaintext inside is the ordinary gzip'd tar stream.
//
// Standard library only: crypto/aes, crypto/cipher, crypto/pbkdf2 (Go 1.24+).

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	backupMagic          = "CMDBKUP1"
	backupVersion        = 1
	backupModeKey        = 1
	backupModePassphrase = 2
	backupChunkSize      = 64 * 1024
	backupPBKDF2Iter     = 600_000
	backupMinIter        = 100_000
	backupMaxIter        = 50_000_000
	backupKeychainSvc    = "commandem-backup-key"
)

var errBackupKeyNotFound = errors.New("no backup key found")

// errBackupAuth is returned for any authentication failure: wrong key, wrong
// passphrase, a modified chunk or a truncated stream. They are deliberately
// indistinguishable to the caller.
var errBackupAuth = errors.New("backup failed authentication (wrong key or passphrase, or the archive was modified or truncated)")

// backupHeader is the parsed container header.
type backupHeader struct {
	Mode      byte
	KeyID     [8]byte
	ArchiveID [16]byte
	Salt      [16]byte
	Iter      uint32
	raw       []byte // exact bytes, used as AAD
}

func (h *backupHeader) keyIDHex() string { return hex.EncodeToString(h.KeyID[:]) }

func newBackupHeader(mode byte, keyID [8]byte, salt [16]byte, iter uint32) (*backupHeader, error) {
	var archiveID [16]byte
	if _, err := rand.Read(archiveID[:]); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString(backupMagic)
	b.WriteByte(backupVersion)
	b.WriteByte(mode)
	b.Write(keyID[:])
	b.Write(archiveID[:])
	if mode == backupModePassphrase {
		b.Write(salt[:])
		_ = binary.Write(&b, binary.BigEndian, iter)
	}
	return &backupHeader{Mode: mode, KeyID: keyID, ArchiveID: archiveID, Salt: salt, Iter: iter, raw: b.Bytes()}, nil
}

// readBackupHeader parses the header, returning errNotEncryptedBackup when the
// magic is absent.
var errNotEncryptedBackup = errors.New("not an encrypted commandem backup")

func readBackupHeader(r io.Reader) (*backupHeader, error) {
	fixed := make([]byte, len(backupMagic)+2+8+16)
	if _, err := io.ReadFull(r, fixed); err != nil {
		return nil, errNotEncryptedBackup
	}
	if string(fixed[:len(backupMagic)]) != backupMagic {
		return nil, errNotEncryptedBackup
	}
	if fixed[8] != backupVersion {
		return nil, fmt.Errorf("unsupported encrypted backup version %d", fixed[8])
	}
	h := &backupHeader{Mode: fixed[9]}
	copy(h.KeyID[:], fixed[10:18])
	copy(h.ArchiveID[:], fixed[18:34])
	raw := append([]byte(nil), fixed...)
	switch h.Mode {
	case backupModeKey:
	case backupModePassphrase:
		ext := make([]byte, 16+4)
		if _, err := io.ReadFull(r, ext); err != nil {
			return nil, errBackupAuth
		}
		copy(h.Salt[:], ext[:16])
		h.Iter = binary.BigEndian.Uint32(ext[16:])
		if h.Iter < backupMinIter || h.Iter > backupMaxIter {
			return nil, fmt.Errorf("encrypted backup has an unacceptable PBKDF2 iteration count (%d)", h.Iter)
		}
		raw = append(raw, ext...)
	default:
		return nil, fmt.Errorf("unsupported encrypted backup mode %d", h.Mode)
	}
	h.raw = raw
	return h, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("backup key must be 32 bytes, got %d", len(key))
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

func frameAAD(h *backupHeader, index uint64, flag byte) []byte {
	aad := make([]byte, 0, len(h.raw)+9)
	aad = append(aad, h.raw...)
	aad = binary.BigEndian.AppendUint64(aad, index)
	return append(aad, flag)
}

// chunkWriter encrypts everything written to it into authenticated frames.
type chunkWriter struct {
	w     io.Writer
	h     *backupHeader
	aead  cipher.AEAD
	buf   []byte
	index uint64
	done  bool
}

func newChunkWriter(w io.Writer, h *backupHeader, key []byte) (*chunkWriter, error) {
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(h.raw); err != nil {
		return nil, err
	}
	return &chunkWriter{w: w, h: h, aead: aead, buf: make([]byte, 0, backupChunkSize)}, nil
}

func (c *chunkWriter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		room := backupChunkSize - len(c.buf)
		take := min(room, len(p))
		c.buf = append(c.buf, p[:take]...)
		p = p[take:]
		// Hold a full buffer back until more data arrives, so Close always
		// has the last bytes to seal as the final frame.
		if len(c.buf) == backupChunkSize && len(p) > 0 {
			if err := c.flush(0); err != nil {
				return 0, err
			}
		}
	}
	return n, nil
}

func (c *chunkWriter) flush(flag byte) error {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	ct := c.aead.Seal(nil, nonce, c.buf, frameAAD(c.h, c.index, flag))
	frame := make([]byte, 0, 5+len(nonce)+len(ct))
	frame = append(frame, flag)
	frame = binary.BigEndian.AppendUint32(frame, uint32(len(ct)))
	frame = append(frame, nonce...)
	frame = append(frame, ct...)
	if _, err := c.w.Write(frame); err != nil {
		return err
	}
	c.index++
	c.buf = c.buf[:0]
	return nil
}

// Close seals the remaining bytes as the final frame. It does not close w.
func (c *chunkWriter) Close() error {
	if c.done {
		return nil
	}
	c.done = true
	return c.flush(1)
}

// chunkReader verifies and decrypts frames. It returns io.EOF only after a
// final-flagged frame verified and nothing follows it.
type chunkReader struct {
	r     io.Reader
	h     *backupHeader
	aead  cipher.AEAD
	buf   []byte
	index uint64
	final bool
}

func newChunkReader(r io.Reader, h *backupHeader, key []byte) (*chunkReader, error) {
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	return &chunkReader{r: r, h: h, aead: aead}, nil
}

func (c *chunkReader) Read(p []byte) (int, error) {
	for len(c.buf) == 0 {
		if c.final {
			return 0, io.EOF
		}
		if err := c.next(); err != nil {
			return 0, err
		}
	}
	n := copy(p, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

func (c *chunkReader) next() error {
	head := make([]byte, 5)
	if _, err := io.ReadFull(c.r, head); err != nil {
		return errBackupAuth // truncated: no final frame seen
	}
	flag := head[0]
	ctLen := binary.BigEndian.Uint32(head[1:])
	if flag > 1 || ctLen < uint32(c.aead.Overhead()) || ctLen > backupChunkSize+uint32(c.aead.Overhead()) {
		return errBackupAuth
	}
	body := make([]byte, c.aead.NonceSize()+int(ctLen))
	if _, err := io.ReadFull(c.r, body); err != nil {
		return errBackupAuth
	}
	nonce, ct := body[:c.aead.NonceSize()], body[c.aead.NonceSize():]
	pt, err := c.aead.Open(nil, nonce, ct, frameAAD(c.h, c.index, flag))
	if err != nil {
		return errBackupAuth
	}
	c.index++
	c.buf = pt
	if flag == 1 {
		c.final = true
		var one [1]byte
		if n, _ := c.r.Read(one[:]); n > 0 {
			return errBackupAuth // data after the final frame
		}
	}
	return nil
}

// ---------------------------------------------------------------- key store

// backupKeyStore holds the raw 32-byte backup keys. Production uses the macOS
// login Keychain; tests and e2e use a file-backed fake in a temp directory.
type backupKeyStore interface {
	Get(id string) ([]byte, error)
	Put(id string, key []byte) error
	Current() (string, error) // errBackupKeyNotFound when none yet
	SetCurrent(id string) error
}

// defaultBackupKeyStore returns the login Keychain store. The file-backed
// store exists for tests only and is reachable solely through
// testBackupKeyStore, which is nil in the shipped binary.
func defaultBackupKeyStore() backupKeyStore {
	if ks := testBackupKeyStore(); ks != nil {
		return ks
	}
	return keychainBackupKeyStore{}
}

type fileBackupKeyStore struct{ dir string }

func (f fileBackupKeyStore) Get(id string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(f.dir, "key-"+filepath.Base(id)))
	if err != nil {
		return nil, errBackupKeyNotFound
	}
	return hex.DecodeString(strings.TrimSpace(string(b)))
}

func (f fileBackupKeyStore) Put(id string, key []byte) error {
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.dir, "key-"+filepath.Base(id)), []byte(hex.EncodeToString(key)), 0o600)
}

func (f fileBackupKeyStore) Current() (string, error) {
	b, err := os.ReadFile(filepath.Join(f.dir, "current"))
	if err != nil {
		return "", errBackupKeyNotFound
	}
	return strings.TrimSpace(string(b)), nil
}

func (f fileBackupKeyStore) SetCurrent(id string) error {
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.dir, "current"), []byte(id), 0o600)
}

// keychainBackupKeyStore uses the `security` CLI. Secrets are passed through
// `security -i` on stdin so they never appear in a process argument list.
type keychainBackupKeyStore struct{}

func (keychainBackupKeyStore) find(account string) (string, error) {
	out, err := exec.Command("security", "find-generic-password", "-s", backupKeychainSvc, "-a", account, "-w").Output()
	if err != nil {
		return "", errBackupKeyNotFound
	}
	return strings.TrimSpace(string(out)), nil
}

func (keychainBackupKeyStore) add(account, value string) error {
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n", backupKeychainSvc, account, value))
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = out // never echo: it can contain the command line
		return fmt.Errorf("could not write the backup key to the login Keychain: %w", err)
	}
	return nil
}

func (k keychainBackupKeyStore) Get(id string) ([]byte, error) {
	s, err := k.find("key-" + id)
	if err != nil {
		return nil, err
	}
	return hex.DecodeString(s)
}
func (k keychainBackupKeyStore) Put(id string, key []byte) error {
	return k.add("key-"+id, hex.EncodeToString(key))
}
func (k keychainBackupKeyStore) Current() (string, error)   { return k.find("current") }
func (k keychainBackupKeyStore) SetCurrent(id string) error { return k.add("current", id) }

// loadOrCreateBackupKey returns the current key, creating one on first use.
func loadOrCreateBackupKey(ks backupKeyStore) (id [8]byte, key []byte, err error) {
	if cur, cerr := ks.Current(); cerr == nil {
		if b, derr := hex.DecodeString(cur); derr == nil && len(b) == 8 {
			if k, kerr := ks.Get(cur); kerr == nil && len(k) == 32 {
				copy(id[:], b)
				return id, k, nil
			}
		}
	}
	key = make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		return
	}
	if _, err = rand.Read(id[:]); err != nil {
		return
	}
	hexID := hex.EncodeToString(id[:])
	if err = ks.Put(hexID, key); err != nil {
		return
	}
	err = ks.SetCurrent(hexID)
	return
}

// parseBackupKeyText accepts "<keyid>:<64 hex>" (the export format) or bare
// 64 hex characters.
func parseBackupKeyText(s string) (keyID string, key []byte, err error) {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, ':'); i >= 0 {
		keyID, s = s[:i], s[i+1:]
	}
	key, err = hex.DecodeString(strings.TrimSpace(s))
	if err != nil || len(key) != 32 {
		return "", nil, errors.New("key must be 64 hex characters (optionally prefixed by <keyid>:)")
	}
	return keyID, key, nil
}

func derivePassphraseKey(pass string, salt []byte, iter int) ([]byte, error) {
	if pass == "" {
		return nil, errors.New("empty passphrase")
	}
	return pbkdf2.Key(sha256.New, pass, salt, iter, 32)
}
