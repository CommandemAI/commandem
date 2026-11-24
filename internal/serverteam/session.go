package serverteam

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// The __Host- prefix makes browsers require Secure, Path=/ and no Domain,
	// so a sibling subdomain cannot set or overwrite these cookies.
	sessionCookie = "__Host-commandem_session"
	loginCookie   = "__Host-commandem_login"
	loginTTL      = 10 * time.Minute
	maxUsedNonces = 100_000
	csrfHeader    = "X-Commandem-CSRF"
)

var b64 = base64.RawURLEncoding

type session struct {
	ID      string `json:"sid"`
	Subject string `json:"sub"`
	Email   string `json:"email"`
	// IssuedAt and Expiry are Unix milliseconds.
	IssuedAt int64 `json:"iat"`
	Expiry   int64 `json:"exp"`
}

type loginState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Expiry   int64  `json:"exp"`
}

// keys are derived from the one configured session key, one per purpose, so
// a value made for one purpose never verifies for another.
type keys struct {
	sign, csrf []byte
	seal       cipher.AEAD
}

func deriveKeys(master []byte) (keys, error) {
	derive := func(label string) []byte {
		mac := hmac.New(sha256.New, master)
		mac.Write([]byte("commandem-server v1 " + label))
		return mac.Sum(nil)
	}
	block, err := aes.NewCipher(derive("login state"))
	if err != nil {
		return keys{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return keys{}, err
	}
	return keys{sign: derive("session cookie"), csrf: derive("csrf token"), seal: aead}, nil
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return b64.EncodeToString(b)
}

func (k keys) mac(key []byte, value string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return b64.EncodeToString(mac.Sum(nil))
}

// signSession returns "v1.<payload>.<mac>".
func (k keys) signSession(s session) string {
	payload, _ := json.Marshal(s)
	body := "v1." + b64.EncodeToString(payload)
	return body + "." + k.mac(k.sign, body)
}

func (k keys) readSession(value string, now time.Time) (session, bool) {
	var s session
	cut := strings.LastIndexByte(value, '.')
	if cut < 0 || len(value) > 2048 || !strings.HasPrefix(value, "v1.") {
		return s, false
	}
	body, tag := value[:cut], value[cut+1:]
	if !hmac.Equal([]byte(k.mac(k.sign, body)), []byte(tag)) {
		return s, false
	}
	payload, err := b64.DecodeString(strings.TrimPrefix(body, "v1."))
	if err != nil || json.Unmarshal(payload, &s) != nil {
		return s, false
	}
	if s.ID == "" || s.Email == "" || now.UnixMilli() >= s.Expiry {
		return s, false
	}
	return s, true
}

func (k keys) csrfToken(s session) string { return k.mac(k.csrf, s.ID) }

// sealLogin encrypts the pending sign-in (state, nonce, PKCE verifier) so the
// browser carries it without being able to read or change it.
func (k keys) sealLogin(l loginState) string {
	plain, _ := json.Marshal(l)
	nonce := make([]byte, k.seal.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return b64.EncodeToString(k.seal.Seal(nonce, nonce, plain, []byte(loginCookie)))
}

func (k keys) openLogin(value string, now time.Time) (loginState, error) {
	var l loginState
	raw, err := b64.DecodeString(value)
	if err != nil || len(value) > 2048 || len(raw) < k.seal.NonceSize() {
		return l, errors.New("invalid sign-in state")
	}
	plain, err := k.seal.Open(nil, raw[:k.seal.NonceSize()], raw[k.seal.NonceSize():], []byte(loginCookie))
	if err != nil || json.Unmarshal(plain, &l) != nil || now.UnixMilli() >= l.Expiry {
		return l, errors.New("invalid or expired sign-in state")
	}
	return l, nil
}

func setCookie(w http.ResponseWriter, name, value string, maxAge time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteLaxMode, MaxAge: int(maxAge.Seconds())}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// usedNonces remembers the nonce of every completed sign-in until its
// sign-in window closes, so a captured callback cannot be played again.
type usedNonces struct {
	mu   sync.Mutex
	seen map[string]int64 // nonce -> expiry, Unix milliseconds
}

func (u *usedNonces) used(nonce string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	_, ok := u.seen[nonce]
	return ok
}

// claim records the nonce and reports false if it was already used or the
// table is full (fail closed).
func (u *usedNonces) claim(nonce string, expiry int64, now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.seen == nil {
		u.seen = map[string]int64{}
	}
	if _, ok := u.seen[nonce]; ok {
		return false
	}
	if len(u.seen) >= maxUsedNonces {
		for n, exp := range u.seen {
			if exp <= now.UnixMilli() {
				delete(u.seen, n)
			}
		}
		if len(u.seen) >= maxUsedNonces {
			return false
		}
	}
	u.seen[nonce] = expiry
	return true
}
