package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const webDAVDeliveryCredentialInputLimit = 16 << 10

type collaborationWebDAVPullResult struct {
	BindingID  string `json:"binding_id"`
	EventCount int    `json:"event_count"`
}

// Standalone operation flags are checked before private input, saved state or
// credential resolution. Explicitly supplied empty/false flags count too.
func dispatchCollaborationWebDAVDelivery(cmd *cobra.Command) (bool, int) {
	selected := ""
	for _, name := range []string{"preview-webdav-delivery", "apply-webdav-delivery", "pull-webdav-binding", "retry-webdav-delivery"} {
		if cmd.Flags().Changed(name) {
			if selected != "" {
				fmt.Fprintln(os.Stderr, "commandem: choose only one WebDAV delivery operation")
				return true, 2
			}
			selected = name
		}
	}
	if selected == "" {
		return false, 0
	}
	invalid := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		if flag.Name == selected || flag.Name == "json" || (flag.Name == "approve-digest" && selected == "apply-webdav-delivery") || (flag.Name == "dry-run" && selected == "preview-webdav-delivery") {
			return
		}
		if invalid == "" {
			invalid = flag.Name
		}
	})
	if invalid != "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by this standalone WebDAV delivery operation\n", invalid)
		return true, 2
	}
	value, _ := cmd.Flags().GetString(selected)
	if strings.TrimSpace(value) == "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s requires an explicit input\n", selected)
		return true, 2
	}
	approved, _ := cmd.Flags().GetString("approve-digest")
	if selected == "apply-webdav-delivery" && strings.TrimSpace(approved) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --apply-webdav-delivery requires --approve-digest from the reviewed plan")
		return true, 2
	}
	response := collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion}
	options := collabsync.WebDAVDeliveryOptions{ResolveCredential: resolveWebDAVDeliveryEnvironmentCredential}
	switch selected {
	case "preview-webdav-delivery":
		var request collabsync.WebDAVDeliveryRequest
		if err := decodeLocalMarkdownSetupInput(value, &request); err != nil {
			return true, webDAVDeliveryInputFailure()
		}
		if !validWebDAVDeliveryEnvironmentReference(request.CredentialReference) {
			return true, webDAVDeliveryCredentialReferenceFailure()
		}
		plan, err := collabsync.PrepareWebDAVDelivery(cmd.Context(), request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: WebDAV delivery preview failed destination, source or privacy validation; no delivery attempted")
			return true, 1
		}
		response.Action, response.WebDAVDeliveryPlan = collabsync.SurfacePreview, &plan
	case "apply-webdav-delivery":
		var plan collabsync.WebDAVDeliveryPlan
		if err := decodeLocalMarkdownSetupInput(value, &plan); err != nil {
			return true, webDAVDeliveryInputFailure()
		}
		if !validWebDAVDeliveryEnvironmentReference(plan.Request.CredentialReference) {
			return true, webDAVDeliveryCredentialReferenceFailure()
		}
		result, err := collabsync.ApplyWebDAVDelivery(cmd.Context(), collabsync.DefaultOperationsStore(), plan, approved, options)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: WebDAV delivery refused or could not complete; inspect the saved delivery state before retrying")
			return true, 1
		}
		response.Action, response.WebDAVDelivery = collabsync.SurfaceApply, &result
	case "pull-webdav-binding":
		events, err := collabsync.PullWebDAVDelivery(cmd.Context(), collabsync.DefaultOperationsStore(), value, 100, options)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: saved WebDAV binding or remote observation failed validation; no native content import attempted")
			return true, 1
		}
		response.Action, response.WebDAVPull = collabsync.SurfaceApply, &collaborationWebDAVPullResult{BindingID: value, EventCount: len(events)}
	case "retry-webdav-delivery":
		result, err := collabsync.RetryWebDAVDelivery(cmd.Context(), collabsync.DefaultOperationsStore(), value, options)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: saved WebDAV delivery refused or could not complete; its approval, retry deadline and delivery identity remain required")
			return true, 1
		}
		response.Action, response.WebDAVDelivery = collabsync.SurfaceApply, &result
	}
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return true, printCollaborationSyncResponse(response, jsonOutput)
}

func webDAVDeliveryInputFailure() int {
	// Imported values, paths, response bodies and HTTP errors never reach this
	// boundary. JSON review is the sole output containing selected source bytes.
	fmt.Fprintln(os.Stderr, "commandem: WebDAV delivery input must match its exact strict JSON schema")
	return 1
}

func webDAVDeliveryCredentialReferenceFailure() int {
	fmt.Fprintln(os.Stderr, "commandem: WebDAV delivery requires an explicit uppercase environment-variable reference; credential values are not accepted in requests")
	return 1
}

// The CLI resolves only an explicitly named environment variable. Profile is
// a logical identity; no provider login or ambient account selection occurs.
func resolveWebDAVDeliveryEnvironmentCredential(ctx context.Context, reference collabsync.CredentialReference) (collabsync.WebDAVCredential, error) {
	failure := errors.New("webdav_environment_credential_unavailable")
	if ctx == nil || ctx.Err() != nil || reference.Profile == "" || reference.Profile != strings.TrimSpace(reference.Profile) || !utf8.ValidString(reference.Profile) || strings.IndexFunc(reference.Profile, unicode.IsControl) >= 0 || !validWebDAVDeliveryEnvironmentReference(reference.Reference) {
		return collabsync.WebDAVCredential{}, failure
	}
	value, present := os.LookupEnv(reference.Reference)
	if !present {
		return collabsync.WebDAVCredential{}, failure
	}
	credential, err := decodeWebDAVDeliveryEnvironmentCredential([]byte(value))
	if err != nil {
		return collabsync.WebDAVCredential{}, failure
	}
	return credential, nil
}

func validWebDAVDeliveryEnvironmentReference(reference string) bool {
	if len(reference) == 0 || len(reference) > 128 {
		return false
	}
	for i, c := range reference {
		if c != '_' && (c < 'A' || c > 'Z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func decodeWebDAVDeliveryEnvironmentCredential(raw []byte) (collabsync.WebDAVCredential, error) {
	failure := errors.New("webdav_environment_credential_unavailable")
	if len(raw) == 0 || len(raw) > webDAVDeliveryCredentialInputLimit || !utf8.Valid(raw) || !validSetupJSONUnicode(raw) {
		return collabsync.WebDAVCredential{}, failure
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	structure := json.NewDecoder(bytes.NewReader(raw))
	structure.UseNumber()
	first, err := structure.Token()
	if err != nil || first != json.Delim('{') || inspectSetupJSONContainer(structure, '{', 1, reflect.TypeOf(input)) != nil {
		return collabsync.WebDAVCredential{}, failure
	}
	if _, err := structure.Token(); err != io.EOF {
		return collabsync.WebDAVCredential{}, failure
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.Username == "" || input.Password == "" || strings.Contains(input.Username, ":") || strings.IndexFunc(input.Username, unicode.IsControl) >= 0 || strings.IndexFunc(input.Password, unicode.IsControl) >= 0 {
		return collabsync.WebDAVCredential{}, failure
	}
	return collabsync.WebDAVCredential{Username: input.Username, Password: input.Password}, nil
}

func printWebDAVDeliveryText(response collaborationSyncResponse) bool {
	if p := response.WebDAVDeliveryPlan; p != nil {
		fmt.Printf("WebDAV delivery preview\n  allowed: %t\n  collection: %s\n  Profile: %s\n  approval: %s\n", p.Review.Allowed, p.Request.Collection, p.Request.Profile, p.Digest)
		for _, denial := range p.Review.Denials {
			fmt.Printf("  blocked: %s\n", denial)
		}
		for _, disclosure := range p.Disclosures {
			fmt.Printf("  scope: %s\n", disclosure)
		}
		return true
	}
	if r := response.WebDAVDelivery; r != nil {
		fmt.Printf("WebDAV delivery\n  operation: %s\n  state: %s\n  remote revision: %s\n", r.OperationID, r.State, r.RemoteRevision)
		return true
	}
	if r := response.WebDAVPull; r != nil {
		fmt.Printf("WebDAV observation\n  binding: %s\n  events recorded: %d\n  native content import: not attempted\n", r.BindingID, r.EventCount)
		return true
	}
	return false
}
