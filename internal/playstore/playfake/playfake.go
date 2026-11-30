// Package playfake is an in-process fake of the androidpublisher v3 edits
// endpoints the upload verb uses, plus the OAuth token endpoint. Edits are
// transactional like the real API: changes made inside an edit become
// visible only after commit. It exists for tests and the e2e suite; nothing
// here talks to Google.
package playfake

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/playstore/aab"
)

// Image is one stored image.
type Image struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

// Listing mirrors the androidpublisher Listing resource.
type Listing struct {
	Language         string `json:"language,omitempty"`
	Title            string `json:"title"`
	ShortDescription string `json:"shortDescription"`
	FullDescription  string `json:"fullDescription"`
	Video            string `json:"video,omitempty"`
}

// Details mirrors AppDetails.
type Details struct {
	DefaultLanguage string `json:"defaultLanguage,omitempty"`
	ContactEmail    string `json:"contactEmail,omitempty"`
	ContactPhone    string `json:"contactPhone,omitempty"`
	ContactWebsite  string `json:"contactWebsite,omitempty"`
}

// State is the app's committed listing.
type State struct {
	Details  Details
	Listings map[string]Listing
	Images   map[string][]Image // key: "<lang>/<imageType>"
	Tracks   map[string]Track   // key: track name
	Bundles  []int64            // versionCodes uploaded and committed
}

// Release mirrors TrackRelease.
type Release struct {
	Name         string          `json:"name,omitempty"`
	VersionCodes []string        `json:"versionCodes"`
	Status       string          `json:"status"`
	ReleaseNotes []LocalizedText `json:"releaseNotes,omitempty"`
}

// LocalizedText is one release-notes entry.
type LocalizedText struct {
	Language string `json:"language"`
	Text     string `json:"text"`
}

// Track mirrors the Track resource.
type Track struct {
	Track    string    `json:"track"`
	Releases []Release `json:"releases"`
}

func (s State) clone() State {
	c := State{Details: s.Details, Listings: map[string]Listing{}, Images: map[string][]Image{},
		Tracks: map[string]Track{}, Bundles: append([]int64(nil), s.Bundles...)}
	for k, v := range s.Tracks {
		c.Tracks[k] = v
	}
	for k, v := range s.Listings {
		c.Listings[k] = v
	}
	for k, v := range s.Images {
		c.Images[k] = append([]Image(nil), v...)
	}
	return c
}

// Call is one recorded request.
type Call struct{ Method, Path string }

// Fake is the server.
type Fake struct {
	*httptest.Server
	Package   string
	PublicKey *rsa.PublicKey // verifies the JWT assertion when set

	mu        sync.Mutex
	Committed State
	staged    map[string]State
	Calls     []Call
	Commits   int
	TokenErr  string // when set, the token endpoint fails with this body
	JWTClaims map[string]any
	nextID    int
	fails     []failRule
	// Uploads records each bundle body's size and the versionCode read from it.
	Uploads []Upload
	// Staged bundle upload bodies are not kept; only these facts are.
}

type failRule struct {
	method, frag string
	status, left int
}

// FailNext makes the next n requests whose method matches and whose path
// contains frag answer with an HTTP error status (for example 503).
func (f *Fake) FailNext(method, frag string, status, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails = append(f.fails, failRule{method, frag, status, n})
}

// Count returns how many recorded requests match the method and path fragment.
func (f *Fake) Count(method, frag string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.Calls {
		if c.Method == method && strings.Contains(c.Path, frag) {
			n++
		}
	}
	return n
}

// Upload is one accepted bundles.upload.
type Upload struct {
	VersionCode int64
	Bytes       int
	SHA256      string
}

// New starts a fake for one package.
func New(pkg string) *Fake {
	f := &Fake{Package: pkg, staged: map[string]State{},
		Committed: State{Listings: map[string]Listing{}, Images: map[string][]Image{}, Tracks: map[string]Track{}}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// Mutating returns the recorded calls that change the listing: everything
// except creating or deleting a read-only edit, and reads.
func (f *Fake) Mutating() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Call
	for _, c := range f.Calls {
		switch {
		case c.Method == "GET":
		case c.Method == "POST" && strings.HasSuffix(c.Path, "/edits"):
		case c.Method == "DELETE" && strings.Count(strings.TrimPrefix(c.Path, "/androidpublisher/v3/applications/"+f.Package+"/edits/"), "/") == 0:
		case c.Path == "/token":
		default:
			out = append(out, c)
		}
	}
	return out
}

// Sum returns the sha256 hex of data, the form the API reports.
func Sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, Call{r.Method, r.URL.Path})
	if r.URL.Path == "/token" {
		f.token(w, r)
		return
	}
	if r.Header.Get("Authorization") != "Bearer fake-access-token" {
		http.Error(w, `{"error":{"code":401}}`, 401)
		return
	}
	for i := range f.fails {
		fr := &f.fails[i]
		if fr.left > 0 && fr.method == r.Method && strings.Contains(r.URL.Path, fr.frag) {
			fr.left--
			http.Error(w, `{"error":{"code":`+strconv.Itoa(fr.status)+`,"message":"The service is currently unavailable."}}`, fr.status)
			return
		}
	}
	if strings.HasPrefix(r.URL.Path, "/upload") && strings.HasSuffix(r.URL.Path, "/bundles") && r.Method == "POST" &&
		(r.Header.Get("Content-Type") != "application/octet-stream" || r.URL.Query().Get("uploadType") != "media") {
		http.Error(w, `{"error":{"code":400,"message":"bad upload request"}}`, 400)
		return
	}
	p := r.URL.Path
	upload := false
	if strings.HasPrefix(p, "/upload") {
		upload = true
		p = strings.TrimPrefix(p, "/upload")
	}
	pre := "/androidpublisher/v3/applications/" + f.Package + "/edits"
	if !strings.HasPrefix(p, pre) {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(p, pre)
	js := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	if rest == "" && r.Method == "POST" {
		f.nextID++
		id := "edit" + string(rune('0'+f.nextID))
		f.staged[id] = f.Committed.clone()
		js(200, map[string]string{"id": id, "expiryTimeSeconds": "9999999999"})
		return
	}
	parts := strings.Split(strings.TrimPrefix(rest, "/"), "/")
	id := strings.TrimSuffix(parts[0], ":commit")
	st, ok := f.staged[id]
	if !ok {
		js(404, map[string]any{"error": map[string]any{"code": 404, "message": "edit not found"}})
		return
	}
	switch {
	case strings.HasSuffix(parts[0], ":commit") && r.Method == "POST":
		f.Committed = st
		delete(f.staged, id)
		f.Commits++
		js(200, map[string]string{"id": id})
	case len(parts) == 1 && r.Method == "DELETE":
		delete(f.staged, id)
		w.WriteHeader(204)
	case len(parts) == 2 && parts[1] == "details" && r.Method == "GET":
		js(200, st.Details)
	case len(parts) == 2 && parts[1] == "details" && r.Method == "PATCH":
		var d Details
		_ = json.NewDecoder(r.Body).Decode(&d)
		if d.DefaultLanguage != "" {
			st.Details.DefaultLanguage = d.DefaultLanguage
		}
		if d.ContactEmail != "" {
			st.Details.ContactEmail = d.ContactEmail
		}
		if d.ContactPhone != "" {
			st.Details.ContactPhone = d.ContactPhone
		}
		if d.ContactWebsite != "" {
			st.Details.ContactWebsite = d.ContactWebsite
		}
		f.staged[id] = st
		js(200, st.Details)
	case len(parts) == 3 && parts[1] == "listings" && r.Method == "GET":
		l, ok := st.Listings[parts[2]]
		if !ok {
			js(404, map[string]any{"error": map[string]any{"code": 404, "message": "no listing"}})
			return
		}
		js(200, l)
	case len(parts) == 3 && parts[1] == "listings" && r.Method == "PUT":
		var l Listing
		_ = json.NewDecoder(r.Body).Decode(&l)
		l.Language = parts[2]
		st.Listings[parts[2]] = l
		js(200, l)
	case len(parts) == 4 && parts[1] == "listings" && r.Method == "GET":
		out := []map[string]string{}
		for _, im := range st.Images[parts[2]+"/"+parts[3]] {
			out = append(out, map[string]string{"id": im.ID, "url": "https://example.invalid/" + im.ID, "sha1": "", "sha256": im.SHA256})
		}
		js(200, map[string]any{"images": out})
	case len(parts) == 4 && parts[1] == "listings" && r.Method == "DELETE":
		delete(st.Images, parts[2]+"/"+parts[3])
		js(200, map[string]any{"deleted": []any{}})
	case upload && len(parts) == 4 && parts[1] == "listings" && r.Method == "POST":
		body, _ := io.ReadAll(r.Body)
		f.nextID++
		im := Image{ID: "img" + string(rune('0'+f.nextID)), SHA256: Sum(body)}
		k := parts[2] + "/" + parts[3]
		st.Images[k] = append(st.Images[k], im)
		js(200, map[string]any{"image": map[string]string{"id": im.ID, "sha256": im.SHA256}})
	case upload && len(parts) == 2 && parts[1] == "bundles" && r.Method == "POST":
		body, _ := io.ReadAll(r.Body)
		info, err := aab.ReadBytes(body)
		if err != nil {
			js(400, map[string]any{"error": map[string]any{"code": 400, "message": "invalid bundle: " + err.Error()}})
			return
		}
		for _, c := range st.Bundles {
			if c == info.VersionCode {
				js(400, map[string]any{"error": map[string]any{"code": 400, "message": "apkUpgradeVersionConflict"}})
				return
			}
		}
		st.Bundles = append(st.Bundles, info.VersionCode)
		f.staged[id] = st
		f.Uploads = append(f.Uploads, Upload{VersionCode: info.VersionCode, Bytes: len(body), SHA256: Sum(body)})
		js(200, map[string]any{"versionCode": info.VersionCode, "sha256": Sum(body)})
	case len(parts) == 2 && parts[1] == "tracks" && r.Method == "GET":
		out := []Track{}
		for _, t := range st.Tracks {
			out = append(out, t)
		}
		js(200, map[string]any{"kind": "androidpublisher#tracksListResponse", "tracks": out})
	case len(parts) == 3 && parts[1] == "tracks" && r.Method == "GET":
		t, ok := st.Tracks[parts[2]]
		if !ok {
			js(404, map[string]any{"error": map[string]any{"code": 404, "message": "track not found"}})
			return
		}
		js(200, t)
	case len(parts) == 3 && parts[1] == "tracks" && r.Method == "PUT":
		var t Track
		_ = json.NewDecoder(r.Body).Decode(&t)
		t.Track = parts[2]
		for _, rel := range t.Releases {
			for _, vc := range rel.VersionCodes {
				if !hasCode(st.Bundles, vc) {
					js(400, map[string]any{"error": map[string]any{"code": 400, "message": "Version code " + vc + " is not in this edit"}})
					return
				}
			}
		}
		st.Tracks[parts[2]] = t
		f.staged[id] = st
		js(200, t)
	default:
		http.NotFound(w, r)
	}
}

func hasCode(have []int64, s string) bool {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return false
	}
	for _, h := range have {
		if h == n {
			return true
		}
	}
	return false
}

// CommittedTrack returns a track as last committed.
func (f *Fake) CommittedTrack(name string) Track {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Committed.Tracks[name]
}

// SeedTrack puts a committed release on a track, as if shipped earlier.
func (f *Fake) SeedTrack(track, status string, codes ...int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var vs []string
	for _, c := range codes {
		vs = append(vs, strconv.FormatInt(c, 10))
		f.Committed.Bundles = append(f.Committed.Bundles, c)
	}
	f.Committed.Tracks[track] = Track{Track: track, Releases: []Release{{VersionCodes: vs, Status: status}}}
}

func (f *Fake) token(w http.ResponseWriter, r *http.Request) {
	if f.TokenErr != "" {
		http.Error(w, f.TokenErr, 400)
		return
	}
	_ = r.ParseForm()
	if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		http.Error(w, `{"error":"unsupported_grant_type"}`, 400)
		return
	}
	parts := strings.Split(r.Form.Get("assertion"), ".")
	if len(parts) != 3 {
		http.Error(w, `{"error":"invalid_grant"}`, 400)
		return
	}
	if f.PublicKey != nil {
		sig, err := base64.RawURLEncoding.DecodeString(parts[2])
		h := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if err != nil || rsa.VerifyPKCS1v15(f.PublicKey, crypto.SHA256, h[:], sig) != nil {
			http.Error(w, `{"error":"invalid_grant","error_description":"bad signature"}`, 400)
			return
		}
	}
	if raw, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
		_ = json.Unmarshal(raw, &f.JWTClaims)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"access_token":"fake-access-token","token_type":"Bearer","expires_in":3600}`))
}

// ServiceAccountJSON builds a service-account key file pointing at this
// fake's token endpoint, signed by priv (PKCS#8 PEM, like Google's files).
func (f *Fake) ServiceAccountJSON(priv *rsa.PrivateKey) []byte {
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	b, _ := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "uploader@example-project.iam.gserviceaccount.com",
		"private_key_id": "keyid-SECRET-1234", "private_key": string(pemKey), "token_uri": f.URL + "/token",
	})
	return b
}
