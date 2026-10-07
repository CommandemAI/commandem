package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Preserve earlier standalone dispatcher precedence and refuse every unrelated
// Changed flag before opening input, locating native state, or consulting any
// registry, operations, provider, or destination surface.
func dispatchNativeNoteInventory(cmd *cobra.Command) (bool, int) {
	const flagName = "inspect-native-note-inventory"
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
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone native Note inventory\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(flagName)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-native-note-inventory requires a request file or - for stdin")
		return true, 2
	}
	var request collabsync.NativeNoteInventoryRequest
	if err := decodeLocalMarkdownSetupInput(path, &request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native Note inventory:", nativeNoteInventoryDiagnostic(err))
		return true, 1
	}
	// The shared default locator may migrate a legacy support directory. Invalid
	// requests and Incognito must refuse before calling it, not merely before the
	// eventual file read. This is not a whole-process filesystem-write guarantee.
	if err := collabsync.ValidateNativeNoteInventoryRequest(request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native Note inventory:", nativeNoteInventoryDiagnostic(err))
		return true, 1
	}
	inventory, err := collabsync.InspectNativeNoteInventory(collabsync.DefaultNativeStore(), request)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native Note inventory:", nativeNoteInventoryDiagnostic(err))
		return true, 1
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return true, printCollaborationSyncResponse(collaborationSyncResponse{
		SchemaVersion:       collabsync.CollaborationSurfaceSchemaVersion,
		Action:              collabsync.SurfacePreview,
		NativeNoteInventory: &inventory,
	}, jsonOutput)
}

// Only exact fixed causes cross this boundary. Future decoder or package
// diagnostics cannot echo imported titles, identities, or filesystem paths.
// Cobra's earlier lexical parsing is unchanged and outside this guarantee.
func nativeNoteInventoryDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "cannot open setup input", "cannot read setup input",
		"setup input must be valid UTF-8", "setup input must be one strict JSON object",
		"setup input does not match its required schema", "setup input exceeds its nesting limit",
		"setup input contains malformed Unicode escapes", "setup input contains duplicate object members":
		return strings.ReplaceAll(message, "setup input", "native Note inventory input")
	}
	if message == fmt.Sprintf("setup input exceeds %d bytes", planningSyncInputLimit) {
		return fmt.Sprintf("native Note inventory input exceeds %d bytes", planningSyncInputLimit)
	}
	switch message {
	case "native Note inventory privacy mode is unsupported",
		"Incognito refuses persistent native Note inventory",
		"native Note inventory request schema is unsupported",
		"native Note inventory requires an exact project identity",
		"native Note inventory state JSON is invalid or unsupported",
		"native Note inventory requires the current native schema",
		"native Note inventory state is invalid",
		"native Note inventory exceeds the entry limit",
		"native Note inventory cannot be encoded",
		"native Note inventory exceeds the encoded byte limit":
		return message
	}
	const readPrefix = "native Note inventory: "
	if strings.HasPrefix(message, readPrefix) {
		switch strings.TrimPrefix(message, readPrefix) {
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
	return "native Note inventory failed validation; no inventory returned"
}

func printNativeNoteInventoryText(response collaborationSyncResponse) bool {
	inventory := response.NativeNoteInventory
	if inventory == nil {
		return false
	}
	fmt.Printf("Native Note inventory\n  effect: Point-in-time local read; no native writes or delivery approval\n  project: %q\n  notes: %d\n  state proof: %s\n", inventory.ProjectID, len(inventory.Notes), inventory.StateDigest)
	for _, entry := range inventory.Notes {
		fmt.Printf("  note / target kind / object / revision / visibility / tombstone: %q / %q / %q / %q / %q / %t\n", entry.ID, entry.Target.Kind, entry.Target.ObjectID, entry.CurrentRevision, entry.Visibility, entry.Tombstone)
	}
	fmt.Println("  next: Capture an exact row again with --inspect-native-source before use.\n  limit: Titles in --json remain private local metadata.\n  limit: This inventory is not authentication, future currentness, or outbound approval.")
	return true
}
