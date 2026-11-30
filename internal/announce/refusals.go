package announce

import (
	"bufio"
	"encoding/json"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const refusalsFile = "announce_refusals.jsonl"
const maxRefusalRows = 200

// Refusal is one content-free record of an announce attempt that stored
// nothing. It never carries the message text.
type Refusal struct {
	At      time.Time `json:"at"`
	Outcome string    `json:"outcome"`
	Code    string    `json:"code"`
	Cause   string    `json:"cause"`
	To      string    `json:"to,omitempty"`
	From    string    `json:"from,omitempty"`
}

// RecordRefusal appends one refused attempt so history can show it.
func RecordRefusal(r Refusal) error {
	r.Outcome = "refused"
	if r.At.IsZero() {
		r.At = time.Now().UTC()
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(support.Path(refusalsFile), b, 0o600, maxRefusalRows)
}

// ListRefusals returns refused attempts, newest first. limit<=0 means all.
func ListRefusals(limit int) ([]Refusal, error) {
	f, err := os.Open(support.InspectionPath(refusalsFile))
	if err != nil {
		if os.IsNotExist(err) {
			return []Refusal{}, nil
		}
		return nil, err
	}
	defer f.Close()
	var rows []Refusal
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r Refusal
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Code != "" {
			rows = append(rows, r)
		}
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	if rows == nil {
		rows = []Refusal{}
	}
	return rows, sc.Err()
}
