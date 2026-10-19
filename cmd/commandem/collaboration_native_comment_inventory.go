package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// New-selector scalar validation stays local. The shared setup decoder enforces
// strict object shape, spelling, Unicode, depth and input size; RawMessage also
// lets this contract distinguish omitted optional scalars from explicit null.
type nativeCommentInventoryInput struct {
	SchemaVersion  json.RawMessage `json:"schema_version"`
	ProjectID      json.RawMessage `json:"project_id"`
	PrivacyMode    json.RawMessage `json:"privacy_mode,omitempty"`
	IncludePrivate json.RawMessage `json:"include_private,omitempty"`
}

func decodeNativeCommentInventoryInput(path string) (collabsync.NativeCommentInventoryRequest, error) {
	var wire nativeCommentInventoryInput
	if err := decodeLocalMarkdownSetupInput(path, &wire); err != nil {
		return collabsync.NativeCommentInventoryRequest{}, err
	}
	var request collabsync.NativeCommentInventoryRequest
	scalar := func(raw json.RawMessage, target any, optional bool) bool {
		if len(raw) == 0 {
			return optional
		}
		if strings.TrimSpace(string(raw)) == "null" {
			return false
		}
		return json.Unmarshal(raw, target) == nil
	}
	if !scalar(wire.SchemaVersion, &request.SchemaVersion, false) || !scalar(wire.ProjectID, &request.ProjectID, false) || !scalar(wire.PrivacyMode, &request.PrivacyMode, true) || !scalar(wire.IncludePrivate, &request.IncludePrivate, true) {
		return collabsync.NativeCommentInventoryRequest{}, errors.New("setup input does not match its required schema")
	}
	return request, nil
}

// Validate the explicit local request before the default locator, whose legacy
// support migration can write. Earlier standalone dispatch keeps precedence.
func dispatchNativeCommentInventory(cmd *cobra.Command) (bool, int) {
	const flagName = "inspect-native-comment-inventory"
	if !cmd.Flags().Changed(flagName) {
		return false, 0
	}
	invalid := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case flagName, "json", "dry-run":
			return
		}
		if invalid == "" {
			invalid = flag.Name
		}
	})
	if invalid != "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone native Comment inventory\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(flagName)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-native-comment-inventory requires a request file or - for stdin")
		return true, 2
	}
	request, err := decodeNativeCommentInventoryInput(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native Comment inventory:", nativeCommentInventoryDiagnostic(err))
		return true, 1
	}
	if err := collabsync.ValidateNativeCommentInventoryRequest(request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native Comment inventory:", nativeCommentInventoryDiagnostic(err))
		return true, 1
	}
	inventory, err := collabsync.InspectNativeCommentInventory(collabsync.DefaultNativeStore(), request)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native Comment inventory:", nativeCommentInventoryDiagnostic(err))
		return true, 1
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return true, printCollaborationSyncResponse(collaborationSyncResponse{
		SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion,
		Action:        collabsync.SurfacePreview, NativeCommentInventory: &inventory,
	}, jsonOutput)
}

// Only fixed known causes cross this boundary; imported values, paths and
// unknown future decoder/package details never become a diagnostic.
func nativeCommentInventoryDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "cannot open setup input", "cannot read setup input",
		"setup input must be valid UTF-8", "setup input must be one strict JSON object",
		"setup input does not match its required schema", "setup input exceeds its nesting limit",
		"setup input contains malformed Unicode escapes", "setup input contains duplicate object members":
		return strings.ReplaceAll(message, "setup input", "native Comment inventory input")
	}
	if message == fmt.Sprintf("setup input exceeds %d bytes", planningSyncInputLimit) {
		return fmt.Sprintf("native Comment inventory input exceeds %d bytes", planningSyncInputLimit)
	}
	switch message {
	case "native Comment inventory privacy mode is unsupported",
		"Incognito refuses persistent native Comment inventory",
		"native Comment inventory request schema is unsupported",
		"native Comment inventory requires an exact project identity",
		"native Comment inventory state JSON is invalid or unsupported",
		"native Comment inventory requires the current native schema",
		"native Comment inventory state is invalid",
		"native Comment inventory exceeds the entry limit",
		"native Comment inventory cannot be encoded",
		"native Comment inventory exceeds the encoded byte limit":
		return message
	}
	const prefix = "native Comment inventory: "
	if strings.HasPrefix(message, prefix) {
		switch strings.TrimPrefix(message, prefix) {
		case "native-source capture store path is required",
			"native-source capture requires readable existing native state",
			"native-source capture requires regular native state",
			"native-source capture state exceeds the byte limit",
			"native-source capture state cannot be opened",
			"native-source capture state changed during inspection",
			"native-source capture state cannot be read":
			return message
		}
	}
	return "native Comment inventory failed validation; no inventory returned"
}

func printNativeCommentInventoryText(response collaborationSyncResponse) bool {
	inventory := response.NativeCommentInventory
	if inventory == nil {
		return false
	}
	fmt.Printf("Native Comment selector inventory\n  effect: Explicit local metadata inspection; no content export or context admission\n  project: %q\n  comments: %d\n  include private: %t (local read only)\n  state proof: %s\n", inventory.ProjectID, len(inventory.Comments), inventory.IncludePrivate, inventory.StateDigest)
	for _, entry := range inventory.Comments {
		fmt.Printf("  kind / id / target kind / project / object / revision / visibility: %q / %q / %q / %q / %q / %q / %q\n", entry.Kind, entry.ID, entry.Target.Kind, entry.Target.ProjectID, entry.Target.ObjectID, entry.Revision, entry.Visibility)
	}
	fmt.Println("  next: Recapture an exact current selector with --inspect-native-source before using its content.")
	for _, limit := range inventory.Limits {
		fmt.Printf("  limit: %s\n", limit)
	}
	return true
}
