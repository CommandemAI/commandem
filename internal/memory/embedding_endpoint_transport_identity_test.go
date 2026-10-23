package memory

import (
	"errors"
	"net/http"
	"testing"
)

func TestEmbeddingSpaceEndpointTransportBoundary(t *testing.T) {
	t.Setenv("COMMANDEM_EMBED_MODEL", "synthetic-endpoint-model")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	read := func(endpoint string) EmbeddingSpace {
		t.Helper()
		t.Setenv("COMMANDEM_EMBED_URL", endpoint)
		space, err := CurrentEmbeddingSpace()
		if err != nil {
			t.Fatal("synthetic endpoint unavailable", err)
		}
		return space
	}
	route := func(endpoint string) string {
		t.Helper()
		t.Setenv("COMMANDEM_EMBED_URL", endpoint)
		req, err := http.NewRequest(http.MethodPost, embedURL()+"/embeddings", nil)
		if err != nil {
			t.Fatal(err)
		}
		return req.URL.RequestURI()
	}
	t.Run("healthy_actual_final_slash_trim", func(t *testing.T) {
		if route("http://unused.invalid/v1") == "" || route("http://unused.invalid/v1") != route("http://unused.invalid/v1/") {
			t.Fatal("invalid healthy request equivalence")
		}
		a := read("http://unused.invalid/v1")
		b := read("http://unused.invalid/v1/")
		if !a.SameConfiguration(b) {
			t.Fatal("healthy embedURL final-slash normalization changed namespace")
		}
	})
	t.Run("path_slash_before_query_is_distinct", func(t *testing.T) {
		if route("http://unused.invalid/v1/?route=synthetic") == route("http://unused.invalid/v1?route=synthetic") {
			t.Fatal("invalid discriminator: request targets are equal")
		}
		a := read("http://unused.invalid/v1/?route=synthetic")
		b := read("http://unused.invalid/v1?route=synthetic")
		if a.SameConfiguration(b) {
			t.Fatal("ENDPOINT_TRANSPORT_IDENTITY_COLLISION: path slash before query changes the request route but reused namespace")
		}
	})
	t.Run("empty_query_marker_is_distinct", func(t *testing.T) {
		if route("http://unused.invalid/v1?") == route("http://unused.invalid/v1") {
			t.Fatal("invalid discriminator: request targets are equal")
		}
		a := read("http://unused.invalid/v1?")
		b := read("http://unused.invalid/v1")
		if a.SameConfiguration(b) {
			t.Fatal("ENDPOINT_TRANSPORT_IDENTITY_COLLISION: empty query marker changes suffix placement but reused namespace")
		}
	})
	for _, endpoint := range []string{"http://unused.invalid/v1#synthetic", "http://unused.invalid/v1#"} {
		name := "fragment"
		if endpoint[len(endpoint)-1] == '#' {
			name = "empty_fragment_marker"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("COMMANDEM_EMBED_URL", endpoint)
			if _, err := CurrentEmbeddingSpace(); !errors.Is(err, ErrEmbeddingSpaceUnavailable) {
				t.Fatal("ENDPOINT_FRAGMENT_NOT_REFUSED: a fragment changes suffix placement without an admissible endpoint identity")
			}
		})
	}
}
