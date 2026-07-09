package recipehub

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Handler builds the registry HTTP API over a Store.
//
//	Public:  POST /v1/recipes                    submit (-> pending)
//	         GET  /v1/recipes[?q=]               list APPROVED
//	         GET  /v1/recipes/{slug}             one approved entry
//	         GET  /v1/recipes/{slug}/install     raw .md (+ download count)
//	Admin:   GET  /v1/queue                      pending submissions
//	         POST /v1/recipes/{slug}/moderate    approve/reject
//
// Admin routes require `Authorization: Bearer <adminToken>`; an empty adminToken
// disables them (a read/submit-only public mirror). ratePerMin throttles writes
// per client IP (0 = a sane default) -- submissions are a spam surface.
func Handler(s *Store, adminToken string, ratePerMin int) http.Handler {
	if ratePerMin <= 0 {
		ratePerMin = 30
	}
	lim := &limiter{perMin: ratePerMin, buckets: map[string]*bucket{}}
	mux := http.NewServeMux()

	admin := func(r *http.Request) bool {
		if adminToken == "" {
			return false
		}
		h := r.Header.Get("Authorization")
		return strings.HasPrefix(h, "Bearer ") &&
			subtleEqual(strings.TrimPrefix(h, "Bearer "), adminToken)
	}

	mux.HandleFunc("POST /v1/recipes", func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(clientIP(r)) {
			writeErr(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		var in struct{ Name, Raw, Submitter string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		e, err := s.Submit(in.Name, in.Raw, in.Submitter, time.Now().UTC())
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, e)
	})

	mux.HandleFunc("GET /v1/recipes", func(w http.ResponseWriter, r *http.Request) {
		status := Status(StatusApproved)
		if q := r.URL.Query().Get("status"); q != "" && admin(r) {
			status = Status(q) // only an admin may list non-approved
		}
		list, err := s.List(status, r.URL.Query().Get("q"))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"recipes": stripRaw(list), "count": len(list)})
	})

	mux.HandleFunc("GET /v1/recipes/{slug}", func(w http.ResponseWriter, r *http.Request) {
		e, ok, err := s.Get(r.PathValue("slug"))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !ok || (e.Status != StatusApproved && !admin(r)) {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		writeJSON(w, http.StatusOK, e)
	})

	mux.HandleFunc("GET /v1/recipes/{slug}/install", func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(clientIP(r)) {
			writeErr(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		e, err := s.IncDownload(r.PathValue("slug"))
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"slug": e.Slug, "raw": e.Raw, "recipe": e.Recipe,
			"submitter": e.Submitter, "downloads": e.Downloads,
		})
	})

	mux.HandleFunc("GET /v1/queue", func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			writeErr(w, http.StatusUnauthorized, "admin token required")
			return
		}
		list, err := s.List(StatusPending, r.URL.Query().Get("q"))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"recipes": list, "count": len(list)})
	})

	mux.HandleFunc("POST /v1/recipes/{slug}/moderate", func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			writeErr(w, http.StatusUnauthorized, "admin token required")
			return
		}
		var in struct {
			Approve bool
			Note    string
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		e, err := s.Moderate(r.PathValue("slug"), in.Approve, in.Note, time.Now().UTC())
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, e)
	})

	// ----- plugins: the executable artifact kind (stricter model) -----

	mux.HandleFunc("POST /v1/plugins", func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(clientIP(r)) {
			writeErr(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		var in struct{ Raw, Submitter, Token string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxPluginArtifactBytes+64*1024)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		v, minted, err := s.SubmitPlugin(in.Raw, in.Submitter, in.Token, time.Now().UTC())
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		// The minted token rides ONLY this response; the server keeps its hash.
		writeJSON(w, http.StatusCreated, map[string]any{
			"slug": v.Manifest.Name, "version": v.Version, "status": v.Status,
			"sha256": v.SHA256, "lint": v.Lint, "publish_token": minted,
		})
	})

	mux.HandleFunc("GET /v1/plugins", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.ListPlugins(r.URL.Query().Get("q"))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		// Catalog rows: latest approved manifest summary, no raw bodies.
		type row struct {
			Slug      string         `json:"slug"`
			Version   string         `json:"version"`
			Manifest  PluginManifest `json:"manifest"`
			Submitter string         `json:"submitter,omitempty"`
			Downloads int            `json:"downloads"`
		}
		rows := make([]row, 0, len(list))
		for _, e := range list {
			v, _ := e.LatestApproved()
			rows = append(rows, row{Slug: e.Slug, Version: v.Version, Manifest: v.Manifest,
				Submitter: v.Submitter, Downloads: e.Downloads})
		}
		writeJSON(w, http.StatusOK, map[string]any{"plugins": rows, "count": len(rows)})
	})

	mux.HandleFunc("GET /v1/plugins/{slug}", func(w http.ResponseWriter, r *http.Request) {
		e, ok, err := s.GetPlugin(r.PathValue("slug"))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !ok {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		if admin(r) {
			writeJSON(w, http.StatusOK, e) // full history for the moderator
			return
		}
		v, approved := e.LatestApproved()
		if !approved {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"slug": e.Slug, "version": v.Version, "manifest": v.Manifest, "raw": v.Raw,
			"script": v.Script, "sha256": v.SHA256, "lint": v.Lint,
			"submitter": v.Submitter, "downloads": e.Downloads,
		})
	})

	mux.HandleFunc("GET /v1/plugins/{slug}/install", func(w http.ResponseWriter, r *http.Request) {
		// Rate-limited: install does a flock'd index rewrite (Downloads++), so
		// an anonymous flood could serialize writes + inflate counts.
		if !lim.allow(clientIP(r)) {
			writeErr(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		v, err := s.InstallPlugin(r.PathValue("slug"))
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"slug": v.Manifest.Name, "version": v.Version, "manifest": v.Manifest,
			"script": v.Script, "sha256": v.SHA256, "lint": v.Lint, "submitter": v.Submitter,
		})
	})

	mux.HandleFunc("GET /v1/plugins-queue", func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			writeErr(w, http.StatusUnauthorized, "admin token required")
			return
		}
		// Full source + manifest + lint: the moderator must see everything.
		pending, err := s.PendingPlugins()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"plugins": pending, "count": len(pending)})
	})

	mux.HandleFunc("POST /v1/plugins/{slug}/moderate", func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			writeErr(w, http.StatusUnauthorized, "admin token required")
			return
		}
		var in struct {
			Version      string `json:"version"`
			Approve      bool   `json:"approve"`
			OverrideLint bool   `json:"override_lint"`
			Note         string `json:"note"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&in); err != nil {
			// A malformed/truncated body must NOT default to a silent reject.
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		v, err := s.ModeratePlugin(r.PathValue("slug"), in.Version, in.Approve, in.OverrideLint, in.Note, time.Now().UTC())
		if err != nil {
			// Red-lint refusal and missing-version are both client-addressable.
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, v)
	})

	mux.HandleFunc("POST /v1/plugins/{slug}/rekey", func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			writeErr(w, http.StatusUnauthorized, "admin token required")
			return
		}
		tok, err := s.RekeyPlugin(r.PathValue("slug"))
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"slug": r.PathValue("slug"), "publish_token": tok})
	})

	return mux
}

// stripRaw drops the (large) raw body from list results; install carries it.
func stripRaw(list []Entry) []Entry {
	out := make([]Entry, len(list))
	for i, e := range list {
		e.Raw = ""
		out[i] = e
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// subtleEqual is a constant-time-ish compare for the admin token (length +
// byte equality without early-exit on the common-length case).
func subtleEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

// limiter is a minimal per-IP token bucket for the write endpoint.
type limiter struct {
	mu      sync.Mutex
	perMin  int
	buckets map[string]*bucket
}
type bucket struct {
	tokens float64
	last   time.Time
}

func (l *limiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b := l.buckets[ip]
	if b == nil {
		b = &bucket{tokens: float64(l.perMin), last: now}
		l.buckets[ip] = b
	}
	b.tokens += now.Sub(b.last).Minutes() * float64(l.perMin)
	if b.tokens > float64(l.perMin) {
		b.tokens = float64(l.perMin)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
