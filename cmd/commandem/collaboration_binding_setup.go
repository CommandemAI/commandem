package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const localMarkdownSetupInputDepth = 64

func validateLocalMarkdownSetupFlags(cmd *cobra.Command, applyPath string) bool {
	invalid := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case "preview-local-markdown-setup", "apply-local-markdown-setup", "json", "dry-run":
			return
		case "approve-digest":
			if strings.TrimSpace(applyPath) != "" {
				return
			}
		}
		if invalid == "" {
			invalid = flag.Name
		}
	})
	if invalid != "" {
		fmt.Fprintf(os.Stderr, "commandem: --%s is not used by standalone Local Markdown destination setup\n", invalid)
		return false
	}
	return true
}

func cmdLocalMarkdownBindingSetup(previewPath, applyPath, approvedDigest string, jsonOutput bool) int {
	response := collaborationSyncResponse{SchemaVersion: collabsync.CollaborationSurfaceSchemaVersion}
	if previewPath != "" {
		var request collabsync.LocalMarkdownBindingSetupRequest
		if err := decodeLocalMarkdownSetupInput(previewPath, &request); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview Local Markdown destination setup:", localMarkdownSetupDiagnostic(err))
			return 1
		}
		plan, err := collabsync.PrepareLocalMarkdownBindingSetup(request)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: preview Local Markdown destination setup:", localMarkdownSetupDiagnostic(err))
			return 1
		}
		response.Action, response.LocalMarkdownSetupPlan = collabsync.SurfacePreview, &plan
	} else {
		var plan collabsync.LocalMarkdownBindingSetupPlan
		if err := decodeLocalMarkdownSetupInput(applyPath, &plan); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply Local Markdown destination setup:", localMarkdownSetupDiagnostic(err))
			return 1
		}
		result, err := collabsync.ApplyLocalMarkdownBindingSetup(collabsync.DefaultOperationsStore(), plan, approvedDigest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: apply Local Markdown destination setup:", localMarkdownSetupDiagnostic(err))
			return 1
		}
		response.Action, response.LocalMarkdownSetup = collabsync.SurfaceApply, &result
	}
	return printCollaborationSyncResponse(response, jsonOutput)
}

// Package and filesystem errors may carry imported identifiers or paths.
// Preserve only fixed, recognized causes at this new CLI boundary.
func localMarkdownSetupDiagnostic(err error) string {
	message := err.Error()
	switch message {
	case "cannot open setup input", "cannot read setup input",
		"setup input must be valid UTF-8", "setup input must be one strict JSON object",
		"setup input does not match its required schema", "setup input exceeds its nesting limit",
		"setup input contains malformed Unicode escapes",
		"setup input contains duplicate object members",
		"Local Markdown setup requires an existing real directory",
		"Local Markdown setup directory identity cannot be resolved",
		"Local Markdown setup requires exactly one directory or Obsidian vault",
		"Local Markdown setup requires an existing valid Obsidian vault",
		"Local Markdown setup plan no longer matches its reviewed request",
		"Local Markdown setup approval digest does not match the reviewed plan",
		"collaboration setup state and lock must be outside the destination directory",
		"collaboration setup state and lock must be outside the physical destination directory":
		return message
	}
	if message == fmt.Sprintf("setup input exceeds %d bytes", planningSyncInputLimit) {
		return message
	}
	switch {
	case strings.HasPrefix(message, "unsupported Local Markdown binding setup schema version "):
		return "unsupported Local Markdown setup schema version"
	case strings.HasPrefix(message, "invalid privacy mode "):
		return "privacy mode must be standard, strict or incognito"
	case strings.HasPrefix(message, "Local Markdown setup is blocked: "):
		return "persistent setup is blocked by acknowledgement or Incognito policy"
	case strings.HasPrefix(message, "capability binding ") && strings.HasSuffix(message, " already exists with different state"):
		return "binding already exists with different configuration"
	case strings.HasPrefix(message, "capability binding creation requires operations schema "):
		return "saved collaboration state requires an explicit upgrade; setup refuses migration or replacement"
	case strings.HasPrefix(message, "invalid collaboration operations store"):
		return "saved collaboration state is invalid; setup refuses replacement"
	default:
		return "destination configuration or saved collaboration state failed validation; no content export attempted"
	}
}

// Setup reviews bind exact identities. Do not inherit JSON's lossy invalid
// UTF-8 or duplicate-member handling, or echo imported data in diagnostics.
// Existing planning/content-operation readers deliberately remain unchanged.
func decodeLocalMarkdownSetupInput(path string, target any) error {
	var reader io.Reader = os.Stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return errors.New("cannot open setup input")
		}
		defer file.Close()
		reader = file
	}
	raw, err := io.ReadAll(io.LimitReader(reader, planningSyncInputLimit+1))
	if err != nil {
		return errors.New("cannot read setup input")
	}
	if len(raw) > planningSyncInputLimit {
		return fmt.Errorf("setup input exceeds %d bytes", planningSyncInputLimit)
	}
	if !utf8.Valid(raw) {
		return errors.New("setup input must be valid UTF-8")
	}
	if !validSetupJSONUnicode(raw) {
		return errors.New("setup input contains malformed Unicode escapes")
	}
	structure := json.NewDecoder(bytes.NewReader(raw))
	structure.UseNumber()
	first, err := structure.Token()
	if err != nil || first != json.Delim('{') {
		return errors.New("setup input must be one strict JSON object")
	}
	if err := inspectSetupJSONContainer(structure, '{', 1, nil); err != nil {
		return err
	}
	if _, err := structure.Token(); err != io.EOF {
		return errors.New("setup input must be one strict JSON object")
	}
	// A structural pass precedes spelling checks so unknown values still
	// witness depth/duplicate refusal. Typed struct members then require exact
	// JSON tags; case-sensitive mapping keys deliberately remain unchanged.
	spelling := json.NewDecoder(bytes.NewReader(raw))
	spelling.UseNumber()
	_, _ = spelling.Token() // The structural pass proved the object header.
	if err := inspectSetupJSONContainer(spelling, '{', 1, reflect.TypeOf(target)); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return errors.New("setup input does not match its required schema")
	}
	return nil
}

func inspectSetupJSONContainer(decoder *json.Decoder, kind json.Delim, depth int, schema reflect.Type) error {
	if depth > localMarkdownSetupInputDepth {
		return errors.New("setup input exceeds its nesting limit")
	}
	keys := make(map[string]struct{})
	for schema != nil && schema.Kind() == reflect.Pointer {
		schema = schema.Elem()
	}
	for decoder.More() {
		var childSchema reflect.Type
		if kind == '{' {
			key, err := decoder.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return errors.New("setup input must be one strict JSON object")
			}
			if _, exists := keys[name]; exists {
				return errors.New("setup input contains duplicate object members")
			}
			keys[name] = struct{}{}
			if schema != nil {
				switch schema.Kind() {
				case reflect.Map:
					childSchema = schema.Elem()
				case reflect.Struct:
					for i := 0; i < schema.NumField(); i++ {
						field := schema.Field(i)
						if field.PkgPath == "" && strings.Split(field.Tag.Get("json"), ",")[0] == name {
							childSchema = field.Type
							break
						}
					}
					if childSchema == nil {
						return errors.New("setup input does not match its required schema")
					}
				}
			}
		} else if schema != nil && (schema.Kind() == reflect.Slice || schema.Kind() == reflect.Array) {
			childSchema = schema.Elem()
		}
		value, err := decoder.Token()
		if err != nil {
			return errors.New("setup input must be one strict JSON object")
		}
		if delim, ok := value.(json.Delim); ok {
			if delim != '{' && delim != '[' {
				return errors.New("setup input must be one strict JSON object")
			}
			if err := inspectSetupJSONContainer(decoder, delim, depth+1, childSchema); err != nil {
				return err
			}
		}
	}
	closing := json.Delim('}')
	if kind == '[' {
		closing = ']'
	}
	last, err := decoder.Token()
	if err != nil || last != closing {
		return errors.New("setup input must be one strict JSON object")
	}
	return nil
}

// encoding/json replaces unpaired UTF-16 escapes with U+FFFD. Reject those
// before decoding while preserving literal replacement characters, proper
// surrogate pairs and escaped backslashes that are not Unicode escapes.
func validSetupJSONUnicode(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
		} else if inString && raw[i] == '\\' {
			if i+1 >= len(raw) {
				return false
			}
			if raw[i+1] != 'u' {
				i++
				continue
			}
			if i+6 > len(raw) {
				return false
			}
			code, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
			if err != nil || (code >= 0xdc00 && code <= 0xdfff) {
				return false
			}
			if code >= 0xd800 && code <= 0xdbff {
				if i+12 > len(raw) || raw[i+6] != '\\' || raw[i+7] != 'u' {
					return false
				}
				low, err := strconv.ParseUint(string(raw[i+8:i+12]), 16, 16)
				if err != nil || low < 0xdc00 || low > 0xdfff {
					return false
				}
				i += 6
			}
			i += 5
		}
	}
	return true
}

func printLocalMarkdownSetupText(response collaborationSyncResponse) bool {
	if plan := response.LocalMarkdownSetupPlan; plan != nil {
		fmt.Printf("Local Markdown destination setup preview\n  effect: Configuration only; no content export\n  binding: %s\n  destination: %s\n  project: %s\n  account / Profile: %s / %s\n  file mode: %s\n  direction: %s (push-only)\n  authority: %s\n  retention: %s\n  allowed: %t\n  approval: %s\n",
			plan.Binding.ID, plan.Binding.RemoteContainer, plan.Binding.LocalProjectID,
			plan.Binding.Connection.Account, plan.Binding.Connection.Profile, plan.FileMode,
			plan.Binding.Direction, plan.Binding.Authority, plan.Retention, plan.Allowed, plan.Digest)
		for _, disclosure := range plan.Disclosures {
			fmt.Printf("  disclosure: %s\n", disclosure)
		}
		for _, denial := range plan.Denials {
			fmt.Printf("  blocked: %s\n", denial)
		}
		return true
	}
	if result := response.LocalMarkdownSetup; result != nil {
		state := "already configured (unchanged)"
		if result.Created {
			state = "created"
		}
		fmt.Printf("Local Markdown destination setup %s\n  binding: %s\n  approval: %s\n  effect: Configuration only; no content export\n  defaults, pull and watchers: unchanged\n", state, result.BindingID, result.ReviewDigest)
		return true
	}
	return false
}
