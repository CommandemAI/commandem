package collabsync

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	webDAVHTTPTestName     = "webdav-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.md"
	webDAVHTTPTestUsername = "dav-fixture-user"
	webDAVHTTPTestPassword = "DAV_FIXTURE_PASSWORD_CANARY"
)

type webDAVHTTPTestFile struct {
	raw  []byte
	etag string
}

type webDAVHTTPTestFixture struct {
	server *httptest.Server
	mu     sync.Mutex
	files  map[string]webDAVHTTPTestFile

	requests       int
	mutations      int
	version        int
	races          bool
	lastIfMatch    string
	lastIfNone     string
	lastDepth      string
	credentialRefs []CredentialReference
}

func newWebDAVHTTPTestFixture(t *testing.T) *webDAVHTTPTestFixture {
	t.Helper()
	fixture := &webDAVHTTPTestFixture{files: map[string]webDAVHTTPTestFile{}}
	fixture.server = httptest.NewTLSServer(http.HandlerFunc(fixture.serveHTTP))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (fixture *webDAVHTTPTestFixture) config() WebDAVManagedFilesConfig {
	reference := CredentialReference{Profile: "dav-fixture-profile", Reference: "DAV_FIXTURE_REFERENCE"}
	return WebDAVManagedFilesConfig{
		Connection: ConnectionRef{Provider: WebDAVManagedFilesProvider, Account: "dav-fixture-account", Profile: reference.Profile, Endpoint: fixture.server.URL + "/dav/"},
		Collection: fixture.server.URL + "/dav/",
		Credential: reference,
		Client:     fixture.server.Client(),
		ResolveCredential: func(_ context.Context, received CredentialReference) (WebDAVCredential, error) {
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			fixture.credentialRefs = append(fixture.credentialRefs, received)
			return WebDAVCredential{Username: webDAVHTTPTestUsername, Password: webDAVHTTPTestPassword}, nil
		},
	}
}

func newWebDAVHTTPTestTransport(t *testing.T, config WebDAVManagedFilesConfig) *webDAVHTTP {
	t.Helper()
	transport, err := newWebDAVHTTP(config)
	if err != nil {
		t.Fatalf("construct isolated DAV transport: %v", err)
	}
	return transport
}

func (fixture *webDAVHTTPTestFixture) serveHTTP(w http.ResponseWriter, request *http.Request) {
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	fixture.requests++
	username, password, authenticated := request.BasicAuth()
	if !authenticated || username != webDAVHTTPTestUsername || password != webDAVHTTPTestPassword {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if request.URL.Path == "/dav/" && request.Method == "PROPFIND" {
		fixture.lastDepth = request.Header.Get("Depth")
		if fixture.lastDepth != "1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		var listing strings.Builder
		listing.WriteString(`<d:multistatus xmlns:d="DAV:">`)
		listing.WriteString(webDAVHTTPTestListingResponse("/dav/", "", true))
		for name, file := range fixture.files {
			listing.WriteString(webDAVHTTPTestListingResponse("/dav/"+name, file.etag, false))
		}
		listing.WriteString(`</d:multistatus>`)
		_, _ = io.WriteString(w, listing.String())
		return
	}
	name := strings.TrimPrefix(request.URL.Path, "/dav/")
	if request.URL.Path != "/dav/"+name || !validWebDAVName(name) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	file, exists := fixture.files[name]
	switch request.Method {
	case http.MethodGet:
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", file.etag)
		_, _ = w.Write(file.raw)
	case http.MethodPut:
		if fixture.races {
			fixture.races = false
			fixture.version++
			file = webDAVHTTPTestFile{raw: []byte("external-winner"), etag: fmt.Sprintf(`"v%d"`, fixture.version)}
			fixture.files[name] = file
			exists = true
		}
		fixture.lastIfMatch = request.Header.Get("If-Match")
		fixture.lastIfNone = request.Header.Get("If-None-Match")
		if fixture.lastIfNone == "*" && exists || fixture.lastIfMatch != "" && (!exists || fixture.lastIfMatch != file.etag) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		// Intentionally permissive when conditional headers are omitted. The
		// unsafe control must overwrite, otherwise the race instrument cannot
		// distinguish protection provided by the real transport.
		raw, err := io.ReadAll(request.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fixture.version++
		file = webDAVHTTPTestFile{raw: raw, etag: fmt.Sprintf(`"v%d"`, fixture.version)}
		fixture.files[name] = file
		fixture.mutations++
		w.Header().Set("ETag", file.etag)
		if exists {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func webDAVHTTPTestListingResponse(href, etag string, collection bool) string {
	var escapedHref, escapedETag bytes.Buffer
	_ = xml.EscapeText(&escapedHref, []byte(href))
	_ = xml.EscapeText(&escapedETag, []byte(etag))
	typeValue := ""
	if collection {
		typeValue = `<d:collection/>`
	}
	return `<d:response><d:href>` + escapedHref.String() + `</d:href><d:propstat><d:prop><d:getetag>` + escapedETag.String() + `</d:getetag><d:resourcetype>` + typeValue + `</d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`
}

func webDAVHTTPTestError(t *testing.T, err error, kind FailureKind, code string) {
	t.Helper()
	var delivery *DeliveryError
	if !errors.As(err, &delivery) || delivery.Kind != kind || delivery.Code != code {
		t.Fatalf("expected bounded delivery failure %s/%s", kind, code)
	}
	for _, canary := range []string{"RESPONSE_BODY_CANARY", "TRANSPORT_ERROR_CANARY", "RESOLVER_ERROR_CANARY", webDAVHTTPTestPassword, "https://", "/dav/"} {
		if strings.Contains(err.Error(), canary) {
			t.Fatal("DAV failure exposed provider or credential content")
		}
	}
}

func TestWebDAVHTTPConditionalTLSRoundTrip(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	config := fixture.config()
	transport := newWebDAVHTTPTestTransport(t, config)
	ctx := context.Background()
	if raw, etag, exists, err := transport.get(ctx, webDAVHTTPTestName); err != nil || exists || raw != nil || etag != "" {
		t.Fatal("missing object was not represented as absent")
	}
	original := []byte("# Portable Markdown\r\n\nBody with unicode: λ.\n---\n")
	firstETag, err := transport.put(ctx, webDAVHTTPTestName, original, "")
	if err != nil || !validWebDAVETag(firstETag) {
		t.Fatal("conditional TLS create failed")
	}
	fixture.mu.Lock()
	if fixture.lastIfMatch != "" || fixture.lastIfNone != "*" {
		t.Error("create did not use only If-None-Match: *")
	}
	fixture.mu.Unlock()
	raw, readETag, exists, err := transport.get(ctx, webDAVHTTPTestName)
	if err != nil || !exists || readETag != firstETag || !bytes.Equal(raw, original) {
		t.Fatal("TLS GET changed Markdown or entity identity")
	}
	replacement := []byte("Edited Markdown\n")
	secondETag, err := transport.put(ctx, webDAVHTTPTestName, replacement, firstETag)
	if err != nil || secondETag == firstETag {
		t.Fatal("conditional replacement failed")
	}
	fixture.mu.Lock()
	if fixture.lastIfMatch != firstETag || fixture.lastIfNone != "" {
		t.Error("replace did not use only the exact If-Match")
	}
	fixture.mu.Unlock()
	_, err = transport.put(ctx, webDAVHTTPTestName, []byte("stale"), firstETag)
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_precondition_failed")
	_, err = transport.put(ctx, webDAVHTTPTestName, []byte("duplicate create"), "")
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_precondition_failed")
	resources, err := transport.list(ctx)
	if err != nil || len(resources) != 1 || resources[0].Name != webDAVHTTPTestName || resources[0].ETag != secondETag {
		t.Fatal("flat DAV listing did not preserve the managed object")
	}
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.mutations != 2 || fixture.lastDepth != "1" || len(fixture.credentialRefs) != fixture.requests {
		t.Fatal("request, mutation, Depth, or credential-resolution evidence differs")
	}
	for _, reference := range fixture.credentialRefs {
		if reference != config.Credential {
			t.Fatal("a request resolved a different credential reference")
		}
	}
}

func TestWebDAVHTTPRaceInstrumentDiscriminates(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	transport := newWebDAVHTTPTestTransport(t, fixture.config())
	ctx := context.Background()
	baseline, err := transport.put(ctx, webDAVHTTPTestName, []byte("baseline"), "")
	if err != nil {
		t.Fatal("seed conditional race fixture")
	}
	fixture.mu.Lock()
	fixture.races = true
	fixture.mu.Unlock()
	_, err = transport.put(ctx, webDAVHTTPTestName, []byte("stale-proposal"), baseline)
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_precondition_failed")
	fixture.mu.Lock()
	if string(fixture.files[webDAVHTTPTestName].raw) != "external-winner" || fixture.mutations != 1 {
		t.Error("conditional transport overwrote the racing winner")
	}
	fixture.races = true
	fixture.mu.Unlock()
	unsafe, err := http.NewRequestWithContext(ctx, http.MethodPut, fixture.server.URL+"/dav/"+webDAVHTTPTestName, strings.NewReader("unsafe-control-overwrite"))
	if err != nil {
		t.Fatal("construct unsafe control")
	}
	unsafe.SetBasicAuth(webDAVHTTPTestUsername, webDAVHTTPTestPassword)
	response, err := fixture.server.Client().Do(unsafe)
	if err != nil {
		t.Fatal("unsafe control did not reach the real fixture")
	}
	response.Body.Close()
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if response.StatusCode != http.StatusNoContent || string(fixture.files[webDAVHTTPTestName].raw) != "unsafe-control-overwrite" || fixture.mutations != 2 {
		t.Fatal("race design is broken: omission of precondition did not overwrite")
	}
}

func TestWebDAVHTTPCanonicalScopeAndValidators(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	config := fixture.config()
	for _, collection := range []string{
		"http://dav.invalid/dav/", "https://dav.invalid/dav", "https://user:password@dav.invalid/dav/",
		"https://dav.invalid/dav/?q=1", "https://dav.invalid/dav/?", "https://dav.invalid/dav/#fragment",
		"https://dav.invalid/dav/../other/", "https://dav.invalid/dav/./", "https://dav.invalid/dav//",
		"https://dav.invalid/dav/%2e%2e/", "https://dav.invalid/dav%20space/", "https://DAV.invalid/dav/",
		"https:///dav/", "https://dav.invalid/dav/\\other/", " https://dav.invalid/dav/",
	} {
		t.Run(collection, func(t *testing.T) {
			invalid := config
			invalid.Collection = collection
			_, err := newWebDAVHTTP(invalid)
			webDAVHTTPTestError(t, err, FailurePermanent, "webdav_invalid_collection")
		})
	}
	for _, value := range []string{`"opaque"`, `""`, `"tag-with-backslash\and,comma"`, `"opaque-λ"`} {
		if !validWebDAVETag(value) {
			t.Error("valid strong entity tag was refused")
		}
	}
	for _, value := range []string{"", `W/"weak"`, "*", `"one", "two"`, `"unterminated`, "\"control\n\"", `"space inside"`, ` "outside"`, `"embedded"quote"`, string([]byte{'"', 0xff, '"'}), `"` + strings.Repeat("a", webDAVHTTPMaxETagBytes) + `"`} {
		if validWebDAVETag(value) {
			t.Error("invalid strong entity tag was accepted")
		}
	}
	for _, name := range []string{"", "note.md", strings.ToUpper(webDAVHTTPTestName), "../" + webDAVHTTPTestName, webDAVHTTPTestName + "/", strings.Replace(webDAVHTTPTestName, "a", "g", 1), "webdav-" + strings.Repeat("a", 63) + ".md"} {
		if validWebDAVName(name) {
			t.Error("unmanaged filename was accepted")
		}
	}
	if !validWebDAVName("webdav-" + strings.Repeat("0123456789abcdef", 4) + ".md") {
		t.Error("managed lowercase SHA-256 filename was refused")
	}
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.requests != 0 || len(fixture.credentialRefs) != 0 {
		t.Fatal("invalid constructor scope touched credentials or HTTP")
	}
}

func TestWebDAVHTTPRejectsInvalidMutationBeforeCredentials(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	transport := newWebDAVHTTPTestTransport(t, fixture.config())
	_, err := transport.put(context.Background(), "../"+webDAVHTTPTestName, nil, "")
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_invalid_name")
	_, err = transport.put(context.Background(), webDAVHTTPTestName, make([]byte, webDAVMaxFileBytes+1), "")
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_artifact_too_large")
	_, err = transport.put(context.Background(), webDAVHTTPTestName, nil, `W/"weak"`)
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_strong_etag_required")
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.requests != 0 || len(fixture.credentialRefs) != 0 {
		t.Fatal("invalid mutation touched credentials or HTTP")
	}
}

func TestWebDAVHTTPListingRequiresNamespacedUnambiguousFlatScope(t *testing.T) {
	valid := webDAVHTTPTestListingResponse("/dav/"+webDAVHTTPTestName, `"list-tag"`, false)
	wrap := func(inner string) string { return `<d:multistatus xmlns:d="DAV:">` + inner + `</d:multistatus>` }
	cases := []struct {
		name, listing, code string
	}{
		{"wrong root namespace", strings.Replace(wrap(valid), `xmlns:d="DAV:"`, `xmlns:d="other:"`, 1), "webdav_invalid_listing"},
		{"foreign response namespace", wrap(strings.Replace(strings.Replace(valid, `<d:response>`, `<x:response xmlns:x="other:">`, 1), `</d:response>`, `</x:response>`, 1)), "webdav_invalid_listing"},
		{"foreign href namespace", wrap(strings.Replace(strings.Replace(valid, `<d:href>`, `<x:href xmlns:x="other:">`, 1), `</d:href>`, `</x:href>`, 1)), "webdav_invalid_listing"},
		{"duplicate href member", wrap(strings.Replace(valid, `</d:href>`, `</d:href><d:href>/dav/ignored.md</d:href>`, 1)), "webdav_invalid_listing"},
		{"duplicate canonical identity", wrap(valid + valid), "webdav_duplicate_listing_identity"},
		{"foreign unmanaged path", wrap(webDAVHTTPTestListingResponse("/other/unmanaged.md", `"tag"`, false)), "webdav_foreign_listing_href"},
		{"foreign unmanaged origin", wrap(webDAVHTTPTestListingResponse("https://foreign.invalid/dav/unmanaged.md", `"tag"`, false)), "webdav_foreign_listing_href"},
		{"protocol relative origin", wrap(webDAVHTTPTestListingResponse("//foreign.invalid/dav/unmanaged.md", `"tag"`, false)), "webdav_foreign_listing_href"},
		{"nested unmanaged path", wrap(webDAVHTTPTestListingResponse("/dav/nested/unmanaged.md", `"tag"`, false)), "webdav_foreign_listing_href"},
		{"escaped traversal", wrap(webDAVHTTPTestListingResponse("/dav/%2e%2e/unmanaged.md", `"tag"`, false)), "webdav_foreign_listing_href"},
		{"literal traversal", wrap(webDAVHTTPTestListingResponse("/dav/../unmanaged.md", `"tag"`, false)), "webdav_foreign_listing_href"},
		{"query", wrap(webDAVHTTPTestListingResponse("/dav/unmanaged.md?token=RESPONSE_BODY_CANARY", `"tag"`, false)), "webdav_foreign_listing_href"},
		{"empty fragment", wrap(webDAVHTTPTestListingResponse("/dav/unmanaged.md#", `"tag"`, false)), "webdav_foreign_listing_href"},
		{"missing etag", wrap(webDAVHTTPTestListingResponse("/dav/"+webDAVHTTPTestName, "", false)), "webdav_strong_etag_required"},
		{"weak etag", wrap(webDAVHTTPTestListingResponse("/dav/"+webDAVHTTPTestName, `W/"weak"`, false)), "webdav_strong_etag_required"},
		{"managed collection", wrap(webDAVHTTPTestListingResponse("/dav/"+webDAVHTTPTestName+"/", `"tag"`, true)), "webdav_invalid_listing"},
		{"duplicate property", wrap(strings.Replace(valid, `</d:getetag>`, `</d:getetag><d:getetag>&quot;other&quot;</d:getetag>`, 1)), "webdav_invalid_listing"},
		{"malformed", `<d:multistatus xmlns:d="DAV:"><d:response>`, "webdav_invalid_listing"},
		{"multiple roots", wrap(valid) + wrap(valid), "webdav_invalid_listing"},
		{"doctype", `<!DOCTYPE x [<!ENTITY y "RESPONSE_BODY_CANARY">]>` + wrap(valid), "webdav_invalid_listing"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fixture := newWebDAVHTTPTestFixture(t)
			config := fixture.config()
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				if request.Method != "PROPFIND" || request.Header.Get("Depth") != "1" {
					t.Error("listing used a different provider request")
				}
				w.WriteHeader(http.StatusMultiStatus)
				_, _ = io.WriteString(w, test.listing)
			}))
			defer server.Close()
			config.Collection, config.Client = server.URL+"/dav/", server.Client()
			transport := newWebDAVHTTPTestTransport(t, config)
			_, err := transport.list(context.Background())
			webDAVHTTPTestError(t, err, FailurePermanent, test.code)
		})
	}
}

func TestWebDAVHTTPListingValidatesIdentityBeforeFiltering(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	transport := newWebDAVHTTPTestTransport(t, fixture.config())
	managed := webDAVHTTPTestListingResponse(fixture.server.URL+"/dav/"+webDAVHTTPTestName, `"tag"`, false)
	unmanaged := webDAVHTTPTestListingResponse("/dav/ordinary.md", "", false)
	root := webDAVHTTPTestListingResponse("/dav/", "", true)
	listing := `<d:multistatus xmlns:d="DAV:">` + root + unmanaged + managed + `</d:multistatus>`
	resources, err := transport.parseListing([]byte(listing))
	if err != nil || len(resources) != 1 || resources[0].Name != webDAVHTTPTestName {
		t.Fatal("valid unmanaged file was not safely filtered from a flat listing")
	}
	duplicateUnmanaged := `<d:multistatus xmlns:d="DAV:">` + unmanaged + unmanaged + `</d:multistatus>`
	_, err = transport.parseListing([]byte(duplicateUnmanaged))
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_duplicate_listing_identity")
	duplicateForms := `<d:multistatus xmlns:d="DAV:">` + managed + webDAVHTTPTestListingResponse("/dav/"+webDAVHTTPTestName, `"tag"`, false) + `</d:multistatus>`
	_, err = transport.parseListing([]byte(duplicateForms))
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_duplicate_listing_identity")
}

func TestWebDAVHTTPListingResourceBound(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	transport := newWebDAVHTTPTestTransport(t, fixture.config())
	var listing strings.Builder
	listing.WriteString(`<d:multistatus xmlns:d="DAV:">`)
	for index := 0; index <= webDAVMaxResources; index++ {
		name := fmt.Sprintf("webdav-%064x.md", index)
		listing.WriteString(webDAVHTTPTestListingResponse("/dav/"+name, `"tag"`, false))
	}
	listing.WriteString(`</d:multistatus>`)
	_, err := transport.parseListing([]byte(listing.String()))
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_resource_limit_exceeded")
}

func TestWebDAVHTTPStatusFailuresAreSanitized(t *testing.T) {
	cases := []struct {
		status int
		kind   FailureKind
		code   string
	}{
		{401, FailurePermanent, "webdav_authentication_failed"},
		{403, FailurePermanent, "webdav_authorization_failed"},
		{412, FailurePermanent, "webdav_precondition_failed"},
		{429, FailureRateLimit, "webdav_rate_limited"},
		{500, FailureTransient, "webdav_server_unavailable"},
		{503, FailureTransient, "webdav_server_unavailable"},
		{301, FailurePermanent, "webdav_redirect_refused"},
		{405, FailurePermanent, "webdav_unexpected_status"},
	}
	for _, test := range cases {
		t.Run(fmt.Sprint(test.status), func(t *testing.T) {
			fixture := newWebDAVHTTPTestFixture(t)
			config := fixture.config()
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", "https://foreign.invalid/RESPONSE_BODY_CANARY")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, "RESPONSE_BODY_CANARY")
			}))
			defer server.Close()
			config.Collection, config.Client = server.URL+"/dav/", server.Client()
			transport := newWebDAVHTTPTestTransport(t, config)
			_, _, _, err := transport.get(context.Background(), webDAVHTTPTestName)
			webDAVHTTPTestError(t, err, test.kind, test.code)
		})
	}
}

func TestWebDAVHTTPRedirectsDisabledWithoutChangingCallerClient(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	config := fixture.config()
	var mu sync.Mutex
	redirectedRequests, originalPolicyCalls := 0, 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Cookie") != "" {
			t.Error("explicit Basic transport inherited ambient cookies")
		}
		if request.URL.Path == "/redirected" {
			mu.Lock()
			redirectedRequests++
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Location", "/redirected")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	config.Collection, config.Client = server.URL+"/dav/", server.Client()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal("construct ambient cookie control")
	}
	collection, err := url.Parse(config.Collection)
	if err != nil {
		t.Fatal("construct ambient cookie scope")
	}
	jar.SetCookies(collection, []*http.Cookie{{Name: "ambient", Value: "COOKIE_CANARY"}})
	config.Client.Jar = jar
	config.Client.Timeout = time.Minute
	config.Client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		originalPolicyCalls++
		return nil
	}
	transport := newWebDAVHTTPTestTransport(t, config)
	_, err = transport.put(context.Background(), webDAVHTTPTestName, []byte("proposal"), "")
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_redirect_refused")
	mu.Lock()
	if redirectedRequests != 0 || originalPolicyCalls != 0 {
		t.Error("provider redirect was followed or caller redirect policy invoked")
	}
	mu.Unlock()
	if config.Client.Timeout != time.Minute || config.Client.CheckRedirect == nil || config.Client.Jar != jar || transport.client.Jar != nil || transport.client.Timeout != webDAVHTTPRequestTimeout {
		t.Fatal("transport changed caller client or failed to bound its clone")
	}
	_ = config.Client.CheckRedirect(nil, nil)
	if originalPolicyCalls != 1 {
		t.Fatal("caller redirect policy was replaced")
	}
}

func TestWebDAVHTTPRequiresStrongResponseETags(t *testing.T) {
	for _, values := range [][]string{nil, {`W/"weak"`}, {`"unclosed`}, {`"one"`, `"two"`}, {string([]byte{'"', 0xff, '"'})}} {
		t.Run(fmt.Sprint(values), func(t *testing.T) {
			fixture := newWebDAVHTTPTestFixture(t)
			config := fixture.config()
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				for _, value := range values {
					w.Header().Add("ETag", value)
				}
				if request.Method == http.MethodPut {
					w.WriteHeader(http.StatusCreated)
				} else {
					_, _ = io.WriteString(w, "body")
				}
			}))
			defer server.Close()
			config.Collection, config.Client = server.URL+"/dav/", server.Client()
			transport := newWebDAVHTTPTestTransport(t, config)
			_, _, _, err := transport.get(context.Background(), webDAVHTTPTestName)
			webDAVHTTPTestError(t, err, FailurePermanent, "webdav_strong_etag_required")
			_, err = transport.put(context.Background(), webDAVHTTPTestName, []byte("body"), "")
			webDAVHTTPTestError(t, err, FailurePermanent, "webdav_strong_etag_required")
		})
	}
}

func TestWebDAVHTTPBoundsResponseBytesAndSanitizesTruncation(t *testing.T) {
	for _, method := range []string{http.MethodGet, "PROPFIND"} {
		for _, chunked := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/chunked=%t", method, chunked), func(t *testing.T) {
				fixture := newWebDAVHTTPTestFixture(t)
				config := fixture.config()
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("ETag", `"tag"`)
					if !chunked {
						w.Header().Set("Content-Length", fmt.Sprint(webDAVMaxFileBytes+1))
					}
					status := http.StatusOK
					if method == "PROPFIND" {
						status = http.StatusMultiStatus
					}
					w.WriteHeader(status)
					if chunked {
						w.(http.Flusher).Flush()
					}
					_, _ = w.Write(bytes.Repeat([]byte("x"), webDAVMaxFileBytes+1))
				}))
				defer server.Close()
				config.Collection, config.Client = server.URL+"/dav/", server.Client()
				transport := newWebDAVHTTPTestTransport(t, config)
				var err error
				if method == http.MethodGet {
					_, _, _, err = transport.get(context.Background(), webDAVHTTPTestName)
				} else {
					_, err = transport.list(context.Background())
				}
				webDAVHTTPTestError(t, err, FailurePermanent, "webdav_response_too_large")
			})
		}
	}
	fixture := newWebDAVHTTPTestFixture(t)
	config := fixture.config()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"tag"`)
		w.Header().Set("Content-Length", "999")
		_, _ = io.WriteString(w, "RESPONSE_BODY_CANARY")
	}))
	defer server.Close()
	config.Collection, config.Client = server.URL+"/dav/", server.Client()
	transport := newWebDAVHTTPTestTransport(t, config)
	_, _, _, err := transport.get(context.Background(), webDAVHTTPTestName)
	webDAVHTTPTestError(t, err, FailureTransient, "webdav_response_read_failed")
}

type webDAVHTTPTestRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip webDAVHTTPTestRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestWebDAVHTTPResolverAndNetworkFailuresAreSanitized(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	config := fixture.config()
	config.ResolveCredential = func(_ context.Context, _ CredentialReference) (WebDAVCredential, error) {
		return WebDAVCredential{}, errors.New("RESOLVER_ERROR_CANARY " + webDAVHTTPTestPassword)
	}
	transport := newWebDAVHTTPTestTransport(t, config)
	_, _, _, err := transport.get(context.Background(), webDAVHTTPTestName)
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_credential_unavailable")
	fixture.mu.Lock()
	if fixture.requests != 0 {
		t.Error("failed credential resolution reached HTTP")
	}
	fixture.mu.Unlock()
	config = fixture.config()
	config.Client = &http.Client{Transport: webDAVHTTPTestRoundTripper(func(request *http.Request) (*http.Response, error) {
		deadline, bounded := request.Context().Deadline()
		if !bounded || time.Until(deadline) > webDAVHTTPRequestTimeout {
			t.Error("request context was not bounded")
		}
		return nil, errors.New("TRANSPORT_ERROR_CANARY " + request.URL.String())
	})}
	transport = newWebDAVHTTPTestTransport(t, config)
	_, _, _, err = transport.get(context.Background(), webDAVHTTPTestName)
	webDAVHTTPTestError(t, err, FailureTransient, "webdav_request_failed")
}

func TestWebDAVHTTPInvalidCredentialScopeAndRevokedAuth(t *testing.T) {
	fixture := newWebDAVHTTPTestFixture(t)
	config := fixture.config()
	for _, change := range []func(*WebDAVManagedFilesConfig){
		func(config *WebDAVManagedFilesConfig) { config.Credential.Profile = "other-profile" },
		func(config *WebDAVManagedFilesConfig) { config.Credential.Reference = "" },
		func(config *WebDAVManagedFilesConfig) { config.ResolveCredential = nil },
	} {
		invalid := config
		change(&invalid)
		_, err := newWebDAVHTTP(invalid)
		webDAVHTTPTestError(t, err, FailurePermanent, "webdav_invalid_credential_reference")
	}
	fixture.mu.Lock()
	if fixture.requests != 0 || len(fixture.credentialRefs) != 0 {
		t.Error("invalid credential configuration touched the server or resolver")
	}
	fixture.mu.Unlock()
	config.ResolveCredential = func(_ context.Context, reference CredentialReference) (WebDAVCredential, error) {
		if reference != config.Credential {
			t.Error("revoked-auth request selected another credential reference")
		}
		return WebDAVCredential{Username: webDAVHTTPTestUsername, Password: "REVOKED_FIXTURE_PASSWORD"}, nil
	}
	transport := newWebDAVHTTPTestTransport(t, config)
	_, err := transport.put(context.Background(), webDAVHTTPTestName, []byte("proposal"), "")
	webDAVHTTPTestError(t, err, FailurePermanent, "webdav_authentication_failed")
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.mutations != 0 || len(fixture.files) != 0 {
		t.Fatal("revoked fixture authentication allowed a mutation")
	}
}
