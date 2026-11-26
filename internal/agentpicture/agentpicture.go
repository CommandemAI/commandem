// Package agentpicture generates an agent's picture from a prompt with an
// image provider the owner chose. The provider is a setting, off by default.
//
// Settings are one small additive file (image_provider.json) under the support
// directory. It holds names and references only: a credential is an
// environment variable name or a keychain:/bitwarden:/op:// reference resolved
// through the credential routing at call time, never a secret value. Nothing
// here logs, returns or stores a key.
package agentpicture

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register the decoders used to validate a response
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/credentialroute"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Providers.
const (
	ProviderNone   = "none"
	ProviderGemini = "gemini"
	ProviderOpenAI = "openai"
	ProviderLocal  = "local"
)

// SettingName is the user-facing name of the setting, quoted in refusals.
const SettingName = "image provider setting (commandem profile image-provider)"

// MaxImageBytes caps a saved picture; MaxResponseBytes caps what is read from
// a provider before decoding.
const (
	MaxImageBytes    = 8 << 20
	MaxResponseBytes = 12 << 20
	MaxPromptChars   = 1000
	Size             = "1024x1024"
)

// BaseURLEnv overrides the provider base URL. Tests point it at a loopback
// fake server; a non-loopback value is ignored.
const BaseURLEnv = "COMMANDEM_IMAGE_BASE_URL"

// SchemaVersion is the settings file schema this build writes.
const SchemaVersion = 1

// PriceSource says where the price table came from and when.
const PriceSource = "approximate list prices, checked in 2026-11-25; confirm on the provider's pricing page before relying on them"

type price struct {
	Model string
	USD   float64
}

// prices is the small checked-in table: one default model per provider.
var prices = map[string]price{
	ProviderGemini: {"imagen-4.0-fast-generate-001", 0.02},
	ProviderOpenAI: {"gpt-image-1", 0.042},
	ProviderLocal:  {"", 0},
}

// Config is the image provider setting.
type Config struct {
	SchemaVersion int    `json:"schema_version"`
	Provider      string `json:"provider"`
	Model         string `json:"model,omitempty"`
	// CredentialRef is an environment variable name or a keychain:item,
	// bitwarden:uuid or op:// reference. Empty means the provider's usual
	// environment variable.
	CredentialRef string `json:"credential_ref,omitempty"`
	// Command is the absolute path of the program the local provider runs.
	Command string `json:"command,omitempty"`
}

// ErrNewerSchema is returned when the file is from a newer commandem.
var ErrNewerSchema = errors.New("image provider settings are from a newer commandem; update before changing them")

// Path is the settings file.
func Path() string { return support.Path("image_provider.json") }

// Load reads the settings; a missing file is provider none. A corrupt file is
// quarantined and read as none.
func Load() (Config, error) {
	c := Config{SchemaVersion: SchemaVersion, Provider: ProviderNone}
	b, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var in Config
	if json.Unmarshal(b, &in) != nil || in.SchemaVersion < 1 {
		if _, qerr := store.QuarantineCorrupt(Path()); qerr != nil {
			return c, qerr
		}
		return c, nil
	}
	if in.Provider == "" {
		in.Provider = ProviderNone
	}
	return in, nil
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// Validate checks a config before it is saved.
func (c Config) Validate() error {
	switch c.Provider {
	case ProviderNone, ProviderGemini, ProviderOpenAI, ProviderLocal:
	default:
		return fmt.Errorf("provider %q is not one of none, gemini, openai, local", c.Provider)
	}
	if c.CredentialRef != "" && !envName.MatchString(c.CredentialRef) {
		if err := credentialroute.ValidateReference(c.CredentialRef); err != nil {
			return fmt.Errorf("credential reference: use an environment variable name or a keychain:, bitwarden: or op:// reference; never a key value")
		}
	}
	if len(c.Model) > 80 || strings.ContainsAny(c.Model, " \t\r\n/\\?#") {
		return errors.New("model is a plain model name")
	}
	if c.Command != "" && !filepath.IsAbs(c.Command) {
		return errors.New("command is an absolute path")
	}
	return nil
}

// Save writes the settings atomically, refusing to overwrite a newer schema.
func Save(c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if b, err := os.ReadFile(Path()); err == nil {
		var in struct {
			SchemaVersion int `json:"schema_version"`
		}
		if json.Unmarshal(b, &in) == nil && in.SchemaVersion > SchemaVersion {
			return ErrNewerSchema
		}
	}
	c.SchemaVersion = SchemaVersion
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		return err
	}
	return store.WriteAtomic(Path(), append(b, '\n'), 0o600)
}

// Plan is what a generation will do and cost, before it runs.
type Plan struct {
	Provider     string  `json:"provider"`
	Model        string  `json:"model,omitempty"`
	Size         string  `json:"size"`
	EstimatedUSD float64 `json:"estimated_cost_usd"`
	PriceSource  string  `json:"price_source"`
	Setting      string  `json:"setting"`
}

// PlanFor returns the plan for the config, or a refusal that names the setting.
func PlanFor(c Config) (Plan, error) {
	if c.Provider == "" || c.Provider == ProviderNone {
		return Plan{}, fmt.Errorf("no image provider is set; choose gemini, openai or local in the %s", SettingName)
	}
	p, ok := prices[c.Provider]
	if !ok {
		return Plan{}, fmt.Errorf("unknown image provider %q; change the %s", c.Provider, SettingName)
	}
	if c.Provider == ProviderLocal && c.Command == "" {
		return Plan{}, fmt.Errorf("the local provider needs a command path; set one in the %s (--command /absolute/path)", SettingName)
	}
	model := c.Model
	if model == "" {
		model = p.Model
	}
	return Plan{Provider: c.Provider, Model: model, Size: Size, EstimatedUSD: p.USD,
		PriceSource: PriceSource, Setting: SettingName}, nil
}

// Result is a finished generation.
type Result struct {
	Plan
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	Format string `json:"format"`
}

// Generate runs the plan and saves the image for agentID. It returns the saved
// path; the caller sets the profile picture.
func Generate(ctx context.Context, c Config, agentID, prompt string) (Result, error) {
	plan, err := PlanFor(c)
	if err != nil {
		return Result{}, err
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" || len([]rune(prompt)) > MaxPromptChars {
		return Result{}, fmt.Errorf("the prompt is 1 to %d characters", MaxPromptChars)
	}
	var raw []byte
	switch c.Provider {
	case ProviderLocal:
		raw, err = runLocal(ctx, c.Command, prompt)
	default:
		var key string
		if key, err = resolveKey(ctx, c); err != nil {
			return Result{}, err
		}
		raw, err = callProvider(ctx, plan, key, prompt)
	}
	if err != nil {
		return Result{}, err
	}
	format, err := validateImage(raw)
	if err != nil {
		return Result{}, err
	}
	dir := support.Path("agent-pictures")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Result{}, err
	}
	name := fmt.Sprintf("%s-%d.%s", safeName(agentID), time.Now().UnixNano(), format)
	path := filepath.Join(dir, name)
	if err := store.WriteAtomic(path, raw, 0o644); err != nil {
		return Result{}, err
	}
	return Result{Plan: plan, Path: path, Bytes: len(raw), Format: format}, nil
}

func safeName(id string) string {
	var b strings.Builder
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// validateImage accepts a PNG or JPEG within the size cap and returns its
// extension.
func validateImage(raw []byte) (string, error) {
	if len(raw) == 0 || len(raw) > MaxImageBytes {
		return "", fmt.Errorf("the provider returned no image or one over %d MB; nothing was saved", MaxImageBytes>>20)
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", errors.New("the provider did not return a PNG or JPEG image; nothing was saved")
	}
	if format == "jpeg" {
		return "jpg", nil
	}
	return "png", nil
}

func defaultEnv(provider string) string {
	if provider == ProviderGemini {
		return "GEMINI_API_KEY"
	}
	return "OPENAI_API_KEY"
}

// resolveKey reads the credential. The value is returned only to the caller
// that puts it in a request header.
func resolveKey(ctx context.Context, c Config) (string, error) {
	ref := c.CredentialRef
	if ref == "" {
		ref = defaultEnv(c.Provider)
	}
	if envName.MatchString(ref) {
		if v := strings.TrimSpace(os.Getenv(ref)); v != "" {
			return v, nil
		}
		return "", fmt.Errorf("no key found: set the environment variable %s, or point the %s at a keychain: reference (--credential-ref)", ref, SettingName)
	}
	v, err := credentialroute.ReadReference(ctx, ref)
	if err != nil || strings.TrimSpace(v) == "" {
		return "", fmt.Errorf("could not read the key from the configured reference; check the %s", SettingName)
	}
	return strings.TrimSpace(v), nil
}

func baseURL(provider string) string {
	if o := os.Getenv(BaseURLEnv); o != "" {
		if u, err := url.Parse(o); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			if ip := net.ParseIP(u.Hostname()); (ip != nil && ip.IsLoopback()) || u.Hostname() == "localhost" {
				return strings.TrimRight(o, "/")
			}
		}
	}
	if provider == ProviderGemini {
		return "https://generativelanguage.googleapis.com"
	}
	return "https://api.openai.com"
}

// callProvider makes one HTTPS request and returns the decoded image bytes.
// Errors never include the key or the response body.
func callProvider(ctx context.Context, plan Plan, key, prompt string) ([]byte, error) {
	var endpoint string
	var body any
	header := http.Header{"Content-Type": {"application/json"}}
	switch plan.Provider {
	case ProviderGemini:
		endpoint = baseURL(plan.Provider) + "/v1beta/models/" + url.PathEscape(plan.Model) + ":predict"
		header.Set("x-goog-api-key", key)
		body = map[string]any{"instances": []map[string]string{{"prompt": prompt}},
			"parameters": map[string]any{"sampleCount": 1, "aspectRatio": "1:1"}}
	default:
		endpoint = baseURL(plan.Provider) + "/v1/images/generations"
		header.Set("Authorization", "Bearer "+key)
		body = map[string]any{"model": plan.Model, "prompt": prompt, "size": plan.Size, "n": 1}
	}
	payload, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("could not build the provider request")
	}
	req.Header = header
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		return nil, errors.New("the image provider could not be reached")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		return nil, errors.New("the image provider response could not be read")
	}
	if len(data) > MaxResponseBytes {
		return nil, fmt.Errorf("the provider response is over %d MB; nothing was saved", MaxResponseBytes>>20)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the image provider answered HTTP %d; nothing was generated", resp.StatusCode)
	}
	var b64 string
	if plan.Provider == ProviderGemini {
		var r struct {
			Predictions []struct {
				B64 string `json:"bytesBase64Encoded"`
			} `json:"predictions"`
		}
		if json.Unmarshal(data, &r) == nil && len(r.Predictions) > 0 {
			b64 = r.Predictions[0].B64
		}
	} else {
		var r struct {
			Data []struct {
				B64 string `json:"b64_json"`
			} `json:"data"`
		}
		if json.Unmarshal(data, &r) == nil && len(r.Data) > 0 {
			b64 = r.Data[0].B64
		}
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return nil, errors.New("the provider response carried no image; nothing was saved")
	}
	return raw, nil
}

// runLocal runs the configured program as `<command> <output file>` with the
// prompt on standard input; it must write a PNG or JPEG to the output file.
func runLocal(ctx context.Context, command, prompt string) ([]byte, error) {
	st, err := os.Stat(command)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o111 == 0 {
		return nil, fmt.Errorf("the local command %s is not an executable file; change the %s", command, SettingName)
	}
	tmp, err := os.MkdirTemp("", "commandem-picture-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "out")
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, command, out)
	cmd.Stdin = strings.NewReader(prompt)
	if err := cmd.Run(); err != nil {
		return nil, errors.New("the local image command failed; nothing was saved")
	}
	f, err := os.Open(out)
	if err != nil {
		return nil, errors.New("the local image command wrote no output file; nothing was saved")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxImageBytes+1))
	if err != nil {
		return nil, err
	}
	return raw, nil
}
