package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/squadron"
)

// squadronOpenStanding returns the project's open standing squadron, or nil.
func squadronOpenStanding(project string) (*squadron.Squadron, error) {
	boards, skipped, err := squadron.Open().ListReadOnly()
	if err != nil || skipped != 0 {
		return nil, fmt.Errorf("could not confirm the project's standing squadron")
	}
	for _, b := range boards {
		if b.Standing && !b.Closed() && b.Project == project {
			return b, nil
		}
	}
	return nil, nil
}

// squadronDuty is `squadron duty <project> [<id>] --as NAME --active|--standby|--parked`.
// With no id it targets the project's open standing squadron.
func squadronDuty(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	reason, _ := cmd.Flags().GetString("reason")
	var picked []squadron.Duty
	for name, d := range map[string]squadron.Duty{"active": squadron.DutyActive, "standby": squadron.DutyStandby, "parked": squadron.DutyParked} {
		if on, _ := cmd.Flags().GetBool(name); on {
			picked = append(picked, d)
		}
	}
	if len(picked) != 1 {
		return squadronUsage("usage: commandem squadron duty <project> [<id>] --as NAME --active|--standby|--parked [--reason R] [--json]")
	}
	duty := picked[0]
	pattern, id := "", ""
	if len(rest) > 0 {
		pattern = rest[0]
	}
	if len(rest) > 1 {
		id = rest[1]
	}
	var sq *squadron.Squadron
	if id != "" || pattern == "" {
		var code int
		if sq, code = squadronResolveRef(cmd, id); sq == nil {
			return code
		}
		if c := squadronCheckProject(pattern, sq); c != 0 {
			return c
		}
	} else {
		base, _, code := squadronBaseName(pattern)
		if base == "" {
			return code
		}
		var err error
		if sq, err = squadronOpenStanding(base); err != nil {
			return squadronErr(err)
		} else if sq == nil {
			return squadronErr(fmt.Errorf("project %s has no open standing squadron (squadron new --standing)", base))
		}
	}
	member := squadronMemberName(cmd)
	if strings.TrimSpace(member) == "" {
		return squadronUsage("duty needs --as NAME (the member)")
	}
	now := time.Now()
	changed := false
	var since *time.Time
	err := squadronUpdate(sq.ID, func(s *squadron.Squadron) error {
		c, err := s.SetDuty(member, duty, reason, now)
		if err != nil {
			return err
		}
		changed = c
		since = s.Member(member).DutySince
		if !c {
			return squadron.ErrSkipWrite
		}
		return nil
	})
	if err != nil {
		return squadronErr(err)
	}
	if jsonOut {
		return emitJSON(map[string]any{"squadron_duty": map[string]any{
			"squadron": sq.ID, "member": member, "duty": string(duty), "duty_since": since, "changed": changed,
		}})
	}
	if changed {
		fmt.Printf("%s is now %s on %s\n", member, duty, sq.ID)
	} else {
		fmt.Printf("%s already %s on %s\n", member, duty, sq.ID)
	}
	return 0
}
