package e2e

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

const webDAVCredentialEnvironment610 = "LOCAL_DAV_FIXTURE_CREDENTIAL_610"
const webDAVCredentialCanary610 = "LOCAL_DAV_CREDENTIAL_CANARY_610"
const webDAVBodyCanary610 = "PRIVATE_DAV_CLI_BODY_610"

type localDAVFile610 struct {
	raw  []byte
	etag string
}
type localDAVDelivery610 struct {
	c                       *cli
	server                  *httptest.Server
	support, ca, emptyRoots string
	request                 collabsync.WebDAVDeliveryRequest
	mu                      sync.Mutex
	files                   map[string]localDAVFile610
	requests, mutations     int
	lastIfNone, lastIfMatch string
}

func newLocalDAVDelivery610(t *testing.T) *localDAVDelivery610 {
	t.Helper()
	c := newCLI(t)
	f := &localDAVDelivery610{c: c, support: filepath.Join(c.home, "support"), ca: filepath.Join(c.home, "fixture-ca.pem"), emptyRoots: filepath.Join(c.home, "empty-roots"), files: map[string]localDAVFile610{}}
	if err := os.Mkdir(f.emptyRoots, 0700); err != nil {
		t.Fatal(err)
	}
	f.server = httptest.NewUnstartedServer(http.HandlerFunc(f.serveHTTP))
	f.server.Config.ErrorLog = log.New(io.Discard, "", 0)
	f.server.StartTLS()
	t.Cleanup(f.server.Close)
	localAdapterWrite610(t, f.ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.server.Certificate().Raw}))
	f.request = collabsync.WebDAVDeliveryRequest{
		SchemaVersion: 1, BindingID: "local-dav-cli", Account: "fixture-account", Profile: "fixture-profile", Collection: f.server.URL + "/dav/", CredentialReference: webDAVCredentialEnvironment610,
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "dav-comment", Revision: "r1", Body: webDAVBodyCanary610 + " **Markdown** λ.\r\n[[reference]].\n\n",
			Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "fixture-project", ObjectID: "fixture-project"}, Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal},
			Attachments: []collabsync.AttachmentRef{{ID: "attachment-ref", Name: "reference.txt", Digest: "sha256:reference"}}},
		Operation: collabsync.OperationCreate, Acknowledged: true,
	}
	return f
}

func (f *localDAVDelivery610) run(t *testing.T, credential string, raw []byte, args ...string) (string, string, int) {
	t.Helper()
	// SSL trust is overridden only in this child. This exercises the real
	// default TLS client without adding a production trust or insecure hook.
	env := []string{"COMMANDEM_HOME=" + f.support, "SSL_CERT_FILE=" + f.ca, "SSL_CERT_DIR=" + f.emptyRoots, "GODEBUG=x509sslcertoverrideplatform=1", webDAVCredentialEnvironment610 + "=" + credential}
	return localAdapterRun610(t, f.c, env, raw, args...)
}

func localDAVCredential610() string {
	return `{"username":"fixture-user","password":"` + webDAVCredentialCanary610 + `"}`
}

func (f *localDAVDelivery610) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests, f.mutations
}

func (f *localDAVDelivery610) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	u, p, ok := r.BasicAuth()
	if !ok || u != "fixture-user" || p != webDAVCredentialCanary610 {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, webDAVCredentialCanary610)
		return
	}
	if r.Method == "PROPFIND" && r.URL.Path == "/dav/" {
		if r.Header.Get("Depth") != "1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, `<d:multistatus xmlns:d="DAV:">`+localDAVListing610("/dav/", "", true))
		for name, file := range f.files {
			_, _ = io.WriteString(w, localDAVListing610("/dav/"+name, file.etag, false))
		}
		_, _ = io.WriteString(w, `</d:multistatus>`)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/dav/")
	if r.URL.Path != "/dav/"+name || !strings.HasPrefix(name, "webdav-") || !strings.HasSuffix(name, ".md") || strings.Contains(name, "/") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	file, exists := f.files[name]
	switch r.Method {
	case http.MethodGet:
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", file.etag)
		_, _ = w.Write(file.raw)
	case http.MethodPut:
		f.lastIfNone, f.lastIfMatch = r.Header.Get("If-None-Match"), r.Header.Get("If-Match")
		if f.lastIfNone == "*" && exists || f.lastIfMatch != "" && (!exists || f.lastIfMatch != file.etag) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, (2<<20)+1))
		if err != nil || len(raw) > 2<<20 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.mutations++
		file = localDAVFile610{raw: raw, etag: fmt.Sprintf(`"cli-v%d"`, f.mutations)}
		f.files[name] = file
		w.Header().Set("ETag", file.etag)
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func localDAVListing610(href, etag string, collection bool) string {
	var h, e bytes.Buffer
	_ = xml.EscapeText(&h, []byte(href))
	_ = xml.EscapeText(&e, []byte(etag))
	kind := ""
	if collection {
		kind = `<d:collection/>`
	}
	return `<d:response><d:href>` + h.String() + `</d:href><d:propstat><d:prop><d:getetag>` + e.String() + `</d:getetag><d:resourcetype>` + kind + `</d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`
}

func (f *localDAVDelivery610) preview(t *testing.T) collabsync.WebDAVDeliveryPlan {
	t.Helper()
	out, stderr, code := f.run(t, "", localAdapterJSON610(t, f.request), "sync", "collaboration", "--preview-webdav-delivery", "-", "--json")
	var plan collabsync.WebDAVDeliveryPlan
	if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "preview", "webdav_delivery_plan"), &plan) != nil || plan.Digest == "" || !plan.Review.Allowed {
		t.Fatal("actual WebDAV preview did not return an allowed private review", code, stderr)
	}
	if strings.Contains(out, webDAVCredentialCanary610) {
		t.Fatal("preview resolved or exposed credentials")
	}
	return plan
}

func TestLocalWebDAVDeliveryCLIRealTLSRoundTripReplayRetryAndPull(t *testing.T) {
	t.Parallel()
	f := newLocalDAVDelivery610(t)
	before := collaborationFileModesTree(t, f.c.home)
	plan := f.preview(t)
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("real preview used HTTPS/credentials or persisted state")
	}
	raw := localAdapterJSON610(t, plan)
	out, stderr, code := f.run(t, localDAVCredential610(), raw, "sync", "collaboration", "--apply-webdav-delivery", "-", "--approve-digest", plan.Digest, "--json")
	var first collabsync.WebDAVDeliveryResult
	if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "webdav_delivery"), &first) != nil || !first.Created || first.State != collabsync.DeliveryDone || first.RemoteRevision == "" || first.OperationID == "" {
		t.Fatal("actual private-CA HTTPS delivery failed", code, stderr)
	}
	if strings.Contains(out, webDAVBodyCanary610) || strings.Contains(out, webDAVCredentialCanary610) || strings.Contains(out, "reference.txt") {
		t.Fatal("normal delivery result exposed private source or credentials")
	}
	f.mu.Lock()
	valid := f.mutations == 1 && len(f.files) == 1 && f.lastIfNone == "*" && f.lastIfMatch == ""
	for _, file := range f.files {
		_, body, framed := bytes.Cut(file.raw, []byte("\n---\n"))
		valid = valid && framed && bytes.Equal(body, []byte(f.request.Source.Body)) && bytes.Contains(file.raw, []byte("attachment-ref"))
	}
	f.mu.Unlock()
	if !valid {
		t.Fatal("actual HTTPS fixture did not receive exactly one conditional portable create")
	}
	requestsBefore, mutationsBefore := f.counts()
	statePath := filepath.Join(f.support, "collaboration-operations.json")
	stateBefore, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"sync", "collaboration", "--apply-webdav-delivery", "-", "--approve-digest", plan.Digest, "--json"},
		{"sync", "collaboration", "--retry-webdav-delivery", first.OperationID, "--json"},
	} {
		out, stderr, code = f.run(t, "unusable-credential-json", raw, args...)
		var replay collabsync.WebDAVDeliveryResult
		if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "webdav_delivery"), &replay) != nil || replay.Created || replay.OperationID != first.OperationID || replay.RemoteRevision != first.RemoteRevision {
			t.Fatal("completed replay/retry required credentials or changed exact delivery identity", code, stderr)
		}
		if strings.Contains(out, webDAVCredentialCanary610) || strings.Contains(out, webDAVBodyCanary610) {
			t.Fatal("completed replay/retry exposed private values")
		}
	}
	stateAfter, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(stateBefore, stateAfter) {
		t.Fatal("completed replay/retry changed saved state", err)
	}
	if requests, mutations := f.counts(); requests != requestsBefore || mutations != mutationsBefore {
		t.Fatal("completed replay/retry repeated actual HTTPS")
	}
	for _, count := range []int{1, 0} {
		out, stderr, code = f.run(t, localDAVCredential610(), nil, "sync", "collaboration", "--pull-webdav-binding", first.BindingID, "--json")
		var pull struct {
			BindingID  string `json:"binding_id"`
			EventCount int    `json:"event_count"`
		}
		if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "webdav_pull"), &pull) != nil || pull.BindingID != first.BindingID || pull.EventCount != count || strings.Contains(out, webDAVBodyCanary610) {
			t.Fatal("actual saved HTTPS Pull lost count/deduplication/privacy semantics", code, stderr, pull)
		}
	}
	state, _, err := collabsync.InspectOperationsState(collabsync.NewOperationsStore(statePath, nil))
	if err != nil || len(state.CapabilityOutbox) != 1 || len(state.CapabilityReceipts) != 1 || len(state.CapabilityInbox) != 1 || state.CapabilityInbox[0].State != collabsync.InboxPending {
		t.Fatal("actual HTTPS workflow lost shared pending observation/delivery state", err)
	}
	for _, entry := range collaborationFileModesTree(t, f.support) {
		if strings.Contains(entry.Content, webDAVCredentialCanary610) || strings.Contains(entry.Content, "fixture-user") {
			t.Fatal("saved state retained resolved credential values")
		}
	}
}

func TestLocalWebDAVDeliveryCLINegativeInputsHaveNoHTTPOrPersistentWrites(t *testing.T) {
	t.Parallel()
	f := newLocalDAVDelivery610(t)
	plan := f.preview(t)
	for _, changed := range []bool{false, true} {
		candidate := plan
		approved := plan.Digest
		if changed {
			candidate.Request.Source.Body = "unreviewed replacement"
		} else {
			approved = "sha256:" + strings.Repeat("0", 64)
		}
		before := collaborationFileModesTree(t, f.c.home)
		out, stderr, code := f.run(t, localDAVCredential610(), localAdapterJSON610(t, candidate), "sync", "collaboration", "--apply-webdav-delivery", "-", "--approve-digest", approved, "--json")
		if code != 1 || out != "" || strings.Contains(stderr, webDAVBodyCanary610) || strings.Contains(stderr, webDAVCredentialCanary610) {
			t.Fatal("unreviewed HTTPS operation succeeded or leaked input", code, stderr)
		}
		if requests, mutations := f.counts(); requests != 0 || mutations != 0 || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
			t.Fatal("unreviewed HTTPS operation touched transport or state")
		}
	}
	bad := f.request
	bad.CredentialReference = "not-a-secret-reference"
	invalidReferenceBefore := collaborationFileModesTree(t, f.c.home)
	out, stderr, code := f.run(t, localDAVCredential610(), localAdapterJSON610(t, bad), "sync", "collaboration", "--preview-webdav-delivery", "-", "--json")
	if code != 1 || out != "" || strings.Contains(stderr, webDAVCredentialCanary610) {
		t.Fatal("invalid credential-reference input was accepted or leaked", code, stderr)
	}
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 || !reflect.DeepEqual(invalidReferenceBefore, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("invalid credential-reference preview changed fixture state or contacted HTTP")
	}
	before := collaborationFileModesTree(t, f.c.home)
	out, stderr, code = f.run(t, localDAVCredential610(), []byte("unread-dav-private-canary"), "sync", "collaboration", "--preview-webdav-delivery", "-", "--pull=false", "--json")
	if code != 2 || out != "" || strings.Contains(stderr, "unread-dav-private-canary") {
		t.Fatal("mixed HTTPS flags reached private input", code, stderr)
	}
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("invalid flags used HTTPS or persisted state")
	}
	// Same fixture must subsequently receive actual healthy traffic. A counter
	// disconnected from this compiled child's endpoint would otherwise pass.
	out, stderr, code = f.run(t, localDAVCredential610(), localAdapterJSON610(t, plan), "sync", "collaboration", "--apply-webdav-delivery", "-", "--approve-digest", plan.Digest, "--json")
	if code != 0 {
		t.Fatal("HTTP counter's healthy opposite control failed", code, stderr)
	}
	if requests, mutations := f.counts(); requests == 0 || mutations != 1 {
		t.Fatal("HTTP no-I/O instrument cannot discriminate real delivery")
	}
}
