package landing

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

const (
	Schema          = 1
	MaxMessageBytes = 64 << 10
	maxRequestBytes = 512 << 10
)

// errInvalid marks content that can never become valid (bad shape, bad
// schema, not a bounded regular file). I/O errors do not carry it, so callers
// quarantine only what is permanently bad and retry the rest.
var errInvalid = errors.New("invalid landing state")

var (
	requestID = regexp.MustCompile(`^[a-f0-9]{32}$`)
	commitID  = regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`)
)

type Request struct {
	Schema  int       `json:"schema"`
	ID      string    `json:"id"`
	Project string    `json:"project"`
	SHA     string    `json:"sha"`
	Message string    `json:"message"`
	Run     string    `json:"run,omitempty"`
	Alone   bool      `json:"alone,omitempty"`
	Created time.Time `json:"created"`
}

// Submit writes an intent only. Queue contents are not an authorization,
// trusted result, or instruction to run a command on the host.
func Submit(queue string, request Request) (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	request.ID = hex.EncodeToString(nonce[:])
	request.Schema = Schema
	request.Created = time.Now().UTC()
	if err := request.validate(); err != nil {
		return "", err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	return request.ID, store.WriteAtomic(filepath.Join(queue, request.ID+".json"), payload, 0600)
}

func (r Request) validate() error {
	if r.Schema != Schema || !requestID.MatchString(r.ID) || !commitID.MatchString(r.SHA) ||
		strings.TrimSpace(r.Project) == "" || len(r.Project) > 512 || r.Created.IsZero() {
		return errors.New("invalid landing request identity or schema")
	}
	if strings.TrimSpace(r.Message) == "" || len(r.Message) > MaxMessageBytes {
		return errors.New("landing message is empty or too large")
	}
	if len(r.Run) > 1024 {
		return errors.New("landing test filter is too large")
	}
	if _, err := regexp.Compile(r.Run); err != nil {
		return fmt.Errorf("invalid landing test filter: %w", err)
	}
	return nil
}

func ReadRegular(path string, limit int64) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > limit {
		return nil, fmt.Errorf("%w: expected a bounded regular file", errInvalid)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, errors.New("file changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: file exceeds size limit", errInvalid)
	}
	return data, err
}

// Requests is read-only. A service must claim entries across a separate
// trust boundary before treating their contents as a work item.
func Requests(queue, id string) ([]Request, error) {
	if id != "" && !requestID.MatchString(id) {
		return nil, errors.New("invalid landing request ID")
	}
	names := []string{id + ".json"}
	if id == "" {
		entries, err := os.ReadDir(queue)
		if errors.Is(err, fs.ErrNotExist) {
			return []Request{}, nil
		}
		if err != nil {
			return nil, err
		}
		names = nil
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasSuffix(name, ".json") && requestID.MatchString(strings.TrimSuffix(name, ".json")) {
				names = append(names, name)
			}
		}
	}
	requests := make([]Request, 0, len(names))
	for _, name := range names {
		data, err := ReadRegular(filepath.Join(queue, name), maxRequestBytes)
		if err != nil {
			return nil, fmt.Errorf("read landing request %s: %w", name, err)
		}
		var request Request
		if err := json.Unmarshal(data, &request); err != nil {
			return nil, fmt.Errorf("decode landing request %s: %w: %v", name, errInvalid, err)
		}
		if request.Schema > Schema {
			return nil, fmt.Errorf("read landing request %s: %w", name, errNewerSchema)
		}
		if request.ID+".json" != name || request.validate() != nil {
			return nil, fmt.Errorf("%w: landing request %s", errInvalid, name)
		}
		requests = append(requests, request)
	}
	slices.SortFunc(requests, func(a, b Request) int {
		if order := a.Created.Compare(b.Created); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return requests, nil
}

// ListRequests reads every queued request for a status listing. An entry from
// a newer Commandem is skipped (its ID is returned in skipped) instead of
// failing the whole listing; any other bad entry still returns an error.
func ListRequests(queue string) ([]Request, []string, error) {
	entries, err := os.ReadDir(queue)
	if errors.Is(err, fs.ErrNotExist) {
		return []Request{}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	requests := []Request{}
	var skipped []string
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !strings.HasSuffix(entry.Name(), ".json") || !requestID.MatchString(id) {
			continue
		}
		one, err := Requests(queue, id)
		if errors.Is(err, errNewerSchema) {
			skipped = append(skipped, id)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		requests = append(requests, one...)
	}
	slices.SortFunc(requests, func(a, b Request) int {
		if order := a.Created.Compare(b.Created); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return requests, skipped, nil
}
