package expseal

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func (p *plan) acked(item string) bool {
	for _, a := range p.opts.AckMissing {
		if a == item {
			return true
		}
	}
	return false
}

func (p *plan) sealedPath() string { return filepath.Join(p.opts.SealedRoot, p.id) }

// guards turns facts into refusals. Order is stable so output is diffable.
func (p *plan) guards() {
	if len(p.livePID) > 0 {
		p.refuse("a live process holds this study (never overridable): %s", strings.Join(p.livePID, ", "))
	}
	if !p.opts.IncludeRecent && !p.newest.IsZero() && p.opts.Now.Sub(p.newest) < p.opts.RecentWindow {
		p.refuse("%s was modified %s ago, inside the %s guard (--include-recent lifts it)",
			p.newestPath, p.opts.Now.Sub(p.newest).Round(time.Minute), p.opts.RecentWindow)
	}
	if len(p.opts.AckMissing) > 0 && strings.TrimSpace(p.opts.Reason) == "" {
		p.refuse("--ack-missing requires --reason")
	}
	hasPrereg, hasResults := false, false
	for _, f := range p.kept {
		if f.Checkout || strings.Contains(f.Rel, "/") {
			if !f.Checkout && strings.HasPrefix(f.Rel, "scores/") {
				hasResults = true
			}
			continue
		}
		l := strings.ToLower(f.Rel)
		if f.Rel == "PREREGISTRATION.md" {
			hasPrereg = true
		}
		if f.Rel == "RESULTS.md" || f.Rel == "VERDICT.json" || strings.Contains(l, "score") || strings.Contains(l, "results") {
			hasResults = true
		}
	}
	if !hasPrereg {
		if p.acked("prereg") {
			p.report.AckedGaps = append(p.report.AckedGaps, "prereg")
		} else {
			p.refuse("PREREGISTRATION.md is missing (acknowledge with --ack-missing prereg --reason ...)")
		}
	}
	if !hasResults {
		if p.acked("results") {
			p.report.AckedGaps = append(p.report.AckedGaps, "results")
		} else {
			p.refuse("no results artifact (RESULTS.md, VERDICT.json or a scores file) is present (acknowledge with --ack-missing results --reason ...)")
		}
	}
	if p.census.TranscriptsMissing > 0 && p.acked("transcripts") {
		p.report.AckedGaps = append(p.report.AckedGaps, "transcripts")
	}
	for _, c := range p.checks {
		if c.Dropped && c.Row.Problem != "" {
			p.refuse("checkout %s: %s", c.Rel, c.Row.Problem)
		}
	}
	if _, err := os.Stat(p.sealedPath()); err == nil {
		p.refuse("a seal already exists at %s (a seal is immutable)", p.sealedPath())
	}
	if p.opts.Apply && p.opts.AnchorDir != "" {
		if _, err := os.Stat(filepath.Join(p.opts.AnchorDir, p.id+".seal.json")); err == nil {
			p.refuse("an anchor already exists at %s", filepath.Join(p.opts.AnchorDir, p.id+".seal.json"))
		}
	}
	sort.Strings(p.report.AckedGaps)
}

func (p *plan) dropList() []DropEntry {
	list := append([]DropEntry{}, p.dropped...)
	for _, c := range p.checks {
		if !c.Dropped {
			continue
		}
		reason := "checkout captured as remote URL + commit + patches"
		if c.Row.Problem != "" {
			reason = "capture REFUSED: " + c.Row.Problem
		}
		list = append(list, DropEntry{Path: c.Rel, Class: "checkout", Bytes: c.Bytes, Files: c.Files, Reason: reason})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
	return list
}

func dropListSHA(list []DropEntry) string {
	var b strings.Builder
	for _, d := range list {
		fmt.Fprintf(&b, "%s\t%s\t%d\n", d.Path, d.Class, d.Bytes)
	}
	return sha([]byte(b.String()))
}

func (p *plan) buildReport() {
	r := &p.report
	ack := r.AckedGaps
	*r = Report{ID: p.id, SourcePath: p.root, KeptWhole: p.keepWhole, KeptWholeBy: p.keepWholeReason, AckedGaps: ack}
	r.Kept.ByCategory = map[string]int64{}
	var unclassified []PathSize
	var largest []PathSize
	for _, f := range p.kept {
		r.Kept.Files++
		r.Kept.Bytes += f.Size
		r.Kept.ByCategory[category(f.Rel, f.Checkout)] += f.Size
		largest = append(largest, PathSize{f.Rel, f.Size})
		if !f.Checkout && !classified(f.Rel) {
			unclassified = append(unclassified, PathSize{f.Rel, f.Size})
			r.UnclassifiedBytes += f.Size
		}
	}
	r.UnclassifiedCount = len(unclassified)
	sort.Slice(largest, func(i, j int) bool { return largest[i].Bytes > largest[j].Bytes })
	if len(largest) > 10 {
		largest = largest[:10]
	}
	r.Kept.Largest = largest
	sort.Slice(unclassified, func(i, j int) bool { return unclassified[i].Bytes > unclassified[j].Bytes })
	if len(unclassified) > 50 {
		unclassified = unclassified[:50]
	}
	r.Unclassified = unclassified

	list := p.dropList()
	r.WouldDrop.List = list
	r.WouldDrop.ByClass = map[string]int64{}
	for _, d := range list {
		r.WouldDrop.Paths++
		r.WouldDrop.Bytes += d.Bytes
		r.WouldDrop.ByClass[d.Class] += d.Bytes
	}
	r.WouldDrop.ListSHA = dropListSHA(list)
	big := append([]DropEntry{}, list...)
	sort.Slice(big, func(i, j int) bool { return big[i].Bytes > big[j].Bytes })
	if len(big) > 20 {
		big = big[:20]
	}
	r.WouldDrop.Largest = big
	r.WouldDrop.NotEnable = "listing only: the drop step is not enabled and nothing is deleted"

	ex := append([]Excluded{}, p.excluded...)
	sort.Slice(ex, func(i, j int) bool { return ex[i].Path < ex[j].Path })
	r.Excluded = ex
	r.Units = p.census
	for _, c := range p.checks {
		r.Checks = append(r.Checks, CheckoutReport{Path: c.Rel, Bytes: c.Bytes, Files: c.Files, Dropped: c.Dropped, Captured: c.Dropped && c.Row.Problem == "", Problem: c.Row.Problem})
	}
	if !p.newest.IsZero() {
		r.Recent.Newest, r.Recent.At = p.newestPath, p.newest.UTC().Format(time.RFC3339)
	}
	if p.census.TranscriptsMissing > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%d attempts have no transcript in the study tree; the seal records that gap as it is", p.census.TranscriptsMissing))
	}
	r.Notes = append(r.Notes, p.notes...)
	r.Refusals = append([]string{}, p.refusals...)
	if r.Refusals == nil {
		r.Refusals = []string{}
	}
	sort.Strings(r.Refusals)
}
