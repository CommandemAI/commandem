package workflowingress

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	defaultReviewPage = 50
	maxReviewPage     = 100
	// A record re-encodes the bounded payload and adds its server-owned metadata.
	maxReviewRecord = 6*maxBody + (16 << 10)
)

var (
	bearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]{32,}=*$`)
	receiptID   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	eventRecord = regexp.MustCompile(`^[0-9a-f]{64}\.json$`)
)

type reviewRow struct {
	ID       string `json:"receipt_id"`
	Status   string `json:"status"`
	Project  string `json:"project"`
	Workflow string `json:"workflow"`
}

type reviewPage struct {
	Version    int         `json:"schema_version"`
	Reviews    []reviewRow `json:"reviews"`
	NextCursor string      `json:"next_cursor,omitempty"`
}

func (c Config) registerReviewList(mux *http.ServeMux, token []byte) error {
	if len(token) > 4096 || !bearerToken.Match(token) || hmac.Equal(token, c.Secret) {
		return errors.New("review list requires a separate operator bearer token of at least 32 characters")
	}
	digest := sha256.Sum256(token)
	c.Secret = nil
	mux.HandleFunc("GET /v1/reviews/pending", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		headers := r.Header.Values("Authorization")
		if len(headers) != 1 || !reviewAuthorized(headers[0], digest) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "operator authorization required", http.StatusUnauthorized)
			return
		}
		limit, cursor, err := reviewQuery(r.URL.RawQuery)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		page, err := c.pendingReviews(limit, cursor)
		if err != nil {
			http.Error(w, "could not read pending reviews", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(page)
	})
	return nil
}

func reviewAuthorized(header string, want [sha256.Size]byte) bool {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	got := sha256.Sum256([]byte(token))
	return hmac.Equal(got[:], want[:])
}

func reviewQuery(raw string) (int, string, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return 0, "", errors.New("invalid pending review query")
	}
	limit := defaultReviewPage
	var cursor string
	for key, value := range values {
		if len(value) != 1 {
			return 0, "", errors.New("duplicate pending review query parameter")
		}
		switch key {
		case "limit":
			limit, err = strconv.Atoi(value[0])
			if err != nil || limit < 1 || limit > maxReviewPage {
				return 0, "", errors.New("review limit must be between 1 and 100")
			}
		case "cursor":
			cursor = value[0]
			if !receiptID.MatchString(cursor) {
				return 0, "", errors.New("invalid pending review cursor")
			}
		default:
			return 0, "", errors.New("unknown pending review query parameter")
		}
	}
	return limit, cursor, nil
}

func (c Config) pendingReviews(limit int, cursor string) (reviewPage, error) {
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return reviewPage{}, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return reviewPage{}, err
	}
	defer dir.Close()

	page := reviewPage{Version: 1, Reviews: make([]reviewRow, 0, limit+1)}
	for {
		entries, err := dir.ReadDir(128)
		if err != nil && !errors.Is(err, io.EOF) {
			return reviewPage{}, err
		}
		for _, entry := range entries {
			if !eventRecord.MatchString(entry.Name()) {
				continue
			}
			row, err := c.readReview(root, entry)
			if err != nil {
				return reviewPage{}, err
			}
			if row.ID == "" || row.ID <= cursor {
				continue
			}
			// Keep only the next page and one lookahead. Directory order is unspecified.
			at, duplicate := slices.BinarySearchFunc(page.Reviews, row.ID, func(row reviewRow, id string) int {
				return strings.Compare(row.ID, id)
			})
			if duplicate || at > limit {
				continue
			}
			if len(page.Reviews) == limit+1 {
				page.Reviews = page.Reviews[:limit]
			}
			page.Reviews = slices.Insert(page.Reviews, at, row)
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}
	if len(page.Reviews) > limit {
		page.Reviews = page.Reviews[:limit]
		page.NextCursor = page.Reviews[limit-1].ID
	}
	return page, nil
}

func (c Config) readReview(root *os.Root, entry fs.DirEntry) (reviewRow, error) {
	info, err := entry.Info()
	if err != nil {
		return reviewRow{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > maxReviewRecord {
		return reviewRow{}, errors.New("invalid private review record file")
	}
	file, err := root.Open(entry.Name())
	if err != nil {
		return reviewRow{}, err
	}
	defer file.Close()

	var stored struct {
		Project  string `json:"project"`
		Workflow string `json:"workflow"`
		Event    struct {
			Source string `json:"source"`
		} `json:"event"`
		Receipt receipt `json:"receipt"`
	}
	decoder := json.NewDecoder(io.LimitReader(file, maxReviewRecord+1))
	if decoder.Decode(&stored) != nil || decoder.Decode(new(any)) != io.EOF ||
		stored.Receipt.Version != 1 || !receiptID.MatchString(stored.Receipt.ID) {
		return reviewRow{}, errors.New("invalid stored review record")
	}
	if stored.Project != c.Project || stored.Workflow != c.Workflow || stored.Event.Source != c.Source ||
		stored.Receipt.Status != "pending_review" {
		return reviewRow{}, nil
	}
	return reviewRow{ID: stored.Receipt.ID, Status: stored.Receipt.Status, Project: c.Project, Workflow: c.Workflow}, nil
}
