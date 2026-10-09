package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/pflag"
)

const (
	webDAVDeliveryCLIBodyCanary       = "PRIVATE_WEBDAV_DELIVERY_SOURCE_CANARY"
	webDAVDeliveryCLICredentialCanary = "WEBDAV_CLI_CREDENTIAL_SECRET_CANARY"
	webDAVDeliveryCLIEnvironmentKey   = "WEBDAV_CLI_FIXTURE_CREDENTIAL"
	webDAVDeliveryCLIUsername         = "dav-cli-fixture-user"
)

type webDAVDeliveryCLIFile struct {
	raw  []byte
	etag string
}

type webDAVDeliveryCLIFixture struct {
	server                  *httptest.Server
	root, support, input    string
	request                 collabsync.WebDAVDeliveryRequest
	mu                      sync.Mutex
	files                   map[string]webDAVDeliveryCLIFile
	requests, mutations     int
	lastIfMatch, lastIfNone string
	methods                 []string
}

func newWebDAVDeliveryCLIFixture(t *testing.T) *webDAVDeliveryCLIFixture {
	t.Helper()
	f := &webDAVDeliveryCLIFixture{root: t.TempDir(), files: map[string]webDAVDeliveryCLIFile{}}
	f.support, f.input = filepath.Join(f.root, "support"), filepath.Join(f.root, "request.json")
	f.server = httptest.NewTLSServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	oldClient := http.DefaultClient
	http.DefaultClient = f.server.Client()
	t.Cleanup(func() { http.DefaultClient = oldClient })
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_LANG", "en")
	t.Setenv(webDAVDeliveryCLIEnvironmentKey, `{"username":"`+webDAVDeliveryCLIUsername+`","password":"`+webDAVDeliveryCLICredentialCanary+`"}`)
	f.request = collabsync.WebDAVDeliveryRequest{
		SchemaVersion: 1, BindingID: "webdav-cli-delivery", Account: "fixture-account", Profile: "fixture-profile",
		Collection: f.server.URL + "/dav/", CredentialReference: webDAVDeliveryCLIEnvironmentKey,
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "fixture-dav-comment", Revision: "fixture-r1", Body: webDAVDeliveryCLIBodyCanary + " **Markdown** λ.\r\n[[reference]].\n\n",
			Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "fixture-project", ObjectID: "fixture-project"}, Visibility: collabsync.VisibilityProject,
			Attachments: []collabsync.AttachmentRef{{ID: "fixture-reference", Name: "fixture.txt", Digest: "sha256:fixture-reference"}}, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}},
		Operation: collabsync.OperationCreate, Acknowledged: true,
	}
	writeCollaborationBindingSetupJSON(t, f.input, f.request)
	return f
}

// The permissive fixture counts actual conditional HTTP mutations, rather
// than inferred state. Only the exact explicitly configured Basic account
// can read/list/write; ignored headers would produce a detectable overwrite.
func (f *webDAVDeliveryCLIFixture) serveHTTP(w http.ResponseWriter, request *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	f.methods = append(f.methods, request.Method)
	username, password, authenticated := request.BasicAuth()
	if !authenticated || username != webDAVDeliveryCLIUsername || password != webDAVDeliveryCLICredentialCanary {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, webDAVDeliveryCLICredentialCanary)
		return
	}
	if request.Method == "PROPFIND" && request.URL.Path == "/dav/" {
		if request.Header.Get("Depth") != "1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<d:multistatus xmlns:d="DAV:">`+webDAVDeliveryCLIListingResponse("/dav/", "", true))
		for name, file := range f.files {
			_, _ = io.WriteString(w, webDAVDeliveryCLIListingResponse("/dav/"+name, file.etag, false))
		}
		_, _ = io.WriteString(w, `</d:multistatus>`)
		return
	}
	name := strings.TrimPrefix(request.URL.Path, "/dav/")
	if request.URL.Path != "/dav/"+name || !strings.HasPrefix(name, "webdav-") || !strings.HasSuffix(name, ".md") || strings.Contains(name, "/") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	file, exists := f.files[name]
	switch request.Method {
	case http.MethodGet:
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", file.etag)
		_, _ = w.Write(file.raw)
	case http.MethodPut:
		f.lastIfMatch, f.lastIfNone = request.Header.Get("If-Match"), request.Header.Get("If-None-Match")
		if f.lastIfNone == "*" && exists || f.lastIfMatch != "" && (!exists || f.lastIfMatch != file.etag) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(request.Body, (2<<20)+1))
		if err != nil || len(raw) > 2<<20 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.mutations++
		file = webDAVDeliveryCLIFile{raw: raw, etag: fmt.Sprintf(`"cli-v%d"`, f.mutations)}
		f.files[name] = file
		w.Header().Set("ETag", file.etag)
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func webDAVDeliveryCLIListingResponse(href, etag string, collection bool) string {
	var escapedHref, escapedETag bytes.Buffer
	_ = xml.EscapeText(&escapedHref, []byte(href))
	_ = xml.EscapeText(&escapedETag, []byte(etag))
	kind := ""
	if collection {
		kind = `<d:collection/>`
	}
	return `<d:response><d:href>` + escapedHref.String() + `</d:href><d:propstat><d:prop><d:getetag>` + escapedETag.String() + `</d:getetag><d:resourcetype>` + kind + `</d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`
}

func (f *webDAVDeliveryCLIFixture) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests, f.mutations
}

func webDAVDeliveryCLIEnvelope(t *testing.T, output, action, field string) json.RawMessage {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &envelope); err != nil || len(envelope) != 4 || string(envelope["schema_version"]) != "1" || string(envelope["action"]) != fmt.Sprintf("%q", action) || string(envelope["collaboration_sync"]) != "null" || len(envelope[field]) == 0 {
		t.Fatal("WebDAV operation did not return its exact standalone envelope", err)
	}
	if strings.Contains(output, webDAVDeliveryCLICredentialCanary) || strings.Contains(output, webDAVDeliveryCLIUsername) {
		t.Fatal("WebDAV output exposed a resolved credential")
	}
	return envelope[field]
}

func webDAVDeliveryCLIPreview(t *testing.T, input string, extra ...string) collabsync.WebDAVDeliveryPlan {
	t.Helper()
	arguments := append([]string{"sync", "collaboration", "--preview-webdav-delivery", input, "--json"}, extra...)
	code, output := execVerb(t, arguments...)
	if code != 0 {
		t.Fatalf("WebDAV preview failed with exit %d", code)
	}
	var plan collabsync.WebDAVDeliveryPlan
	if err := json.Unmarshal(webDAVDeliveryCLIEnvelope(t, output, "preview", "webdav_delivery_plan"), &plan); err != nil || plan.SchemaVersion != 1 || plan.Digest == "" || !plan.Review.Allowed {
		t.Fatal("WebDAV preview omitted exact review material", err)
	}
	return plan
}

func webDAVDeliveryCLIResult(t *testing.T, output string) collabsync.WebDAVDeliveryResult {
	t.Helper()
	var result collabsync.WebDAVDeliveryResult
	if err := json.Unmarshal(webDAVDeliveryCLIEnvelope(t, output, "apply", "webdav_delivery"), &result); err != nil || result.SchemaVersion != 1 || result.OperationID == "" || result.BindingID == "" || result.State != collabsync.DeliveryDone || result.RemoteRevision == "" {
		t.Fatal("WebDAV apply omitted content-free delivery identity", err)
	}
	if strings.Contains(output, webDAVDeliveryCLIBodyCanary) || strings.Contains(output, "fixture.txt") {
		t.Fatal("WebDAV delivery exposed source content or attachment details")
	}
	return result
}

func TestCollaborationWebDAVDeliveryEnvironmentCredentialExactAndBounded(t *testing.T) {
	reference := collabsync.CredentialReference{Profile: "fixture-profile", Reference: webDAVDeliveryCLIEnvironmentKey}
	valid := `{"username":"fixture-user","password":"` + webDAVDeliveryCLICredentialCanary + `"}`
	t.Setenv(webDAVDeliveryCLIEnvironmentKey, valid)
	credential, err := resolveWebDAVDeliveryEnvironmentCredential(context.Background(), reference)
	if err != nil || credential.Username != "fixture-user" || credential.Password != webDAVDeliveryCLICredentialCanary {
		t.Fatal("exact explicitly referenced credential was not delivered")
	}
	t.Setenv(webDAVDeliveryCLIEnvironmentKey, `{"username":"fixture-user","password":"prefix\ud83d\ude42 suffix"}`)
	credential, err = resolveWebDAVDeliveryEnvironmentCredential(context.Background(), reference)
	if err != nil || credential.Password != "prefix🙂 suffix" {
		t.Fatal("valid Unicode escapes or exact password whitespace were lost")
	}
	for _, control := range []struct {
		name, input string
	}{
		{"duplicate", `{"username":"fixture-user","password":"first","password":"` + webDAVDeliveryCLICredentialCanary + `"}`},
		{"escaped duplicate", `{"username":"fixture-user","password":"first","\u0070assword":"` + webDAVDeliveryCLICredentialCanary + `"}`},
		{"unknown", `{"username":"fixture-user","password":"value","token":"` + webDAVDeliveryCLICredentialCanary + `"}`},
		{"case alias", `{"Username":"fixture-user","password":"` + webDAVDeliveryCLICredentialCanary + `"}`},
		{"case collision", `{"username":"fixture-user","password":"first","Password":"` + webDAVDeliveryCLICredentialCanary + `"}`},
		{"missing username", `{"password":"` + webDAVDeliveryCLICredentialCanary + `"}`},
		{"missing password", `{"username":"fixture-user"}`},
		{"null password", `{"username":"fixture-user","password":null}`},
		{"nonstring", `{"username":"fixture-user","password":1}`},
		{"empty", `{"username":"fixture-user","password":""}`},
		{"username colon", `{"username":"fixture:user","password":"value"}`},
		{"username newline", `{"username":"fixture\nuser","password":"value"}`},
		{"password control", `{"username":"fixture-user","password":"value\u0000"}`},
		{"malformed escape", `{"username":"fixture-user","password":"\ud800"}`},
		{"trailing object", valid + ` {"password":"` + webDAVDeliveryCLICredentialCanary + `"}`},
		{"nonobject", `[]`},
		{"oversized", `{"username":"fixture-user","password":"` + strings.Repeat("x", webDAVDeliveryCredentialInputLimit) + `"}`},
		{"invalid UTF8", string([]byte{'{', '"', 'x', '"', ':', '"', 0xff, '"', '}'})},
	} {
		t.Run(control.name, func(t *testing.T) {
			t.Setenv(webDAVDeliveryCLIEnvironmentKey, control.input)
			credential, err := resolveWebDAVDeliveryEnvironmentCredential(context.Background(), reference)
			if err == nil || err.Error() != "webdav_environment_credential_unavailable" || credential != (collabsync.WebDAVCredential{}) {
				t.Fatal("malformed credentials were accepted or exposed in a diagnostic")
			}
		})
	}
	for _, control := range []struct {
		name string
		ref  collabsync.CredentialReference
	}{
		{"missing Profile", collabsync.CredentialReference{Reference: webDAVDeliveryCLIEnvironmentKey}},
		{"padded Profile", collabsync.CredentialReference{Profile: " fixture-profile", Reference: webDAVDeliveryCLIEnvironmentKey}},
		{"control Profile", collabsync.CredentialReference{Profile: "fixture\nprofile", Reference: webDAVDeliveryCLIEnvironmentKey}},
		{"lowercase reference", collabsync.CredentialReference{Profile: "fixture-profile", Reference: "webdav_cli_fixture"}},
		{"digit first", collabsync.CredentialReference{Profile: "fixture-profile", Reference: "1DAV_CREDENTIAL"}},
		{"keychain", collabsync.CredentialReference{Profile: "fixture-profile", Reference: "keychain:fixture"}},
		{"missing reference", collabsync.CredentialReference{Profile: "fixture-profile"}},
		{"oversized reference", collabsync.CredentialReference{Profile: "fixture-profile", Reference: strings.Repeat("A", 129)}},
	} {
		t.Run(control.name, func(t *testing.T) {
			credential, err := resolveWebDAVDeliveryEnvironmentCredential(context.Background(), control.ref)
			if err == nil || err.Error() != "webdav_environment_credential_unavailable" || credential != (collabsync.WebDAVCredential{}) {
				t.Fatal("invalid logical Profile/environment reference reached credential delivery")
			}
		})
	}
	t.Setenv(webDAVDeliveryCLIEnvironmentKey, valid)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if credential, err := resolveWebDAVDeliveryEnvironmentCredential(cancelled, reference); err == nil || credential != (collabsync.WebDAVCredential{}) {
		t.Fatal("cancelled resolution delivered credentials")
	}
}

func TestCollaborationWebDAVDeliveryPreviewFileStdinNoCredentialsHTTPOrState(t *testing.T) {
	f := newWebDAVDeliveryCLIFixture(t)
	// This cannot resolve successfully. Preview must still return the same
	// exact plan, and the callable TLS fixture must see zero HTTP requests.
	t.Setenv(webDAVDeliveryCLIEnvironmentKey, webDAVDeliveryCLICredentialCanary)
	before := collaborationBindingSetupTree(t, f.root)
	plan := webDAVDeliveryCLIPreview(t, f.input, "--dry-run")
	if plan.Request.Source.Body != f.request.Source.Body || plan.Request.Collection != f.request.Collection || plan.Request.CredentialReference != webDAVDeliveryCLIEnvironmentKey || plan.Binding.Provider != collabsync.WebDAVManagedFilesProvider || len(plan.Disclosures) == 0 {
		t.Fatal("preview lost selected destination, reference, private content or limits")
	}
	raw, err := os.ReadFile(f.input)
	if err != nil {
		t.Fatal(err)
	}
	withGateStdin(t, string(raw), func() {
		fromStdin := webDAVDeliveryCLIPreview(t, "-", "--dry-run=false")
		if !reflect.DeepEqual(plan, fromStdin) {
			t.Fatal("file/stdin review changed approval identity")
		}
	})
	code, output := execVerb(t, "sync", "collaboration", "--preview-webdav-delivery", f.input, "--json=false")
	if code != 0 || !strings.Contains(output, plan.Digest) || strings.Contains(output, webDAVDeliveryCLIBodyCanary) || strings.Contains(output, webDAVDeliveryCLICredentialCanary) {
		t.Fatal("plain review omitted approval or exposed source/credentials")
	}
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 {
		t.Fatal("preview reached HTTP")
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestCollaborationWebDAVDeliveryStrictInputAndPlansRefuseBeforeHTTPOrState(t *testing.T) {
	f := newWebDAVDeliveryCLIFixture(t)
	plan := webDAVDeliveryCLIPreview(t, f.input)
	planPath := filepath.Join(f.root, "plan.json")
	planRaw := writeCollaborationBindingSetupJSON(t, planPath, plan)
	requestRaw, err := os.ReadFile(f.input)
	if err != nil {
		t.Fatal(err)
	}
	for _, selected := range []struct {
		flag, path string
		raw        []byte
	}{
		{"preview-webdav-delivery", f.input, requestRaw},
		{"apply-webdav-delivery", planPath, planRaw},
	} {
		for _, control := range []struct {
			name string
			raw  []byte
		}{
			{"duplicate", bytes.Replace(selected.raw, []byte(`"account":`), []byte(`"account":"`+webDAVDeliveryCLICredentialCanary+`","account":`), 1)},
			{"escaped duplicate", bytes.Replace(selected.raw, []byte(`"account":`), []byte(`"\u0061ccount":"`+webDAVDeliveryCLICredentialCanary+`","account":`), 1)},
			{"unknown", append([]byte(`{"unknown":"`+webDAVDeliveryCLICredentialCanary+`",`), selected.raw[1:]...)},
			{"case alias", bytes.Replace(selected.raw, []byte(`"profile"`), []byte(`"Profile"`), 1)},
			{"source case alias", bytes.Replace(selected.raw, []byte(`"body"`), []byte(`"Body"`), 1)},
			{"trailing", append(append([]byte{}, selected.raw...), []byte(` {"secret":"`+webDAVDeliveryCLICredentialCanary+`"}`)...)},
		} {
			t.Run(selected.flag+"/"+control.name, func(t *testing.T) {
				if bytes.Equal(control.raw, selected.raw) {
					t.Fatal("strict input control did not reach its intended malformed input")
				}
				if err := os.WriteFile(selected.path, control.raw, 0o600); err != nil {
					t.Fatal(err)
				}
				before := collaborationBindingSetupTree(t, f.root)
				for _, stdin := range []bool{false, true} {
					invoke := func() {
						input := selected.path
						if stdin {
							input = "-"
						}
						arguments := []string{"sync", "collaboration", "--" + selected.flag, input, "--json"}
						if selected.flag == "apply-webdav-delivery" {
							arguments = append(arguments, "--approve-digest", plan.Digest)
						}
						code, output := execVerb(t, arguments...)
						if code != 1 || !strings.HasPrefix(output, "commandem:") || strings.Contains(output, webDAVDeliveryCLICredentialCanary) || strings.Contains(output, f.request.Collection) || strings.Contains(output, `"webdav_delivery"`) {
							t.Fatal("strict private input returned content or success")
						}
					}
					if stdin {
						withGateStdin(t, string(control.raw), invoke)
					} else {
						invoke()
					}
					assertCollaborationBindingSetupTree(t, f.root, before)
				}
			})
		}
	}
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 {
		t.Fatal("strict input refusal reached HTTP")
	}
}

func TestCollaborationWebDAVDeliveryChangedFlagsRefuseBeforeInputHTTPOrState(t *testing.T) {
	f := newWebDAVDeliveryCLIFixture(t)
	cmd, _, err := newRootCmd().Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	for _, selected := range []string{"preview-webdav-delivery", "apply-webdav-delivery", "pull-webdav-binding", "retry-webdav-delivery"} {
		cmd.Flags().VisitAll(func(flag *pflag.Flag) {
			if flag.Name == selected || flag.Name == "json" || (flag.Name == "dry-run" && selected == "preview-webdav-delivery") || (flag.Name == "approve-digest" && selected == "apply-webdav-delivery") {
				return
			}
			t.Run(selected+"/"+flag.Name, func(t *testing.T) {
				value := ""
				if flag.Value.Type() == "bool" {
					value = "false"
				} else if flag.Value.Type() != "string" {
					t.Fatalf("uncovered sync flag type %s", flag.Value.Type())
				}
				before := collaborationBindingSetupTree(t, f.root)
				arguments := []string{"sync", "collaboration", "--" + selected, filepath.Join(f.root, "ABSENT_PRIVATE_INPUT"), "--" + flag.Name + "=" + value, "--json"}
				if selected == "apply-webdav-delivery" {
					arguments = append(arguments, "--approve-digest=fixture")
				}
				code, output := execVerb(t, arguments...)
				if code != 2 || !strings.HasPrefix(output, "commandem:") || strings.Contains(output, "ABSENT_PRIVATE_INPUT") || strings.Contains(output, "cannot open") {
					t.Fatal("incompatible explicitly supplied flag reached private input/state")
				}
				assertCollaborationBindingSetupTree(t, f.root, before)
			})
		})
	}
	for _, arguments := range [][]string{
		{"sync", "planning", "--preview-webdav-delivery", f.input},
		{"sync", "collaboration", "extra", "--preview-webdav-delivery", f.input},
		{"sync", "collaboration", "--preview-webdav-delivery="},
		{"sync", "collaboration", "--apply-webdav-delivery", f.input},
		{"sync", "collaboration", "--apply-webdav-delivery", f.input, "--approve-digest=", "--json"},
		{"sync", "collaboration", "--apply-webdav-delivery", f.input, "--approve-digest=fixture", "--dry-run=false"},
		{"sync", "collaboration", "--pull-webdav-binding="},
		{"sync", "collaboration", "--retry-webdav-delivery="},
		{"sync", "collaboration", "--retry-webdav-delivery", "fixture", "--dry-run=false"},
	} {
		before := collaborationBindingSetupTree(t, f.root)
		code, output := execVerb(t, arguments...)
		if code != 2 || !strings.HasPrefix(output, "commandem:") {
			t.Fatal("invalid operation arguments reached delivery")
		}
		assertCollaborationBindingSetupTree(t, f.root, before)
	}
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 {
		t.Fatal("flag refusal reached HTTP")
	}
}

func TestCollaborationWebDAVDeliveryWrongApprovalRefusesBeforeHTTPOrState(t *testing.T) {
	f := newWebDAVDeliveryCLIFixture(t)
	plan := webDAVDeliveryCLIPreview(t, f.input)
	path := filepath.Join(f.root, "plan.json")
	writeCollaborationBindingSetupJSON(t, path, plan)
	before := collaborationBindingSetupTree(t, f.root)
	code, output := execVerb(t, "sync", "collaboration", "--apply-webdav-delivery", path, "--approve-digest", "sha256:"+strings.Repeat("0", 64), "--json")
	if code != 1 || !strings.HasPrefix(output, "commandem:") || strings.Contains(output, webDAVDeliveryCLIBodyCanary) || strings.Contains(output, webDAVDeliveryCLICredentialCanary) || strings.Contains(output, `"webdav_delivery"`) {
		t.Fatal("wrong approval returned content or delivery success")
	}
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 {
		t.Fatal("wrong approval reached HTTP")
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestCollaborationWebDAVDeliveryCredentialReferencesRefuseBeforeHTTPOrState(t *testing.T) {
	f := newWebDAVDeliveryCLIFixture(t)
	plan := webDAVDeliveryCLIPreview(t, f.input)
	planPath := filepath.Join(f.root, "plan.json")
	for _, reference := range []string{"", "webdav_fixture", "1DAV_FIXTURE", "keychain:fixture", `{"password":"` + webDAVDeliveryCLICredentialCanary + `"}`, strings.Repeat("A", 129)} {
		request := f.request
		request.CredentialReference = reference
		writeCollaborationBindingSetupJSON(t, f.input, request)
		modifiedPlan := plan
		modifiedPlan.Request.CredentialReference = reference
		writeCollaborationBindingSetupJSON(t, planPath, modifiedPlan)
		before := collaborationBindingSetupTree(t, f.root)
		for _, arguments := range [][]string{
			{"sync", "collaboration", "--preview-webdav-delivery", f.input, "--json"},
			{"sync", "collaboration", "--apply-webdav-delivery", planPath, "--approve-digest", plan.Digest, "--json"},
		} {
			code, output := execVerb(t, arguments...)
			if code != 1 || !strings.Contains(output, "uppercase environment-variable reference") || strings.Contains(output, webDAVDeliveryCLICredentialCanary) || strings.Contains(output, `"webdav_delivery_plan"`) {
				t.Fatal("invalid CLI credential reference returned allowed review or exposed imported values")
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		}
	}
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 {
		t.Fatal("invalid CLI credential reference reached HTTP")
	}
}

func TestCollaborationWebDAVDeliveryCredentialFailuresSuppressResolvedValuesAndProviderBody(t *testing.T) {
	for _, control := range []struct {
		name, credential string
		wantRequests     int
	}{
		{"malformed environment", `{"username":"fixture-user","password":"first","password":"` + webDAVDeliveryCLICredentialCanary + `"}`, 0},
		{"provider authentication refusal", `{"username":"` + webDAVDeliveryCLIUsername + `","password":"WRONG_` + webDAVDeliveryCLICredentialCanary + `"}`, 1},
	} {
		t.Run(control.name, func(t *testing.T) {
			f := newWebDAVDeliveryCLIFixture(t)
			plan := webDAVDeliveryCLIPreview(t, f.input)
			path := filepath.Join(f.root, "plan.json")
			writeCollaborationBindingSetupJSON(t, path, plan)
			t.Setenv(webDAVDeliveryCLIEnvironmentKey, control.credential)
			code, output := execVerb(t, "sync", "collaboration", "--apply-webdav-delivery", path, "--approve-digest", plan.Digest, "--json")
			if code != 1 || !strings.HasPrefix(output, "commandem:") || strings.Contains(output, webDAVDeliveryCLICredentialCanary) || strings.Contains(output, webDAVDeliveryCLIUsername) || strings.Contains(output, webDAVDeliveryCLIBodyCanary) || strings.Contains(output, f.server.URL) {
				t.Fatal("credential/provider refusal exposed imported secrets, content or URL")
			}
			if requests, mutations := f.counts(); requests != control.wantRequests || mutations != 0 {
				t.Fatal("credential refusal did not deliver its intended resolver/HTTP condition")
			}
			for _, witness := range collaborationBindingSetupTree(t, f.support) {
				if strings.Contains(witness.Bytes, webDAVDeliveryCLICredentialCanary) || strings.Contains(witness.Bytes, webDAVDeliveryCLIUsername) {
					t.Fatal("failed delivery retained resolved credential material")
				}
			}
		})
	}
}

func TestCollaborationWebDAVDeliveryActualTLSApplyReplayPullAndCompletedRetry(t *testing.T) {
	for _, input := range []string{"file", "stdin", "pretty-file"} {
		t.Run(input, func(t *testing.T) {
			f := newWebDAVDeliveryCLIFixture(t)
			plan := webDAVDeliveryCLIPreview(t, f.input)
			planPath := filepath.Join(f.root, "plan.json")
			raw := writeCollaborationBindingSetupJSON(t, planPath, plan)
			if input == "pretty-file" {
				var err error
				raw, err = json.MarshalIndent(plan, "", "  ")
				if err != nil || os.WriteFile(planPath, raw, 0o600) != nil {
					t.Fatal("pretty review fixture could not be delivered")
				}
			}
			var code int
			var output string
			invoke := func(path string) {
				code, output = execVerb(t, "sync", "collaboration", "--apply-webdav-delivery", path, "--approve-digest", plan.Digest, "--json")
			}
			if input == "stdin" {
				withGateStdin(t, string(raw), func() { invoke("-") })
			} else {
				invoke(planPath)
			}
			if code != 0 {
				t.Fatalf("actual TLS apply failed with exit %d", code)
			}
			first := webDAVDeliveryCLIResult(t, output)
			if !first.Created || first.BindingID != f.request.BindingID || first.ReviewDigest != plan.Digest {
				t.Fatal("apply lost exact approval identity")
			}
			f.mu.Lock()
			if f.mutations != 1 || len(f.files) != 1 || f.lastIfNone != "*" || f.lastIfMatch != "" {
				f.mu.Unlock()
				t.Fatal("real TLS server did not receive one conditional create")
			}
			for _, file := range f.files {
				if !bytes.Contains(file.raw, []byte(f.request.Source.Body)) || !bytes.Contains(file.raw, []byte("fixture-reference")) {
					f.mu.Unlock()
					t.Fatal("remote managed document lost portable body/reference bytes")
				}
			}
			f.mu.Unlock()
			beforeRequests, _ := f.counts()
			// Completed replay and retry must succeed when the explicitly named
			// environment value no longer supplies a usable credential.
			t.Setenv(webDAVDeliveryCLIEnvironmentKey, "")
			invoke(planPath)
			if code != 0 {
				t.Fatal("completed replay required credentials or HTTP")
			}
			replay := webDAVDeliveryCLIResult(t, output)
			if replay.Created || replay.OperationID != first.OperationID || replay.RemoteRevision != first.RemoteRevision {
				t.Fatal("completed replay changed logical delivery")
			}
			code, output = execVerb(t, "sync", "collaboration", "--retry-webdav-delivery", first.OperationID, "--json")
			if code != 0 {
				t.Fatal("completed retry required credentials or HTTP")
			}
			retry := webDAVDeliveryCLIResult(t, output)
			if retry.OperationID != first.OperationID || retry.RemoteRevision != first.RemoteRevision {
				t.Fatal("completed retry changed original delivery identity")
			}
			if requests, mutations := f.counts(); requests != beforeRequests || mutations != 1 {
				t.Fatal("completed replay/retry sent HTTP or duplicated remote mutation")
			}
			t.Setenv(webDAVDeliveryCLIEnvironmentKey, `{"username":"`+webDAVDeliveryCLIUsername+`","password":"`+webDAVDeliveryCLICredentialCanary+`"}`)
			for index, expectedCount := range []int{1, 0} {
				code, output = execVerb(t, "sync", "collaboration", "--pull-webdav-binding", first.BindingID, "--json")
				if code != 0 {
					t.Fatalf("saved TLS pull %d failed", index)
				}
				var observation collaborationWebDAVPullResult
				if err := json.Unmarshal(webDAVDeliveryCLIEnvelope(t, output, "apply", "webdav_pull"), &observation); err != nil || observation.BindingID != first.BindingID || observation.EventCount != expectedCount || strings.Contains(output, webDAVDeliveryCLIBodyCanary) {
					t.Fatal("saved pull leaked content or lost deduplicated observation count", err)
				}
			}
			for _, witness := range collaborationBindingSetupTree(t, f.support) {
				if strings.Contains(witness.Bytes, webDAVDeliveryCLICredentialCanary) || strings.Contains(witness.Bytes, webDAVDeliveryCLIUsername) {
					t.Fatal("saved state retained resolved credentials")
				}
			}
			code, output = execVerb(t, "sync", "collaboration", "--retry-webdav-delivery", first.OperationID, "--json=false")
			if code != 0 || !strings.Contains(output, first.OperationID) || strings.Contains(output, webDAVDeliveryCLIBodyCanary) || strings.Contains(output, webDAVDeliveryCLICredentialCanary) {
				t.Fatal("plain retry result exposed private content or lost operation identity")
			}
		})
	}
}
