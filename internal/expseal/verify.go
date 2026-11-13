package expseal

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// Failure is one thing verify found wrong.
type Failure struct {
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// VerifyResult is emitted under the `verify` key.
type VerifyResult struct {
	ID                string     `json:"id"`
	SealDir           string     `json:"seal_dir"`
	OK                bool       `json:"ok"`
	Failures          []Failure  `json:"failures"`
	DenominatorSource string     `json:"denominator_source"`
	AckedGaps         []string   `json:"acknowledged_gaps,omitempty"`
	Counts            SealCounts `json:"counts"`
	FilesChecked      int        `json:"files_checked"`
	Citation          string     `json:"citation,omitempty"`
}

var manifestLineRE = regexp.MustCompile(`^([0-9a-f]{64})  (.+)$`)

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Verify re-proves a sealed study read-only. It returns an error only when
// the seal cannot be read at all; every other problem is a Failure.
func Verify(sealDir, anchorDir string) (*VerifyResult, error) {
	sealDir = filepath.Clean(sealDir)
	res := &VerifyResult{SealDir: sealDir, Failures: []Failure{}}
	fail := func(code, p, f string, a ...any) {
		res.Failures = append(res.Failures, Failure{Code: code, Path: p, Message: fmt.Sprintf(f, a...)})
	}
	sealRaw, err := os.ReadFile(filepath.Join(sealDir, "SEAL.json"))
	if err != nil {
		return nil, fmt.Errorf("not a sealed study (no readable SEAL.json): %w", err)
	}
	var sm SealMeta
	if err := json.Unmarshal(sealRaw, &sm); err != nil {
		return nil, fmt.Errorf("SEAL.json is not valid JSON: %w", err)
	}
	res.ID, res.DenominatorSource, res.AckedGaps, res.Counts = sm.ID, sm.DenominatorSrc, sm.AckedGaps, sm.Counts
	res.Citation = fmt.Sprintf("seal:%s@%s", sm.ID, short(sm.ManifestSHA256))

	// manifest
	manifest := map[string]string{}
	mb, err := os.ReadFile(filepath.Join(sealDir, "MANIFEST.sha256"))
	if err != nil {
		fail("manifest_missing", "MANIFEST.sha256", "cannot read the manifest: %v", err)
	}
	sc := bufio.NewScanner(strings.NewReader(string(mb)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		m := manifestLineRE.FindStringSubmatch(sc.Text())
		if m == nil {
			fail("manifest_syntax", "MANIFEST.sha256", "unparseable manifest line")
			continue
		}
		manifest[m[2]] = m[1]
	}
	if got := sha(mb); got != sm.ManifestSHA256 {
		fail("manifest_mismatch", "MANIFEST.sha256", "manifest hash %s does not match SEAL.json %s", short(got), short(sm.ManifestSHA256))
	}
	names := make([]string, 0, len(manifest))
	for n := range manifest {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		res.FilesChecked++
		got, err := fileSHA(filepath.Join(sealDir, filepath.FromSlash(n)))
		switch {
		case os.IsNotExist(err):
			fail("file_missing", n, "%s is listed in the manifest but absent", n)
		case err != nil:
			fail("file_unreadable", n, "%s: %v", n, err)
		case got != manifest[n]:
			fail("hash_mismatch", n, "%s: hash mismatch (sealed %s, now %s)", n, short(manifest[n]), short(got))
		}
	}
	files, err := walkFiles(sealDir)
	if err != nil {
		fail("walk", "", "cannot list the seal: %v", err)
	}
	for _, f := range files {
		if f == "SEAL.json" || f == "MANIFEST.sha256" {
			continue
		}
		if _, ok := manifest[f]; !ok {
			fail("file_unlisted", f, "%s is in the seal but not in the manifest", f)
		}
	}

	// units
	ub, uerr := os.ReadFile(filepath.Join(sealDir, "units.jsonl"))
	if uerr != nil {
		fail("units_missing", "units.jsonl", "cannot read units.jsonl: %v", uerr)
	}
	if got := sha(ub); got != sm.UnitsSHA256 {
		fail("units_mismatch", "units.jsonl", "units.jsonl hash %s does not match SEAL.json %s", short(got), short(sm.UnitsSHA256))
	}
	var rows []UnitRow
	for _, line := range strings.Split(string(ub), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var r UnitRow
		if json.Unmarshal([]byte(line), &r) != nil {
			fail("units_syntax", "units.jsonl", "unparseable unit row")
			continue
		}
		rows = append(rows, r)
	}
	c := census(rows, sm.DenominatorSrc)
	if c.Planned != sm.Counts.Planned || c.Attempts != sm.Counts.Attempts || !reflect.DeepEqual(c.ByState, sm.Counts.ByState) {
		fail("count_mismatch", "units.jsonl", "units.jsonl holds %d planned / %d attempts %v but SEAL.json records %d / %d %v",
			c.Planned, c.Attempts, c.ByState, sm.Counts.Planned, sm.Counts.Attempts, sm.Counts.ByState)
	}
	if got := plannedIDsSHA(rows, sm.DenominatorSrc); got != sm.PlannedIDsSHA256 {
		fail("planned_ids_mismatch", "units.jsonl", "planned unit ids hash %s does not match SEAL.json %s", short(got), short(sm.PlannedIDsSHA256))
	}
	if sm.KeptFiles != countKept(manifest) {
		fail("count_mismatch", "MANIFEST.sha256", "manifest lists %d kept files but SEAL.json records %d", countKept(manifest), sm.KeptFiles)
	}

	// checkouts: whole-kept checkout files are not unit evidence
	var wholeKept []string
	cb, _ := os.ReadFile(filepath.Join(sealDir, "checkouts.jsonl"))
	for _, line := range strings.Split(string(cb), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var cr CheckoutRow
		if json.Unmarshal([]byte(line), &cr) != nil {
			fail("checkouts_syntax", "checkouts.jsonl", "unparseable checkout row")
			continue
		}
		if cr.KeptWhole {
			wholeKept = append(wholeKept, "kept/"+cr.Path+"/")
		}
		for _, a := range []struct{ p, h string }{
			{patchPath(cr.Local), patchSHA(cr.Local)}, {patchPath(cr.Worktree), patchSHA(cr.Worktree)},
			{archPath(cr.Untracked), archSHA(cr.Untracked)},
		} {
			if a.p == "" {
				continue
			}
			if got, ok := manifest[a.p]; !ok {
				fail("checkout_artifact", a.p, "%s (checkout %s) is not in the manifest", a.p, cr.Path)
			} else if got != a.h {
				fail("checkout_artifact", a.p, "%s hash disagrees with checkouts.jsonl", a.p)
			}
		}
	}

	// bijection between evidence files and unit rows
	refs := map[string]int{}
	for _, r := range rows {
		for _, e := range r.Evidence {
			refs[e.Path]++
			h, ok := manifest[e.Path]
			if !ok {
				fail("evidence_unlisted", e.Path, "unit %s attempt %d cites %s, which is not in the manifest", r.Unit, r.Attempt, e.Path)
			} else if h != e.SHA256 {
				fail("evidence_mismatch", e.Path, "unit %s attempt %d records a different hash for %s than the manifest", r.Unit, r.Attempt, e.Path)
			}
		}
	}
	var rels []string
	for _, n := range names {
		if !strings.HasPrefix(n, "kept/") || strings.HasPrefix(n, "kept/_checkouts/") || underAny(n, wholeKept) {
			continue
		}
		rels = append(rels, strings.TrimPrefix(n, "kept/"))
	}
	inUnit := map[string]bool{}
	for _, d := range unitDirsFromRels(rels) {
		inUnit[d] = true
	}
	for _, rel := range rels {
		if !inUnit[path.Dir(rel)] || !isUnitEvidenceKind(path.Base(rel)) {
			continue
		}
		switch refs["kept/"+rel] {
		case 0:
			fail("orphan_evidence", "kept/"+rel, "kept/%s is unit evidence that no row in units.jsonl cites (a unit row was removed)", rel)
		case 1:
		default:
			fail("duplicate_evidence", "kept/"+rel, "kept/%s is cited by %d rows", rel, refs["kept/"+rel])
		}
	}

	// anchors
	if anchorDir == "" {
		fail("anchor_missing", "", "no anchor directory given: the seal cannot be checked against its committed copy")
	} else if ab, err := os.ReadFile(filepath.Join(anchorDir, sm.ID+".seal.json")); err != nil {
		fail("anchor_missing", filepath.Join(anchorDir, sm.ID+".seal.json"), "anchor copy is missing: %v", err)
	} else if !jsonEqual(ab, sealRaw) {
		fail("anchor_mismatch", filepath.Join(anchorDir, sm.ID+".seal.json"), "SEAL.json differs from the committed anchor copy (manifest %s vs anchor %s)", short(sm.ManifestSHA256), short(anchorManifest(ab)))
	}
	ledger := filepath.Join(filepath.Dir(sealDir), "seals.jsonl")
	if lb, err := os.ReadFile(ledger); err != nil {
		fail("ledger_missing", ledger, "seals.jsonl is unreadable: %v", err)
	} else {
		found := false
		for _, line := range strings.Split(string(lb), "\n") {
			var m SealMeta
			if json.Unmarshal([]byte(line), &m) == nil && m.ID == sm.ID {
				found = true
				if !jsonEqual([]byte(line), sealRaw) {
					fail("ledger_mismatch", ledger, "SEAL.json differs from the seals.jsonl entry")
				}
			}
		}
		if !found {
			fail("ledger_missing", ledger, "no seals.jsonl entry for %s", sm.ID)
		}
	}
	res.OK = len(res.Failures) == 0
	return res, nil
}

func countKept(m map[string]string) int {
	n := 0
	for k := range m {
		if strings.HasPrefix(k, "kept/") {
			n++
		}
	}
	return n
}

func underAny(n string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func anchorManifest(b []byte) string {
	var m SealMeta
	_ = json.Unmarshal(b, &m)
	return m.ManifestSHA256
}

func patchPath(p *PatchInfo) string {
	if p == nil {
		return ""
	}
	return p.Patch
}
func patchSHA(p *PatchInfo) string {
	if p == nil {
		return ""
	}
	return p.SHA256
}
func archPath(p *ArchiveInfo) string {
	if p == nil {
		return ""
	}
	return p.Archive
}
func archSHA(p *ArchiveInfo) string {
	if p == nil {
		return ""
	}
	return p.SHA256
}
