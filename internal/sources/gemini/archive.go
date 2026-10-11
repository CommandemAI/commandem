package gemini

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	archiveByteLimit       = 8 * 1024 * 1024
	archiveLineLimit       = 1024 * 1024
	archiveMessageLimit    = 2000
	archiveMarkerByteLimit = 64 * 1024
	archiveJSONDepthLimit  = 64
	archiveJSONValueLimit  = 200000
)

var (
	errArchiveOwnership = errors.New("Gemini archive ownership is unavailable or changed")
	errArchiveSchema    = errors.New("Gemini archive declared identity or schema is unsupported")
	errArchiveRead      = errors.New("Gemini archive could not be read consistently")
)

// Archive contains the complete current saved messages within the selected-read
// bounds. Degraded evidence cannot establish a unique call/result association.
// Gaps contain fixed diagnostics only, never saved content or filesystem paths.
type Archive struct {
	Messages []json.RawMessage
	Degraded bool
	Gaps     []string
}

// ReadArchiveAt reads one exact path from the selected Profile/project inventory.
// Folding follows Gemini CLI 0.59 ChatRecordingService: an ID update replaces a
// whole message in its original position, snapshots replace the set, and rewind
// removes its target and suffix. Unknown rewind targets degrade without deleting
// unrelated evidence. History/Matrix and live Gemini behavior are unchanged.
// Filesystem checks qualify this retained read, not hostile or unseen writers.
func ReadArchiveAt(profileHome, workingDir, path, sessionID string) (Archive, error) {
	if workingDir == "" || path == "" || sessionID == "" {
		return Archive{}, errArchiveOwnership
	}
	owner, err := archiveOwnershipAt(profileHome, workingDir, path)
	if err != nil {
		return Archive{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Archive{}, errArchiveRead
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !sameArchiveFile(owner.selected, before) || !before.Mode().IsRegular() {
		return Archive{}, errArchiveRead
	}
	data, err := io.ReadAll(io.LimitReader(f, archiveByteLimit+1))
	if err != nil {
		return Archive{}, errArchiveRead
	}
	bound := len(data) > archiveByteLimit
	if bound {
		data = data[:archiveByteLimit]
		if strings.HasSuffix(path, ".jsonl") {
			// A bounded final fragment is not a complete saved record.
			if end := bytes.LastIndexByte(data, '\n'); end >= 0 {
				data = data[:end+1]
			} else {
				data = nil
			}
		}
	}
	fold := archiveFold{sessionID: sessionID, positions: map[string]int{}}
	sum := sha256.Sum256([]byte(workingDir))
	fold.projectHash = hex.EncodeToString(sum[:])
	fold.archive.Messages = []json.RawMessage{}
	fold.archive.Gaps = []string{}
	if bound {
		fold.degrade("selected archive exceeds the byte limit")
	}
	if strings.HasSuffix(path, ".json") {
		err = fold.apply(data)
	} else {
		for len(data) > 0 {
			end := bytes.IndexByte(data, '\n')
			if end < 0 {
				end = len(data)
			}
			line := data[:end]
			if len(line) > archiveLineLimit {
				fold.degrade("archive record exceeds the line limit")
			} else if len(bytes.TrimSpace(line)) > 0 {
				if err = fold.apply(line); err != nil {
					break
				}
			}
			if end == len(data) {
				break
			}
			data = data[end+1:]
		}
	}
	if err != nil {
		return Archive{}, err
	}
	if !fold.sawSession {
		return Archive{}, errArchiveSchema
	}
	if !fold.sawHash {
		fold.gap("project hash is not retained; project ownership uses saved markers")
	}
	after, err := f.Stat()
	if err != nil || !sameArchiveFile(before, after) {
		return Archive{}, errArchiveRead
	}
	current, err := archiveOwnershipAt(profileHome, workingDir, path)
	if err != nil || !owner.same(current) || !sameArchiveFile(after, current.selected) {
		return Archive{}, errArchiveOwnership
	}
	return fold.archive, nil
}

type archiveMarker struct {
	info os.FileInfo
	raw  []byte
}

type archiveOwner struct {
	root, project string
	selected      os.FileInfo
	markers       [2]archiveMarker
}

func archiveOwnershipAt(profileHome, workingDir, path string) (archiveOwner, error) {
	paths, err := transcriptPathsAt(profileHome, workingDir)
	if err != nil {
		return archiveOwner{}, errArchiveOwnership
	}
	listed := false
	for _, candidate := range paths {
		if candidate == path {
			listed = true
			break
		}
	}
	root, available := geminiHomeAt(profileHome)
	if !listed || !available {
		return archiveOwner{}, errArchiveOwnership
	}
	owner := archiveOwner{root: root, project: filepath.Base(filepath.Dir(filepath.Dir(path)))}
	owner.selected, err = os.Stat(path)
	if err != nil || !owner.selected.Mode().IsRegular() {
		return archiveOwner{}, errArchiveOwnership
	}
	count := 0
	for i, base := range []string{"tmp", "history"} {
		markerPath := filepath.Join(root, base, owner.project, ".project_root")
		marker, err := readArchiveMarker(markerPath)
		if err != nil {
			return archiveOwner{}, errArchiveOwnership
		}
		if marker.info != nil {
			if strings.TrimSpace(string(marker.raw)) != workingDir {
				return archiveOwner{}, errArchiveOwnership
			}
			count++
		}
		owner.markers[i] = marker
	}
	if count == 0 {
		return archiveOwner{}, errArchiveOwnership
	}
	return owner, nil
}

func readArchiveMarker(path string) (archiveMarker, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return archiveMarker{}, nil
	}
	if err != nil {
		return archiveMarker{}, errArchiveOwnership
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return archiveMarker{}, errArchiveOwnership
	}
	raw, err := io.ReadAll(io.LimitReader(f, archiveMarkerByteLimit+1))
	if err != nil || len(raw) > archiveMarkerByteLimit {
		return archiveMarker{}, errArchiveOwnership
	}
	after, err := f.Stat()
	current, pathErr := os.Stat(path)
	if err != nil || pathErr != nil || !sameArchiveFile(before, after) || !sameArchiveFile(after, current) {
		return archiveMarker{}, errArchiveOwnership
	}
	return archiveMarker{info: after, raw: raw}, nil
}

func sameArchiveFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.Mode() == b.Mode() && a.ModTime().Equal(b.ModTime())
}

func (a archiveOwner) same(b archiveOwner) bool {
	if a.root != b.root || a.project != b.project || !sameArchiveFile(a.selected, b.selected) {
		return false
	}
	for i, left := range a.markers {
		right := b.markers[i]
		if (left.info == nil) != (right.info == nil) || !bytes.Equal(left.raw, right.raw) {
			return false
		}
		if left.info != nil && !sameArchiveFile(left.info, right.info) {
			return false
		}
	}
	return true
}

type archiveFold struct {
	archive                Archive
	sessionID, projectHash string
	sawSession, sawHash    bool
	positions              map[string]int
}

func (f *archiveFold) gap(reason string) {
	for _, old := range f.archive.Gaps {
		if old == reason {
			return
		}
	}
	f.archive.Gaps = append(f.archive.Gaps, reason)
}

func (f *archiveFold) degrade(reason string) {
	f.archive.Degraded = true
	f.gap(reason)
}

func (f *archiveFold) identity(record map[string]json.RawMessage) error {
	for _, field := range []string{"sessionId", "projectHash", "kind"} {
		raw, present := record[field]
		if !present {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return errArchiveSchema
		}
		switch field {
		case "sessionId":
			if value != f.sessionID {
				return errArchiveOwnership
			}
			f.sawSession = true
		case "projectHash":
			if value != f.projectHash {
				return errArchiveOwnership
			}
			f.sawHash = true
		case "kind":
			if value == "subagent" {
				return errArchiveOwnership
			}
		}
	}
	return nil
}

func (f *archiveFold) apply(raw []byte) error {
	shape, err := validateArchiveJSON(raw)
	if shape.ambiguousOwner {
		return errArchiveOwnership
	}
	if err != nil {
		f.degrade("archive contains malformed or ambiguous JSON records")
		return nil
	}
	var record map[string]json.RawMessage
	if json.Unmarshal(raw, &record) != nil || record == nil {
		f.degrade("archive record schema is unsupported")
		return nil
	}
	if err := f.identity(record); err != nil {
		return err
	}
	var update map[string]json.RawMessage
	if set, exists := record["$set"]; exists {
		if json.Unmarshal(set, &update) != nil || update == nil {
			f.degrade("archive metadata update schema is unsupported")
			return nil
		}
		if err := f.identity(update); err != nil {
			return err
		}
	}
	for _, container := range []map[string]json.RawMessage{record, update} {
		if messages, exists := container["messages"]; exists {
			if err := f.snapshotIdentity(messages); err != nil {
				return err
			}
		}
	}
	if shape.duplicate {
		f.degrade("archive contains malformed or ambiguous JSON records")
		return nil
	}
	operations := 0
	for _, field := range []string{"$set", "$rewindTo", "messages"} {
		if _, present := record[field]; present {
			operations++
		}
	}
	if record["id"] != nil || record["type"] != nil {
		operations++
	}
	if operations > 1 {
		// Official saved records carry one fold operation. Do not invent a
		// precedence for ambiguous snapshots/rewinds/message updates.
		f.degrade("archive record combines unsupported fold operations")
		return nil
	}
	if update != nil {
		if messages, exists := update["messages"]; exists {
			return f.snapshot(messages)
		}
		return nil
	}
	if rewind, exists := record["$rewindTo"]; exists {
		var id string
		if json.Unmarshal(rewind, &id) != nil || id == "" {
			f.degrade("archive rewind target is unavailable")
			return nil
		}
		position, found := f.positions[id]
		if !found {
			f.degrade("archive rewind target is unavailable")
			return nil
		}
		f.archive.Messages = f.archive.Messages[:position]
		f.reindex()
		return nil
	}
	if messages, exists := record["messages"]; exists {
		return f.snapshot(messages)
	}
	if _, hasID := record["id"]; hasID || record["type"] != nil {
		f.message(json.RawMessage(raw), false)
		return nil
	}
	// Official headers and metadata-only updates carry no message. Unknown
	// top-level records cannot silently masquerade as supported observations.
	if record["sessionId"] == nil && record["projectHash"] == nil {
		f.degrade("archive record schema is unsupported")
	}
	return nil
}

// Check declared ownership before duplicate/hybrid handling can skip a saved
// snapshot. This does not change the folded messages or invent an operation
// precedence, and checks all bounded elements rather than just retained ones.
func (f *archiveFold) snapshotIdentity(raw json.RawMessage) error {
	var messages []json.RawMessage
	if json.Unmarshal(raw, &messages) != nil {
		return nil
	}
	for _, message := range messages {
		var record map[string]json.RawMessage
		if json.Unmarshal(message, &record) == nil && record != nil {
			if err := f.identity(record); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f *archiveFold) snapshot(raw json.RawMessage) error {
	var messages []json.RawMessage
	if json.Unmarshal(raw, &messages) != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		f.degrade("archive message snapshot schema is unsupported")
		return nil
	}
	f.archive.Messages = []json.RawMessage{}
	f.positions = map[string]int{}
	seen := map[string]bool{}
	for _, message := range messages {
		// Validate every declared owner before the retention cap can drop a
		// message. Snapshot and appended records share the same refusal rule.
		var record map[string]json.RawMessage
		if json.Unmarshal(message, &record) == nil && record != nil {
			if err := f.identity(record); err != nil {
				return err
			}
		}
		id, _, valid := archiveMessageFields(message)
		if valid && id != "" {
			if seen[id] {
				f.degrade("archive snapshot contains duplicate message IDs")
			}
			seen[id] = true
		}
		f.message(message, true)
	}
	return nil
}

func (f *archiveFold) message(raw json.RawMessage, allowAnonymous bool) {
	id, _, valid := archiveMessageFields(raw)
	if !valid {
		f.degrade("archive message schema is unsupported")
		return
	}
	if id == "" && !allowAnonymous {
		f.degrade("archive message update has no retained ID")
		return
	}
	copy := bytes.Clone(raw)
	if position, found := f.positions[id]; id != "" && found {
		f.archive.Messages[position] = copy
		return
	}
	if len(f.archive.Messages) >= archiveMessageLimit {
		f.degrade("archive exceeds the folded message limit")
		return
	}
	if id != "" {
		f.positions[id] = len(f.archive.Messages)
	}
	f.archive.Messages = append(f.archive.Messages, copy)
}

func (f *archiveFold) reindex() {
	f.positions = map[string]int{}
	for i, raw := range f.archive.Messages {
		id, _, valid := archiveMessageFields(raw)
		if valid && id != "" {
			f.positions[id] = i
		}
	}
}

// Decode only exact saved-schema keys. encoding/json's struct matching would
// otherwise let an ID/Type alias change a fold slot, then disappear when a
// later canonical update replaces that whole message.
func archiveMessageFields(raw json.RawMessage) (id, kind string, valid bool) {
	var record map[string]json.RawMessage
	if json.Unmarshal(raw, &record) != nil || record == nil {
		return "", "", false
	}
	for key := range record {
		if key != "id" && strings.EqualFold(key, "id") || key != "type" && strings.EqualFold(key, "type") {
			return "", "", false
		}
	}
	if json.Unmarshal(record["type"], &kind) != nil || kind == "" {
		return "", "", false
	}
	if rawID, present := record["id"]; present {
		if json.Unmarshal(rawID, &id) != nil || bytes.Equal(bytes.TrimSpace(rawID), []byte("null")) {
			return "", "", false
		}
	}
	return id, kind, true
}

type archiveJSONShape struct {
	duplicate, ambiguousOwner bool
}

// Validate keys before encoding/json can discard duplicates. Depth and value
// counts bound recursive validation independently of the selected byte limit.
func validateArchiveJSON(raw []byte) (archiveJSONShape, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	shape := archiveJSONShape{}
	values := 0
	const (
		opaque = iota
		rootOwner
		metadataOwner
		snapshotArray
		snapshotOwner
	)
	var value func(int, int) error
	value = func(depth, location int) error {
		values++
		if depth > archiveJSONDepthLimit || values > archiveJSONValueLimit {
			return errArchiveSchema
		}
		token, err := decoder.Token()
		if err != nil {
			return errArchiveSchema
		}
		delim, container := token.(json.Delim)
		if !container {
			return nil
		}
		switch delim {
		case '{':
			keys := map[string]bool{}
			for decoder.More() {
				token, err := decoder.Token()
				key, ok := token.(string)
				if err != nil || !ok {
					return errArchiveSchema
				}
				if keys[key] {
					shape.duplicate = true
					owner := location == rootOwner || location == metadataOwner || location == snapshotOwner
					if owner && (key == "sessionId" || key == "projectHash" || key == "kind") ||
						location == rootOwner && key == "$set" ||
						(location == rootOwner || location == metadataOwner) && key == "messages" {
						shape.ambiguousOwner = true
					}
				}
				keys[key] = true
				next := opaque
				if location == rootOwner && key == "$set" {
					next = metadataOwner
				} else if (location == rootOwner || location == metadataOwner) && key == "messages" {
					next = snapshotArray
				}
				if err := value(depth+1, next); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim('}') {
				return errArchiveSchema
			}
		case '[':
			next := opaque
			if location == snapshotArray {
				next = snapshotOwner
			}
			for decoder.More() {
				if err := value(depth+1, next); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim(']') {
				return errArchiveSchema
			}
		default:
			return errArchiveSchema
		}
		return nil
	}
	if err := value(0, rootOwner); err != nil {
		return shape, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return shape, errArchiveSchema
	}
	return shape, nil
}
