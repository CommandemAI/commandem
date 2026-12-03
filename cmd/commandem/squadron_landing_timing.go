package main

import (
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/pushaudit"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func squadronReadyLandingTimes(board *squadron.Squadron) []pushaudit.ReadyLanding {
	var ready []pushaudit.ReadyBranch
	for _, member := range board.Members {
		if member.Branch != "" && member.ReadyHead != "" && member.ReadyAt != nil {
			ready = append(ready, pushaudit.ReadyBranch{
				Branch: member.Branch, SHA: member.ReadyHead, ReadyAt: *member.ReadyAt,
			})
		}
	}
	if len(ready) == 0 {
		return nil
	}
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: cannot resolve project for READY landing timing: %v\n", err)
		return nil
	}
	for _, project := range projects {
		if project.Name == board.Project && project.WorkingDir != "" {
			timings, err := pushaudit.MeasureReadyLandingTiming(project.WorkingDir, ready)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: cannot read READY landing timing: %v\n", err)
			}
			return timings
		}
	}
	return nil
}
