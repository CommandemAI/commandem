package memory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/url"
	"os"
	"strings"
)

const (
	EmbeddingSpaceSchemaVersion = 1
	// This is a storage/validation bound, not a model dimension assertion.
	MaxEmbeddingDimensions        = 65536
	MaxEmbeddingHelperBytes int64 = 32 << 20
)

var (
	ErrEmbeddingEmptyVector          = errors.New("memory: empty embedding vector")
	ErrEmbeddingInvalidVector        = errors.New("memory: invalid embedding vector")
	ErrEmbeddingConfigurationChanged = errors.New("memory: embedding configuration changed")
	ErrEmbeddingSpaceUnavailable     = errors.New("memory: embedding space identity unavailable")
	ErrEmbeddingBackendFailed        = errors.New("memory: embedding backend failed")
)

// EmbeddingSpace identifies configured vector coordinates, not provider-attested
// weights. ModelRevision and the effective Apple engine remain unknown. Mode is
// the requested helper pipeline, including its documented fallback behavior.
// Digests are linkable local metadata, not encryption or anonymity.
type EmbeddingSpace struct {
	SchemaVersion int    `json:"schema_version"`
	Backend       string `json:"backend"`
	ModelHash     string `json:"model_hash"`
	EndpointHash  string `json:"endpoint_hash,omitempty"`
	HelperHash    string `json:"helper_hash,omitempty"`
	Mode          string `json:"mode,omitempty"`
	Dimensions    int    `json:"dimensions"`
	ModelRevision string `json:"model_revision"`
}

func embeddingDigest(data []byte) string {
	h := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(h[:])
}

func validEmbeddingDigest(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	for _, c := range value[7:] {
		if c < '0' || c > '9' {
			if c < 'a' || c > 'f' {
				return false
			}
		}
	}
	return true
}

func (s EmbeddingSpace) validConfiguration() bool {
	if s.SchemaVersion != EmbeddingSpaceSchemaVersion || s.ModelRevision != "unknown" || !validEmbeddingDigest(s.ModelHash) || s.Dimensions < 0 || s.Dimensions > MaxEmbeddingDimensions {
		return false
	}
	switch s.Backend {
	case "remote":
		return validEmbeddingDigest(s.EndpointHash) && s.HelperHash == "" && s.Mode == ""
	case "apple":
		return validEmbeddingDigest(s.HelperHash) && s.EndpointHash == "" && (s.Mode == "sentence-preferred-contextual-fallback-v1" || s.Mode == "contextual-preferred-sentence-fallback-v1")
	default:
		return false
	}
}

// WithDimensions binds an actually observed vector length. Configuration-only
// descriptors have dimension zero; customary model dimensions are never guessed.
func (s EmbeddingSpace) WithDimensions(n int) (EmbeddingSpace, error) {
	if !s.validConfiguration() {
		return EmbeddingSpace{}, ErrEmbeddingSpaceUnavailable
	}
	if n <= 0 || n > MaxEmbeddingDimensions {
		return EmbeddingSpace{}, ErrEmbeddingInvalidVector
	}
	s.Dimensions = n
	return s, nil
}

func (s EmbeddingSpace) SameConfiguration(other EmbeddingSpace) bool {
	if !s.validConfiguration() || !other.validConfiguration() {
		return false
	}
	s.Dimensions, other.Dimensions = 0, 0
	return s == other
}

func (s EmbeddingSpace) Compatible(other EmbeddingSpace) bool {
	return s.Dimensions > 0 && s.Dimensions == other.Dimensions && s.SameConfiguration(other)
}

// ValidateVector admits finite nonzero vectors within the storage cap. A zero
// expected dimension means the caller has not observed a dimension yet.
func ValidateVector(vector []float32, expectedDimensions int) error {
	if len(vector) == 0 {
		return ErrEmbeddingEmptyVector
	}
	if expectedDimensions < 0 || expectedDimensions > MaxEmbeddingDimensions || len(vector) > MaxEmbeddingDimensions || (expectedDimensions > 0 && len(vector) != expectedDimensions) {
		return ErrEmbeddingInvalidVector
	}
	nonzero := false
	for _, v := range vector {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return ErrEmbeddingInvalidVector
		}
		if v != 0 {
			nonzero = true
		}
	}
	if !nonzero {
		return ErrEmbeddingInvalidVector
	}
	return nil
}

// CurrentEmbeddingSpace resolves metadata only. It never executes a helper or
// contacts an endpoint. Authorization keys and URL userinfo are not namespace
// inputs. Query values remain opaque digest inputs and may be linkable metadata.
// Scheme/host are case-normalized; the effective base's escaped path, query and
// ForceQuery are preserved. embedURL already removes raw trailing slashes.
func CurrentEmbeddingSpace() (EmbeddingSpace, error) {
	s := EmbeddingSpace{SchemaVersion: EmbeddingSpaceSchemaVersion, ModelRevision: "unknown"}
	model := embedModel()
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "":
		return EmbeddingSpace{}, ErrEmbeddingSpaceUnavailable
	case "apple":
		s.Backend = "apple"
		s.ModelHash = embeddingDigest([]byte("apple-natural-language"))
		helper := appleHelperPath()
		if helper == "" {
			return EmbeddingSpace{}, ErrEmbeddingSpaceUnavailable
		}
		digest, err := embeddingHelperDigest(helper)
		if err != nil {
			return EmbeddingSpace{}, ErrEmbeddingSpaceUnavailable
		}
		s.HelperHash = digest
		s.Mode = "sentence-preferred-contextual-fallback-v1"
		if os.Getenv("POLARIS_EMBED_NL") == "contextual" {
			s.Mode = "contextual-preferred-sentence-fallback-v1"
		}
	default:
		s.Backend = "remote"
		s.ModelHash = embeddingDigest([]byte(model))
		base := embedURL()
		// embedRemote appends /embeddings to the raw base. A fragment delimiter,
		// including an empty fragment, would absorb that suffix instead of routing
		// it as a path. Refuse it rather than certify an ambiguous namespace.
		if strings.Contains(base, "#") {
			return EmbeddingSpace{}, ErrEmbeddingSpaceUnavailable
		}
		u, err := url.Parse(base)
		if err != nil || u.Host == "" || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || u.Opaque != "" {
			return EmbeddingSpace{}, ErrEmbeddingSpaceUnavailable
		}
		// Userinfo is deliberately absent. Header keys are not read here.
		identity := struct {
			Scheme, Host, Path, Query string
			ForceQuery                bool
		}{strings.ToLower(u.Scheme), strings.ToLower(u.Host), u.EscapedPath(), u.RawQuery, u.ForceQuery}
		data, err := json.Marshal(identity)
		if err != nil {
			return EmbeddingSpace{}, ErrEmbeddingSpaceUnavailable
		}
		s.EndpointHash = embeddingDigest(data)
	}
	return s, nil
}

func embeddingHelperDigest(path string) (digest string, resultErr error) {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > MaxEmbeddingHelperBytes {
		return "", ErrEmbeddingSpaceUnavailable
	}
	file, err := openEmbeddingHelper(path)
	if err != nil {
		return "", ErrEmbeddingSpaceUnavailable
	}
	defer func() {
		if file.Close() != nil {
			digest = ""
			resultErr = ErrEmbeddingSpaceUnavailable
		}
	}()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) || info.Size() != before.Size() {
		return "", ErrEmbeddingSpaceUnavailable
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(file, info.Size()+1))
	if err != nil || n != info.Size() {
		return "", ErrEmbeddingSpaceUnavailable
	}
	after, err := file.Stat()
	current, pathErr := os.Lstat(path)
	if err != nil || pathErr != nil || !current.Mode().IsRegular() || !os.SameFile(info, current) || !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return "", ErrEmbeddingSpaceUnavailable
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// EmbedWithSpace binds an embedding to configuration captured before the call.
// Checking again refuses observable drift; it does not attest provider weights
// or arbitrary concurrent/ABA environment changes. Raw backend errors are not
// returned because HTTP/helper errors can include endpoint or path details.
func EmbedWithSpace(ctx context.Context, text string) ([]float32, EmbeddingSpace, error) {
	before, err := CurrentEmbeddingSpace()
	if err != nil {
		return nil, EmbeddingSpace{}, err
	}
	if ctx == nil || ctx.Err() != nil {
		return nil, EmbeddingSpace{}, ErrEmbeddingBackendFailed
	}
	vector, err := embedFn(ctx, text)
	if err != nil {
		return nil, EmbeddingSpace{}, ErrEmbeddingBackendFailed
	}
	if err := ValidateVector(vector, 0); err != nil {
		return nil, EmbeddingSpace{}, err
	}
	after, err := CurrentEmbeddingSpace()
	if err != nil || !before.SameConfiguration(after) {
		return nil, EmbeddingSpace{}, ErrEmbeddingConfigurationChanged
	}
	bound, err := before.WithDimensions(len(vector))
	if err != nil {
		return nil, EmbeddingSpace{}, err
	}
	return vector, bound, nil
}

// EmbedForSpace pairs a pre-query descriptor with its callback. Each invocation
// rechecks that configuration before and after embedding, so a multi-chunk run
// cannot silently mix an observable model/endpoint/helper/mode change.
func EmbedForSpace(space EmbeddingSpace) func(context.Context, string) ([]float32, error) {
	return func(ctx context.Context, text string) ([]float32, error) {
		if !space.validConfiguration() {
			return nil, ErrEmbeddingSpaceUnavailable
		}
		current, err := CurrentEmbeddingSpace()
		if err != nil || !space.SameConfiguration(current) {
			return nil, ErrEmbeddingConfigurationChanged
		}
		vector, bound, err := EmbedWithSpace(ctx, text)
		if err != nil {
			return nil, err
		}
		if !space.SameConfiguration(bound) {
			return nil, ErrEmbeddingConfigurationChanged
		}
		if err := ValidateVector(vector, space.Dimensions); err != nil {
			return nil, err
		}
		return vector, nil
	}
}
