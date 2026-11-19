// Package provider stores named, transport-neutral API configurations. Secrets
// are resolved only at request time; providers.toml contains references only.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type Capabilities struct {
	Streaming bool `toml:"streaming" json:"streaming"`
	Tools     bool `toml:"tools" json:"tools"`
}

type Profile struct {
	Name          string            `toml:"name" json:"name"`
	Family        string            `toml:"family" json:"family"`
	BaseURL       string            `toml:"base_url" json:"base_url"`
	CredentialRef string            `toml:"credential_ref" json:"credential_ref"`
	Headers       map[string]string `toml:"headers" json:"headers"`
	Models        []string          `toml:"models" json:"models"`
	DefaultModel  string            `toml:"default_model" json:"default_model"`
	Capabilities  Capabilities      `toml:"capabilities" json:"capabilities"`
}

type registry struct {
	Profiles []Profile `toml:"profiles"`
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var profileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func (p Profile) Validate() error {
	if !profileName.MatchString(p.Name) {
		return errors.New("profile name must contain only letters, numbers, dots, underscores or hyphens")
	}
	switch p.Family {
	case "openai-compatible", "anthropic", "gemini":
	default:
		return errors.New("family must be openai-compatible, anthropic or gemini")
	}
	u, err := url.Parse(p.BaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("base_url must be an HTTP(S) URL without credentials, query or fragment")
	}
	ref := p.CredentialRef
	if ref != "" && !envName.MatchString(ref) && !(strings.HasPrefix(ref, "keychain:") && strings.TrimSpace(strings.TrimPrefix(ref, "keychain:")) != "" && !strings.ContainsAny(ref, "\r\n")) {
		return errors.New("credential_ref must be an environment variable name or keychain:item")
	}
	for k, v := range p.Headers {
		if !validHeaderName(k) || strings.ContainsAny(v, "\r\n") {
			return errors.New("invalid profile header")
		}
		lower := strings.ToLower(k)
		if strings.Contains(lower, "authorization") || strings.Contains(lower, "key") || strings.Contains(lower, "token") || strings.Contains(lower, "secret") || lower == "cookie" || lower == "set-cookie" {
			return errors.New("authentication headers must use credential_ref; headers are non-secret metadata")
		}
	}
	return nil
}
func validHeaderName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", c)) {
			return false
		}
	}
	return true
}
func path() string { return support.Path("providers.toml") }
func Load() ([]Profile, error) {
	b, err := os.ReadFile(path())
	if os.IsNotExist(err) {
		return []Profile{}, nil
	}
	if err != nil {
		return nil, err
	}
	var r registry
	// Parser diagnostics may quote file contents, so do not forward them.
	if _, err = toml.Decode(string(b), &r); err != nil {
		return nil, errors.New("cannot decode providers.toml")
	}
	seen := map[string]bool{}
	for _, p := range r.Profiles {
		if err := p.Validate(); err != nil {
			return nil, err
		}
		if seen[p.Name] {
			return nil, errors.New("duplicate profile name")
		}
		seen[p.Name] = true
	}
	if r.Profiles == nil {
		r.Profiles = []Profile{}
	}
	return r.Profiles, nil
}
func List() ([]Profile, error) {
	ps, err := Load()
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	return ps, err
}
func Get(name string) (Profile, error) {
	ps, err := Load()
	if err != nil {
		return Profile{}, err
	}
	for _, p := range ps {
		if p.Name == name {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("provider profile %q not found", name)
}
func write(ps []Profile) error {
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(registry{ps}); err != nil {
		return err
	}
	return store.WriteAtomic(path(), b.Bytes(), 0600)
}
func mutate(fn func([]Profile) ([]Profile, error)) error {
	if err := os.MkdirAll(support.Dir(), 0700); err != nil {
		return err
	}
	return store.WithLock(path(), func() error {
		ps, err := Load()
		if err != nil {
			return err
		}
		ps, err = fn(ps)
		if err != nil {
			return err
		}
		return write(ps)
	})
}

// Save upserts one profile, preserving unrelated profiles under the store lock.
func Save(p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	return mutate(func(ps []Profile) ([]Profile, error) {
		for i := range ps {
			if ps[i].Name == p.Name {
				ps[i] = p
				return ps, nil
			}
		}
		return append(ps, p), nil
	})
}
func Remove(name string) error {
	return mutate(func(ps []Profile) ([]Profile, error) {
		for i := range ps {
			if ps[i].Name == name {
				return append(ps[:i], ps[i+1:]...), nil
			}
		}
		return nil, fmt.Errorf("provider profile %q not found", name)
	})
}

var keychainCredential = readKeychainCredential

// Credential resolves a reference only at request time. The returned value is
// never persisted by this package and errors never include the secret.
func Credential(p Profile) (string, error) {
	if p.CredentialRef == "" {
		return "", nil
	}
	if strings.HasPrefix(p.CredentialRef, "keychain:") {
		item := strings.TrimSpace(strings.TrimPrefix(p.CredentialRef, "keychain:"))
		if item == "" || strings.ContainsAny(item, "\r\n") {
			return "", errors.New("invalid Keychain credential reference")
		}
		v, err := keychainCredential(item)
		if err != nil {
			return "", err
		}
		if v == "" {
			return "", fmt.Errorf("Keychain credential %q is empty", item)
		}
		return v, nil
	}
	if !envName.MatchString(p.CredentialRef) {
		return "", errors.New("invalid credential reference")
	}
	v := os.Getenv(p.CredentialRef)
	if v == "" {
		return "", errors.New("credential environment variable is unset or empty")
	}
	return v, nil
}
func request(ctx context.Context, p Profile, method, suffix string, body []byte) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	key, err := Credential(p)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(p.BaseURL, "/")+suffix, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("cannot construct provider request")
	}
	applyProfileRequestHeaders(req, p, key)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("provider request failed (connection, timeout or cancellation)")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return nil, errors.New("cannot read provider response")
	}
	if len(b) > 1<<20 {
		return nil, errors.New("provider response exceeds 1 MiB")
	}
	return b, nil
}

// Discover fills the model catalog. The caller decides whether to persist it.
func Discover(p Profile) (Profile, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, err := request(ctx, p, http.MethodGet, "/models", nil)
	if err != nil {
		return p, err
	}
	var ids []string
	if p.Family == "gemini" {
		var r struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if json.Unmarshal(b, &r) != nil || r.Models == nil {
			return p, errors.New("invalid Gemini models response")
		}
		for _, model := range r.Models {
			ids = append(ids, strings.TrimPrefix(model.Name, "models/"))
		}
	} else {
		var r struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(b, &r) != nil || r.Data == nil {
			return p, errors.New("invalid provider models response")
		}
		for _, model := range r.Data {
			ids = append(ids, model.ID)
		}
	}
	p.Models = []string{}
	seen := map[string]bool{}
	for _, id := range ids {
		if id != "" && !seen[id] {
			p.Models = append(p.Models, id)
			seen[id] = true
		}
	}
	sort.Strings(p.Models)
	if p.DefaultModel == "" && len(p.Models) > 0 {
		p.DefaultModel = p.Models[0]
	}
	return p, nil
}

// Complete is the bounded OpenAI-compatible adapter shared by probes and llm.
func Complete(ctx context.Context, p Profile, prompt string, maxTokens int) (string, error) {
	if p.DefaultModel == "" {
		return "", errors.New("profile has no default_model; run provider discover or set --default-model")
	}
	if p.Family != "openai-compatible" {
		result, err := streamChat(ctx, p, p.DefaultModel,
			[]ChatMessage{{Role: "user", Content: prompt}}, maxTokens, nil)
		if err != nil {
			return "", err
		}
		return result.Text, nil
	}
	body, _ := json.Marshal(map[string]any{"model": p.DefaultModel, "max_tokens": maxTokens, "messages": []map[string]string{{"role": "user", "content": prompt}}})
	b, err := request(ctx, p, http.MethodPost, "/chat/completions", body)
	if err != nil {
		return "", err
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(b, &r) != nil || len(r.Choices) == 0 {
		return "", errors.New("invalid provider completion response")
	}
	return strings.TrimSpace(r.Choices[0].Message.Content), nil
}

type TestResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

func Test(p Profile) TestResult {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := Complete(ctx, p, "Reply OK.", 2)
	r := TestResult{OK: err == nil, LatencyMS: time.Since(start).Milliseconds()}
	if err != nil {
		r.Error = err.Error()
	}
	return r
}
