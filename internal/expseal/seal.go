package expseal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/store"
)

// ErrRefused marks a seal that was refused; the Report names every cause.
var ErrRefused = errors.New("seal refused")

// Run scans the study and, only when opts.Apply is set and nothing refuses,
// writes the seal. Without Apply it writes nothing at all.
func Run(opts Options) (*Report, error) {
	p, err := Scan(opts)
	if err != nil {
		return nil, err
	}
	if len(p.refusals) > 0 {
		return &p.report, ErrRefused
	}
	if !opts.Apply {
		return &p.report, nil
	}
	if err := p.apply(); err != nil {
		return &p.report, err
	}
	return &p.report, nil
}

type studyTOML struct {
	SchemaVersion int    `toml:"schema_version"`
	ID            string `toml:"id"`
	Question      string `toml:"question"`
	Kind          string `toml:"kind"`
	Experiment    string `toml:"experiment"`
	Mission       string `toml:"mission"`
	FirstEvent    string `toml:"first_event"`
	LastEvent     string `toml:"last_event"`
	EventSource   string `toml:"event_source"`
	SealedAt      string `toml:"sealed_at"`
	SealedBy      string `toml:"sealed_by_commit"`
	SourcePath    string `toml:"source_path"`
	KeptWhole     bool   `toml:"kept_whole"`
	Prereg        struct {
		Path                 string `toml:"path"`
		SHA256               string `toml:"sha256"`
		CriteriaWrittenFirst string `toml:"criteria_written_first"`
	} `toml:"prereg"`
	Models struct {
		Declared []string `toml:"declared"`
		Resolved string   `toml:"resolved"`
		Source   string   `toml:"source"`
	} `toml:"models"`
	Spend struct {
		Reported string `toml:"reported_usd"`
		CapUSD   string `toml:"cap_usd"`
		Source   string `toml:"source"`
	} `toml:"spend"`
	Counts struct {
		Planned     int            `toml:"planned"`
		Attempts    int            `toml:"attempts"`
		ByState     map[string]int `toml:"by_state"`
		TranscriptP int            `toml:"transcripts_present"`
		TranscriptM int            `toml:"transcripts_missing"`
		Denominator string         `toml:"denominator_source"`
	} `toml:"counts"`
	Gaps struct {
		Items  []string `toml:"items"`
		Reason string   `toml:"reason"`
		By     string   `toml:"acknowledged_by"`
		At     string   `toml:"acknowledged_at"`
	} `toml:"acknowledged_gaps"`
}

func (p *plan) apply() (err error) {
	for _, f := range p.kept {
		if strings.ContainsAny(f.Rel, "\n\r") {
			return fmt.Errorf("path %q contains a newline and cannot be listed in a manifest", f.Rel)
		}
	}
	if err := os.MkdirAll(p.opts.SealedRoot, 0o700); err != nil {
		return err
	}
	staging := p.sealedPath() + ".partial"
	if _, e := os.Stat(staging); e == nil {
		return fmt.Errorf("a previous partial seal exists at %s; inspect it and remove it yourself", staging)
	}
	if err := os.Mkdir(staging, 0o700); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(staging) // our own unfinished staging directory only
		}
	}()

	hashes := map[string]string{} // seal-relative path -> sha256
	sort.Slice(p.kept, func(i, j int) bool { return p.kept[i].Rel < p.kept[j].Rel })
	for _, f := range p.kept {
		h, e := copyKept(filepath.Join(p.root, filepath.FromSlash(f.Rel)), filepath.Join(staging, "kept", filepath.FromSlash(f.Rel)), f)
		if e != nil {
			return e
		}
		hashes["kept/"+f.Rel] = h
	}

	var cks []CheckoutRow
	for _, c := range p.checks {
		row := c.Row
		if c.Dropped {
			fresh, cap, e := p.captureCheckout(c, true)
			if e != nil {
				return fmt.Errorf("checkout %s: %w", c.Rel, e)
			}
			if fresh.StateSHA256 != c.Row.StateSHA256 {
				return fmt.Errorf("checkout %s changed while sealing (state hash differs); nothing was written", c.Rel)
			}
			row = fresh
			dir := filepath.Join(staging, "kept", "_checkouts", checkoutDirName(c.Rel))
			for _, w := range []struct {
				name string
				data []byte
			}{{"local.patch", cap.local}, {"worktree.patch", cap.worktree}, {"untracked.tar.gz", cap.untracked}} {
				if len(w.data) == 0 {
					continue
				}
				if e := store.WriteAtomic(filepath.Join(dir, w.name), w.data, 0o600); e != nil {
					return e
				}
				hashes["kept/_checkouts/"+checkoutDirName(c.Rel)+"/"+w.name] = sha(w.data)
			}
		}
		cks = append(cks, row)
	}
	sort.Slice(cks, func(i, j int) bool { return cks[i].Path < cks[j].Path })

	units := append([]UnitRow{}, p.units...)
	for i := range units {
		for j := range units[i].Evidence {
			units[i].Evidence[j].SHA256 = hashes[units[i].Evidence[j].Path]
		}
	}
	unitsB := jsonl(units)
	checksB := jsonl(cks)
	list := p.dropList()
	dropB := jsonl(list)
	ex := append([]Excluded{}, p.excluded...)
	sort.Slice(ex, func(i, j int) bool { return ex[i].Path < ex[j].Path })
	exB := jsonl(ex)

	st := p.studyDoc(hashes)
	var tb bytes.Buffer
	if e := toml.NewEncoder(&tb).Encode(st); e != nil {
		return e
	}
	meta := map[string][]byte{"STUDY.toml": tb.Bytes(), "units.jsonl": unitsB, "checkouts.jsonl": checksB, "DROPPED.jsonl": dropB, "EXCLUDED.jsonl": exB}
	for name, data := range meta {
		if e := store.WriteAtomic(filepath.Join(staging, name), data, 0o600); e != nil {
			return e
		}
		hashes[name] = sha(data)
	}
	manifest := manifestBytes(hashes)
	if e := store.WriteAtomic(filepath.Join(staging, "MANIFEST.sha256"), manifest, 0o600); e != nil {
		return e
	}

	var keptBytes int64
	for _, f := range p.kept {
		keptBytes += f.Size
	}
	var dropBytes int64
	for _, d := range list {
		dropBytes += d.Bytes
	}
	sm := SealMeta{
		Schema: SchemaVersion, ID: p.id, SealedAt: p.opts.Now.UTC().Format(time.RFC3339),
		ManifestSHA256: sha(manifest), UnitsSHA256: sha(unitsB), PlannedIDsSHA256: plannedIDsSHA(units, p.planSrc),
		KeptFiles: keptCount(hashes), KeptBytes: keptBytes, DroppedPaths: len(list), DroppedBytes: dropBytes,
		DropListSHA256: dropListSHA(list), DenominatorSrc: p.census.DenominatorSource,
		Counts:    SealCounts{Planned: p.census.Planned, Attempts: p.census.Attempts, ByState: p.census.ByState},
		AckedGaps: p.report.AckedGaps, SealerCommit: p.opts.SealerCommit,
	}
	sealJSON, _ := json.MarshalIndent(sm, "", "  ")
	sealJSON = append(sealJSON, '\n')
	if e := store.WriteAtomic(filepath.Join(staging, "SEAL.json"), sealJSON, 0o600); e != nil {
		return e
	}
	if p.opts.AnchorDir != "" {
		if e := store.WriteAtomic(filepath.Join(p.opts.AnchorDir, p.id+".seal.json"), sealJSON, 0o644); e != nil {
			return e
		}
	}
	compact, _ := json.Marshal(sm)
	if e := store.AppendLine(filepath.Join(p.opts.SealedRoot, "seals.jsonl"), compact, 0o600); e != nil {
		return e
	}
	if e := os.Rename(staging, p.sealedPath()); e != nil {
		return e
	}
	p.report.Applied = true
	p.report.SealedPath = p.sealedPath()
	p.report.SealSHA = sm.ManifestSHA256
	return nil
}

func (p *plan) studyDoc(hashes map[string]string) studyTOML {
	var st studyTOML
	st.SchemaVersion = SchemaVersion
	st.ID, st.Question, st.Kind, st.Experiment, st.Mission = p.id, "unknown", "unknown", "", ""
	st.SealedAt = p.opts.Now.UTC().Format(time.RFC3339)
	st.SealedBy = p.opts.SealerCommit
	st.SourcePath = p.root
	st.KeptWhole = p.keepWhole
	var first, last time.Time
	for _, f := range p.kept {
		if first.IsZero() || f.ModTime.Before(first) {
			first = f.ModTime
		}
		if f.ModTime.After(last) {
			last = f.ModTime
		}
	}
	if !first.IsZero() {
		st.FirstEvent, st.LastEvent = first.UTC().Format(time.RFC3339), last.UTC().Format(time.RFC3339)
	}
	st.EventSource = "kept file mtimes"
	if h, ok := hashes["kept/PREREGISTRATION.md"]; ok {
		st.Prereg.Path, st.Prereg.SHA256 = "kept/PREREGISTRATION.md", h
	} else {
		st.Prereg.SHA256 = "missing"
	}
	st.Prereg.CriteriaWrittenFirst = "unknown"
	st.Models.Resolved = "unknown"
	st.Models.Declared = []string{}
	if p.planDoc != nil && p.planDoc.Model != "" {
		st.Models.Declared, st.Models.Source = []string{p.planDoc.Model}, "plan.json"
	}
	st.Spend.Reported, st.Spend.CapUSD = "unknown", "unknown"
	if p.planDoc != nil && p.planDoc.Ceiling != nil {
		st.Spend.CapUSD, st.Spend.Source = fmt.Sprint(p.planDoc.Ceiling), "plan.json study_ceiling_usd"
	}
	st.Counts.Planned, st.Counts.Attempts, st.Counts.ByState = p.census.Planned, p.census.Attempts, p.census.ByState
	st.Counts.TranscriptP, st.Counts.TranscriptM, st.Counts.Denominator = p.census.TranscriptsPresent, p.census.TranscriptsMissing, p.census.DenominatorSource
	if len(p.report.AckedGaps) > 0 {
		st.Gaps.Items, st.Gaps.Reason = p.report.AckedGaps, p.opts.Reason
		st.Gaps.By, st.Gaps.At = "owner", p.opts.Now.UTC().Format(time.RFC3339)
	}
	return st
}

func jsonl[T any](rows []T) []byte {
	var b bytes.Buffer
	for _, r := range rows {
		j, _ := json.Marshal(r)
		b.Write(j)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func manifestBytes(hashes map[string]string) []byte {
	names := make([]string, 0, len(hashes))
	for n := range hashes {
		names = append(names, n)
	}
	sort.Strings(names)
	var b bytes.Buffer
	for _, n := range names {
		fmt.Fprintf(&b, "%s  %s\n", hashes[n], n)
	}
	return b.Bytes()
}

// copyKept streams one file into the seal and returns its sha256. Large
// kept files are streamed (store.WriteAtomic takes a byte slice); a source
// that changes while it is copied aborts the seal.
func copyKept(src, dst string, want fileEnt) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return "", err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if fi, e := os.Lstat(src); e != nil || fi.Size() != want.Size || !fi.ModTime().Equal(want.ModTime) || n != want.Size {
		return "", fmt.Errorf("%s changed while sealing", want.Rel)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// walkFiles lists regular files under root relative to it (slash form).
func walkFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out, err
}

func keptCount(h map[string]string) int {
	n := 0
	for k := range h {
		if strings.HasPrefix(k, "kept/") {
			n++
		}
	}
	return n
}
