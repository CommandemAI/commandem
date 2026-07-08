package activity

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// Comment is a LOCAL note attached to an activity Event by its stable id -- the
// "comment on a feed item". Append-only (comments.jsonl, capped) and local
// only: it is never posted anywhere. Distinct from `pr --comment` /
// `review --post comment`, which post outbound to a GitHub PR.
type Comment struct {
	ID      string    `json:"id"`
	EventID string    `json:"event_id"`
	Project string    `json:"project"`
	Text    string    `json:"text"`
	TS      time.Time `json:"ts"`
}

func commentsPath() string { return support.Path("comments.jsonl") }

// AddComment appends a comment on an event and returns the stored record.
func AddComment(eventID, project, text string) (Comment, error) {
	eventID = strings.TrimSpace(eventID)
	text = strings.TrimSpace(text)
	if eventID == "" || text == "" {
		return Comment{}, fmt.Errorf("a comment needs an event id and non-empty text")
	}
	c := Comment{
		ID:      fmt.Sprintf("c%d", time.Now().UnixNano()),
		EventID: eventID,
		Project: project,
		Text:    text,
		TS:      time.Now().UTC(),
	}
	b, err := json.Marshal(c)
	if err != nil {
		return Comment{}, err
	}
	if err := store.AppendLineCapped(commentsPath(), b, 0o644, 2000); err != nil {
		return Comment{}, err
	}
	return c, nil
}

// Comments returns every comment grouped by event id (each group oldest-first).
// A missing file is empty; torn/corrupt lines are skipped.
func Comments() (map[string][]Comment, error) {
	f, err := os.Open(commentsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return map[string][]Comment{}, nil
		}
		return nil, err
	}
	defer f.Close()
	out := map[string][]Comment{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var c Comment
		if json.Unmarshal(line, &c) != nil {
			continue
		}
		out[c.EventID] = append(out[c.EventID], c)
	}
	return out, nil
}

// RecentComments returns the last n comments across all events, newest-first.
func RecentComments(n int) ([]Comment, error) {
	byEvent, err := Comments()
	if err != nil {
		return nil, err
	}
	var all []Comment
	for _, cs := range byEvent {
		all = append(all, cs...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].TS.After(all[j].TS) })
	if n > 0 && len(all) > n {
		all = all[:n]
	}
	return all, nil
}

// attachComments fills each event's Comments from the store (oldest-first).
func attachComments(events []Event) {
	byEvent, err := Comments()
	if err != nil || len(byEvent) == 0 {
		return
	}
	for i := range events {
		if cs := byEvent[events[i].ID]; len(cs) > 0 {
			events[i].Comments = cs
		}
	}
}
