package admiral

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// HoldActive, HoldDismissed, and HoldSnoozed are the wire states.
// The panel keeps a hidden row only for dismissed or snoozed.
const (
	HoldActive    = "active"
	HoldDismissed = "dismissed"
	HoldSnoozed   = "snoozed"
	// AlertRestore removes the hold on the current episode.
	AlertRestore = "restore"
	// AlertHoldSchema is the newest alert_holds.json this build reads or writes.
	AlertHoldSchema = 1
)

const alertHoldFileName = "alert_holds.json"

var (
	// ErrNewerAlertHolds means a newer build wrote the file. This build
	// must not rewrite it and must not hide alerts from an unreadable file.
	ErrNewerAlertHolds = errors.New("admiral alert holds were written by a newer commandem; update this binary")
	// ErrNoCurrentAlert means the id is not an alert in this snapshot.
	ErrNoCurrentAlert = errors.New("no current admiral alert")
	// ErrAlertNotHidden means restore was asked for an alert that is showing.
	ErrAlertNotHidden = errors.New("admiral alert is not hidden")
)

// AlertItem is one row of `admiral alerts --json`.
// ID is condition, subject, and episode, so a new episode is a new id.
// Title is for text output only and is not part of the wire object.
type AlertItem struct {
	ID          string `json:"id"`
	Condition   string `json:"condition"`
	Subject     string `json:"subject"`
	Episode     string `json:"episode"`
	State       string `json:"state"`
	Until       string `json:"until"`
	MuteTrigger string `json:"mute_trigger,omitempty"`
	Title       string `json:"-"`
}

// AlertProjection is the current snapshot split into shown and held rows.
type AlertProjection struct {
	Visible []LiveAlert `json:"-"`
	Active  []AlertItem `json:"-"`
	Hidden  []AlertItem `json:"-"`
}

// HiddenCount is the number behind an "N hidden" link.
func (p AlertProjection) HiddenCount() int { return len(p.Hidden) }

// ByID finds the current row for an episode id.
func (p AlertProjection) ByID(id string) (AlertItem, bool) {
	for _, list := range [][]AlertItem{p.Hidden, p.Active} {
		for _, item := range list {
			if item.ID == id {
				return item, true
			}
		}
	}
	return AlertItem{}, false
}

// AlertHoldFile is <support>/admiral/alert_holds.json. It is owner state,
// written with store.WriteAtomic, never a preference. An episode is one
// continuous run of a condition and subject: it stays open while snapshots
// still contain that pair, and the next snapshot after a gap allocates a
// new episode. Dismiss and snooze bind only that episode. AsOf is not the
// episode, because a later capture would otherwise show a dismissed alert
// again on the next poll.
type AlertHoldFile struct {
	Schema   int                                 `json:"schema"`
	Episodes map[string]map[string]EpisodeCursor `json:"episodes,omitempty"`
	Holds    []alertHold                         `json:"holds,omitempty"`
}

// EpisodeCursor is the high-water mark for one condition and subject.
type EpisodeCursor struct {
	High    int  `json:"high"`
	Current int  `json:"current,omitempty"`
	Open    bool `json:"open"`
}

type alertHold struct {
	Condition string    `json:"condition"`
	Subject   string    `json:"subject"`
	Episode   int       `json:"episode"`
	State     string    `json:"state"`
	Until     time.Time `json:"until,omitempty"`
}

// AlertChange is one mutation. An empty Op only refreshes episodes.
type AlertChange struct {
	Op    string
	ID    string
	Until time.Time
}

type issuedAlert struct {
	Alert     LiveAlert
	Condition string
	Subject   string
	Episode   int
}

// AlertEpisodeID is the wire id for one condition, subject, and episode.
// Path escaping keeps a slash inside a subject from looking like a separator.
func AlertEpisodeID(condition, subject, episode string) string {
	return url.PathEscape(condition) + "/" + url.PathEscape(subject) + "/" + url.PathEscape(episode)
}

// ParseAlertSnooze accepts only the three durations the panel sends.
// tomorrow is the next midnight in now's location.
func ParseAlertSnooze(spec string, now time.Time) (time.Time, error) {
	switch spec {
	case "15m":
		return now.Add(15 * time.Minute), nil
	case "1h":
		return now.Add(time.Hour), nil
	case "tomorrow":
		local := now.In(now.Location())
		year, month, day := local.Date()
		return time.Date(year, month, day, 0, 0, 0, 0, local.Location()).AddDate(0, 0, 1), nil
	default:
		return time.Time{}, fmt.Errorf("admiral alerts --for must be 15m, 1h, or tomorrow, got %q", spec)
	}
}

// ObserveAlerts applies this snapshot's episodes and splits held rows out.
func ObserveAlerts(file *AlertHoldFile, obs []AlertObservation, now time.Time) AlertProjection {
	syncEpisodes(file, obs)
	return projectHeld(file, obs, now)
}

// HoldAlert hides the current episode of id. state is dismissed or snoozed.
func HoldAlert(file *AlertHoldFile, obs []AlertObservation, id, state string, until, now time.Time) (AlertProjection, error) {
	syncEpisodes(file, obs)
	if err := putHold(file, obs, id, state, until); err != nil {
		return AlertProjection{}, err
	}
	return projectHeld(file, obs, now), nil
}

// RestoreAlert removes the hold on the current episode of id.
func RestoreAlert(file *AlertHoldFile, obs []AlertObservation, id string, now time.Time) (AlertProjection, error) {
	syncEpisodes(file, obs)
	if err := dropHoldForID(file, obs, id, now); err != nil {
		return AlertProjection{}, err
	}
	return projectHeld(file, obs, now), nil
}

// UpdateAlertHolds loads dir/alert_holds.json, applies change, and writes it
// back under the admiral lock when episodes or holds change. A newer schema
// is returned unread and unwritten. A corrupt file is quarantined and then
// read as empty.
func UpdateAlertHolds(dir string, obs []AlertObservation, now time.Time, change AlertChange) (AlertProjection, error) {
	if dir == "" {
		return AlertProjection{}, fmt.Errorf("admiral alert holds need a support directory")
	}
	path := filepath.Join(dir, alertHoldFileName)
	release, err := store.Lock(path)
	if err != nil {
		return AlertProjection{}, err
	}
	defer release()
	file, err := loadAlertHolds(path)
	if err != nil {
		return AlertProjection{}, err
	}
	changed := syncEpisodes(&file, obs)
	switch change.Op {
	case "":
	case HoldDismissed, HoldSnoozed:
		if err := putHold(&file, obs, change.ID, change.Op, change.Until); err != nil {
			return AlertProjection{}, err
		}
		changed = true
	case AlertRestore:
		if err := dropHoldForID(&file, obs, change.ID, now); err != nil {
			return AlertProjection{}, err
		}
		changed = true
	default:
		return AlertProjection{}, fmt.Errorf("unknown admiral alert action %q", change.Op)
	}
	view := projectHeld(&file, obs, now)
	if changed {
		if err := saveAlertHolds(path, file); err != nil {
			return AlertProjection{}, err
		}
	}
	return view, nil
}

func syncEpisodes(file *AlertHoldFile, obs []AlertObservation) bool {
	changed := false
	seen := map[string]map[string]bool{}
	for _, o := range obs {
		if o.Kind == "" || o.Subject == "" {
			continue
		}
		if seen[o.Kind] == nil {
			seen[o.Kind] = map[string]bool{}
		}
		if seen[o.Kind][o.Subject] {
			continue
		}
		seen[o.Kind][o.Subject] = true
		if file.Episodes == nil {
			file.Episodes = map[string]map[string]EpisodeCursor{}
		}
		if file.Episodes[o.Kind] == nil {
			file.Episodes[o.Kind] = map[string]EpisodeCursor{}
		}
		cur := file.Episodes[o.Kind][o.Subject]
		if !cur.Open {
			cur.High++
			cur.Current = cur.High
			cur.Open = true
			file.Episodes[o.Kind][o.Subject] = cur
			changed = true
		}
	}
	if file.Episodes == nil {
		return false
	}
	for kind, subjects := range file.Episodes {
		for subject, cur := range subjects {
			if !cur.Open || (seen[kind] != nil && seen[kind][subject]) {
				continue
			}
			cur.Open = false
			cur.Current = 0
			file.Episodes[kind][subject] = cur
			changed = true
		}
	}
	return changed
}

func listIssued(file *AlertHoldFile, obs []AlertObservation) []issuedAlert {
	grouped := ProjectAlerts(obs)
	meta := make(map[string]AlertObservation, len(obs))
	for _, o := range obs {
		if o.Kind == "" || o.Subject == "" {
			continue
		}
		id := AlertID(o)
		if _, ok := meta[id]; !ok {
			meta[id] = o
		}
	}
	out := make([]issuedAlert, 0, len(grouped))
	for _, alert := range grouped {
		o, ok := meta[alert.ID]
		if !ok {
			continue
		}
		cur := episodeCursor(file, o.Kind, o.Subject)
		if !cur.Open || cur.Current <= 0 {
			continue
		}
		out = append(out, issuedAlert{Alert: alert, Condition: o.Kind, Subject: o.Subject, Episode: cur.Current})
	}
	return out
}

func episodeCursor(file *AlertHoldFile, kind, subject string) EpisodeCursor {
	if file == nil || file.Episodes == nil || file.Episodes[kind] == nil {
		return EpisodeCursor{}
	}
	return file.Episodes[kind][subject]
}

func findIssued(file *AlertHoldFile, obs []AlertObservation, id string) (issuedAlert, bool) {
	for _, iss := range listIssued(file, obs) {
		if AlertEpisodeID(iss.Condition, iss.Subject, strconv.Itoa(iss.Episode)) == id {
			return iss, true
		}
	}
	return issuedAlert{}, false
}

func putHold(file *AlertHoldFile, obs []AlertObservation, id, state string, until time.Time) error {
	if state != HoldDismissed && state != HoldSnoozed {
		return fmt.Errorf("admiral alert hold state must be dismissed or snoozed")
	}
	if state == HoldSnoozed && until.IsZero() {
		return fmt.Errorf("admiral alerts --snooze needs --for 15m, 1h, or tomorrow")
	}
	iss, ok := findIssued(file, obs, id)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCurrentAlert, id)
	}
	file.Holds = withoutHold(file.Holds, iss.Condition, iss.Subject, iss.Episode)
	hold := alertHold{Condition: iss.Condition, Subject: iss.Subject, Episode: iss.Episode, State: state}
	if state == HoldSnoozed {
		hold.Until = until
	}
	file.Holds = append(file.Holds, hold)
	return nil
}

func dropHoldForID(file *AlertHoldFile, obs []AlertObservation, id string, now time.Time) error {
	iss, ok := findIssued(file, obs, id)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCurrentAlert, id)
	}
	if _, covered := coveringHold(file, iss, now); !covered {
		return fmt.Errorf("%w %q", ErrAlertNotHidden, id)
	}
	file.Holds = withoutHold(file.Holds, iss.Condition, iss.Subject, iss.Episode)
	return nil
}

func withoutHold(holds []alertHold, condition, subject string, episode int) []alertHold {
	kept := make([]alertHold, 0, len(holds))
	for _, hold := range holds {
		if hold.Condition == condition && hold.Subject == subject && hold.Episode == episode {
			continue
		}
		kept = append(kept, hold)
	}
	return kept
}

func coveringHold(file *AlertHoldFile, iss issuedAlert, now time.Time) (alertHold, bool) {
	for _, hold := range file.Holds {
		if hold.Condition != iss.Condition || hold.Subject != iss.Subject || hold.Episode != iss.Episode {
			continue
		}
		if holdCovers(hold, now) {
			return hold, true
		}
	}
	return alertHold{}, false
}

func holdCovers(hold alertHold, now time.Time) bool {
	switch hold.State {
	case HoldDismissed:
		return true
	case HoldSnoozed:
		return !hold.Until.IsZero() && now.Before(hold.Until)
	default:
		return false
	}
}

func projectHeld(file *AlertHoldFile, obs []AlertObservation, now time.Time) AlertProjection {
	p := AlertProjection{Visible: []LiveAlert{}, Active: []AlertItem{}, Hidden: []AlertItem{}}
	seen := map[string]bool{}
	for _, iss := range listIssued(file, obs) {
		item := itemFor(file, iss, now)
		alert := iss.Alert
		alert.ID = item.ID
		if item.State == HoldActive {
			p.Visible = append(p.Visible, alert)
		}
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		if item.State == HoldActive {
			p.Active = append(p.Active, item)
		} else {
			p.Hidden = append(p.Hidden, item)
		}
	}
	return p
}

func itemFor(file *AlertHoldFile, iss issuedAlert, now time.Time) AlertItem {
	episode := strconv.Itoa(iss.Episode)
	item := AlertItem{
		ID:          AlertEpisodeID(iss.Condition, iss.Subject, episode),
		Condition:   iss.Condition,
		Subject:     iss.Subject,
		Episode:     episode,
		State:       HoldActive,
		Title:       iss.Alert.Title,
		MuteTrigger: iss.Alert.MuteTrigger,
	}
	hold, ok := coveringHold(file, iss, now)
	if !ok {
		return item
	}
	item.State = hold.State
	if hold.State == HoldSnoozed && !hold.Until.IsZero() {
		item.Until = hold.Until.Format(time.RFC3339)
	}
	return item
}

func loadAlertHolds(path string) (AlertHoldFile, error) {
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return AlertHoldFile{Schema: AlertHoldSchema}, nil
	}
	if err != nil {
		return AlertHoldFile{}, err
	}
	var probe struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		if _, qerr := store.QuarantineCorrupt(path); qerr != nil {
			return AlertHoldFile{}, qerr
		}
		return AlertHoldFile{Schema: AlertHoldSchema}, nil
	}
	if probe.Schema > AlertHoldSchema {
		return AlertHoldFile{}, ErrNewerAlertHolds
	}
	var file AlertHoldFile
	if err := json.Unmarshal(body, &file); err != nil {
		if _, qerr := store.QuarantineCorrupt(path); qerr != nil {
			return AlertHoldFile{}, qerr
		}
		return AlertHoldFile{Schema: AlertHoldSchema}, nil
	}
	if file.Schema == 0 {
		file.Schema = AlertHoldSchema
	}
	return file, nil
}

func saveAlertHolds(path string, file AlertHoldFile) error {
	file.Schema = AlertHoldSchema
	body, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, append(body, '\n'), 0o600)
}
