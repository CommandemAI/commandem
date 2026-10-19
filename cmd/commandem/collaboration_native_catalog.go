package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// This standalone local inspection validates its request before the default
// support locator. Earlier standalone modes retain their existing precedence.
func dispatchNativeCatalog(cmd *cobra.Command) (bool, int) {
	const flagName = "inspect-native-catalog"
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
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone native catalog inspection\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(flagName)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-native-catalog requires a request file or - for stdin")
		return true, 2
	}
	var request collabsync.NativeCatalogRequest
	if err := decodeLocalMarkdownSetupInput(path, &request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native catalog:", nativeCatalogDiagnostic(err))
		return true, 1
	}
	if err := collabsync.ValidateNativeCatalogRequest(request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native catalog:", nativeCatalogDiagnostic(err))
		return true, 1
	}
	inspection, err := collabsync.InspectNativeCatalog(collabsync.DefaultNativeStore(), request)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native catalog:", nativeCatalogDiagnostic(err))
		return true, 1
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return true, printCollaborationSyncResponse(collaborationSyncResponse{
		SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion,
		Action:        collabsync.SurfacePreview, NativeCatalog: &inspection,
	}, jsonOutput)
}

// Imported values and unknown future decoder/package details never enter an
// error. Cobra's preceding lexical parsing keeps its existing behavior.
func nativeCatalogDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "cannot open setup input", "cannot read setup input",
		"setup input must be valid UTF-8", "setup input must be one strict JSON object",
		"setup input does not match its required schema", "setup input exceeds its nesting limit",
		"setup input contains malformed Unicode escapes", "setup input contains duplicate object members":
		return strings.ReplaceAll(message, "setup input", "native catalog input")
	}
	if message == fmt.Sprintf("setup input exceeds %d bytes", planningSyncInputLimit) {
		return fmt.Sprintf("native catalog input exceeds %d bytes", planningSyncInputLimit)
	}
	switch message {
	case "native catalog privacy mode is unsupported",
		"Incognito refuses persistent native catalog inspection",
		"native catalog request schema is unsupported",
		"native catalog requires an exact project identity",
		"native catalog requires a nonblank UTF-8 literal query within the byte limit",
		"native catalog state JSON is invalid or unsupported",
		"native catalog requires the current native schema",
		"native catalog state is invalid",
		"native catalog exceeds the match limit",
		"native catalog cannot be encoded",
		"native catalog exceeds the encoded byte limit":
		return message
	}
	const readPrefix = "native catalog: "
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
	return "native catalog failed validation; no catalog returned"
}

func printNativeCatalogText(response collaborationSyncResponse) bool {
	catalog := response.NativeCatalog
	if catalog == nil {
		return false
	}
	fmt.Printf("Native Note/Comment catalog\n  effect: Explicit local metadata inspection; no content export or context admission\n  project: %q\n  matches: %d\n  include private: %t (local read only)\n  state proof: %s\n", catalog.ProjectID, len(catalog.Matches), catalog.IncludePrivate, catalog.StateDigest)
	for _, entry := range catalog.Matches {
		fmt.Printf("  kind / id / target kind / project / object / revision / visibility / match fields: %q / %q / %q / %q / %q / %q / %q / %q\n", entry.Kind, entry.ID, entry.Target.Kind, entry.Target.ProjectID, entry.Target.ObjectID, entry.Revision, entry.Visibility, entry.MatchFields)
	}
	fmt.Println("  next: Recapture an exact current selector with --inspect-native-source before using its content.")
	for _, limit := range catalog.Limits {
		fmt.Printf("  limit: %s\n", limit)
	}
	return true
}
