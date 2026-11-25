// Package workflowingress accepts authenticated feedback for owner review.
package workflowingress

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

const maxBody = 32 << 10

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type Config struct {
	Dir, Source, Project, Workflow string
	Secret, OperatorToken          []byte
	// RateLimit is accepted events per minute for the source key (default 60).
	// MaxRecords caps stored records (default 5000). Zero selects the default.
	RateLimit, MaxRecords int

	gate *gate
	now  func() time.Time // test clock; nil means time.Now
	// capUndecided is set by Open (team mode): only records still waiting
	// for a decision count against MaxRecords. Local mode never decides a
	// record, and counts every file as it always has.
	capUndecided bool
}

const (
	defaultRateLimit  = 60
	defaultMaxRecords = 5000
)

// gate holds the in-memory limiter and serializes creation of new records so
// the record cap cannot be overshot by concurrent first deliveries.
type gate struct {
	mu         sync.Mutex
	tokens     float64
	last       time.Time
	capacity   float64
	perSecond  float64
	maxRecords int
	// decided remembers, per record file, whether it carries a decision, so
	// the cap check reads each file once and again only when it changes.
	decided map[string]decidedMark
}

type decidedMark struct {
	size    int64
	modTime time.Time
	decided bool
}

// isDecided reports whether the record file carries a review decision. A
// file that cannot be read or parsed counts as undecided, so damage can only
// make the cap tighter. The caller holds g.mu.
func (g *gate) isDecided(dir string, entry os.DirEntry) bool {
	info, err := entry.Info()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxReviewRecord {
		return false
	}
	if mark, ok := g.decided[entry.Name()]; ok && mark.size == info.Size() && mark.modTime.Equal(info.ModTime()) {
		return mark.decided
	}
	var stored struct {
		Review json.RawMessage `json:"review"`
	}
	data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
	if err != nil || json.Unmarshal(data, &stored) != nil {
		return false
	}
	mark := decidedMark{size: info.Size(), modTime: info.ModTime(), decided: len(stored.Review) != 0 && string(stored.Review) != "null"}
	if g.decided == nil {
		g.decided = map[string]decidedMark{}
	}
	g.decided[entry.Name()] = mark
	return mark.decided
}

// allow takes one token for the source key. When none is left it returns the
// seconds until one is available.
func (g *gate) allow(now time.Time) (bool, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.last.IsZero() {
		g.tokens = min(g.capacity, g.tokens+now.Sub(g.last).Seconds()*g.perSecond)
	}
	g.last = now
	if g.tokens >= 1 {
		g.tokens--
		return true, 0
	}
	return false, max(1, int((1-g.tokens)/g.perSecond)+1)
}

type event struct {
	Version int    `json:"schema_version"`
	ID      string `json:"id"`
	Source  string `json:"source"`
	Type    string `json:"type"`
	Payload struct {
		Message string `json:"message"`
	} `json:"payload"`
}

type receipt struct {
	Version int    `json:"schema_version"`
	ID      string `json:"receipt_id"`
	Status  string `json:"status"`
}

type record struct {
	// ReceivedAt is additive (UTC, RFC 3339); records written before it
	// existed read as empty and still list.
	ReceivedAt  string  `json:"received_at,omitempty"`
	Fingerprint string  `json:"fingerprint"`
	Event       event   `json:"event"`
	Project     string  `json:"project"`
	Workflow    string  `json:"workflow"`
	Receipt     receipt `json:"receipt"`
}

func New(c Config) (http.Handler, error) {
	handler, _, err := build(c)
	return handler, err
}

// build validates the config and returns the handler with the bound config
// (limits defaulted, gate created) that served it.
func build(c Config) (http.Handler, Config, error) {
	if c.Dir == "" || !identifier.MatchString(c.Source) ||
		strings.TrimSpace(c.Project) == "" || strings.TrimSpace(c.Workflow) == "" || len(c.Secret) < 32 {
		return nil, c, errors.New("workflow ingress requires a state directory, source, project, workflow and a 32-byte secret")
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return nil, c, err
	}
	info, err := os.Lstat(c.Dir)
	if err != nil {
		return nil, c, err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return nil, c, errors.New("workflow ingress state directory must be private")
	}
	if err := checkRecordModes(c.Dir); err != nil {
		return nil, c, err
	}
	c.Secret = bytes.Clone(c.Secret)
	if c.RateLimit <= 0 {
		c.RateLimit = defaultRateLimit
	}
	if c.MaxRecords <= 0 {
		c.MaxRecords = defaultMaxRecords
	}
	c.gate = &gate{tokens: float64(c.RateLimit), capacity: float64(c.RateLimit),
		perSecond: float64(c.RateLimit) / 60, maxRecords: c.MaxRecords}
	operatorToken := c.OperatorToken
	c.OperatorToken = nil
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/events", c.handle)
	if len(operatorToken) != 0 {
		if err := c.registerReviewList(mux, operatorToken); err != nil {
			return nil, c, err
		}
	}
	return mux, c, nil
}

func (c Config) handle(w http.ResponseWriter, r *http.Request) {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "event too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	signature := r.Header.Get("X-Commandem-Signature")
	if !strings.HasPrefix(signature, "sha256=") {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	digest, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	mac := hmac.New(sha256.New, c.Secret)
	mac.Write(body)
	if err != nil || !hmac.Equal(mac.Sum(nil), digest) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	var e event
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(&e) != nil || d.Decode(new(any)) != io.EOF ||
		e.Version != 1 || !identifier.MatchString(e.ID) || e.Type != "feedback" ||
		strings.TrimSpace(e.Payload.Message) == "" {
		http.Error(w, "invalid feedback event", http.StatusBadRequest)
		return
	}
	if e.Source != c.Source {
		http.Error(w, "source is not authorized", http.StatusForbidden)
		return
	}
	// Limit per source key, after authentication, so an unauthenticated caller
	// cannot spend the owner's allowance.
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	if ok, wait := c.gate.allow(now()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		http.Error(w, "rate limit exceeded for this source", http.StatusTooManyRequests)
		return
	}
	result, err := c.stage(e, body)
	if errors.Is(err, errFull) {
		http.Error(w, "review store is full; the owner must clear pending records", http.StatusInsufficientStorage)
		return
	}
	if errors.Is(err, errConflict) {
		http.Error(w, "event ID already used for another payload", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "could not stage event", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(result)
}

var (
	errConflict = errors.New("event fingerprint conflict")
	errFull     = errors.New("review store is full")
)

func (c Config) stage(e event, body []byte) (receipt, error) {
	key := sha256.Sum256([]byte(c.Source + "\x00" + e.ID))
	path := filepath.Join(c.Dir, hex.EncodeToString(key[:])+".json")
	unlock, err := store.Lock(path)
	if err != nil {
		return receipt{}, err
	}
	defer unlock()
	hash := sha256.Sum256(body)
	fingerprint := hex.EncodeToString(hash[:])
	data, err := os.ReadFile(path)
	if err == nil {
		var existing record
		if json.Unmarshal(data, &existing) != nil || existing.Receipt.ID == "" || existing.Receipt.Status != "pending_review" {
			// A corrupt record is quarantined and read as empty, never
			// overwritten in place and never a permanent 503 for this event ID.
			if _, qerr := store.QuarantineCorrupt(path); qerr != nil {
				return receipt{}, qerr
			}
			err = os.ErrNotExist
		} else if existing.Fingerprint != fingerprint {
			return receipt{}, errConflict
		} else {
			return existing.Receipt, nil
		}
	}
	if !errors.Is(err, os.ErrNotExist) {
		return receipt{}, err
	}

	c.gate.mu.Lock()
	defer c.gate.mu.Unlock()
	names, err := os.ReadDir(c.Dir)
	if err != nil {
		return receipt{}, err
	}
	stored := 0
	for _, n := range names {
		if eventRecord.MatchString(n.Name()) && !(c.capUndecided && c.gate.isDecided(c.Dir, n)) {
			stored++
		}
	}
	if stored >= c.gate.maxRecords {
		return receipt{}, errFull
	}

	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return receipt{}, err
	}
	result := receipt{Version: 1, ID: hex.EncodeToString(id), Status: "pending_review"}
	received := time.Now()
	if c.now != nil {
		received = c.now()
	}
	data, err = json.Marshal(record{ReceivedAt: received.UTC().Format(time.RFC3339), Fingerprint: fingerprint, Event: e,
		Project: c.Project, Workflow: c.Workflow, Receipt: result})
	if err != nil {
		return receipt{}, err
	}
	if err := store.WriteAtomic(path, data, 0o600); err != nil {
		return receipt{}, err
	}
	return result, nil
}
