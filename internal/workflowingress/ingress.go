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
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

const maxBody = 32 << 10

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type Config struct {
	Dir, Source, Project, Workflow string
	Secret, OperatorToken          []byte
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
	Fingerprint string  `json:"fingerprint"`
	Event       event   `json:"event"`
	Project     string  `json:"project"`
	Workflow    string  `json:"workflow"`
	Receipt     receipt `json:"receipt"`
}

func New(c Config) (http.Handler, error) {
	if c.Dir == "" || !identifier.MatchString(c.Source) ||
		strings.TrimSpace(c.Project) == "" || strings.TrimSpace(c.Workflow) == "" || len(c.Secret) < 32 {
		return nil, errors.New("workflow ingress requires a state directory, source, project, workflow and a 32-byte secret")
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(c.Dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("workflow ingress state directory must be private")
	}
	c.Secret = bytes.Clone(c.Secret)
	operatorToken := c.OperatorToken
	c.OperatorToken = nil
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/events", c.handle)
	if len(operatorToken) != 0 {
		if err := c.registerReviewList(mux, operatorToken); err != nil {
			return nil, err
		}
	}
	return mux, nil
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
	result, err := c.stage(e, body)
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

var errConflict = errors.New("event fingerprint conflict")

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
		if err := json.Unmarshal(data, &existing); err != nil {
			return receipt{}, err
		}
		if existing.Fingerprint != fingerprint {
			return receipt{}, errConflict
		}
		if existing.Receipt.ID == "" || existing.Receipt.Status != "pending_review" {
			return receipt{}, errors.New("invalid stored receipt")
		}
		return existing.Receipt, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return receipt{}, err
	}

	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return receipt{}, err
	}
	result := receipt{Version: 1, ID: hex.EncodeToString(id), Status: "pending_review"}
	data, err = json.Marshal(record{Fingerprint: fingerprint, Event: e,
		Project: c.Project, Workflow: c.Workflow, Receipt: result})
	if err != nil {
		return receipt{}, err
	}
	if err := store.WriteAtomic(path, data, 0o600); err != nil {
		return receipt{}, err
	}
	return result, nil
}
