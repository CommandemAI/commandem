package main

import (
	"errors"
	"fmt"

	"github.com/CommandemAI/commandem/internal/landing"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

func landControlCommands() []*cobra.Command {
	var reason string
	hold := &cobra.Command{
		Use: "hold", Short: "Pause new landing requests after the active job.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runLandControl(cmd, landing.HoldAction, reason)
		},
	}
	hold.Flags().StringVar(&reason, "reason", "", "Reason for pausing the landing queue.")
	_ = hold.MarkFlagRequired("reason")
	resume := &cobra.Command{
		Use: "resume", Short: "Allow the landing service to take new requests.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runLandControl(cmd, landing.ResumeAction, "")
		},
	}
	var first bool
	reorder := &cobra.Command{
		Use: "reorder <id>", Short: "Move a pending landing request to the front.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !first {
				return errors.New("land reorder requires --first")
			}
			return runLandControl(cmd, landing.FirstAction, args[0])
		},
	}
	reorder.Flags().BoolVar(&first, "first", false, "Move the request to the front of the queue.")
	cancel := &cobra.Command{
		Use: "cancel <id>", Short: "Cancel a pending landing request.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLandControl(cmd, landing.CancelAction, args[0])
		},
	}
	return []*cobra.Command{hold, resume, reorder, cancel}
}

func runLandControl(cmd *cobra.Command, action landing.ControlAction, value string) error {
	path := support.InspectionPath("landing", "control.json")
	if path == "" {
		return errors.New("Commandem support directory is unavailable")
	}
	if action == landing.FirstAction || action == landing.CancelAction {
		if _, err := landing.Requests(support.InspectionPath("landing", "queue"), value); err != nil {
			return err
		}
	}
	control, err := landing.ApplyControl(path, action, value)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Landing queue: %s\n", action)
	if control.Recovered != "" {
		// Any verb may be the first to see a recovered ledger; say so.
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: the landing control ledger was corrupt and is kept as %s; the queue stays held until `land resume` is run twice (the first shows this notice)\n", control.Recovered)
	}
	return nil
}
