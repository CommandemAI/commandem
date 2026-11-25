package account

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

var b64 = base64.RawURLEncoding

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return b64.EncodeToString(b)
}

func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return b64.EncodeToString(sum[:])
}

// keys are derived from the one configured session key, one per purpose, so
// a value made for one purpose never verifies for another.
type keys struct {
	csrf []byte
	seal cipher.AEAD
}

func deriveKeys(master []byte) (keys, error) {
	derive := func(label string) []byte {
		mac := hmac.New(sha256.New, master)
		mac.Write([]byte("commandem-account v1 " + label))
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
	return keys{csrf: derive("csrf token"), seal: aead}, nil
}

// csrfToken is tied to one session, so it dies with the session.
func (k keys) csrfToken(sessionHash string) string {
	mac := hmac.New(sha256.New, k.csrf)
	mac.Write([]byte(sessionHash))
	return b64.EncodeToString(mac.Sum(nil))
}

// loginState is the pending sign-in the browser carries, sealed so it can
// neither read nor change it.
type loginState struct {
	Provider string `json:"p"`
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Expiry   int64  `json:"exp"`
	// LinkAccount and LinkSession are set when a signed-in person is adding
	// a provider: the account, and the hash of the session that asked.
	LinkAccount string `json:"link,omitempty"`
	LinkSession string `json:"link_sid,omitempty"`
	// AppChallenge and AppState are set when the Commandem app started the
	// sign-in: its PKCE challenge and its own state value.
	AppChallenge string `json:"app_challenge,omitempty"`
	AppState     string `json:"app_state,omitempty"`
}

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
	if err != nil || len(value) > 4096 || len(raw) < k.seal.NonceSize() {
		return l, errors.New("invalid sign-in state")
	}
	plain, err := k.seal.Open(nil, raw[:k.seal.NonceSize()], raw[k.seal.NonceSize():], []byte(loginCookie))
	if err != nil || json.Unmarshal(plain, &l) != nil || now.UnixMilli() >= l.Expiry {
		return l, errors.New("invalid or expired sign-in state")
	}
	return l, nil
}

// appConfirm is the pending app sign-in after the provider vouched for the
// person and before they confirmed on the account host. It rides in a sealed
// cookie that is bound to this one purpose.
type appConfirm struct {
	Account   string `json:"account"`
	Challenge string `json:"challenge"`
	State     string `json:"state"`
	Nonce     string `json:"nonce"` // seeds the form token
	Expiry    int64  `json:"exp"`
}

func (k keys) sealConfirm(c appConfirm) string {
	plain, _ := json.Marshal(c)
	nonce := make([]byte, k.seal.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return b64.EncodeToString(k.seal.Seal(nonce, nonce, plain, []byte(appConfirmCookie)))
}

func (k keys) openConfirm(value string, now time.Time) (appConfirm, error) {
	var c appConfirm
	raw, err := b64.DecodeString(value)
	if err != nil || len(value) > 2048 || len(raw) < k.seal.NonceSize() {
		return c, errors.New("invalid confirmation")
	}
	plain, err := k.seal.Open(nil, raw[:k.seal.NonceSize()], raw[k.seal.NonceSize():], []byte(appConfirmCookie))
	if err != nil || json.Unmarshal(plain, &c) != nil || now.UnixMilli() >= c.Expiry {
		return c, errors.New("invalid or expired confirmation")
	}
	return c, nil
}

// confirmToken is the form field of the confirmation page: it ties the
// click to the cookie the page was served for.
func (k keys) confirmToken(c appConfirm) string {
	mac := hmac.New(sha256.New, k.csrf)
	mac.Write([]byte("app confirm " + c.Nonce))
	return b64.EncodeToString(mac.Sum(nil))
}

// onceTable remembers one-time values until they expire. It is bounded and
// fails closed when full.
type onceTable[T any] struct {
	mu   sync.Mutex
	max  int
	seen map[string]onceEntry[T]
}

type onceEntry[T any] struct {
	value  T
	expiry int64 // Unix milliseconds
}

// put records key and reports false if it is already there or the table is
// full of unexpired entries.
func (o *onceTable[T]) put(key string, value T, expiry int64, now time.Time) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.seen == nil {
		o.seen = map[string]onceEntry[T]{}
	}
	if _, ok := o.seen[key]; ok {
		return false
	}
	if len(o.seen) >= o.max {
		for k, e := range o.seen {
			if e.expiry <= now.UnixMilli() {
				delete(o.seen, k)
			}
		}
		if len(o.seen) >= o.max {
			return false
		}
	}
	o.seen[key] = onceEntry[T]{value, expiry}
	return true
}

func (o *onceTable[T]) size() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.seen)
}

func (o *onceTable[T]) has(key string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, ok := o.seen[key]
	return ok
}

// take removes key and returns its value if it was there and not expired.
func (o *onceTable[T]) take(key string, now time.Time) (T, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	e, ok := o.seen[key]
	delete(o.seen, key)
	if !ok || e.expiry <= now.UnixMilli() {
		var zero T
		return zero, false
	}
	return e.value, true
}
