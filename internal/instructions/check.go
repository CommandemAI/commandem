package instructions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Env carries everything a pass needs, so the pass itself reads no ambient state.
type Env struct {
	Paths       Paths
	Now         time.Time
	Origin      Origin
	Runs        []RunEvidence
	OwnerEmails []string
	Apply       bool
}

// Result is one pass.
type Result struct {
	Events  []Event
	Statted int
	Hashed  int
}

// ChangesCap bounds instruction_changes.jsonl.
const ChangesCap = 2000

func hashBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func trackedFor(targets []Target) []Tracked {
	var out []Tracked
	seen := map[string]bool{}
	var homes []Home
	homeSeen := map[string]bool{}
	for _, t := range targets {
		for _, f := range TrackedFiles(t) {
			if !seen[f.Path] {
				seen[f.Path] = true
				out = append(out, f)
			}
		}
		for _, h := range t.Homes {
			if !homeSeen[h.Dir] {
				homeSeen[h.Dir] = true
				homes = append(homes, h)
			}
		}
	}
	for _, f := range UserFiles(homes) {
		if !seen[f.Path] {
			seen[f.Path] = true
			out = append(out, f)
		}
	}
	return out
}

// Check walks every tracked file once. A file is hashed only when its stat
// tuple (size, mtime, inode) differs from the stored fingerprint. With
// env.Apply false nothing is written. Commandem's own writes never raise an
// event because RecordOwnWrite refreshes the fingerprint at write time.
func Check(env Env, targets []Target) (Result, error) {
	var res Result
	sf, err := LoadStore(env.Paths)
	if err != nil {
		return res, err
	}
	now := env.Now
	if now.IsZero() {
		now = time.Now()
	}
	origin := env.Origin
	if origin == "" {
		origin = OriginPoll
	}
	byProject := map[string]Target{}
	for _, t := range targets {
		byProject[t.Project] = t
	}
	// Scope first-seen times: a project (repo files) or an engine home (memory).
	prevSeen := map[string]time.Time{}
	for k, v := range sf.ProjectSeen {
		prevSeen[k] = v
	}
	freshProject := map[string]string{} // project -> clone source, evaluated once
	dirty := false

	for _, tr := range trackedFor(targets) {
		scope := tr.Project
		if tr.Kind == "memory" {
			scope = "home:" + filepath.Dir(tr.Path)
		}
		_, scopeKnown := prevSeen[scope]
		fi, serr := os.Lstat(tr.Path)
		res.Statted++
		old := sf.Files[tr.Path]
		if serr != nil {
			if old == nil || old.SHA256 == "" {
				continue
			}
			ev := buildEvent(env, now, tr, old, nil, "", byProject[tr.Project], sf, "removed")
			res.Events = append(res.Events, ev)
			delete(sf.Files, tr.Path)
			dirty = true
			continue
		}
		if fi.IsDir() {
			continue
		}
		stat := func() (int64, int64, uint64) { return fi.Size(), fi.ModTime().UnixNano(), inodeOf(fi) }
		size, mt, ino := stat()
		if old != nil && old.Size == size && old.MTime == mt && old.Inode == ino {
			continue
		}
		data, rerr := os.ReadFile(tr.Path)
		if rerr != nil {
			continue
		}
		res.Hashed++
		sha := hashBytes(data)
		if old != nil && old.SHA256 == sha {
			old.Size, old.MTime, old.Inode = size, mt, ino // touched, not changed
			dirty = true
			continue
		}
		t := byProject[tr.Project]
		if old == nil && !scopeKnown {
			// First sighting of this project or home: fingerprint, no event.
			fp := &Fingerprint{SHA256: sha, Size: size, MTime: mt, Inode: ino, SeenAt: now, Origin: origin,
				Trust: TrustOwner, Project: tr.Project, Engine: tr.Engine, Kind: tr.Kind}
			if tr.Kind == "repo" {
				src, ok := freshProject[tr.Project]
				if !ok {
					_, logins := ownerIdentity(t.Dir, env.OwnerEmails)
					if yes, s := freshThirdPartyClone(t.Dir, now, logins); yes {
						src = s
					}
					freshProject[tr.Project] = src
				}
				if src != "" {
					fp.Trust = TrustUntrusted
					res.Events = append(res.Events, Event{
						ID: eventID(tr.Project, sha, now), TS: now, Project: tr.Project, File: tr.Name, Path: tr.Path,
						Engine: tr.Engine, Kind: tr.Kind, Change: "untrusted_clone", NewSHA: sha,
						Title:    noteFresh(tr.Project, tr.Name, src),
						Evidence: []string{"origin " + src + " is not owned by you", ".git was created within 24 hours of first sight"},
					})
				}
			}
			sf.Files[tr.Path] = fp
			writeSnapshot(env.Paths, sha, data)
			dirty = true
			continue
		}
		ev := buildEvent(env, now, tr, old, data, sha, t, sf, "modified")
		res.Events = append(res.Events, ev)
		trust := TrustOwner
		if old != nil {
			trust = old.Trust
		}
		sf.Files[tr.Path] = &Fingerprint{SHA256: sha, Size: size, MTime: mt, Inode: ino, SeenAt: now, Origin: origin,
			Trust: trust, Project: tr.Project, Engine: tr.Engine, Kind: tr.Kind}
		writeSnapshot(env.Paths, sha, data)
		dirty = true
	}
	// Record scopes first seen.
	for _, tr := range trackedFor(targets) {
		scope := tr.Project
		if tr.Kind == "memory" {
			scope = "home:" + filepath.Dir(tr.Path)
		}
		if _, ok := sf.ProjectSeen[scope]; !ok {
			sf.ProjectSeen[scope] = now
			dirty = true
		}
	}
	sort.SliceStable(res.Events, func(i, j int) bool { return res.Events[i].Path < res.Events[j].Path })
	if env.Apply {
		for _, ev := range res.Events {
			b, _ := json.Marshal(ev)
			if err := store.AppendLineCapped(env.Paths.Changes, b, 0o600, ChangesCap); err != nil {
				return res, err
			}
		}
		if dirty {
			if err := SaveStore(env.Paths, sf); err != nil {
				return res, err
			}
		}
	}
	return res, nil
}

func eventID(project, sha string, now time.Time) string {
	if len(sha) > 8 {
		sha = sha[:8]
	}
	return fmt.Sprintf("instr:%s:%s:%d", project, sha, now.Unix())
}

func buildEvent(env Env, now time.Time, tr Tracked, old *Fingerprint, data []byte, sha string, t Target, sf *StoreFile, change string) Event {
	from := now
	oldText := ""
	oldSHA := ""
	prevTrust := TrustOwner
	if old != nil {
		from, oldSHA, prevTrust = old.SeenAt, old.SHA256, old.Trust
		oldText, _ = readSnapshot(env.Paths, old.SHA256)
	} else if s, ok := sf.ProjectSeen[tr.Project]; ok {
		from = s
	}
	ev := Evidence{From: from, To: now, Runs: env.Runs, PrevTrust: prevTrust, Kind: tr.Kind, Engine: tr.Engine, Project: tr.Project}
	if t.Dir != "" {
		emails, _ := ownerIdentity(t.Dir, env.OwnerEmails)
		if tr.Kind == "repo" {
			if rel, err := filepath.Rel(t.Dir, tr.Path); err == nil {
				ev.Commit = commitEvidence(t.Dir, rel, from, now, emails)
			}
		}
		ev.Deps = depEvidence(t.Dir, from, now)
	}
	a := Classify(ev)
	d := ComputeDiff(oldText, string(data))
	title, suggest := Describe(tr, tr.Project, a, d.Added, d.Removed)
	if change == "removed" {
		title = fmt.Sprintf("%s was removed from %s.", tr.Name, tr.Project)
	}
	return Event{ID: eventID(tr.Project, sha+change, now), TS: now, Project: tr.Project, File: tr.Name, Path: tr.Path,
		Engine: tr.Engine, Kind: tr.Kind, Change: change, Writer: a.Writer, Evidence: a.Evidence, Title: title,
		Suggest: suggest, Detail: d.Text, Added: d.Added, Removed: d.Removed, OldSHA: oldSHA, NewSHA: sha, Alert: a.Alert}
}

// RecordOwnWrite refreshes the fingerprint for a file Commandem just wrote, so
// the write never raises a change event. Best effort: it never fails the write.
func RecordOwnWrite(p Paths, project, path string, data []byte) {
	if p.Store == "" || path == "" {
		return
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return
	}
	sf, err := LoadStore(p)
	if err != nil {
		return
	}
	sha := hashBytes(data)
	trust := TrustOwner
	if old := sf.Files[path]; old != nil {
		trust = old.Trust
		if project == "" {
			project = old.Project
		}
	}
	sf.Files[path] = &Fingerprint{SHA256: sha, Size: fi.Size(), MTime: fi.ModTime().UnixNano(), Inode: inodeOf(fi),
		SeenAt: time.Now(), Origin: OriginCommandemWrite, Trust: trust, Project: project, Kind: "repo"}
	writeSnapshot(p, sha, data)
	_ = SaveStore(p, sf)
}

// ReadEvents returns recorded events, oldest first. A corrupt line is skipped.
func ReadEvents(p Paths) []Event {
	data, err := os.ReadFile(p.Changes)
	if err != nil {
		return nil
	}
	var out []Event
	for _, line := range store.SplitLines(data) {
		var e Event
		if json.Unmarshal(line, &e) == nil && e.ID != "" {
			out = append(out, e)
		}
	}
	return out
}

// Pending returns the alert events nobody has accepted yet.
func Pending(p Paths) []Event {
	sf, err := LoadStore(p)
	if err != nil {
		return nil
	}
	var out []Event
	for _, e := range ReadEvents(p) {
		if e.Alert {
			if _, ok := sf.Accepted[e.ID]; !ok {
				out = append(out, e)
			}
		}
	}
	return out
}

// AlertCount is the number of unaccepted alerts for a project.
func AlertCount(p Paths, project string) int {
	n := 0
	for _, e := range Pending(p) {
		if e.Project == project {
			n++
		}
	}
	return n
}

// Accept finds one change by id and, when apply is true, clears its attention
// item. With apply false it only reports what would be cleared.
func Accept(p Paths, id string, apply bool) (Event, error) {
	var found *Event
	for _, e := range ReadEvents(p) {
		if e.ID == id {
			e := e
			found = &e
		}
	}
	if found == nil {
		return Event{}, fmt.Errorf("no instruction change with id %q", id)
	}
	if !apply {
		return *found, nil
	}
	sf, err := LoadStore(p)
	if err != nil {
		return Event{}, err
	}
	sf.Accepted[id] = time.Now()
	return *found, SaveStore(p, sf)
}

// MarkTrusted marks a tracked file as the owner's. With apply false it only reports.
func MarkTrusted(p Paths, path string, apply bool) (*Fingerprint, error) {
	sf, err := LoadStore(p)
	if err != nil {
		return nil, err
	}
	fp := sf.Files[path]
	if fp == nil {
		return nil, fmt.Errorf("%s is not a tracked instruction file", path)
	}
	if apply {
		fp.Trust = TrustOwner
		sf.Trusted[path] = time.Now()
		if err := SaveStore(p, sf); err != nil {
			return nil, err
		}
	}
	return fp, nil
}
