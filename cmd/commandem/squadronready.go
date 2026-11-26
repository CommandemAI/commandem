package main

import (
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func planSquadronReady(project, dir, path string, leaseEdit *squadronLeaseEdit) (*readyreport.Report, error) {
	if path == "" {
		return nil, fmt.Errorf("--ready requires a ready.v1 file")
	}
	if leaseEdit == nil {
		return nil, fmt.Errorf("--ready requires the matching workbench owner lease")
	}
	base, ok := registeredProject(project)
	if !ok {
		return nil, fmt.Errorf("no registered project for READY workbench")
	}
	state, err := workbench.LookupRequired(base.WorkingDir, leaseEdit.original.Slot)
	if err != nil {
		return nil, err
	}
	registered, registeredErr := os.Stat(state.Dir)
	member, memberErr := os.Stat(dir)
	if registeredErr != nil || memberErr != nil || !os.SameFile(registered, member) {
		return nil, fmt.Errorf("squadron workbench does not match the registered READY slot")
	}
	refs, err := workbench.ObserveLandingRefs(*state)
	if err != nil {
		return nil, err
	}
	report, err := openReadyFile(path)
	if err != nil {
		return nil, err
	}
	lease := leaseEdit.original
	if leaseEdit.progress.Mission != nil {
		lease.Mission = *leaseEdit.progress.Mission
	}
	mission := workbenchReadyMission(project, &lease, *state, refs)
	if err := checkReadySubject(&report, refs, project, mission); err != nil {
		return nil, err
	}
	return &report, nil
}

func (edit *squadronLeaseEdit) checkReadyOwner() error {
	if edit == nil {
		return fmt.Errorf("workbench owner lease changed before READY could be saved")
	}
	owner := edit.original
	current, err := edit.store.Read(workbench.Slugify(owner.BaseProject), owner.BaseProject, owner.Slot)
	if err != nil {
		return err
	}
	if current == nil || !current.SameTake(owner) {
		return fmt.Errorf("workbench owner lease changed before READY could be saved")
	}
	return nil
}
