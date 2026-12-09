package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/missionevidence"
	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/reviewreceipt"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

const readyFileLimit = 1 << 20

func openReadyFile(path string) (readyreport.Report, error) {
	info, err := os.Stat(path)
	if err != nil {
		return readyreport.Report{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > readyFileLimit {
		return readyreport.Report{}, fmt.Errorf("READY file must be a regular file of at most %d bytes", readyFileLimit)
	}
	f, err := os.Open(path)
	if err != nil {
		return readyreport.Report{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, readyFileLimit+1))
	if err != nil {
		return readyreport.Report{}, err
	}
	if len(data) > readyFileLimit {
		return readyreport.Report{}, fmt.Errorf("READY file exceeds %d bytes", readyFileLimit)
	}
	return readyreport.Parse(data)
}

func readyMission(project, raw string) string {
	raw = strings.TrimSpace(raw)
	if bareMissionID.MatchString(raw) {
		return raw
	}
	if ref, ok := roadmap.ParseRef(raw); ok && ref.Project == project {
		return ref.ID
	}
	return ""
}

func workbenchReadyMission(project string, lease *wblease.Lease, state workbench.State, source workbench.LandingRefs) string {
	if lease != nil {
		if id := readyMission(project, lease.Mission); id != "" {
			return id
		}
	}
	values, err := workbench.MissionTrailers(state.Dir, source.Head)
	if err != nil {
		return ""
	}
	var id string
	for _, value := range values {
		if candidate := readyMission(project, value); candidate != "" {
			if id != "" && id != candidate {
				return ""
			}
			id = candidate
		}
	}
	return id
}

func checkReadySubject(report *readyreport.Report, refs workbench.LandingRefs, project, mission string) error {
	// Match full Git object IDs as observed, so abbreviations and stale
	// reports cannot be silently resolved to this landing.
	for _, field := range []struct{ name, actual, expected string }{
		{"branch", report.Branch, refs.Branch}, {"head", report.Head, refs.Head}, {"merge_base", report.MergeBase, refs.MergeBase},
	} {
		if field.actual != field.expected {
			return fmt.Errorf("READY %s does not match the observed workbench (%s)", field.name, field.expected)
		}
	}
	id := readyMission(project, report.Mission)
	if id == "" || (mission != "" && mission != id) {
		return fmt.Errorf("READY Mission does not match a durable Mission for %s", project)
	}
	report.Mission = id
	return nil
}

func readyArtifact(head string) string { return "ready-" + head + ".json" }

func storeReady(store missionevidence.Store, report readyreport.Report) (string, error) {
	data, err := readyreport.Render(report)
	if err != nil {
		return "", err
	}
	return store.Write(report.Mission, readyArtifact(report.Head), data)
}

// publishReady is the outside-sandbox write. It refuses a symlinked or
// otherwise unsafe Mission directory before any evidence bytes are stored.
func publishReady(store missionevidence.Store, report readyreport.Report) (string, error) {
	if err := store.LstatMission(report.Mission); err != nil {
		return "", err
	}
	return storeReady(store, report)
}

// readyReportFromSquadron returns the ready.v1 a beat stored on the member
// whose workbench is this landing. The beat does not write Mission evidence.
func readyReportFromSquadron(project string, state workbench.State, refs workbench.LandingRefs, mission string) (*readyreport.Report, error) {
	list, _, err := squadron.Open().ListReadOnly()
	if err != nil {
		return nil, err
	}
	var (
		found  string
		report *readyreport.Report
	)
	for _, sq := range list {
		if sq == nil || sq.Project != project {
			continue
		}
		for _, member := range sq.Members {
			if member.ReadyHead != refs.Head || strings.TrimSpace(member.ReadyReport) == "" {
				continue
			}
			memberInfo, memberErr := os.Stat(member.WorkbenchDir)
			stateInfo, stateErr := os.Stat(state.Dir)
			if memberErr != nil || stateErr != nil || !os.SameFile(memberInfo, stateInfo) {
				continue
			}
			parsed, err := readyreport.Parse([]byte(member.ReadyReport))
			if err != nil {
				return nil, err
			}
			if err := checkReadySubject(&parsed, refs, project, mission); err != nil {
				return nil, err
			}
			if found != "" && found != member.ReadyReport {
				return nil, fmt.Errorf("READY report already identifies different bytes")
			}
			found = member.ReadyReport
			copied := parsed
			report = &copied
		}
	}
	return report, nil
}

func readStoredReady(store missionevidence.Store, project, mission string, refs workbench.LandingRefs) (*readyreport.Report, error) {
	if mission == "" {
		return nil, nil
	}
	link, err := missionevidence.Link(mission, readyArtifact(refs.Head))
	if err != nil {
		return nil, err
	}
	data, err := store.Read(link)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	report, err := readyreport.Parse(data)
	if err == nil {
		err = checkReadySubject(&report, refs, project, mission)
	}
	if err != nil {
		return nil, err
	}
	return &report, nil
}

func recordWorkbenchLandingReview(project string, state workbench.State, lease *wblease.Lease, readyFile string, source, result workbench.LandingRefs, refsErr error) {
	warn := func(message string, args ...any) {
		fmt.Fprintf(os.Stderr, "commandem: "+message+"\n", args...)
	}
	if refsErr != nil {
		warn("review receipt missing: cannot pin landing evidence: %v", refsErr)
		return
	}
	store := missionevidence.Default()
	mission := workbenchReadyMission(project, lease, state, source)
	var report *readyreport.Report
	if readyFile != "" {
		submitted, err := openReadyFile(readyFile)
		if err == nil {
			err = checkReadySubject(&submitted, source, project, mission)
		}
		if err == nil {
			_, err = publishReady(store, submitted)
		}
		if err != nil {
			warn("READY could not be recorded: %v", err)
		} else {
			mission = submitted.Mission
			if result == source {
				report = &submitted
			} else {
				warn("READY saved for source head %s. Landing changed the head or base to %s at %s.", source.Head, result.Head, result.MergeBase)
			}
		}
	}
	// Accept an earlier beat report only if it matches the actual result.
	// A source report has no bearing on the rebased head.
	if report == nil && (readyFile == "" || source != result) {
		var err error
		report, err = readStoredReady(store, project, mission, result)
		if err != nil {
			warn("previous READY could not be used: %v", err)
		}
		// A beat stores the report on the member. Publish it only when
		// workbenchReadyMission already resolved this landing's Mission.
		// The squadron file is lane-writable, so a stored report must not
		// choose the Mission. A rebased head does not reuse a source
		// report: the member head has to be this result.
		if report == nil && err == nil && readyFile == "" && mission != "" {
			report, err = readyReportFromSquadron(project, state, result, mission)
			if err != nil {
				warn("previous READY could not be used: %v", err)
			} else if report != nil {
				if _, err = publishReady(store, *report); err != nil {
					warn("previous READY could not be used: %v", err)
					report = nil
				}
			}
		}
	}
	if mission == "" {
		warn("review receipt missing for landing head %s. No durable Mission could be resolved for this landing.", result.Head)
		return
	}
	if err := store.LstatMission(mission); err != nil {
		warn("review receipt missing: %v", err)
		return
	}
	subject := reviewreceipt.LandingSubject{
		Project: project, Branch: result.Branch, Head: result.Head, MergeBase: result.MergeBase, Mission: mission,
	}
	observation, err := reviewreceipt.FindVerifierRecord(journal.Default(), subject, report)
	if err != nil {
		warn("verifier observation unavailable: %v", err)
	}
	review, err := reviewreceipt.RecordLanding(store, subject, report, observation)
	if review.Warning != "" {
		warn("%s", review.Warning)
	}
	if err != nil {
		warn("review receipt could not be recorded: %v", err)
	} else {
		warn("workbench review evidence: %s", review.Link)
	}
}
