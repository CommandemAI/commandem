// Package expseal seals an experiment study tree: it copies the kept
// records into <support>/sealed/<id>/ with a hash manifest, a per-attempt
// unit ledger and a checkout capture, so the study's evidence can be proven
// unmodified and its unit count cannot shrink silently. It never deletes or
// moves anything in the source tree (the experiment seal design note (internal)); the
// later `drop` step is deliberately not built.
package expseal

import "time"

const SchemaVersion = 1

// Options configure one seal run. Zero values take the documented defaults.
type Options struct {
	StudyPath       string        // absolute path of the study directory
	SealedRoot      string        // <support>/sealed
	AnchorDir       string        // where <id>.seal.json anchors are written/read
	Apply           bool          // false = dry run, writes nothing
	IncludeRecent   bool          // lift the recently-modified guard
	RecentWindow    time.Duration // default 48h
	AckMissing      []string      // prereg, results, transcripts
	Reason          string        // required with AckMissing
	SealerCommit    string
	Now             time.Time
	SmallStudyBytes int64 // default 200 MB: kept whole, checkouts included
	UntrackedCap    int64 // default 20 MB per checkout
	Workers         int   // default 6
}

func (o *Options) defaults() {
	if o.RecentWindow == 0 {
		o.RecentWindow = 48 * time.Hour
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.SmallStudyBytes == 0 {
		o.SmallStudyBytes = 200 << 20
	}
	if o.UntrackedCap == 0 {
		o.UntrackedCap = 20 << 20
	}
	if o.Workers == 0 {
		o.Workers = 6
	}
}

// Report is the dry-run (and apply) summary, emitted under the `seal` key.
type Report struct {
	ID          string `json:"id"`
	SourcePath  string `json:"source_path"`
	Applied     bool   `json:"applied"`
	SealedPath  string `json:"sealed_path,omitempty"`
	KeptWhole   bool   `json:"kept_whole"`
	KeptWholeBy string `json:"kept_whole_reason,omitempty"`

	Kept struct {
		Files      int              `json:"files"`
		Bytes      int64            `json:"bytes"`
		ByCategory map[string]int64 `json:"bytes_by_category"`
		Largest    []PathSize       `json:"largest"`
	} `json:"kept"`

	WouldDrop struct {
		Paths     int              `json:"paths"`
		Bytes     int64            `json:"bytes"`
		ByClass   map[string]int64 `json:"bytes_by_class"`
		Largest   []DropEntry      `json:"largest"`
		ListSHA   string           `json:"drop_list_sha256"`
		List      []DropEntry      `json:"list"`
		NotEnable string           `json:"note"`
	} `json:"would_drop"`

	Unclassified      []PathSize `json:"unclassified"`
	UnclassifiedCount int        `json:"unclassified_count"`
	UnclassifiedBytes int64      `json:"unclassified_bytes"`

	Excluded []Excluded `json:"excluded"`

	Units  Census           `json:"units"`
	Checks []CheckoutReport `json:"checkouts"`

	Recent struct {
		Newest string `json:"newest_path,omitempty"`
		At     string `json:"newest_modified,omitempty"`
	} `json:"recent"`

	AckedGaps []string `json:"acknowledged_gaps,omitempty"`
	Refusals  []string `json:"refusals"`
	Notes     []string `json:"notes,omitempty"`

	SealSHA string `json:"manifest_sha256,omitempty"` // apply only
}

type PathSize struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// DropEntry is one path a later drop would remove. Class is cache, lock or
// checkout.
type DropEntry struct {
	Path   string `json:"path"`
	Class  string `json:"class"`
	Bytes  int64  `json:"bytes"`
	Files  int    `json:"files"`
	Reason string `json:"reason"`
}

// Excluded is a path the seal never copied, hashed or opened.
type Excluded struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	Dir    bool   `json:"dir,omitempty"`
	Reason string `json:"reason"`
}

type Census struct {
	DenominatorSource  string         `json:"denominator_source"`
	Planned            int            `json:"planned"`
	Attempts           int            `json:"attempts"`
	ByState            map[string]int `json:"by_state"`
	TranscriptsPresent int            `json:"transcripts_present"`
	TranscriptsMissing int            `json:"transcripts_missing"`
}

type CheckoutReport struct {
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Files    int    `json:"files"`
	Dropped  bool   `json:"would_drop"`
	Captured bool   `json:"captured"`
	Problem  string `json:"problem,omitempty"`
}

// Row types (serialized as JSONL in the seal).

type UnitRow struct {
	Schema        int             `json:"schema"`
	Study         string          `json:"study"`
	Unit          string          `json:"unit"`
	Attempt       int             `json:"attempt"`
	Final         bool            `json:"final"`
	Planned       bool            `json:"planned"`
	Arm           string          `json:"arm"`
	Control       bool            `json:"control"`
	State         string          `json:"state"`
	Outcome       Outcome         `json:"outcome"`
	ModelDeclared string          `json:"model_declared"`
	ModelResolved string          `json:"model_resolved"`
	CostUSD       any             `json:"cost_usd"`
	Started       string          `json:"started"`
	Ended         string          `json:"ended"`
	TimeSource    string          `json:"time_source"`
	Evidence      []Evidence      `json:"evidence"`
	Transcript    TranscriptState `json:"transcript"`
	Checkout      string          `json:"checkout,omitempty"`
}

type Outcome struct {
	Claimed any    `json:"claimed,omitempty"`
	Status  string `json:"status"`
	Error   any    `json:"error,omitempty"`
}

type Evidence struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type TranscriptState struct {
	State    string   `json:"state"`
	LookedIn []string `json:"looked_in,omitempty"`
}

type CheckoutRow struct {
	Path        string       `json:"path"`
	Bytes       int64        `json:"bytes"`
	Files       int          `json:"files"`
	KeptWhole   bool         `json:"kept_whole"`
	Remote      *RemoteInfo  `json:"remote,omitempty"`
	BaseCommit  string       `json:"base_commit,omitempty"`
	BaseSource  string       `json:"base_commit_source,omitempty"`
	HeadCommit  string       `json:"head_commit,omitempty"`
	HeadTree    string       `json:"head_tree,omitempty"`
	Shallow     bool         `json:"shallow"`
	Local       *PatchInfo   `json:"local_commits,omitempty"`
	Worktree    *PatchInfo   `json:"worktree,omitempty"`
	Untracked   *ArchiveInfo `json:"untracked,omitempty"`
	Ignored     *IgnoredInfo `json:"ignored,omitempty"`
	StateSHA256 string       `json:"state_sha256,omitempty"`
	Problem     string       `json:"problem,omitempty"`
	LocalLog    []string     `json:"local_commit_log,omitempty"`
}

type RemoteInfo struct {
	URL      string `json:"url"`
	Source   string `json:"source"`
	Verified bool   `json:"verified"`
}

type PatchInfo struct {
	Count  int    `json:"count"`
	Patch  string `json:"patch,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Bytes  int    `json:"bytes"`
}

type ArchiveInfo struct {
	Count   int    `json:"count"`
	Archive string `json:"archive,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Bytes   int64  `json:"bytes"`
}

type IgnoredInfo struct {
	Entries  int  `json:"entries"`
	Captured bool `json:"captured"`
}

// SealMeta is SEAL.json: written last, anchored outside the seal directory.
type SealMeta struct {
	Schema           int        `json:"schema"`
	ID               string     `json:"id"`
	SealedAt         string     `json:"sealed_at"`
	ManifestSHA256   string     `json:"manifest_sha256"`
	UnitsSHA256      string     `json:"units_sha256"`
	PlannedIDsSHA256 string     `json:"planned_ids_sha256"`
	KeptFiles        int        `json:"kept_files"`
	KeptBytes        int64      `json:"kept_bytes"`
	DroppedPaths     int        `json:"dropped_paths"`
	DroppedBytes     int64      `json:"dropped_bytes"`
	DropListSHA256   string     `json:"drop_list_sha256"`
	Counts           SealCounts `json:"counts"`
	DenominatorSrc   string     `json:"denominator_source"`
	AckedGaps        []string   `json:"acknowledged_gaps,omitempty"`
	SealerCommit     string     `json:"sealer_commit"`
}

type SealCounts struct {
	Planned  int            `json:"planned"`
	Attempts int            `json:"attempts"`
	ByState  map[string]int `json:"by_state"`
}
