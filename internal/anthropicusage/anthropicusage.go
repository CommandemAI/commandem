// Package anthropicusage reads GROUND-TRUTH API usage and cost from Anthropic's
// Usage & Cost Admin API.
//
// WHY IT EXISTS. commandem's `cost` and `tokens` verbs estimate spend by
// replaying transcripts against list pricing, and they say so honestly ("on a
// flat-rate plan the dollar figure is an estimate vs list pricing, not an
// invoice"). For anyone whose traffic is billed to a Claude Console
// ORGANIZATION, that estimate has an authoritative replacement: real token
// counts and real USD, straight from the billing system.
//
// WHAT IT DOES NOT COVER, stated up front because it is the question people
// actually ask. This reports API (pay-as-you-go) usage billed to an
// organization. It does NOT report Claude Pro/Max SUBSCRIPTION usage, and in
// particular it has no notion of the 5-hour / 7-day rate-limit windows Claude
// Code runs against -- those are a subscription construct on a different meter.
// A Max subscriber who creates a Console org sees an EMPTY report here, which
// is correct, not broken. Subscription window utilization comes from
// rate_limit_event.unifiedWindows (see agents.PersistRealUsage).
//
// RAW HTTP ON PURPOSE. Anthropic ships these two endpoints in no SDK -- the
// docs are explicit that usage and cost reports are curl-only -- so stdlib
// net/http is not a shortcut here, it is the only option, and it keeps the
// dependency doctrine intact.
package anthropicusage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the Admin API host. Overridable for tests.
const DefaultBaseURL = "https://api.anthropic.com"

// apiVersion is the required anthropic-version header value.
const apiVersion = "2023-06-01"

// Client talks to the Usage & Cost Admin API.
type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
}

// Credential resolves the admin credential, in the order the docs describe.
//
// ANTHROPIC_ADMIN_KEY is the name Anthropic's own curl examples use, so it is
// checked first. ANTHROPIC_API_KEY is accepted as a fallback ONLY because the
// docs note a personal or service-account key that is not workspace-scoped also
// works -- but a workspace-scoped key does not, and we cannot tell them apart
// locally, so a 401 from the server is the real arbiter and the caller reports
// it rather than guessing.
func Credential() string {
	for _, k := range []string{"ANTHROPIC_ADMIN_KEY", "ANTHROPIC_API_KEY"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// Available reports whether a credential exists at all. A false here is a QUIET
// SKIP, never a warning: most commandem users are subscription-only and have no
// organization, and nagging them to configure a thing they cannot use is
// exactly the cry-wolf failure the deps preflight was just fixed for.
func Available() bool { return Credential() != "" }

// New builds a client from the environment.
func New() *Client {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("ANTHROPIC_BASE_URL")), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	return &Client{BaseURL: base, Key: Credential(),
		HTTP: &http.Client{Timeout: 20 * time.Second}}
}

// Bucket is one time bucket of token usage.
type Bucket struct {
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	// Grouped totals, summed across every result row in the bucket.
	UncachedInput int64 `json:"uncached_input_tokens"`
	CachedInput   int64 `json:"cached_input_tokens"`
	CacheCreation int64 `json:"cache_creation_tokens"`
	Output        int64 `json:"output_tokens"`
	// PerModel is keyed by model id when the report was grouped by model.
	PerModel map[string]int64 `json:"per_model,omitempty"`
}

// Total is every token in the bucket, cache included.
func (b Bucket) Total() int64 {
	return b.UncachedInput + b.CachedInput + b.CacheCreation + b.Output
}

// Report is a normalized usage report over a time span.
type Report struct {
	StartingAt string   `json:"starting_at"`
	EndingAt   string   `json:"ending_at"`
	Buckets    []Bucket `json:"buckets"`
	// CostUSD is nil unless the cost report was fetched too -- the two are
	// SEPARATE endpoints, and conflating "we have usage" with "we have cost"
	// would let a caller print a confident $0.00 that only means "not asked".
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

// Totals sums every bucket.
func (r Report) Totals() Bucket {
	var t Bucket
	t.PerModel = map[string]int64{}
	for _, b := range r.Buckets {
		t.UncachedInput += b.UncachedInput
		t.CachedInput += b.CachedInput
		t.CacheCreation += b.CacheCreation
		t.Output += b.Output
		for m, n := range b.PerModel {
			t.PerModel[m] += n
		}
	}
	if len(t.PerModel) == 0 {
		t.PerModel = nil
	}
	return t
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.BaseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("anthropic-version", apiVersion)
	req.Header.Set("x-api-key", c.Key)
	// The docs ask integrations to identify themselves so Anthropic can see
	// usage patterns. Cheap, and it is the polite thing for a tool that polls.
	req.Header.Set("User-Agent", "Commandem/1.0 (https://github.com/CommandemAI/commandem)")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// 401/403 is the COMMON case, not an exception: a subscription-only
		// account has no admin credential and a workspace-scoped key is
		// rejected. Say which, so the caller can explain rather than dump a code.
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("admin credential rejected (%d) -- these endpoints need an "+
				"Admin API key or an org:admin token from a Claude Console ORGANIZATION; "+
				"a workspace-scoped key and a Pro/Max subscription login will not work",
				resp.StatusCode)
		default:
			return fmt.Errorf("usage API: HTTP %d", resp.StatusCode)
		}
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// wire mirrors the endpoint's response shape, decoded loosely: the report rows
// carry many optional grouping dimensions we do not use, and unknown keys are
// ignored so an added dimension cannot break the read.
type wire struct {
	Data []struct {
		StartingAt string `json:"starting_at"`
		EndingAt   string `json:"ending_at"`
		Results    []struct {
			UncachedInput int64  `json:"uncached_input_tokens"`
			CachedInput   int64  `json:"cache_read_input_tokens"`
			CacheCreation int64  `json:"cache_creation_input_tokens"`
			Output        int64  `json:"output_tokens"`
			Model         string `json:"model"`
		} `json:"results"`
	} `json:"data"`
	pageInfo
}

// pageInfo is shared by both legacy Admin report endpoints.
type pageInfo struct {
	HasMore  bool   `json:"has_more"`
	NextPage string `json:"next_page"`
}

// advancePage refuses a broken/infinite continuation rather than returning a
// partial bill as complete. The bound caps malformed or excessive responses.
func advancePage(q url.Values, p pageInfo, seen map[string]bool) (bool, error) {
	if !p.HasMore {
		return false, nil
	}
	if strings.TrimSpace(p.NextPage) == "" {
		return false, fmt.Errorf("usage API pagination incomplete: has_more without next_page")
	}
	if seen[p.NextPage] {
		return false, fmt.Errorf("usage API pagination incomplete: repeated cursor")
	}
	if len(seen) >= 999 {
		return false, fmt.Errorf("usage API pagination incomplete: exceeded 1000 pages")
	}
	seen[p.NextPage] = true
	q.Set("page", p.NextPage)
	return true, nil
}

// Usage fetches the messages usage report between two instants.
//
// bucketWidth is "1m", "1h" or "1d"; the endpoint caps how many buckets each
// width may return (1d: 31). All continuation pages are required for a
// complete report; a failed or malformed continuation returns an error.
func (c *Client) Usage(ctx context.Context, from, to time.Time, bucketWidth string) (*Report, error) {
	q := url.Values{}
	q.Set("starting_at", from.UTC().Format(time.RFC3339))
	q.Set("ending_at", to.UTC().Format(time.RFC3339))
	q.Set("bucket_width", bucketWidth)
	q.Add("group_by[]", "model")
	rep := &Report{StartingAt: from.UTC().Format(time.RFC3339), EndingAt: to.UTC().Format(time.RFC3339)}
	seen := map[string]bool{}
	for {
		var w wire
		if err := c.get(ctx, "/v1/organizations/usage_report/messages", q, &w); err != nil {
			return nil, err
		}
		for _, d := range w.Data {
			b := Bucket{StartsAt: d.StartingAt, EndsAt: d.EndingAt, PerModel: map[string]int64{}}
			for _, r := range d.Results {
				b.UncachedInput += r.UncachedInput
				b.CachedInput += r.CachedInput
				b.CacheCreation += r.CacheCreation
				b.Output += r.Output
				if r.Model != "" {
					b.PerModel[r.Model] += r.UncachedInput + r.CachedInput + r.CacheCreation + r.Output
				}
			}
			if len(b.PerModel) == 0 {
				b.PerModel = nil
			}
			rep.Buckets = append(rep.Buckets, b)
		}
		more, err := advancePage(q, w.pageInfo, seen)
		if err != nil {
			return nil, err
		}
		if !more {
			break
		}
	}

	return rep, nil
}

// costWire is the cost endpoint's shape. Amounts are decimal STRINGS, and the
// docs describe them in lowest units (cents), so they are parsed and scaled
// rather than read as dollars -- an off-by-100 here would misreport the bill.
type costWire struct {
	pageInfo
	Data []struct {
		Results []struct {
			Amount   string `json:"amount"`
			Currency string `json:"currency"`
		} `json:"results"`
	} `json:"data"`
}

// Cost fetches total spend in USD over the span. Daily granularity only.
func (c *Client) Cost(ctx context.Context, from, to time.Time) (float64, error) {
	q := url.Values{}
	q.Set("starting_at", from.UTC().Format(time.RFC3339))
	q.Set("ending_at", to.UTC().Format(time.RFC3339))
	var total float64
	seen := map[string]bool{}
	for {
		var w costWire
		if err := c.get(ctx, "/v1/organizations/cost_report", q, &w); err != nil {
			return 0, err
		}
		total += SumCents(w)
		more, err := advancePage(q, w.pageInfo, seen)
		if err != nil {
			return 0, err
		}
		if !more {
			return total, nil
		}
	}
}

// SumCents totals a cost response. Split out so the cents->dollars contract is
// unit-testable without a server.
func SumCents(w costWire) float64 {
	var cents float64
	for _, d := range w.Data {
		for _, r := range d.Results {
			if v, err := strconv.ParseFloat(strings.TrimSpace(r.Amount), 64); err == nil {
				cents += v
			}
		}
	}
	return cents / 100
}
