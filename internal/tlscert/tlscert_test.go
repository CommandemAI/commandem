package tlscert

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type logSink struct{ lines []string }

func (l *logSink) logf(format string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logSink) contains(sub string) bool {
	for _, s := range l.lines {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func newStore(t *testing.T) (Store, *logSink) {
	t.Helper()
	sink := &logSink{}
	return Store{Dir: filepath.Join(t.TempDir(), "tls"), Logf: sink.logf}, sink
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fi.Mode().Perm()
}

func TestLoadOrCreatePersistsOneIdentityWithExpectedModesAndSANs(t *testing.T) {
	s, _ := newStore(t)
	hosts := []string{"localhost", "127.0.0.1", "studio.local", "100.101.102.103", "studio.tail1234.ts.net"}
	first, err := s.LoadOrCreate(hosts)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if got := mode(t, s.KeyPath()); got != 0o600 {
		t.Errorf("key mode = %o, want 600", got)
	}
	if got := mode(t, s.CertPath()); got != 0o644 {
		t.Errorf("cert mode = %o, want 644", got)
	}
	if !strings.HasPrefix(first.Pin(), "sha256/") {
		t.Fatalf("pin = %q, want sha256/ prefix", first.Pin())
	}
	// The pin is the SHA-256 of the DER SubjectPublicKeyInfo, base64url
	// without padding.
	sum := sha256.Sum256(first.Leaf.RawSubjectPublicKeyInfo)
	if want := "sha256/" + base64.RawURLEncoding.EncodeToString(sum[:]); first.Pin() != want {
		t.Errorf("pin = %q, want %q", first.Pin(), want)
	}
	for _, h := range []string{"localhost", "studio.local", "studio.tail1234.ts.net", "127.0.0.1", "100.101.102.103"} {
		if err := first.Leaf.VerifyHostname(h); err != nil {
			t.Errorf("certificate does not cover %q: %v", h, err)
		}
	}
	if first.Leaf.NotAfter.Sub(first.Leaf.NotBefore).Hours() < 24*365*5 {
		t.Errorf("certificate is not long-lived: %s to %s", first.Leaf.NotBefore, first.Leaf.NotAfter)
	}

	// A second start reuses the persisted identity: no silent rotation.
	second, err := s.LoadOrCreate(hosts)
	if err != nil {
		t.Fatalf("second LoadOrCreate: %v", err)
	}
	if second.Pin() != first.Pin() {
		t.Errorf("pin changed across loads: %q then %q", first.Pin(), second.Pin())
	}
	if second.Leaf.SerialNumber.Cmp(first.Leaf.SerialNumber) != 0 {
		t.Errorf("certificate was reissued although nothing changed")
	}
}

func TestHTTPSHandshakeSucceedsAndPinMatchesPersistedCert(t *testing.T) {
	s, _ := newStore(t)
	id, err := s.LoadOrCreate([]string{"localhost", "127.0.0.1"})
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	srv.TLS = id.ServerConfig()
	srv.StartTLS()
	defer srv.Close()

	// Raw handshake: the served leaf hashes to the pin of the cert on disk.
	conn, err := tls.Dial("tcp", srv.Listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	served := conn.ConnectionState().PeerCertificates[0]
	_ = conn.Close()
	persisted, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if Pin(served) != persisted.Pin() {
		t.Fatalf("served pin %q != persisted pin %q", Pin(served), persisted.Pin())
	}

	// A client pinned to that fingerprint connects without any CA trust.
	cfg, err := ClientConfig(persisted.Pin())
	if err != nil {
		t.Fatalf("ClientConfig: %v", err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("pinned GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d", resp.StatusCode)
	}

	// The control that must fail: a client pinned to a different key is
	// refused, so the pin check is not vacuous.
	other, _ := newStore(t)
	otherID, err := other.LoadOrCreate([]string{"localhost"})
	if err != nil {
		t.Fatalf("other LoadOrCreate: %v", err)
	}
	wrongCfg, err := ClientConfig(otherID.Pin())
	if err != nil {
		t.Fatalf("ClientConfig(other): %v", err)
	}
	wrong := &http.Client{Transport: &http.Transport{TLSClientConfig: wrongCfg}}
	if resp, err := wrong.Get(srv.URL); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("a client pinned to another key connected")
	} else if !errors.Is(err, ErrPinMismatch) {
		t.Errorf("error = %v, want ErrPinMismatch", err)
	}
}

func TestLooseKeyModeIsRepairedWithALoggedReason(t *testing.T) {
	s, sink := newStore(t)
	first, err := s.LoadOrCreate([]string{"localhost"})
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if err := os.Chmod(s.KeyPath(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(s.CertPath(), 0o666); err != nil {
		t.Fatal(err)
	}
	again, err := s.LoadOrCreate([]string{"localhost"})
	if err != nil {
		t.Fatalf("LoadOrCreate after chmod: %v", err)
	}
	if got := mode(t, s.KeyPath()); got != 0o600 {
		t.Errorf("key mode after repair = %o, want 600", got)
	}
	if got := mode(t, s.CertPath()); got != 0o644 {
		t.Errorf("cert mode after repair = %o, want 644", got)
	}
	if again.Pin() != first.Pin() {
		t.Errorf("a permission repair must not rotate the key")
	}
	if !sink.contains("644") || !sink.contains("600") || !sink.contains(KeyFile) {
		t.Errorf("repair was not logged with a reason; log = %q", sink.lines)
	}
}

func TestSymlinkedKeyIsRefused(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.LoadOrCreate([]string{"localhost"}); err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	real := s.KeyPath() + ".real"
	if err := os.Rename(s.KeyPath(), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, s.KeyPath()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadOrCreate([]string{"localhost"}); err == nil {
		t.Fatalf("a symlinked key file was accepted")
	} else if !strings.Contains(err.Error(), "regular file") {
		t.Errorf("error = %v, want it to name the cause", err)
	}
}

func TestDamagedIdentityIsRefusedNotSilentlyReplaced(t *testing.T) {
	s, _ := newStore(t)
	first, err := s.LoadOrCreate([]string{"localhost"})
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if err := os.WriteFile(s.CertPath(), []byte("not a certificate"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadOrCreate([]string{"localhost"}); err == nil {
		t.Fatalf("a damaged certificate was accepted or silently replaced")
	}
	// Only the explicit command replaces it.
	rotated, err := s.Rotate([]string{"localhost"})
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	if rotated.Pin() == first.Pin() {
		t.Errorf("rotation kept the old key")
	}
}

func TestRotationChangesThePin(t *testing.T) {
	s, sink := newStore(t)
	first, err := s.LoadOrCreate([]string{"localhost"})
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	rotated, err := s.Rotate([]string{"localhost"})
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	if rotated.Pin() == first.Pin() {
		t.Fatalf("pin unchanged after rotation: %q", rotated.Pin())
	}
	loaded, err := s.Load()
	if err != nil {
		t.Fatalf("Load after rotate: %v", err)
	}
	if loaded.Pin() != rotated.Pin() {
		t.Errorf("persisted pin %q != rotated pin %q", loaded.Pin(), rotated.Pin())
	}
	if got := mode(t, s.KeyPath()); got != 0o600 {
		t.Errorf("key mode after rotation = %o, want 600", got)
	}
	if !sink.contains("rotated") {
		t.Errorf("rotation was not logged; log = %q", sink.lines)
	}
}

func TestNewAddressReissuesTheCertificateWithoutChangingThePin(t *testing.T) {
	s, sink := newStore(t)
	first, err := s.LoadOrCreate([]string{"localhost"})
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	second, err := s.LoadOrCreate([]string{"localhost", "100.64.0.9", "studio.tail1234.ts.net"})
	if err != nil {
		t.Fatalf("LoadOrCreate with new hosts: %v", err)
	}
	if second.Pin() != first.Pin() {
		t.Fatalf("a new address changed the pin: %q then %q", first.Pin(), second.Pin())
	}
	if err := second.Leaf.VerifyHostname("studio.tail1234.ts.net"); err != nil {
		t.Errorf("reissued certificate does not cover the new name: %v", err)
	}
	if !second.Leaf.IPAddresses[len(second.Leaf.IPAddresses)-1].Equal(net.ParseIP("100.64.0.9")) {
		t.Errorf("reissued certificate IPs = %v", second.Leaf.IPAddresses)
	}
	if err := second.Leaf.VerifyHostname("localhost"); err != nil {
		t.Errorf("reissued certificate dropped an old name: %v", err)
	}
	if !sink.contains("reissued") {
		t.Errorf("reissue was not logged; log = %q", sink.lines)
	}
}

func TestLoadReportsMissingIdentity(t *testing.T) {
	s, _ := newStore(t)
	if _, err := s.Load(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Load on an empty dir = %v, want ErrNotFound", err)
	}
}

func TestParsePinAcceptsBothBase64Alphabets(t *testing.T) {
	sum := sha256.Sum256([]byte("spki"))
	for _, enc := range []string{
		base64.RawURLEncoding.EncodeToString(sum[:]),
		base64.StdEncoding.EncodeToString(sum[:]),
	} {
		got, err := ParsePin("sha256/" + enc)
		if err != nil || string(got) != string(sum[:]) {
			t.Errorf("ParsePin(%q) = %x, %v", enc, got, err)
		}
	}
	for _, bad := range []string{"", "sha1/abcd", "sha256/", "sha256/AAAA"} {
		if _, err := ParsePin(bad); err == nil {
			t.Errorf("ParsePin(%q) accepted a malformed pin", bad)
		}
	}
}

// opensslVectorPin is the SPKI fingerprint of testdata/openssl-p256.pem as
// computed by OpenSSL 4.1.0, independently of this package:
//
//	openssl x509 -in testdata/openssl-p256.pem -pubkey -noout |
//	  openssl pkey -pubin -outform der | openssl dgst -sha256 -binary | openssl base64
//
// The certificate itself was made by openssl (req -x509 -newkey ec, P-256);
// its private key was discarded. This pins the exact bytes the phone hashes.
const opensslVectorPin = "2+W34JR3c3Fhgp7MPi8HawBAib+P+J01ujCYaMxNFSo="

func parsePEMCert(t *testing.T, pemBytes []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		t.Fatal("no PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func TestPinMatchesOpenSSLVector(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "openssl-p256.pem"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := base64.StdEncoding.DecodeString(opensslVectorPin)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParsePin(Pin(parsePEMCert(t, raw)))
	if err != nil {
		t.Fatalf("ParsePin(Pin(cert)): %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("pin digest = %x\nopenssl says %x", got, want)
	}
	// The standard-alphabet form openssl prints parses to the same digest.
	if viaStd, err := ParsePin(PinPrefix + opensslVectorPin); err != nil || !bytes.Equal(viaStd, want) {
		t.Errorf("ParsePin(standard base64) = %x, %v", viaStd, err)
	}
}

// The same comparison, live, for a certificate this package generated: the
// pin a phone receives equals what openssl computes from the file on disk.
func TestPinOfGeneratedCertMatchesLiveOpenSSL(t *testing.T) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl not installed")
	}
	s, _ := newStore(t)
	id, err := s.LoadOrCreate([]string{"localhost"})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := exec.Command("openssl", "x509", "-in", s.CertPath(), "-pubkey", "-noout").Output()
	if err != nil {
		t.Fatalf("openssl x509: %v", err)
	}
	der := exec.Command("openssl", "pkey", "-pubin", "-outform", "der")
	der.Stdin = bytes.NewReader(pub)
	spki, err := der.Output()
	if err != nil {
		t.Fatalf("openssl pkey: %v", err)
	}
	dgst := exec.Command("openssl", "dgst", "-sha256", "-binary")
	dgst.Stdin = bytes.NewReader(spki)
	want, err := dgst.Output()
	if err != nil {
		t.Fatalf("openssl dgst: %v", err)
	}
	got, _ := ParsePin(id.Pin())
	if !bytes.Equal(got, want) {
		t.Fatalf("pin digest = %x\nopenssl says %x", got, want)
	}
}
