package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/spf13/cobra"
)

const planningSyncInputLimit = 2 << 20

type planningSyncResponse struct {
	SchemaVersion int                           `json:"schema_version"`
	Action        planningsync.SurfaceAction    `json:"action"`
	PlanningSync  *planningsync.SurfaceSnapshot `json:"planning_sync,omitempty"`
	Preview       *planningsync.Preview         `json:"preview,omitempty"`
	Operation     *planningsync.OperationDraft  `json:"operation,omitempty"`
}

func cmdPlanningSync(cmd *cobra.Command, _ []string) int {
	jsonOutput, _ := cmd.Flags().GetBool("json")
	previewPath, _ := cmd.Flags().GetString("preview")
	applyPath, _ := cmd.Flags().GetString("prepare-apply")
	pullPath, _ := cmd.Flags().GetString("prepare-pull")

	modes := 0
	for _, value := range []string{previewPath, applyPath, pullPath} {
		if strings.TrimSpace(value) != "" {
			modes++
		}
	}
	if modes > 1 {
		fmt.Fprintln(os.Stderr, "commandem: choose only one of --preview, --prepare-apply, or --prepare-pull")
		return 2
	}

	response := planningSyncResponse{SchemaVersion: planningsync.SurfaceSchemaVersion}
	switch {
	case previewPath != "":
		var request planningsync.PreviewRequest
		if err := decodePlanningSyncInput(previewPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync preview:", err)
			return 1
		}
		if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync preview:", err)
			return 1
		}
		preview, err := planningsync.PreviewProjection(request.Source, request.Binding, request.Capabilities, request.Operation)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync preview:", err)
			return 1
		}
		response.Action = planningsync.SurfacePreview
		response.Preview = &preview
	case applyPath != "":
		var request planningsync.ApplyRequest
		if err := decodePlanningSyncInput(applyPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync apply preflight:", err)
			return 1
		}
		if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync apply preflight:", err)
			return 1
		}
		draft, err := planningsync.PrepareApply(request.Preview, request.ApprovedDigest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync apply preflight:", err)
			return 1
		}
		response.Action = planningsync.SurfaceApply
		response.Operation = &draft
	case pullPath != "":
		var request planningsync.PullRequest
		if err := decodePlanningSyncInput(pullPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync pull preflight:", err)
			return 1
		}
		if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync pull preflight:", err)
			return 1
		}
		draft, err := planningsync.PreparePull(request.Binding)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: planning sync pull preflight:", err)
			return 1
		}
		response.Action = planningsync.SurfacePull
		response.Operation = &draft
	default:
		snapshot := planningsync.ContractSnapshot()
		response.Action = "contract"
		response.PlanningSync = &snapshot
	}

	if jsonOutput {
		if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: encode planning sync response:", err)
			return 1
		}
		return 0
	}
	printPlanningSyncResponse(response)
	return 0
}

func decodePlanningSyncInput(path string, target any) error {
	var reader io.Reader
	var file *os.File
	if path == "-" {
		reader = os.Stdin
	} else {
		opened, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("open input: %w", err)
		}
		file = opened
		defer file.Close()
		reader = file
	}
	raw, err := io.ReadAll(io.LimitReader(reader, planningSyncInputLimit+1))
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	if len(raw) > planningSyncInputLimit {
		return fmt.Errorf("input exceeds %d bytes", planningSyncInputLimit)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode input: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return fmt.Errorf("decode input: expected one JSON object")
	}
	return nil
}

func printPlanningSyncResponse(response planningSyncResponse) {
	switch {
	case response.PlanningSync != nil:
		fmt.Println("Planning Sync contract")
		for _, availability := range response.PlanningSync.Availability {
			state := "available"
			if !availability.Available {
				state = "unavailable"
			}
			fmt.Printf("  %-10s %s", availability.Action, state)
			if availability.Reason != "" {
				fmt.Printf(" (%s)", availability.Reason)
			}
			fmt.Println()
		}
	case response.Preview != nil:
		fmt.Printf("Planning preview %s: %d writes, %d relations, %d losses", response.Preview.Digest, len(response.Preview.Writes), len(response.Preview.Relations), len(response.Preview.Losses))
		if response.Preview.Blocked {
			fmt.Print(" (blocked)")
		}
		fmt.Println()
	case response.Operation != nil:
		fmt.Printf("Planning %s preflight prepared for binding %s. No provider request was made.\n", response.Operation.Action, response.Operation.BindingID)
	}
}
