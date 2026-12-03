package main

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/spf13/cobra"
)

func squadronBind(cmd *cobra.Command, rest []string) int {
	if squadronUnattended() {
		return squadronUsage("squadron bind is refused in an unattended run or plugin")
	}
	if _, authenticated := laneid.AuthenticatedCaller(); authenticated {
		return squadronUsage("squadron bind is refused from a chat lane; use the owner terminal")
	}
	flags := cmd.Flags()
	member, _ := flags.GetString("to")
	key, _ := flags.GetString("lane-key")
	ref, _ := flags.GetString("squadron")
	member, key = strings.TrimSpace(member), laneid.NormalizeKey(key)
	if len(rest) > 1 || ref == "" || member == "" || key == "" {
		return squadronUsage("usage: commandem squadron bind [<project>] --squadron ID --to MEMBER --lane-key KEY [--confirm HASH]")
	}
	st := squadron.Open()
	id, err := st.ResolveID(ref)
	if err != nil {
		return squadronErr(err)
	}
	target := squadron.CoordinatorBindTarget{MemberID: member, LaneKey: key}
	board, digest, err := st.PreviewCoordinatorBind(id, target)
	if err != nil {
		return squadronErr(err)
	}
	if len(rest) == 1 {
		if code := squadronCheckProject(rest[0], board); code != 0 {
			return code
		}
	}
	if board.Closed() {
		return squadronUsage("squadron bind requires an open squadron")
	}
	candidate := board.Member(member)
	if candidate == nil || !candidate.Live() || candidate.InProcess {
		return squadronUsage("squadron bind requires a live top-level member")
	}

	confirmation, _ := flags.GetString("confirm")
	jsonOut, _ := flags.GetBool("json")
	if !flags.Changed("confirm") {
		if _, live := laneid.ResolveLiveLaneKey(key); !live {
			return squadronUsage("squadron bind requires a unique verified live lane")
		}
		if jsonOut {
			return emitJSON(map[string]any{"binding": map[string]any{
				"squadron": board.ID, "project": board.Project, "member": member,
				"lane_key": key, "confirmation": digest,
			}})
		}
		fmt.Printf("Preview coordinator binding for %s in %s to member %s, lane %q.\n", board.ID, board.Project, member, key)
		fmt.Printf("Repeat this invocation with --confirm %s to bind.\n", digest)
		return 0
	}
	if decoded, err := hex.DecodeString(confirmation); err != nil || len(decoded) != 32 {
		return squadronUsage("squadron bind --confirm needs the SHA-256 digest from the preview")
	}
	err = st.ConfirmCoordinatorBind(board.ID, target, confirmation, func(current *squadron.Squadron) error {
		if _, live := laneid.ResolveLiveLaneKey(key); !live {
			return fmt.Errorf("the verified target lane is no longer uniquely live")
		}
		return current.BindCoordinator(member, key, time.Now().UTC())
	})
	if err != nil {
		return squadronErr(err)
	}
	if jsonOut {
		return emitJSON(map[string]any{"binding": map[string]string{
			"squadron": board.ID, "project": board.Project, "member": member, "lane_key": key,
		}})
	}
	fmt.Printf("Bound coordinator %s on %s.\n", member, board.ID)
	return 0
}
