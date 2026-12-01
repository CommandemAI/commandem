// land-small-evidence is the read-only receipt adapter for land-small.sh.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/donereceipt"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/missionevidence"
	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/reviewreceipt"
	"github.com/CommandemAI/commandem/internal/verifier"
	"github.com/CommandemAI/commandem/internal/verifygate"
)

var namedRed = regexp.MustCompile(`(?im)^\s*(?:red(?:[- ]first)?\s*:\s*.*\bTest[A-Z0-9_]\w*\b|.*\bTest[A-Z0-9_]\w*\b.*\b(?:failed|seen failing)\b)`)
var missionTrailer = regexp.MustCompile(`(?m)^Mission:[ \t]*(m-[0-9a-f]+)[ \t]*$`)

func main() {
	if len(os.Args) != 8 {
		fmt.Fprintln(os.Stderr, "usage: land-small-evidence worktree branch head merge-base since go-paths commit-bodies")
		os.Exit(2)
	}
	worktree, branch, head, base := os.Args[1], os.Args[2], os.Args[3], os.Args[4]
	since, err := time.Parse(time.RFC3339, os.Args[5])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	paths := strings.FieldsFunc(read(os.Args[6]), func(r rune) bool { return r == 0 })
	body := read(os.Args[7])
	var records []buildslot.Record
	if worktree != "" {
		records = buildslot.ReadRecords(since)
	}
	missing := donereceipt.Missing(donereceipt.Input{
		Worktree: worktree, Since: since, Changed: paths, Records: records,
	})
	coverage := len(missing) == 0
	switch {
	case len(paths) == 0:
		fmt.Println("PASS 4: no changed Go packages")
	case worktree == "":
		fmt.Println("FAIL 4: branch has no checked-out worktree at the pinned head")
	case !coverage:
		fmt.Printf("FAIL 4: no passing slot receipt covers %s\n", strings.Join(missing, ", "))
	default:
		fmt.Println("PASS 4: passing slot receipts cover every changed Go package")
	}

	red := true
	switch {
	case namedRed.MatchString(body):
		fmt.Println("PASS 5: commit body names a test observed red")
	case receiptPair(records, worktree, since):
		fmt.Println("PASS 5: a failing test receipt precedes a passing receipt for the same command and directory")
	case verifiedReady(branch, head, base, body):
		fmt.Println("PASS 5: verifier observed behavioral red for the matching READY check")
	default:
		fmt.Println("FAIL 5: no named red test, ordered test receipts, or verified READY evidence")
		red = false
	}
	if !coverage || !red {
		os.Exit(1)
	}
}

func read(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	return string(data)
}

func receiptPair(records []buildslot.Record, worktree string, since time.Time) bool {
	type check struct{ dir, command string }
	failed := make(map[check]time.Time)
	// The ledger is appended by concurrent runs. Compare timestamps explicitly.
	ordered := slices.Clone(records)
	slices.SortStableFunc(ordered, func(a, b buildslot.Record) int {
		return a.FinishedAt.Compare(b.FinishedAt)
	})
	for _, record := range ordered {
		if !donereceipt.IsTestRecord(worktree, since, record) {
			continue
		}
		key := check{filepath.Clean(record.CWD), record.Command}
		if record.ExitCode != 0 {
			if failed[key].IsZero() {
				failed[key] = record.FinishedAt
			}
		} else if red := failed[key]; !red.IsZero() && red.Before(record.StartedAt) {
			return true
		}
	}
	return false
}

func verifiedReady(branch, head, base, body string) bool {
	for _, match := range missionTrailer.FindAllStringSubmatch(body, -1) {
		mission := match[1]
		link, err := missionevidence.Link(mission, "ready-"+head+".json")
		if err != nil {
			continue
		}
		data, err := missionevidence.Default().Read(link)
		if err != nil {
			continue
		}
		report, err := readyreport.Parse(data)
		if err != nil {
			continue
		}
		subject := reviewreceipt.LandingSubject{
			Project: "Commandem", Mission: mission, Branch: branch, Head: head, MergeBase: base,
		}
		record, err := reviewreceipt.FindVerifierRecord(journal.Default(), subject, &report)
		if err == nil && record != nil &&
			verifygate.ObserveUnchangedBase(*record) == gatecontract.ResultRejected &&
			reviewreceipt.Assess(record.Outcome, report).Outcome == verifier.Verified {
			return true
		}
	}
	return false
}
