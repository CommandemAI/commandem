// Package aab reads the two facts the Play release verb needs from an Android
// App Bundle using only the standard library: the versionCode and versionName
// in base/manifest/AndroidManifest.xml (an aapt2 protobuf XmlNode) and the
// signing certificate in META-INF/*.RSA (a JAR-style PKCS#7 SignedData).
//
// It does not verify the JAR digests; Play does that on upload. Its job is to
// say which upload key signed the file before anything leaves the machine.
package aab

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"strconv"
	"strings"
)

const (
	manifestPath = "base/manifest/AndroidManifest.xml"
	maxEntry     = 16 << 20
)

// Info is what a bundle declares about itself.
type Info struct {
	Package       string `json:"package,omitempty"`
	VersionCode   int64  `json:"version_code"`
	VersionName   string `json:"version_name"`
	SigningSHA1   string `json:"signing_sha1"`
	SigningSHA256 string `json:"signing_sha256"`
	SignerSubject string `json:"signer_subject,omitempty"`
}

// Fingerprint formats a digest as upper-case colon-separated hex, the form
// Play Console and keytool print.
func Fingerprint(sum []byte) string {
	h := strings.ToUpper(hex.EncodeToString(sum))
	var parts []string
	for i := 0; i+2 <= len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}

// NormalizeFingerprint lowercases a fingerprint and drops separators so two
// spellings of one value compare equal.
func NormalizeFingerprint(s string) string {
	r := strings.NewReplacer(":", "", " ", "", "-", "")
	return strings.ToLower(r.Replace(strings.TrimSpace(s)))
}

// ReadFile reads a bundle from disk.
func ReadFile(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Info{}, err
	}
	return Read(f, st.Size())
}

// ReadBytes reads a bundle held in memory.
func ReadBytes(b []byte) (Info, error) { return Read(bytes.NewReader(b), int64(len(b))) }

// Read reads a bundle from any random-access source.
func Read(r io.ReaderAt, size int64) (Info, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return Info{}, errors.New("not an Android App Bundle: not a zip file")
	}
	var info Info
	var man, sig []byte
	for _, f := range zr.File {
		switch {
		case f.Name == manifestPath:
			if man, err = readEntry(f); err != nil {
				return info, err
			}
		case sig == nil && strings.HasPrefix(f.Name, "META-INF/") && isSigBlock(f.Name):
			if sig, err = readEntry(f); err != nil {
				return info, err
			}
		}
	}
	if man == nil {
		return info, fmt.Errorf("not an Android App Bundle: no %s", manifestPath)
	}
	if sig == nil {
		return info, errors.New("bundle is not signed: no META-INF/*.RSA, *.DSA or *.EC signature block")
	}
	if err := parseManifest(man, &info); err != nil {
		return info, err
	}
	cert, err := signerCert(sig)
	if err != nil {
		return info, err
	}
	s1, s256 := sha1.Sum(cert.Raw), sha256.Sum256(cert.Raw)
	info.SigningSHA1, info.SigningSHA256 = Fingerprint(s1[:]), Fingerprint(s256[:])
	info.SignerSubject = cert.Subject.String()
	return info, nil
}

func isSigBlock(name string) bool {
	u := strings.ToUpper(name)
	return strings.HasSuffix(u, ".RSA") || strings.HasSuffix(u, ".DSA") || strings.HasSuffix(u, ".EC")
}

func readEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxEntry+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxEntry {
		return nil, fmt.Errorf("%s is larger than %d bytes", f.Name, maxEntry)
	}
	return b, nil
}

// ---- protobuf (aapt2 Resources.proto XmlNode) ----

type pbField struct {
	num  int
	wt   int
	v    uint64
	data []byte
}

var errTrunc = errors.New("manifest protobuf is truncated")

func pbFields(b []byte) ([]pbField, error) {
	var out []pbField
	for len(b) > 0 {
		tag, n := uvarint(b)
		if n == 0 {
			return nil, errTrunc
		}
		b = b[n:]
		f := pbField{num: int(tag >> 3), wt: int(tag & 7)}
		switch f.wt {
		case 0:
			v, n := uvarint(b)
			if n == 0 {
				return nil, errTrunc
			}
			f.v, b = v, b[n:]
		case 1:
			if len(b) < 8 {
				return nil, errTrunc
			}
			b = b[8:]
		case 2:
			l, n := uvarint(b)
			if n == 0 || uint64(len(b)-n) < l {
				return nil, errTrunc
			}
			f.data, b = b[n:n+int(l)], b[n+int(l):]
		case 5:
			if len(b) < 4 {
				return nil, errTrunc
			}
			b = b[4:]
		default:
			return nil, errors.New("manifest protobuf has an unknown wire type")
		}
		out = append(out, f)
	}
	return out, nil
}

func uvarint(b []byte) (uint64, int) {
	var v uint64
	for i := 0; i < len(b) && i < 10; i++ {
		v |= uint64(b[i]&0x7f) << (7 * uint(i))
		if b[i] < 0x80 {
			return v, i + 1
		}
	}
	return 0, 0
}

// parseManifest walks XmlNode{element=1} -> XmlElement{attribute=4} ->
// XmlAttribute{name=2, value=3, compiled_item=6} -> Item{prim=7} ->
// Primitive{int_decimal_value=6}. The string value is preferred and the
// compiled integer is the fallback.
func parseManifest(b []byte, info *Info) error {
	node, err := pbFields(b)
	if err != nil {
		return err
	}
	var el []pbField
	for _, f := range node {
		if f.num == 1 && f.wt == 2 {
			if el, err = pbFields(f.data); err != nil {
				return err
			}
		}
	}
	if el == nil {
		return errors.New("bundle manifest has no root element")
	}
	var haveCode bool
	for _, f := range el {
		if f.num != 4 || f.wt != 2 {
			continue
		}
		attr, err := pbFields(f.data)
		if err != nil {
			return err
		}
		var name, value string
		var compiled []byte
		for _, a := range attr {
			switch {
			case a.num == 2 && a.wt == 2:
				name = string(a.data)
			case a.num == 3 && a.wt == 2:
				value = string(a.data)
			case a.num == 6 && a.wt == 2:
				compiled = a.data
			}
		}
		switch name {
		case "package":
			info.Package = value
		case "versionName":
			info.VersionName = value
		case "versionCode":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil {
				info.VersionCode, haveCode = n, true
			} else if n, ok := compiledInt(compiled); ok {
				info.VersionCode, haveCode = n, true
			}
		}
	}
	if !haveCode || info.VersionCode <= 0 {
		return errors.New("bundle manifest has no readable versionCode")
	}
	return nil
}

func compiledInt(item []byte) (int64, bool) {
	fs, err := pbFields(item)
	if err != nil {
		return 0, false
	}
	for _, f := range fs {
		if f.num == 7 && f.wt == 2 {
			ps, err := pbFields(f.data)
			if err != nil {
				return 0, false
			}
			for _, p := range ps {
				if (p.num == 6 || p.num == 7) && p.wt == 0 {
					return int64(int32(uint32(p.v))), true
				}
			}
		}
	}
	return 0, false
}

// ---- PKCS#7 SignedData ----

func signerCert(der []byte) (*x509.Certificate, error) {
	bad := errors.New("bundle signature block is not valid PKCS#7")
	var top asn1.RawValue
	if _, err := asn1.Unmarshal(der, &top); err != nil || top.Tag != asn1.TagSequence {
		return nil, bad
	}
	var oid, wrap asn1.RawValue
	rest, err := asn1.Unmarshal(top.Bytes, &oid)
	if err != nil {
		return nil, bad
	}
	if _, err := asn1.Unmarshal(rest, &wrap); err != nil || wrap.Class != asn1.ClassContextSpecific {
		return nil, bad
	}
	var sd asn1.RawValue
	if _, err := asn1.Unmarshal(wrap.Bytes, &sd); err != nil || sd.Tag != asn1.TagSequence {
		return nil, bad
	}
	var certs []*x509.Certificate
	var serial *big.Int
	for rest := sd.Bytes; len(rest) > 0; {
		var el asn1.RawValue
		if rest, err = asn1.Unmarshal(rest, &el); err != nil {
			return nil, bad
		}
		switch {
		case el.Class == asn1.ClassContextSpecific && el.Tag == 0:
			for c := el.Bytes; len(c) > 0; {
				var one asn1.RawValue
				if c, err = asn1.Unmarshal(c, &one); err != nil {
					return nil, bad
				}
				if cert, err := x509.ParseCertificate(one.FullBytes); err == nil {
					certs = append(certs, cert)
				}
			}
		case el.Class == asn1.ClassUniversal && el.Tag == asn1.TagSet && len(certs) > 0 && serial == nil:
			serial = signerSerial(el.Bytes)
		}
	}
	if len(certs) == 0 {
		return nil, errors.New("bundle signature block carries no certificate")
	}
	if serial != nil {
		for _, c := range certs {
			if c.SerialNumber.Cmp(serial) == 0 {
				return c, nil
			}
		}
	}
	return certs[0], nil
}

// signerSerial reads the first SignerInfo's issuerAndSerialNumber serial.
func signerSerial(set []byte) *big.Int {
	var si asn1.RawValue
	if _, err := asn1.Unmarshal(set, &si); err != nil {
		return nil
	}
	var ver, ias asn1.RawValue
	rest, err := asn1.Unmarshal(si.Bytes, &ver)
	if err != nil {
		return nil
	}
	if _, err := asn1.Unmarshal(rest, &ias); err != nil {
		return nil
	}
	var issuer asn1.RawValue
	rest, err = asn1.Unmarshal(ias.Bytes, &issuer)
	if err != nil {
		return nil
	}
	n := new(big.Int)
	if _, err := asn1.Unmarshal(rest, &n); err != nil {
		return nil
	}
	return n
}
