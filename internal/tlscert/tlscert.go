// Package tlscert owns the Mac's own TLS identity for the phone and web
// surface: one long-lived self-signed ECDSA P-256 certificate, persisted in
// the support directory, that clients trust by pinning its public key rather
// than through a certificate authority.
//
// Why a pin and not a CA: the Mac is reached by a LAN name, a Tailscale name
// or a bare address, none of which a public CA will certify, and asking the
// owner to install a private root on every phone is the kind of step that
// gets skipped. Pairing already hands the phone a one-time code out of band
// (a QR on the Mac's own screen), so the same channel carries the SHA-256 of
// the certificate's SubjectPublicKeyInfo. A client that checks that value on
// every handshake is talking to the Mac that showed the QR.
//
// The pin is over the public key, not the certificate, so the certificate can
// be reissued (a new Tailscale address, a new host name, an approaching
// expiry) without unpairing anything. Only Rotate replaces the key, and only
// an explicit command calls it.
package tlscert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

const (
	// CertFile and KeyFile are the identity's file names inside Store.Dir.
	CertFile = "web-cert.pem"
	KeyFile  = "web-key.pem"

	// PinPrefix names the digest. The value after it is the SHA-256 of the
	// DER SubjectPublicKeyInfo in base64url without padding, so it can ride
	// in a URL query unescaped.
	PinPrefix = "sha256/"

	keyMode  os.FileMode = 0o600
	certMode os.FileMode = 0o644

	// lifetime is long because clients pin the key and do no chain or expiry
	// policy of their own; a short lifetime would only add reissues.
	lifetime = 10 * 365 * 24 * time.Hour
	// renewBefore is how close to expiry a load reissues the certificate
	// (same key, same pin).
	renewBefore = 30 * 24 * time.Hour
)

var (
	// ErrNotFound means no identity has been created in the directory yet.
	ErrNotFound = errors.New("tlscert: no certificate has been created yet")
	// ErrPinMismatch means the server presented a key other than the pinned one.
	ErrPinMismatch = errors.New("tlscert: server key does not match the pinned fingerprint")
)

// Identity is a loaded certificate and key.
type Identity struct {
	Cert tls.Certificate
	Leaf *x509.Certificate
}

// Pin returns the identity's fingerprint, "sha256/<base64url>".
func (id *Identity) Pin() string { return Pin(id.Leaf) }

// ServerConfig returns the TLS configuration that serves this identity.
// HTTP/1.1 only: the handlers behind it stream with per-request deadlines
// that were written and tested against HTTP/1.1.
func (id *Identity) ServerConfig() *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{id.Cert},
		NextProtos:   []string{"http/1.1"},
	}
}

// Pin returns "sha256/<base64url>" over the certificate's SubjectPublicKeyInfo.
func Pin(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return PinPrefix + base64.RawURLEncoding.EncodeToString(sum[:])
}

// ParsePin decodes a pin to its 32 digest bytes. It accepts base64url and
// standard base64, with or without padding, because platform pinning tools
// disagree on the alphabet.
func ParsePin(pin string) ([]byte, error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(pin), PinPrefix)
	if !ok {
		return nil, fmt.Errorf("tlscert: pin %q does not start with %q", pin, PinPrefix)
	}
	rest = strings.TrimRight(rest, "=")
	rest = strings.NewReplacer("+", "-", "/", "_").Replace(rest)
	sum, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return nil, fmt.Errorf("tlscert: pin is not base64: %w", err)
	}
	if len(sum) != sha256.Size {
		return nil, fmt.Errorf("tlscert: pin decodes to %d bytes, want %d", len(sum), sha256.Size)
	}
	return sum, nil
}

// ClientConfig returns a TLS client configuration that accepts exactly the
// server whose public key hashes to pin, and nothing else. Chain and host
// name checks are replaced by the pin: the certificate is self-signed, so
// they could not pass, and the pin is the stronger statement.
func ClientConfig(pin string) (*tls.Config, error) {
	want, err := ParsePin(pin)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // replaced by VerifyConnection below
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return fmt.Errorf("%w: no certificate presented", ErrPinMismatch)
			}
			got := sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if subtle.ConstantTimeCompare(got[:], want) != 1 {
				return ErrPinMismatch
			}
			return nil
		},
	}, nil
}

// Store reads and writes the identity in Dir.
type Store struct {
	Dir string
	// Logf receives one line for every repair, reissue and rotation, each
	// stating its reason. Nil discards them.
	Logf func(format string, args ...any)
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// CertPath is the certificate's path.
func (s Store) CertPath() string { return filepath.Join(s.Dir, CertFile) }

// KeyPath is the private key's path.
func (s Store) KeyPath() string { return filepath.Join(s.Dir, KeyFile) }

func (s Store) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s Store) withLock(fn func() error) error {
	if s.Dir == "" {
		return errors.New("tlscert: no support directory to keep the certificate in")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("tlscert: %w", err)
	}
	return store.WithLock(filepath.Join(s.Dir, "web-identity"), fn)
}

// Load reads the persisted identity. It never creates or replaces a key. A
// file whose mode is too open is tightened and the reason logged; a file that
// is not a regular file, a damaged file, or a certificate that does not match
// the key is refused, because replacing it would change the pin behind the
// owner's back.
func (s Store) Load() (*Identity, error) {
	keyMissing, err := s.checkFile(s.KeyPath(), keyMode,
		"the private key must be readable only by its owner")
	if err != nil {
		return nil, err
	}
	certMissing, err := s.checkFile(s.CertPath(), certMode,
		"the certificate must not be writable by other users")
	if err != nil {
		return nil, err
	}
	switch {
	case keyMissing && certMissing:
		return nil, ErrNotFound
	case keyMissing || certMissing:
		return nil, fmt.Errorf("tlscert: %s holds only half of the certificate and key pair; %s", s.Dir, rotateHint)
	}
	certPEM, err := os.ReadFile(s.CertPath())
	if err != nil {
		return nil, fmt.Errorf("tlscert: %w", err)
	}
	keyPEM, err := os.ReadFile(s.KeyPath())
	if err != nil {
		return nil, fmt.Errorf("tlscert: %w", err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("tlscert: the certificate or key in %s is damaged or they do not match (%v); %s", s.Dir, err, rotateHint)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("tlscert: the certificate in %s is damaged (%v); %s", s.Dir, err, rotateHint)
	}
	if _, ok := pair.PrivateKey.(*ecdsa.PrivateKey); !ok {
		return nil, fmt.Errorf("tlscert: the key in %s is not an ECDSA key; %s", s.Dir, rotateHint)
	}
	pair.Leaf = leaf
	return &Identity{Cert: pair, Leaf: leaf}, nil
}

const rotateHint = "run `commandem web --rotate-cert` to make a new one (paired devices must pair again)"

// checkFile enforces that path is a regular file with exactly mode want,
// repairing the mode when it differs and saying why.
func (s Store) checkFile(path string, want os.FileMode, why string) (missing bool, err error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("tlscert: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("tlscert: %s is not a regular file (%s); refusing to use it", path, fi.Mode().Type())
	}
	if got := fi.Mode().Perm(); got != want {
		if err := os.Chmod(path, want); err != nil {
			return false, fmt.Errorf("tlscert: %s has mode %o and it could not be set to %o: %w", path, got, want, err)
		}
		s.logf("tlscert: %s mode was %o; set to %o because %s", filepath.Base(path), got, want, why)
	}
	return false, nil
}

// LoadOrCreate returns the persisted identity, creating it on first use. When
// the certificate does not cover one of hosts, or is close to expiry, it is
// reissued with the same key, so the pin does not change.
func (s Store) LoadOrCreate(hosts []string) (*Identity, error) {
	var id *Identity
	err := s.withLock(func() error {
		loaded, err := s.Load()
		if errors.Is(err, ErrNotFound) {
			key, kerr := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if kerr != nil {
				return fmt.Errorf("tlscert: generate key: %w", kerr)
			}
			id, err = s.issue(key, hosts, true)
			if err == nil {
				s.logf("tlscert: created a new certificate in %s (pin %s)", s.Dir, id.Pin())
			}
			return err
		}
		if err != nil {
			return err
		}
		missing := uncovered(loaded.Leaf, hosts)
		expiring := s.now().Add(renewBefore).After(loaded.Leaf.NotAfter)
		if len(missing) == 0 && !expiring {
			id = loaded
			return nil
		}
		reason := "it expires " + loaded.Leaf.NotAfter.Format("2006-01-02")
		if len(missing) > 0 {
			reason = "it did not cover " + strings.Join(missing, ", ")
		}
		key := loaded.Cert.PrivateKey.(*ecdsa.PrivateKey)
		id, err = s.issue(key, append(names(loaded.Leaf), hosts...), false)
		if err == nil {
			s.logf("tlscert: reissued the certificate with the same key because %s (pin unchanged)", reason)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return id, nil
}

// Rotate replaces the key and certificate. Every client that pinned the old
// key will refuse the server until it pairs again, so this is called only by
// an explicit owner command.
func (s Store) Rotate(hosts []string) (*Identity, error) {
	var id *Identity
	err := s.withLock(func() error {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return fmt.Errorf("tlscert: generate key: %w", err)
		}
		id, err = s.issue(key, hosts, true)
		if err == nil {
			s.logf("tlscert: rotated the certificate key on request (new pin %s)", id.Pin())
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return id, nil
}

// issue self-signs a certificate for key covering hosts and persists it,
// writing the key too when writeKey is set.
func (s Store) issue(key *ecdsa.PrivateKey, hosts []string, writeKey bool) (*Identity, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, fmt.Errorf("tlscert: serial: %w", err)
	}
	now := s.now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Commandem"},
		NotBefore:             now.Add(-time.Hour), // tolerate a phone clock that runs behind
		NotAfter:              now.Add(lifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	seen := map[string]bool{}
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("tlscert: sign: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("tlscert: encode key: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	// Key first: a crash between the two writes leaves a pair that does not
	// match, which Load refuses, rather than a certificate with no key.
	if writeKey {
		if err := writeFile(s.KeyPath(), keyPEM, keyMode); err != nil {
			return nil, err
		}
	}
	if err := writeFile(s.CertPath(), certPEM, certMode); err != nil {
		return nil, err
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("tlscert: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("tlscert: %w", err)
	}
	pair.Leaf = leaf
	return &Identity{Cert: pair, Leaf: leaf}, nil
}

// writeFile writes atomically and then sets the mode explicitly, so the
// result does not depend on the process umask.
func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := store.WriteAtomic(path, data, mode); err != nil {
		return fmt.Errorf("tlscert: %w", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("tlscert: %w", err)
	}
	return nil
}

// names lists every DNS name and address the certificate covers.
func names(leaf *x509.Certificate) []string {
	out := append([]string{}, leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		out = append(out, ip.String())
	}
	return out
}

// uncovered returns the hosts the certificate does not list.
func uncovered(leaf *x509.Certificate, hosts []string) []string {
	var out []string
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
		if h == "" {
			continue
		}
		if ip := net.ParseIP(h); ip != nil {
			found := false
			for _, have := range leaf.IPAddresses {
				if bytes.Equal(have.To16(), ip.To16()) {
					found = true
					break
				}
			}
			if !found {
				out = append(out, h)
			}
			continue
		}
		found := false
		for _, have := range leaf.DNSNames {
			if have == h {
				found = true
				break
			}
		}
		if !found {
			out = append(out, h)
		}
	}
	return out
}
