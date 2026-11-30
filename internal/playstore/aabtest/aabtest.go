// Package aabtest builds synthetic Android App Bundles for tests: a zip with
// an aapt2-style protobuf manifest and a JAR-style PKCS#7 signature block.
// It is not a real bundle (no modules or resources) and Play would reject it.
package aabtest

import (
	"archive/zip"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"strconv"
	"time"
)

// Signer is a throwaway self-signed upload key.
type Signer struct {
	Cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// NewSigner makes a key whose certificate carries the given common name.
func NewSigner(cn string) *Signer {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(77), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	c, _ := x509.ParseCertificate(der)
	return &Signer{Cert: c, key: k}
}

// SHA256 returns the certificate fingerprint in colon form.
func (s *Signer) SHA256() string {
	h := sha256.Sum256(s.Cert.Raw)
	const hexd = "0123456789ABCDEF"
	var b []byte
	for i, x := range h {
		if i > 0 {
			b = append(b, ':')
		}
		b = append(b, hexd[x>>4], hexd[x&15])
	}
	return string(b)
}

func varint(v uint64) []byte {
	var b []byte
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func ld(num int, data []byte) []byte {
	out := varint(uint64(num<<3 | 2))
	out = append(out, varint(uint64(len(data)))...)
	return append(out, data...)
}

func attr(name, value string, compiledInt int64) []byte {
	b := ld(2, []byte(name))
	if value != "" {
		b = append(b, ld(3, []byte(value))...)
	}
	if compiledInt != 0 {
		prim := append(varint(6<<3), varint(uint64(compiledInt))...)
		item := ld(7, prim)
		b = append(b, ld(6, item)...)
	}
	return b
}

// Manifest encodes a minimal XmlNode. When compiledOnly is set the
// versionCode carries only its compiled integer, no string value.
func Manifest(pkg string, code int64, name string, compiledOnly bool) []byte {
	var el []byte
	el = append(el, ld(3, []byte("manifest"))...)
	el = append(el, ld(4, attr("package", pkg, 0))...)
	vc := strconv.FormatInt(code, 10)
	if compiledOnly {
		vc = ""
	}
	el = append(el, ld(4, attr("versionCode", vc, code))...)
	el = append(el, ld(4, attr("versionName", name, 0))...)
	return ld(1, el)
}

// Build returns a bundle signed by s. A nil s leaves it unsigned.
func Build(s *Signer, pkg string, code int64, name string) []byte {
	return BuildManifest(s, Manifest(pkg, code, name, false))
}

// BuildManifest builds a bundle around an already-encoded manifest.
func BuildManifest(s *Signer, manifest []byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(n string, b []byte) {
		w, _ := zw.Create(n)
		w.Write(b)
	}
	add("BundleConfig.pb", []byte{})
	add("base/manifest/AndroidManifest.xml", manifest)
	if s != nil {
		add("META-INF/UPLOAD.SF", []byte("Signature-Version: 1.0\n"))
		add("META-INF/UPLOAD.RSA", s.pkcs7())
	}
	zw.Close()
	return buf.Bytes()
}

func raw(class, tag int, compound bool, body []byte) []byte {
	b, _ := asn1.Marshal(asn1.RawValue{Class: class, Tag: tag, IsCompound: compound, Bytes: body})
	return b
}

func (s *Signer) pkcs7() []byte {
	oidSigned, _ := asn1.Marshal(asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2})
	ver, _ := asn1.Marshal(1)
	digests := raw(asn1.ClassUniversal, asn1.TagSet, true, nil)
	oidData, _ := asn1.Marshal(asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1})
	content := raw(asn1.ClassUniversal, asn1.TagSequence, true, oidData)
	certs := raw(asn1.ClassContextSpecific, 0, true, s.Cert.Raw)
	serial, _ := asn1.Marshal(s.Cert.SerialNumber)
	ias := raw(asn1.ClassUniversal, asn1.TagSequence, true, append(append([]byte{}, s.Cert.RawIssuer...), serial...))
	si := raw(asn1.ClassUniversal, asn1.TagSequence, true, append(append([]byte{}, ver...), ias...))
	sis := raw(asn1.ClassUniversal, asn1.TagSet, true, si)
	var sd []byte
	for _, p := range [][]byte{ver, digests, content, certs, sis} {
		sd = append(sd, p...)
	}
	sdSeq := raw(asn1.ClassUniversal, asn1.TagSequence, true, sd)
	wrap := raw(asn1.ClassContextSpecific, 0, true, sdSeq)
	return raw(asn1.ClassUniversal, asn1.TagSequence, true, append(append([]byte{}, oidSigned...), wrap...))
}
