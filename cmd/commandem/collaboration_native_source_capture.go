package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Earlier standalone dispatchers reject this Changed flag before their I/O;
// this dispatcher precedes the remaining legacy collaboration contract paths.
func dispatchNativeSourceCapture(cmd *cobra.Command) (bool, int) {
	const flagName = "inspect-native-source"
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
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone native source inspection\n", invalid)
		return true, 2
	}
	path, _ := cmd.Flags().GetString(flagName)
	if strings.TrimSpace(path) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --inspect-native-source requires a request file or - for stdin")
		return true, 2
	}
	var request collabsync.NativeSourceCaptureRequest
	if err := decodeLocalMarkdownSetupInput(path, &request); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native source:", nativeSourceCaptureDiagnostic(err))
		return true, 1
	}
	// The default support locator may migrate a legacy directory. Privacy
	// refusals must not invoke it; the accepted API owns their fixed causes.
	var native *collabsync.NativeStore
	mode, modeErr := privacy.ParseMode(string(request.PrivacyMode))
	if modeErr == nil && mode != privacy.ModeIncognito {
		native = collabsync.DefaultNativeStore()
	}
	capture, err := collabsync.InspectNativeSource(native, request)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: inspect native source:", nativeSourceCaptureDiagnostic(err))
		return true, 1
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return true, printCollaborationSyncResponse(collaborationSyncResponse{
		SchemaVersion:       collabsync.CollaborationSurfaceSchemaVersion,
		Action:              collabsync.SurfacePreview,
		NativeSourceCapture: &capture,
	}, jsonOutput)
}

// Only exact fixed causes cross this handler boundary. Future package or
// decoder diagnostics cannot echo imported member values or filesystem paths.
// Cobra's earlier lexical parsing is unchanged and outside this guarantee.
func nativeSourceCaptureDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "cannot open setup input", "cannot read setup input",
		"setup input must be valid UTF-8", "setup input must be one strict JSON object",
		"setup input does not match its required schema", "setup input exceeds its nesting limit",
		"setup input contains malformed Unicode escapes", "setup input contains duplicate object members":
		return strings.ReplaceAll(message, "setup input", "native source input")
	case "native-source capture privacy mode is unsupported",
		"Incognito refuses persistent native-source capture",
		"native-source capture state JSON is invalid or unsupported",
		"native-source capture requires the current native schema",
		"native-source capture state is invalid",
		"native-source capture source cannot be encoded",
		"native-source capture request schema is unsupported",
		"native-source capture artifact kind is unsupported",
		"native-source capture requires exact artifact, target, and revision identities",
		"native-source capture target is invalid",
		"native-source capture store path is required",
		"native-source capture requires readable existing native state",
		"native-source capture requires regular native state",
		"native-source capture state exceeds the byte limit",
		"native-source capture state cannot be opened",
		"native-source capture state changed during inspection",
		"native-source capture state cannot be read",
		"native-source capture target does not match the native artifact",
		"native-source capture expected revision is stale",
		"native-source capture current Note is invalid",
		"native-source capture current Note revision is missing",
		"native-source capture current Comment is invalid",
		"native-source capture native Comment thread is missing",
		"native-source capture artifact is missing":
		return message
	}
	if message == fmt.Sprintf("setup input exceeds %d bytes", planningSyncInputLimit) {
		return fmt.Sprintf("native source input exceeds %d bytes", planningSyncInputLimit)
	}
	return "native source inspection failed validation; no capture returned"
}

func printNativeSourceCaptureText(response collaborationSyncResponse) bool {
	capture := response.NativeSourceCapture
	if capture == nil {
		return false
	}
	source := capture.Source
	fmt.Printf("Native source inspection\n  effect: Point-in-time local read; no writes or delivery approval\n  artifact kind / id: %q / %q\n  target kind / project / object: %q / %q / %q\n  revision: %q\n  source proof: %s\n  state proof: %s\n  limit: No outbound approval is granted by this capture.\n  limit: Future currentness is not established; recapture before use.\n  limit: Use --json only for private review; its selected Source contains content.\n",
		source.Kind, source.ID, source.Target.Kind, source.Target.ProjectID,
		source.Target.ObjectID, source.Revision, capture.SourceDigest, capture.StateDigest)
	return true
}
