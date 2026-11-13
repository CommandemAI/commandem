package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const journalShortHelp = "Read content-free journal facts. Writes are not enabled pending privacy audit release. Not tamper proof; ordinary startup migration may occur."
const journalMaxShow = 1000

// The command delegates all journal reads/writes to the package. The interface
// permits command-boundary controls without exporting the package's fsops seam.
type journalCommandAPI interface {
	Scan(journal.Cursor, func(journal.Ref, journal.Event) bool) (journal.Cursor, journal.ScanStats, error)
	RunMarks() (map[string]journal.RunMark, time.Time, journal.ScanStats, error)
	Verify() journal.Report
}

// No production initialization is supplied. A successful privacy metadata
// transport test is NOT permission to install this binding. Coordinator release
// of producer launch-path privacy plus CLI qualification is required first.
type journalCommandWriter interface {
	Birth() (journal.BirthStamp, bool, error)
	Enable(context.Context) (journal.BirthStamp, error)
	Repair(context.Context, bool) (journal.RepairResult, error)
	RestoreBirth(context.Context, bool) (journal.RepairResult, error)
	AppendBatch(context.Context, []journal.Event) ([]journal.Ref, error)
}
type journalCommandWriteBindings struct {
	RunPrivacy journal.RunPrivacyReader
	// Required side-effect-free consumer guard before run-source lookup. It must
	// use the package's native/startup/current protected roots, not trust an
	// override as proof of isolation. CheckWriteContext supplies that shared
	// preflight; binding still waits for explicit producer privacy release.
	BeforeLookup func(context.Context) error
	NewWriter    func(journal.SubjectAdmission) journalCommandWriter
}

var journalCommandWrites *journalCommandWriteBindings // nil: no production writer
var errJournalWritesUnavailable = errors.New("journal writes are not enabled: privacy producer audit and command binding are pending")

func journalWriteBinding(ctx context.Context) (*journalCommandWriteBindings, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := journalMarkAdmission(ctx); err != nil {
		return nil, err
	}
	d := journalCommandWrites
	if d == nil || d.RunPrivacy == nil || d.BeforeLookup == nil || d.NewWriter == nil {
		return nil, errJournalWritesUnavailable
	}
	if err := d.BeforeLookup(ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return d, nil
}

var journalCommandSource = func() journalCommandAPI {
	// InspectionPath does not migrate the legacy support directory on a read.
	return &journal.Journal{Dir: support.InspectionPath("journal")}
}
var journalCommandFindRuns = journalFindRuns

func registerJournalFlags(fs *pflag.FlagSet) {
	fs.Bool("json", false, "Emit machine-readable journal data under a named key.")
	fs.String("type", "", "With show: exact event type filter.")
	fs.StringArray("run", nil, "Run id (repeat to filter show or mark several runs in one batch).")
	fs.String("mission", "", "With show: exact Mission reference filter.")
	fs.String("since", "", "With show: positive Go-duration lookback, for example 24h.")
	fs.IntP("limit", "n", 100, "With show: number of newest matching events (1 to 1000), in file order.")
	fs.Bool("seen", false, "With mark: record an unconfirmed seen act; never proof of the owner.")
	fs.Bool("dismiss", false, "With mark: record an unconfirmed dismiss act; does not clear a failed row.")
	fs.String("reason", "", "With mark: optional reason, at most 200 characters, always redacted.")
	fs.Bool("repair", false, "With verify: explicitly preserve unpublished/orphan bytes before repair; unavailable until write binding is released.")
	fs.Bool("restore-birth", false, "With verify: restore only the original missing birth stamp from intact active checkpoint; never reset cut-over.")
	fs.Bool("dry-run", false, "With verify --repair or --restore-birth: preview with no writes.")
	fs.Bool("yes", false, "With enable or a mutating verify operation: confirm this explicit administration once.")
}

type journalEventRow struct {
	Ref   journal.Ref   `json:"ref"`
	Event journal.Event `json:"event"`
	Newer bool          `json:"newer,omitempty"`
}

// A named envelope avoids promoted MarshalJSON hiding the addressing fields.
// Newer envelope bytes remain intact under event instead of losing unknown keys.
func (r journalEventRow) MarshalJSON() ([]byte, error) {
	raw := r.Event.Raw
	if r.Event.V <= journal.Version || len(raw) == 0 {
		var err error
		raw, err = json.Marshal(r.Event)
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(struct {
		Ref   journal.Ref     `json:"ref"`
		Event json.RawMessage `json:"event"`
		Newer bool            `json:"newer,omitempty"`
	}{r.Ref, raw, r.Newer})
}

type journalShowPayload struct {
	Schema  int                    `json:"schema"`
	Events  []journalEventRow      `json:"events"`
	Cursor  journal.Cursor         `json:"cursor"`
	Sources []journal.SourceStatus `json:"sources"`
	Stats   journal.ScanStats      `json:"stats"`
	Error   string                 `json:"error,omitempty"`
}
type journalMarksPayload struct {
	Schema  int                    `json:"schema"`
	Birth   *time.Time             `json:"birth"`
	Runs    []journal.RunMark      `json:"runs"`
	Sources []journal.SourceStatus `json:"sources"`
	Stats   journal.ScanStats      `json:"stats"`
	Error   string                 `json:"error,omitempty"`
}
type journalMarkPayload struct {
	Schema    int           `json:"schema"`
	Action    string        `json:"action"`
	RunIDs    []string      `json:"run_ids"`
	Refs      []journal.Ref `json:"refs"`
	Confirmed bool          `json:"confirmed"`
	Label     string        `json:"label"`
}

func cmdJournal(cmd *cobra.Command, args []string) int {
	action := "show"
	if len(args) > 1 {
		return journalCommandError(2, "journal accepts one action: show, marks, mark, enable, or verify")
	}
	if len(args) == 1 {
		action = args[0]
	}
	switch action {
	case "show", "marks", "mark", "enable", "verify":
	default:
		return journalCommandError(2, "unknown journal action")
	}
	if code := journalValidateModeFlags(cmd, action); code != 0 {
		return code
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if action == "mark" {
		return journalMarkCommand(cmd, asJSON)
	}
	if action == "enable" {
		return journalAdminCommand(cmd, action, asJSON)
	}
	if action == "verify" {
		repair, _ := cmd.Flags().GetBool("repair")
		restore, _ := cmd.Flags().GetBool("restore-birth")
		if repair || restore {
			return journalAdminCommand(cmd, action, asJSON)
		}
	}
	source := journalCommandSource()
	switch action {
	case "show":
		return journalShowCommand(cmd, source, asJSON)
	case "marks":
		return journalMarksCommand(source, asJSON)
	case "verify":
		report := source.Verify()
		if asJSON {
			if emitJSON(map[string]any{"journal_verify": report}) != 0 {
				return 1
			}
		} else {
			if report.NeverWritten {
				fmt.Fprintln(os.Stdout, "Journal has never been written.")
			} else {
				for _, f := range report.Findings {
					level := "reported"
					if f.Severe {
						level = "severe"
					}
					fmt.Fprintf(os.Stdout, "%s: %s (%d)\n", journalInline(f.Kind), level, f.Count)
				}
				fmt.Fprintln(os.Stdout, "Integrity checks are not tamper proof. A same-user process can rewrite a segment and its seal together.")
			}
		}
		if report.HasSevere() {
			return 1
		}
		return 0
	}
	return 2
}
func journalValidateModeFlags(cmd *cobra.Command, action string) int {
	allowed := map[string]bool{"json": true}
	switch action {
	case "show":
		for _, k := range []string{"type", "run", "mission", "since", "limit"} {
			allowed[k] = true
		}
	case "mark":
		for _, k := range []string{"run", "seen", "dismiss", "reason"} {
			allowed[k] = true
		}
	case "enable":
		allowed["yes"] = true
	case "verify":
		for _, k := range []string{"repair", "restore-birth", "dry-run", "yes"} {
			allowed[k] = true
		}
	}
	for _, k := range []string{"type", "run", "mission", "since", "limit", "seen", "dismiss", "reason", "repair", "restore-birth", "dry-run", "yes"} {
		if cmd.Flags().Changed(k) && !allowed[k] {
			return journalCommandError(2, "--"+k+" is not available with journal "+action)
		}
	}
	if action == "verify" {
		repair, _ := cmd.Flags().GetBool("repair")
		restore, _ := cmd.Flags().GetBool("restore-birth")
		if repair && restore {
			return journalCommandError(2, "choose --repair or --restore-birth, not both")
		}
		if !repair && !restore && (cmd.Flags().Changed("dry-run") || cmd.Flags().Changed("yes")) {
			return journalCommandError(2, "--dry-run and --yes require --repair or --restore-birth")
		}
	}
	return 0
}

func journalAdminCommand(cmd *cobra.Command, action string, asJSON bool) int {
	yes, _ := cmd.Flags().GetBool("yes")
	dry, _ := cmd.Flags().GetBool("dry-run")
	if !dry && !yes {
		return journalCommandError(2, "explicit journal administration requires --yes; use verify --repair --dry-run to inspect first")
	}
	d, err := journalWriteBinding(cmd.Context())
	if err != nil {
		return journalCommandError(1, err.Error())
	}
	w := d.NewWriter(journal.SubjectAdmissionFromRunPrivacy(d.RunPrivacy))
	if w == nil {
		return journalCommandError(1, errJournalWritesUnavailable.Error())
	}
	if action == "enable" {
		b, err := w.Enable(cmd.Context())
		if err != nil {
			return journalCommandError(1, err.Error())
		}
		if asJSON {
			return emitJSON(map[string]any{"journal_enable": map[string]any{"schema": 1, "birth": b}})
		}
		fmt.Fprintln(os.Stdout, "Journal enabled with its original durable cut-over. This is not owner proof.")
		return 0
	}
	restore, _ := cmd.Flags().GetBool("restore-birth")
	var r journal.RepairResult
	if restore {
		r, err = w.RestoreBirth(cmd.Context(), dry)
	} else {
		r, err = w.Repair(cmd.Context(), dry)
	}
	if err != nil {
		applied := 0
		for _, a := range r.Actions {
			if a.Applied {
				applied++
			}
		}
		cause := fmt.Sprintf("journal administration failed: %v (changed=%t actions=%d applied=%d manual_required=%t)", err, r.Changed, len(r.Actions), applied, r.ManualRequired)
		if errors.Is(err, journal.ErrRepairMayApplied) || r.Changed || applied > 0 {
			cause += "; outcome may be partial, inspect artifacts before retry"
		}
		return journalCommandError(1, cause)
	}
	if asJSON {
		if emitJSON(map[string]any{"journal_repair": map[string]any{"schema": 1, "result": r, "restore_birth": restore}}) != 0 {
			return 1
		}
	}
	if !asJSON {
		fmt.Fprintf(os.Stdout, "Journal repair preview=%t changed=%t actions=%d. Preserved artifacts are inspection evidence, not owner proof.\n", r.DryRun, r.Changed, len(r.Actions))
	}
	return 0
}
func journalMarkCommand(cmd *cobra.Command, asJSON bool) int {
	seen, _ := cmd.Flags().GetBool("seen")
	dismiss, _ := cmd.Flags().GetBool("dismiss")
	if seen == dismiss {
		return journalCommandError(2, "journal mark requires exactly one of --seen or --dismiss")
	}
	ids, _ := cmd.Flags().GetStringArray("run")
	if len(ids) == 0 {
		return journalCommandError(2, "journal mark requires --run")
	}
	unique := make([]string, 0, len(ids))
	found := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return journalCommandError(2, "journal mark refuses an empty run id")
		}
		if !found[id] {
			found[id] = true
			unique = append(unique, id)
		}
	}
	if len(unique) > journal.MaxBatchEvents {
		return journalCommandError(2, fmt.Sprintf("journal mark accepts at most %d runs in one batch", journal.MaxBatchEvents))
	}
	reason, _ := cmd.Flags().GetString("reason")
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return journalCommandError(2, "journal mark reason is longer than 200 characters")
	}
	reason, _ = secrets.Redact(reason) // never the env-disableable display helper
	if utf8.RuneCountInString(reason) > 200 {
		return journalCommandError(2, "redacted journal mark reason is longer than 200 characters")
	}
	d, err := journalWriteBinding(cmd.Context())
	if err != nil {
		return journalCommandError(1, err.Error())
	}
	runs, err := journalCommandFindRuns(unique)
	if err != nil {
		return journalCommandError(1, err.Error())
	}
	typ, action := journal.OwnerSeen, "seen"
	if dismiss {
		typ, action = journal.OwnerDismissed, "dismissed"
	}
	payload, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil {
		return journalCommandError(1, "could not encode journal mark")
	}
	events := make([]journal.Event, 0, len(unique))
	for _, id := range unique {
		r := runs[id]
		if r == nil || r.Project == "" {
			return journalCommandError(1, "run has no recorded project: "+id)
		}
		events = append(events, journal.Event{Type: typ, Origin: journal.Origin{Binary: resolveVersion()}, Subject: journal.Subject{Project: r.Project, Run: id}, Actor: journal.Actor{Kind: "unknown", Basis: "none", Proof: nil}, Idem: typ + ":" + id, Payload: payload})
	}
	admit := journal.SubjectAdmissionFromRunPrivacy(d.RunPrivacy)
	for _, e := range events {
		privacy, err := admit(cmd.Context(), e.Subject)
		if err != nil {
			return journalCommandError(1, err.Error())
		}
		if privacy == journal.SubjectPrivate {
			return journalCommandError(1, journal.ErrSubjectPrivate.Error())
		}
		if privacy != journal.SubjectPersistent {
			return journalCommandError(1, journal.ErrSubjectPrivacyUnknown.Error())
		}
	}
	w := d.NewWriter(admit)
	if w == nil {
		return journalCommandError(1, errJournalWritesUnavailable.Error())
	}
	_, present, err := w.Birth()
	if err != nil {
		return journalCommandError(1, "journal source integrity: "+err.Error())
	}
	if !present {
		return journalCommandError(1, "journal is not enabled; no cut-over or mark created")
	}
	refs, err := w.AppendBatch(cmd.Context(), events)
	if err != nil {
		return journalCommandError(1, "could not record journal mark: "+err.Error())
	}
	label := action + " (not confirmed)"
	response := journalMarkPayload{Schema: 1, Action: action, RunIDs: unique, Refs: refs, Confirmed: false, Label: label}
	if asJSON {
		return emitJSON(map[string]any{"journal_mark": response})
	}
	fmt.Fprintf(os.Stdout, "Recorded %s for %d run(s). This is not proof of the owner and does not clear a failed row.\n", label, len(unique))
	return 0
}

// Process fences are explicit CLI policy. Context/path/privacy/harness checks
// reuse the package guard before any run lookup; success is not write admission.
func journalMarkAdmission(ctx context.Context) error {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
		return errors.New("journal mark is unavailable inside an unattended run")
	}
	if os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return errors.New("journal mark is unavailable inside a plugin")
	}
	return journal.Default().CheckWriteContext(ctx)
}

type journalRunHeader struct {
	RunID   string `json:"run_id"`
	Project string `json:"project"`
}
type journalRunReadLimits struct {
	Bytes       int64
	RecordBytes int64
	Records     int
}

var errJournalRunBound = errors.New("run source exceeds bounded header-reader limits")

func journalRunLimits() journalRunReadLimits {
	return journalRunReadLimits{Bytes: 128 << 20, RecordBytes: 4 << 20, Records: 10000}
}

// Max 4 KiB read-ahead keeps Decoder's buffered overread bounded. Each decoded
// value is also bounded, before decoding can allocate an unbounded JSON buffer.
// Limits are ordinary parser inputs; the real lookup always supplies constants.
type journalRunInput struct {
	source io.Reader
	left   int64
	phase  int64
}

func (r *journalRunInput) Read(p []byte) (int, error) {
	if r.left <= 0 || r.phase <= 0 {
		return 0, errJournalRunBound
	}
	if len(p) > 4096 {
		p = p[:4096]
	}
	if int64(len(p)) > r.left {
		p = p[:int(r.left)]
	}
	if int64(len(p)) > r.phase {
		p = p[:int(r.phase)]
	}
	n, err := r.source.Read(p)
	r.left -= int64(n)
	r.phase -= int64(n)
	return n, err
}
func journalRunDecode(d *json.Decoder, in *journalRunInput, limits journalRunReadLimits, v any) error {
	in.phase = limits.RecordBytes + 4096
	start := d.InputOffset()
	err := d.Decode(v)
	if d.InputOffset()-start > limits.RecordBytes {
		return errJournalRunBound
	}
	return err
}
func journalRunToken(d *json.Decoder, in *journalRunInput, limits journalRunReadLimits) (json.Token, error) {
	in.phase = limits.RecordBytes + 4096
	start := d.InputOffset()
	tok, err := d.Token()
	if d.InputOffset()-start > limits.RecordBytes {
		return nil, errJournalRunBound
	}
	return tok, err
}
func journalReadLiveHeaders(r io.Reader, want map[string]bool, limits journalRunReadLimits) (map[string]*journalRunHeader, error) {
	in := &journalRunInput{source: r, left: limits.Bytes + 1, phase: limits.RecordBytes + 4096}
	d := json.NewDecoder(in)
	tok, err := journalRunToken(d, in, limits)
	if err != nil || tok != json.Delim('{') {
		return nil, errors.New("run store is not a readable object")
	}
	out := map[string]*journalRunHeader{}
	keys := map[string]bool{}
	for d.More() {
		tok, err = journalRunToken(d, in, limits)
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok || len(key) > 1024 || keys[key] || len(keys) >= 64 {
			return nil, errors.New("run store has ambiguous or excessive fields")
		}
		keys[key] = true
		switch key {
		case "schema_version":
			var schema int
			if err = journalRunDecode(d, in, limits, &schema); err != nil {
				return nil, err
			}
			if schema < 0 || schema > 2 {
				return nil, errors.New("run store schema is unsupported for journal lookup")
			}
		case "runs":
			tok, err = journalRunToken(d, in, limits)
			if err != nil {
				return nil, err
			}
			if tok == nil {
				continue
			}
			if tok != json.Delim('[') {
				return nil, errors.New("run store runs must be an array")
			}
			count := 0
			for d.More() {
				count++
				if count > limits.Records {
					return nil, errJournalRunBound
				}
				var h journalRunHeader
				if err = journalRunDecode(d, in, limits, &h); err != nil {
					return nil, err
				}
				if h.RunID == "" {
					return nil, errors.New("run store has a run without an id")
				}
				if want[h.RunID] {
					cp := h
					out[h.RunID] = &cp
				}
			}
			if tok, err = journalRunToken(d, in, limits); err != nil || tok != json.Delim(']') {
				return nil, errors.New("run store runs are incomplete")
			}
		default:
			var ignored json.RawMessage
			if err = journalRunDecode(d, in, limits, &ignored); err != nil {
				return nil, err
			}
		}
	}
	if tok, err = journalRunToken(d, in, limits); err != nil || tok != json.Delim('}') {
		return nil, errors.New("run store is incomplete")
	}
	var extra json.RawMessage
	err = journalRunDecode(d, in, limits, &extra)
	if in.left <= 0 {
		return nil, errJournalRunBound
	}
	if err != io.EOF {
		return nil, errors.New("run store has trailing or excessive input")
	}
	return out, nil
}
func journalReadArchiveHeaders(r io.Reader, want map[string]bool, limits journalRunReadLimits) (map[string]*journalRunHeader, error) {
	in := &journalRunInput{source: r, left: limits.Bytes + 1, phase: limits.Bytes + 1}
	scanner := bufio.NewScanner(in)
	initial := 4096
	if limits.RecordBytes+1 < int64(initial) {
		initial = int(limits.RecordBytes + 1)
	}
	scanner.Buffer(make([]byte, initial), int(limits.RecordBytes+1))
	out := map[string]*journalRunHeader{}
	count := 0
	for scanner.Scan() {
		count++
		if count > limits.Records || int64(len(scanner.Bytes()))+1 > limits.RecordBytes {
			return nil, errJournalRunBound
		}
		var h journalRunHeader
		if json.Unmarshal(scanner.Bytes(), &h) != nil || h.RunID == "" {
			return nil, errors.New("run archive has an unreadable header; no mark written")
		}
		if want[h.RunID] {
			cp := h
			out[h.RunID] = &cp
		}
	}
	if in.left <= 0 {
		return nil, errJournalRunBound
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("bounded run archive read: %w", err)
	}
	return out, nil
}
func journalOpenRunSource(path string, limits journalRunReadLimits) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > limits.Bytes {
		return nil, errors.New("run source is unsafe or exceeds 128 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) || after.Size() > limits.Bytes {
		_ = f.Close()
		return nil, errors.New("run source changed identity or exceeded its bound")
	}
	return f, nil
}
func journalFindRuns(ids []string) (map[string]*journalRunHeader, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	limits := journalRunLimits()
	out := map[string]*journalRunHeader{}
	f, err := journalOpenRunSource(support.InspectionPath("agents.json"), limits)
	if err == nil {
		out, err = journalReadLiveHeaders(f, want, limits)
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
	} else if os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		return nil, fmt.Errorf("nonmigrating live run header lookup: %w", err)
	}
	unresolved := map[string]bool{}
	for _, id := range ids {
		if out[id] == nil {
			unresolved[id] = true
		}
	}
	if len(unresolved) > 0 {
		f, err = journalOpenRunSource(support.InspectionPath("runs_archive.jsonl"), limits)
		if err == nil {
			var archived map[string]*journalRunHeader
			archived, err = journalReadArchiveHeaders(f, unresolved, limits)
			closeErr := f.Close()
			if err == nil {
				err = closeErr
			}
			if err == nil {
				for id, h := range archived {
					out[id] = h
				}
			}
		} else if os.IsNotExist(err) {
			err = nil
		}
		if err != nil {
			return nil, fmt.Errorf("nonmigrating archived run header lookup: %w", err)
		}
	}
	for _, id := range ids {
		if out[id] == nil {
			return nil, fmt.Errorf("run not found in live or archived history: %s", journalInline(id))
		}
	}
	return out, nil
}
func journalShowCommand(cmd *cobra.Command, source journalCommandAPI, asJSON bool) int {
	limit, _ := cmd.Flags().GetInt("limit")
	if limit < 1 || limit > journalMaxShow {
		return journalCommandError(2, "journal show limit must be between 1 and 1000")
	}
	typ, _ := cmd.Flags().GetString("type")
	mission, _ := cmd.Flags().GetString("mission")
	ids, _ := cmd.Flags().GetStringArray("run")
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	since, _ := cmd.Flags().GetString("since")
	var cutoff time.Time
	if since != "" {
		d, err := time.ParseDuration(since)
		if err != nil || d <= 0 {
			return journalCommandError(2, "journal show --since requires a positive Go duration")
		}
		cutoff = time.Now().UTC().Add(-d)
	}
	ring := make([]journalEventRow, limit)
	matched := 0
	cursor, st, scanErr := source.Scan(journal.Cursor{}, func(ref journal.Ref, e journal.Event) bool {
		if typ != "" && e.Type != typ {
			return true
		}
		if mission != "" && e.Subject.Mission != mission {
			return true
		}
		if len(wanted) > 0 && !wanted[e.Subject.Run] {
			return true
		}
		// A newer envelope with no readable timestamp is flagged/raw, never guessed
		// to be older than the requested lookback.
		if !cutoff.IsZero() && !e.TS.IsZero() && e.TS.Before(cutoff) {
			return true
		}
		row := journalEventRow{Event: e, Ref: ref, Newer: e.V > journal.Version}
		ring[matched%limit] = row
		matched++
		return true
	})
	count := matched
	if count > limit {
		count = limit
	}
	rows := make([]journalEventRow, 0, count)
	start := 0
	if matched > limit {
		start = matched % limit
	}
	for i := 0; i < count; i++ {
		rows = append(rows, ring[(start+i)%limit])
	}
	response := journalShowPayload{Schema: 1, Events: rows, Cursor: cursor, Sources: st.Sources, Stats: st}
	if response.Sources == nil {
		response.Sources = []journal.SourceStatus{}
	}
	if scanErr != nil {
		response.Error = scanErr.Error()
	}
	if asJSON {
		return emitJSON(map[string]any{"journal": response})
	}
	if len(rows) == 0 {
		fmt.Fprintln(os.Stdout, "No matching journal events.")
	}
	for _, row := range rows {
		when := "timestamp unknown"
		if !row.Event.TS.IsZero() {
			when = row.Event.TS.UTC().Format(time.RFC3339)
		}
		suffix := ""
		if row.Newer {
			suffix = " (newer envelope; raw fields retained in JSON)"
		}
		fmt.Fprintf(os.Stdout, "%s  %s  %s  %s%s\n", when, journalInline(row.Event.Type), journalInline(row.Event.Subject.Project), journalInline(row.Event.Subject.Run), suffix)
	}
	journalReadWarnings(st.Sources, scanErr)
	return 0 // incomplete read is explicitly represented, not an empty/error exit
}
func journalMarksCommand(source journalCommandAPI, asJSON bool) int {
	marks, birth, st, readErr := source.RunMarks()
	rows := make([]journal.RunMark, 0, len(marks))
	for _, m := range marks {
		rows = append(rows, m)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].RunID < rows[j].RunID })
	response := journalMarksPayload{Schema: 1, Runs: rows, Sources: st.Sources, Stats: st}
	if !birth.IsZero() {
		at := birth
		response.Birth = &at
	}
	if response.Sources == nil {
		response.Sources = []journal.SourceStatus{}
	}
	if readErr != nil {
		response.Error = readErr.Error()
	}
	if asJSON {
		return emitJSON(map[string]any{"marks": response})
	}
	if len(rows) == 0 {
		fmt.Fprintln(os.Stdout, "Journal has no run marks.")
	}
	for _, m := range rows {
		fmt.Fprintf(os.Stdout, "%s  %s", journalInline(m.RunID), journalInline(m.Label))
		if m.Reason != "" {
			fmt.Fprintf(os.Stdout, "  %s", journalInline(m.Reason))
		}
		fmt.Fprintln(os.Stdout)
	}
	journalReadWarnings(st.Sources, readErr)
	return 0
}
func journalReadWarnings(sources []journal.SourceStatus, err error) {
	for _, s := range sources {
		if !s.OK {
			fmt.Fprintf(os.Stderr, "commandem: journal source %s: %s\n", journalInline(s.Name), journalInline(s.Error))
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: journal read is incomplete:", journalInline(err.Error()))
	}
}
func journalCommandError(code int, message string) int {
	fmt.Fprintln(os.Stderr, "commandem:", journalInline(message))
	return code
}
func journalInline(s string) string {
	r, _ := secrets.Redact(s)
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, r))
}
