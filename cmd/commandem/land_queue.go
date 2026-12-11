package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/landing"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

func landRequestCommand() *cobra.Command {
	var messageFile, filter string
	var alone bool
	cmd := &cobra.Command{
		Use: "request <sha>", Short: "Queue a pinned landing request.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !landSHA.MatchString(args[0]) {
				return errors.New("landing request requires a hexadecimal commit ID")
			}
			message, err := landing.ReadRegular(messageFile, landing.MaxMessageBytes)
			if err != nil {
				return fmt.Errorf("read merge message: %w", err)
			}
			if err := validateLandInput(args[0], string(message)); err != nil {
				return err
			}
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			project, err := registeredWindowRepo(dir)
			if err != nil {
				return err
			}
			if project == "" {
				return errors.New("register this repository before requesting a landing")
			}
			out, err := safegit.Command(cmd.Context(), dir, "rev-parse", "--verify", "--end-of-options", args[0]+"^{commit}").Output()
			if err != nil {
				return fmt.Errorf("resolve candidate commit: %w", err)
			}
			root := support.Dir()
			if root == "" {
				return errors.New("Commandem support directory is unavailable")
			}
			id, err := landing.Submit(filepath.Join(root, "landing", "queue"), landing.Request{
				Project: project, SHA: strings.TrimSpace(string(out)), Message: string(message), Run: filter, Alone: alone,
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), id)
			return nil
		},
	}
	cmd.Flags().StringVar(&messageFile, "msg-file", "", "Read the merge message from this file.")
	cmd.Flags().StringVar(&filter, "run", "", "Scope the gate to a Go test regular expression.")
	cmd.Flags().BoolVar(&alone, "alone", false, "Require a standalone landing.")
	_ = cmd.MarkFlagRequired("msg-file")
	return cmd
}

type landingQueueStatus struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	SHA     string `json:"sha"`
	State   string `json:"state"`
	OnMain  bool   `json:"on_main"`
	Hold    string `json:"hold,omitempty"`
	Exit    *int   `json:"exit,omitempty"`
	Log     string `json:"log,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

func landStatusCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use: "status [id]", Short: "Show queued landing requests.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var id string
			if len(args) == 1 {
				id = args[0]
			}
			queue := support.InspectionPath("landing", "queue")
			if queue == "" {
				return errors.New("Commandem support directory is unavailable")
			}
			var requests []landing.Request
			var skipped []string
			var err error
			if id == "" {
				requests, skipped, err = landing.ListRequests(queue)
			} else {
				requests, err = landing.Requests(queue, id)
			}
			if err != nil && id != "" && errors.Is(err, fs.ErrNotExist) {
				// A quarantined or finished request leaves the queue; its
				// result is the record.
				outcome, oerr := landing.ReadOutcome(filepath.Dir(queue), id)
				if oerr != nil {
					return err
				}
				requests, err = []landing.Request{{ID: id, Project: outcome.Project, SHA: outcome.SHA}}, nil
			}
			if err != nil {
				return err
			}
			configs, err := registry.LoadFrom(support.InspectionPath("projects"))
			if err != nil && len(requests) != 0 {
				return err
			}
			control, err := landing.ReadControl(support.InspectionPath("landing", "control.json"))
			if err != nil {
				return err
			}
			rows := make([]landingQueueStatus, 0, len(requests))
			for _, request := range requests {
				row := landingQueueStatus{ID: request.ID, Project: request.Project, SHA: request.SHA, State: "queued", Hold: control.Hold}
				if control.Canceled[request.ID] {
					row.State = "canceled"
				}
				outcome, err := landing.ReadOutcome(filepath.Dir(queue), request.ID)
				if err == nil {
					row.State, row.Project, row.SHA = outcome.State, outcome.Project, outcome.SHA
					row.Log, row.Reason = outcome.Log, outcome.Reason
					if outcome.State == "refused" && outcome.Reason == "canceled" {
						row.State = "canceled" // keeps the status shape from before cancel wrote a result
					}
					if outcome.State != "gating" {
						row.Exit = &outcome.Exit
					}
				} else if !errors.Is(err, fs.ErrNotExist) {
					return err
				}
				for _, cfg := range configs {
					if cfg.Name == row.Project {
						row.OnMain = safegit.Command(cmd.Context(), cfg.WorkingDir, "merge-base", "--is-ancestor", row.SHA, "refs/heads/main").Run() == nil
						break
					}
				}
				rows = append(rows, row)
			}
			for _, skip := range skipped {
				rows = append(rows, landingQueueStatus{ID: skip, State: "skipped", Reason: "written by a newer Commandem; left in place"})
			}
			if asJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				if id != "" {
					return encoder.Encode(rows[0])
				}
				return encoder.Encode(rows)
			}
			for _, row := range rows {
				fmt.Fprintf(cmd.OutOrStdout(), "%s  %s  %s  %s  on_main=%t\n", row.ID, row.State, row.Project, row.SHA, row.OnMain)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the queued requests as JSON.")
	return cmd
}
