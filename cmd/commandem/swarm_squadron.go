package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// A fleet swarm can span several projects. Each project gets its own Bridge
// record linked to the same swarm, so it never inherits another project's lanes.
func (l *swarmLaunch) squadronFor(project string, now time.Time) string {
	if l.teams == nil || project == "" {
		return ""
	}
	l.teamMu.Lock()
	defer l.teamMu.Unlock()
	if id := l.teams[project]; id != "" {
		return id
	}
	s := squadron.New(l.title, project, now)
	s.SwarmID = l.id
	pid := os.Getpid()
	s.AddEvent(now, squadron.EventCreated, "launcher", s.Title)
	// The PID proves liveness, but this project record cannot stop a launcher
	// shared with other projects. The swarm's stop command owns that scope.
	if _, err := s.Join(squadron.JoinInput{ID: "launcher", Role: "coordinator",
		PID: pid, PIDStarted: agents.ProcLstart(pid), InProcess: true,
		ChatAddress: strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS"))}, now); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: squadron coordinator: %v\n", err)
		return ""
	}
	if err := squadron.Open().Create(s); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: squadron for swarm %s: %v\n", l.id, err)
		return ""
	}
	l.teams[project] = s.ID
	return s.ID
}

func (l *swarmLaunch) recordSquadronWorker(w swarm.Worker, runID, phase string, now time.Time) {
	id := l.squadronFor(w.Project, now)
	if id == "" {
		return
	}
	if err := squadron.Open().Update(id, func(s *squadron.Squadron) error {
		member := s.Member(w.ID)
		if member != nil && !member.Live() {
			return squadron.ErrSkipWrite
		}
		if _, err := s.Join(squadron.JoinInput{ID: w.ID, Role: w.Role, Agent: w.Agent,
			Model: w.Model, Account: w.Account, RunID: runID, Task: "Swarm assignment", Branch: w.Branch,
			InProcess: true}, now); err != nil {
			return err
		}
		if phase == "" {
			return nil
		}
		return s.Leave(w.ID, phase == string(agents.Done), phase, now)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: squadron %s: worker %s: %v\n", id, w.ID, err)
	}
}

func (l *swarmLaunch) closeSquadrons(now time.Time) {
	l.teamMu.Lock()
	defer l.teamMu.Unlock()
	for _, id := range l.teams {
		if err := squadron.Open().Update(id, func(s *squadron.Squadron) error {
			if s.Closed() {
				return squadron.ErrSkipWrite
			}
			if err := s.Leave(s.Coordinator, true, "", now); err != nil {
				return err
			}
			return s.Close(now)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: squadron %s: close: %v\n", id, err)
		}
	}
}
