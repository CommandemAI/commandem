package recipehub

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Handler builds the registry HTTP API over a Store.
//
// It serves three artifact kinds under /v1/{recipes,plugins,skills}; recipes
// shown here, plugins/skills mirror the same submit/list/get/install/moderate
// shape (skills add a measured-verdict endpoint):
//
//	Public:  POST /v1/recipes                    submit (-> pending)
//	         GET  /v1/recipes[?q=]               list APPROVED
//	         GET  /v1/recipes/{slug}             one approved entry
//	         GET  /v1/recipes/{slug}/install     raw .md (+ download count)
//	Admin:   GET  /v1/queue                      pending submissions
//	         POST /v1/recipes/{slug}/moderate    approve/reject
//	Skills:  POST /v1/skills, GET /v1/skills[?q], GET /v1/skills/{slug}[/install],
//	         GET /v1/skills-queue (admin), POST /v1/skills/{slug}/moderate (admin),
//	         POST /v1/skills/{slug}/verdict (admin -- attach a measured lift)
//
// Admin routes require `Authorization: Bearer <adminToken>`; an empty adminToken
// disables them (a read/submit-only public mirror). ratePerMin throttles writes
// per client IP (0 = a sane default) -- submissions are a spam surface.
//
// githubVerify, when non-nil, resolves a submit request's `Authorization: Bearer
// <github-token>` to a verified GitHub login (the server derives the submitter
// identity rather than trusting the claimed string); nil disables GitHub
// identity, so submissions stay self-claimed.
func Handler(s *Store, adminToken string, ratePerMin int, trustProxy bool, githubVerify func(context.Context, string) (string, error)) http.Handler {
	if ratePerMin <= 0 {
		ratePerMin = 30
	}
	lim := &limiter{perMin: ratePerMin, buckets: map[string]*bucket{}}
	ip := func(r *http.Request) string { return clientIP(r, trustProxy) }
	mux := http.NewServeMux()

	admin := func(r *http.Request) bool {
		return adminToken != "" && subtleEqual(bearerToken(r), adminToken)
	}

	mux.HandleFunc("POST /v1/recipes", func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(ip(r)) {
			writeErr(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		var in struct{ Name, Raw, Submitter string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		// A bearer token on the (public) submit route is a GitHub device-flow
		// token: resolve it to a verified login server-side. A present-but-invalid
		// token is a failed auth attempt (401), not a silent downgrade; an absent
		// token is an anonymous self-claimed submission.
		submitter, verified := in.Submitter, false
		if tok := bearerToken(r); tok != "" && githubVerify != nil {
			login, verr := githubVerify(r.Context(), tok)
			if verr != nil {
				writeErr(w, http.StatusUnauthorized, "github auth failed: "+verr.Error())
				return
			}
			submitter, verified = login, true
		}
		e, err := s.SubmitVerified(in.Name, in.Raw, submitter, verified, time.Now().UTC())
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
		if !lim.allow(ip(r)) {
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
		if !lim.allow(ip(r)) {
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
		// Official is the legacy routing flag for pinned entries that ship with the
		// binary are listed even on an empty registry, so featured.json
		// and the app's Discover agree with the website.
		type row struct {
			Slug      string         `json:"slug"`
			Version   string         `json:"version"`
			Manifest  PluginManifest `json:"manifest"`
			Submitter string         `json:"submitter,omitempty"`
			Downloads int            `json:"downloads"`
			Official  bool           `json:"official,omitempty"`
		}
		rows := make([]row, 0, len(list)+len(OfficialPlugins))
		isOfficial := map[string]bool{}
		q := r.URL.Query().Get("q")
		for _, o := range OfficialPlugins {
			isOfficial[o.Slug] = true
			if o.Matches(q) {
				rows = append(rows, row{Slug: o.Slug, Version: o.Version, Manifest: o.Manifest(),
					Submitter: o.Author, Official: true})
			}
		}
		for _, e := range list {
			if isOfficial[e.Slug] {
				continue // the official entry wins a slug clash
			}
			v, _ := e.LatestApproved()
			rows = append(rows, row{Slug: e.Slug, Version: v.Version, Manifest: v.Manifest,
				Submitter: v.Submitter, Downloads: e.Downloads})
		}
		writeJSON(w, http.StatusOK, map[string]any{"plugins": rows, "count": len(rows), "featured": s.FeaturedPlugins()})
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
		if !lim.allow(ip(r)) {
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

	// ----- skills: the capability-package artifact kind (recipe-like model) -----

	mux.HandleFunc("POST /v1/skills", func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(ip(r)) {
			writeErr(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		var in struct {
			Name      string `json:"name"`
			SkillMD   string `json:"skill_md"`
			Eval      string `json:"eval"`
			Submitter string `json:"submitter"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512*1024)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		submitter, verified := in.Submitter, false
		if tok := bearerToken(r); tok != "" && githubVerify != nil {
			login, verr := githubVerify(r.Context(), tok)
			if verr != nil {
				writeErr(w, http.StatusUnauthorized, "github auth failed: "+verr.Error())
				return
			}
			submitter, verified = login, true
		}
		e, err := s.SubmitSkill(in.Name, in.SkillMD, in.Eval, submitter, verified, time.Now().UTC())
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, e)
	})

	mux.HandleFunc("GET /v1/skills", func(w http.ResponseWriter, r *http.Request) {
		status := Status(StatusApproved)
		if q := r.URL.Query().Get("status"); q != "" && admin(r) {
			status = Status(q)
		}
		list, err := s.ListSkills(status, r.URL.Query().Get("q"))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"skills": stripSkillBody(list), "count": len(list)})
	})

	mux.HandleFunc("GET /v1/skills/{slug}", func(w http.ResponseWriter, r *http.Request) {
		e, ok, err := s.GetSkill(r.PathValue("slug"))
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

	mux.HandleFunc("GET /v1/skills/{slug}/install", func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(ip(r)) {
			writeErr(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		e, err := s.IncSkillDownload(r.PathValue("slug"))
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"slug": e.Slug, "skill_md": e.SkillMD, "eval": e.Eval, "sha256": e.PackageSHA256(),
			"description": e.Description, "submitter": e.Submitter,
			"downloads": e.Downloads, "verdict": e.Verdict,
		})
	})

	mux.HandleFunc("GET /v1/skills-queue", func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			writeErr(w, http.StatusUnauthorized, "admin token required")
			return
		}
		list, err := s.ListSkills(StatusPending, r.URL.Query().Get("q"))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"skills": list, "count": len(list)})
	})

	mux.HandleFunc("POST /v1/skills/{slug}/moderate", func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			writeErr(w, http.StatusUnauthorized, "admin token required")
			return
		}
		var in struct {
			Approve bool
			Note    string
			// The measured-gate override (phase 296b): approving an
			// unmeasured or measured-HURTS skill refuses without it --
			// enforced SERVER-side like the plugin lint gate, so a client
			// can't rubber-stamp around it.
			OverrideUnmeasured bool `json:"override_unmeasured"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		e, err := s.ModerateSkill(r.PathValue("slug"), in.Approve, in.OverrideUnmeasured, in.Note, time.Now().UTC())
		if err != nil {
			if errors.Is(err, ErrUnmeasuredSkill) {
				writeErr(w, http.StatusConflict, err.Error())
				return
			}
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, e)
	})

	// The measured-lift endpoint (the differentiator): an admin records a
	// verdict from `commandem measure --skill`. Additive -- never changes
	// moderation state, only attaches the number the storefront ranks by.
	mux.HandleFunc("POST /v1/skills/{slug}/verdict", func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			writeErr(w, http.StatusUnauthorized, "admin token required")
			return
		}
		var in SkillVerdict
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json")
			return
		}
		if in.MeasuredAt.IsZero() {
			in.MeasuredAt = time.Now().UTC()
		}
		e, err := s.SetSkillVerdict(r.PathValue("slug"), in)
		if err != nil {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, e)
	})

	// CORS: the public read endpoints are fetched cross-origin by the static
	// recipe gallery (a different origin). `*` is safe -- the API is public-read,
	// and CORS never bypasses the bearer auth on submit/moderate.
	return corsWrap(mux)
}

// stripSkillBody drops the large SKILL.md/eval from list results; the install
// route carries them. Keeps the verdict + description for the storefront card.
func stripSkillBody(list []SkillEntry) []SkillEntry {
	out := make([]SkillEntry, len(list))
	for i, e := range list {
		e.SkillMD = ""
		e.Eval = ""
		out[i] = e
	}
	return out
}

func corsWrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.ServeHTTP(w, r)
	})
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

// clientIP returns the throttling key. By default it is the transport peer
// (r.RemoteAddr) -- NOT spoofable. With trustProxy (set only when the registry
// runs behind a trusted TLS-terminating edge like Fly), it reads the real
// client from the edge's header instead of the proxy's own address; otherwise
// every request behind the proxy shares one bucket and the limiter is useless.
// trustProxy MUST NOT be enabled when the port is directly reachable -- then
// the header is attacker-controlled.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		// Authoritative, edge-set client-IP headers (the proxy overwrites them,
		// so a client can't forge them THROUGH the proxy). Cloudflare +Fly.
		for _, h := range []string{"CF-Connecting-IP", "Fly-Client-IP"} {
			if v := strings.TrimSpace(r.Header.Get(h)); v != "" {
				return v
			}
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// RIGHTMOST entry = the IP the single trusted appending proxy
			// (nginx $proxy_add_x_forwarded_for, Caddy) actually observed and
			// appended. The leftmost is client-supplied and spoofable -- using
			// it was the classic XFF mistake. This assumes exactly ONE trusted
			// hop in front (see deploy/registry/README.md).
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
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

// bearerToken extracts the `Authorization: Bearer <token>` value, or "".
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	return ""
}

// limiter is a per-IP token bucket for the write endpoints. The bucket map is
// HARD-BOUNDED (limiterMaxBuckets): without eviction, distinct source IPs --
// trivially rotated over IPv6 -- would grow it without limit into a memory-
// exhaustion DoS (review finding). Eviction drops fully-recovered idle buckets
// first, then the least-recently-seen, so memory is bounded regardless of key
// churn; an evicted client just gets a fresh full bucket next time (no harm --
// a bucket at full tokens was not being throttled anyway).
type limiter struct {
	mu      sync.Mutex
	perMin  int
	buckets map[string]*bucket
}
type bucket struct {
	tokens float64
	last   time.Time
}

const limiterMaxBuckets = 20000

func (l *limiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b := l.buckets[ip]
	if b == nil {
		if len(l.buckets) >= limiterMaxBuckets {
			l.evictLocked(now)
		}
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

// evictLocked (caller holds l.mu) bounds the map. It BATCHES: drop all
// fully-recovered idle buckets, then, if still at the cap, drop the oldest down
// to 80% so the next sweep is thousands of inserts away. That amortizes
// eviction to ~O(log n) per insert -- a per-insert O(n) scan would itself be a
// CPU-DoS under a distinct-IP flood.
func (l *limiter) evictLocked(now time.Time) {
	full := float64(l.perMin)
	for k, b := range l.buckets {
		if b.tokens >= full && now.Sub(b.last) > time.Minute {
			delete(l.buckets, k)
		}
	}
	if len(l.buckets) < limiterMaxBuckets {
		return
	}
	type kt struct {
		k string
		t time.Time
	}
	all := make([]kt, 0, len(l.buckets))
	for k, b := range l.buckets {
		all = append(all, kt{k, b.last})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].t.Before(all[j].t) })
	target := limiterMaxBuckets * 8 / 10
	for i := 0; i < len(all) && len(l.buckets) > target; i++ {
		delete(l.buckets, all[i].k)
	}
}
