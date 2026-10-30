package clitracking

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func target(t *testing.T, id string) Target {
	t.Helper()
	value, ok := LookupForPlatform(id, "darwin", "arm64")
	if !ok {
		t.Fatal("missing test target")
	}
	return value
}

func TestParseLatestSourceShapes(t *testing.T) {
	cases := []struct{ id, raw, want string }{
		{"claude", `{"name":"@anthropic-ai/claude-code","version":"2.1.3"}`, "2.1.3"},
		{"codex", `{"name":"@openai/codex","version":"1.2.3-beta.10+build.007"}`, "1.2.3-beta.10+build.007"},
		{"aider", `{"info":{"name":"Aider_Chat","version":"0.86.2"}}`, "0.86.2"},
		{"goose", `{"tag_name":"v1.57.0","draft":false,"prerelease":false}`, "1.57.0"},
		{"gh", `{"tag_name":"v2.103.3+build.1","draft":false,"prerelease":false}`, "2.103.3+build.1"},
		{"antigravity", `{"version":"1.4.11","url":"https://example.invalid/archive","sha512":"unused-artifact-field"}`, "1.4.11"},
	}
	for _, test := range cases {
		t.Run(test.id, func(t *testing.T) {
			got, err := ParseLatest(target(t, test.id).LatestSource, []byte(test.raw))
			if err != nil || got != test.want {
				t.Fatalf("got %q/%v, want %q", got, err, test.want)
			}
		})
	}
}

func TestParseLatestRefusesMalformedAndWrongChannels(t *testing.T) {
	cases := []struct {
		name, id, raw string
		want          error
	}{
		{"syntax", "aider", `{`, ErrInvalidResponse},
		{"trailing", "aider", `{"info":{"name":"aider-chat","version":"1.2.3"}} {}`, ErrInvalidResponse},
		{"null", "aider", `null`, ErrInvalidResponse},
		{"array", "aider", `[]`, ErrInvalidResponse},
		{"missing", "codex", `{"name":"@openai/codex"}`, ErrInvalidResponse},
		{"wrong package", "codex", `{"name":"unrelated","version":"1.2.3"}`, ErrInvalidResponse},
		{"wrong pypi package", "aider", `{"info":{"name":"aider-not-this","version":"1.2.3"}}`, ErrInvalidResponse},
		{"wrong type", "antigravity", `{"version":123}`, ErrInvalidResponse},
		{"prose version", "antigravity", `{"version":"release 1.2.3"}`, ErrInvalidResponse},
		{"missing release qualification", "gh", `{"tag_name":"v1.2.3"}`, ErrInvalidResponse},
		{"draft", "gh", `{"tag_name":"v1.2.3","draft":true,"prerelease":false}`, ErrNonStableRelease},
		{"prerelease", "goose", `{"tag_name":"v1.2.3-rc.1","draft":false,"prerelease":true}`, ErrNonStableRelease},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := ParseLatest(target(t, test.id).LatestSource, []byte(test.raw))
			if got != "" || !errors.Is(err, test.want) {
				t.Fatalf("unexpected acceptance %q/%v", got, err)
			}
		})
	}
	if _, err := ParseLatest(LatestSource{Kind: "unknown"}, []byte(`{}`)); !errors.Is(err, ErrInvalidSource) {
		t.Fatal(err)
	}
}

func TestNormalizeVersionRetainsPrereleaseAndBuild(t *testing.T) {
	for _, input := range []string{"1.2.3", "v1.2.3-rc.12+build.007", "999999999999999999999.2.3", "0.0.0-0"} {
		got, err := NormalizeVersion(input)
		if err != nil || got != strings.TrimPrefix(input, "v") {
			t.Fatalf("%q -> %q/%v", input, got, err)
		}
	}
	for _, input := range []string{"1.2", "01.2.3", "1.2.03", "1.2.3-01", "1.2.3-rc..1", "1.2.3+", " 1.2.3", "1.2.3\n", "tool v1.2.3", "1.2.3.4"} {
		if got, err := NormalizeVersion(input); err == nil || got != "" {
			t.Fatalf("invalid version accepted: %q", input)
		}
	}
}

func TestCompareVersionsSemverPrecedence(t *testing.T) {
	order := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "2.0.0"}
	for i, a := range order {
		for j, b := range order {
			got, err := CompareVersions(a, b)
			want := 0
			if i < j {
				want = -1
			}
			if i > j {
				want = 1
			}
			if err != nil || got != want {
				t.Fatalf("%s vs %s: %d/%v want %d", a, b, got, err, want)
			}
		}
	}
	for _, pair := range [][2]string{{"v1.2.3+build.1", "1.2.3+build.2"}, {"1.2.3-alpha+1", "1.2.3-alpha+2"}} {
		if got, err := CompareVersions(pair[0], pair[1]); err != nil || got != 0 {
			t.Fatalf("build metadata affected precedence: %d/%v", got, err)
		}
	}
	if got, err := CompareVersions("999999999999999999999.0.0", "2.0.0"); err != nil || got != 1 {
		t.Fatalf("numeric overflow: %d/%v", got, err)
	}
	if got, err := CompareVersions("1.0.0-999999999999999999999", "1.0.0-2"); err != nil || got != 1 {
		t.Fatalf("prerelease overflow: %d/%v", got, err)
	}
	for _, pair := range [][2]string{{"invalid", "1.2.3"}, {"1.2.3", "invalid"}} {
		if _, err := CompareVersions(pair[0], pair[1]); err == nil {
			t.Fatal("invalid input silently compared")
		}
	}
}

func TestFetchLatestLocalHTTPHealthyAndHeaders(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.Header.Get("Accept") != "application/json" || r.Header.Get("User-Agent") == "" || r.Header.Get("Authorization") != "" {
			t.Error("wrong metadata request shape")
		}
		io.WriteString(w, `{"name":"@openai/codex","version":"1.2.3-beta.2+fixture"}`)
	}))
	defer server.Close()
	wantSource := target(t, "codex").LatestSource.URL
	got, err := FetchLatest(context.Background(), target(t, "codex"), FetchOptions{Client: server.Client(), URLOverride: server.URL})
	if err != nil || got.Version != "1.2.3-beta.2+fixture" || got.SourceURL != wantSource || calls.Load() != 1 {
		t.Fatalf("bad fetch: %+v/%v calls%d", got, err, calls.Load())
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error { b.closed = true; return nil }

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) {
	return 0, errors.New("private failure content must not be exported")
}

func TestFetchLatestFailureAndBodyBounds(t *testing.T) {
	valid := `{"name":"@openai/codex","version":"1.2.3"}`
	cases := []struct {
		name   string
		status int
		body   io.Reader
		limit  int64
		want   error
	}{
		{"healthy exact boundary", 200, strings.NewReader(valid), int64(len(valid)), nil},
		{"oversize by one", 200, strings.NewReader(valid + " "), int64(len(valid)), ErrResponseTooLarge},
		{"status", 503, strings.NewReader("private body"), 0, ErrHTTPStatus},
		{"redirect", 302, strings.NewReader(""), 0, ErrHTTPStatus},
		{"malformed", 200, strings.NewReader("not json"), 0, ErrInvalidResponse},
		{"read error", 200, brokenReader{}, 0, ErrTransport},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			body := &trackedBody{Reader: test.body}
			client := doerFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: test.status, Body: body}, nil
			})
			got, err := FetchLatest(context.Background(), target(t, "codex"), FetchOptions{Client: client, MaxBodyBytes: test.limit})
			if !errors.Is(err, test.want) || !body.closed || (err != nil && got != (Latest{})) {
				t.Fatalf("bad outcome %+v/%v closed%v", got, err, body.closed)
			}
			if err != nil && strings.Contains(err.Error(), "private") {
				t.Fatal("raw failure content exported")
			}
		})
	}
	for _, response := range []*http.Response{nil, {StatusCode: 200}} {
		_, err := FetchLatest(context.Background(), target(t, "codex"), FetchOptions{Client: doerFunc(func(*http.Request) (*http.Response, error) { return response, nil })})
		if !errors.Is(err, ErrInvalidResponse) {
			t.Fatal(err)
		}
	}
	_, err := FetchLatest(context.Background(), target(t, "codex"), FetchOptions{Client: doerFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("private network value") })})
	if !errors.Is(err, ErrTransport) || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
}

func TestFetchLatestCancellationAndTimeout(t *testing.T) {
	var calls atomic.Int32
	client := doerFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := FetchLatest(ctx, target(t, "codex"), FetchOptions{Client: client})
	if !errors.Is(err, context.Canceled) || calls.Load() != 0 {
		t.Fatalf("cancelled request ran: %v/%d", err, calls.Load())
	}
	_, err = FetchLatest(context.Background(), target(t, "codex"), FetchOptions{Client: client, Timeout: time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 1 {
		t.Fatalf("timeout not delivered: %v/%d", err, calls.Load())
	}
}

func TestFetchLatestAbsentInvalidAndConfiguredHardCaps(t *testing.T) {
	client := doerFunc(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > DefaultFetchTimeout {
			t.Error("timeout hard cap missing")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat(" ", int(MaxResponseBytes+1))))}, nil
	})
	_, err := FetchLatest(context.Background(), target(t, "codex"), FetchOptions{Client: client, Timeout: time.Hour, MaxBodyBytes: MaxResponseBytes * 2})
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatal(err)
	}
	never := doerFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid/absent source made HTTP request")
		return nil, nil
	})
	local, _ := Lookup("local")
	agy, _ := LookupForPlatform("antigravity", "unsupported", "unknown")
	for _, test := range []struct {
		target Target
		want   error
	}{{local, ErrNoLatestSource}, {agy, ErrUnsupportedPlatform}, {Target{LatestSource: LatestSource{Kind: "unknown", URL: "https://example.invalid"}}, ErrInvalidSource}} {
		if _, err := FetchLatest(context.Background(), test.target, FetchOptions{Client: never}); !errors.Is(err, test.want) {
			t.Fatal(err)
		}
	}
	for _, address := range []string{"bad://host", "http://user:password@host", "http://", "://invalid"} {
		if _, err := FetchLatest(context.Background(), target(t, "codex"), FetchOptions{Client: never, URLOverride: address}); !errors.Is(err, ErrInvalidSource) {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(target(t, "codex").VersionArgs, []string{"--version"}) {
		t.Fatal("metadata fetch mutated declaration")
	}
}
