package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// `commandem agents <project> --set <name>` (Mission m-ad137ec2, round 2): the
// field-edit backend of the app's Agent Builder editor, mirroring
// `manifest --write`. A JSON patch arrives on stdin as a flat object of dotted
// field names to values (text, true/false, or a list of text). It goes through
// agentdef's PatchProject, the comment- and encoding-preserving writer, so the
// owner's comments, unknown fields and TOML/YAML/JSON choice survive a save.
//
// Dry-run first (CLI convention: --apply writes files): without --apply the
// patch is applied IN MEMORY by agentdef.PatchPreview and judged by the same
// schema + fleet-policy + outcome-check verdict `--validate` gives, so an
// unsaved draft is validated by Go, never by Swift. Nothing is written until
// --apply, and a draft that fails validation is refused on --apply exactly
// as it is reported on the preview.

// agentSetMaxPatchBytes bounds the stdin patch (an instructions body can be
// long; one MiB is far above the schema's own field limits).
const agentSetMaxPatchBytes = 1 << 20

type agentSetResult struct {
	Slug string `json:"slug"`
	// Applied: the source file was rewritten (only with --apply).
	Applied bool `json:"applied"`
	// Changed: the patch would change (or did change) the source bytes.
	Changed bool     `json:"changed"`
	Fields  []string `json:"fields"`
	Valid   bool     `json:"valid"`
	Error   string   `json:"error,omitempty"`
	// OutcomeCheck/NextStep/Gate mirror agentValidateResult for the result.
	OutcomeCheck string           `json:"outcome_check,omitempty"`
	NextStep     string           `json:"next_step,omitempty"`
	Gate         *agentGateResult `json:"gate,omitempty"`
	// RecompileNeeded: engine files generated from the old definition no
	// longer match it; `--compile --apply` refreshes them.
	RecompileNeeded bool `json:"recompile_needed,omitempty"`
}

// parseAgentSetPatch turns the stdin JSON object into an agentdef.ScalarPatch.
func parseAgentSetPatch(data []byte) (agentdef.ScalarPatch, error) {
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil || raw == nil {
		return nil, errors.New("the patch must be a JSON object of field names to values")
	}
	if dec.More() {
		return nil, errors.New("the patch must be a single JSON object")
	}
	patch := agentdef.ScalarPatch{}
	for key, value := range raw {
		if !agentdef.EditableKey(key) {
			return nil, fmt.Errorf("%q is not a field the editor can change", key)
		}
		var s string
		var b bool
		var list []string
		switch {
		case json.Unmarshal(value, &s) == nil && bytes.HasPrefix(bytes.TrimSpace(value), []byte(`"`)):
			patch[key] = s
		case json.Unmarshal(value, &b) == nil && (string(bytes.TrimSpace(value)) == "true" || string(bytes.TrimSpace(value)) == "false"):
			patch[key] = b
		case json.Unmarshal(value, &list) == nil && bytes.HasPrefix(bytes.TrimSpace(value), []byte(`[`)):
			if list == nil {
				list = []string{}
			}
			patch[key] = list
		default:
			return nil, fmt.Errorf("%q must be text, true/false, or a list of text", key)
		}
		if !agentdef.PatchValueOK(key, patch[key]) {
			return nil, fmt.Errorf("%q has the wrong kind of value", key)
		}
	}
	return patch, nil
}

// plainPatchError rewrites the editor's internal refusals as sentences that
// say what happened and what to do. Validation failures keep their own text.
func plainPatchError(err error) string {
	msg := err.Error()
	switch {
	case errors.Is(err, agentdef.ErrNewerSchema):
		return "This agent was written by a newer version of Commandem, so this version will not edit it."
	case strings.Contains(msg, "multiline TOML requires"):
		return "This agent's source file uses multi-line text, which the form cannot rewrite safely. Edit the file directly."
	case strings.Contains(msg, "comment or hash-bearing binding"):
		return "A field you changed has a comment or a # on its line in the source file, so the form will not rewrite it. Edit the file directly, or remove that comment."
	case strings.Contains(msg, "changed an unrequested field"):
		return "That edit could not be applied without also changing other parts of the file, so nothing was written."
	case strings.Contains(msg, "unsupported scalar patch"):
		return "One of those fields cannot be edited from here."
	}
	if i := strings.Index(msg, "cannot preserve this source form: "); i >= 0 {
		msg = msg[i+len("cannot preserve this source form: "):]
	}
	msg = strings.TrimPrefix(msg, "unsupported agent field type: ")
	msg = strings.TrimPrefix(msg, "agent definition: ")
	return msg
}

func cmdAgentsSet(cmd *cobra.Command, args []string, name string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --set <name> [--apply] [--json] (JSON patch on stdin)")
		return 2
	}
	if apply && agentDefSelfGateRefused("--set --apply") {
		return 1
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	slug := agentdef.NormalizeSlug(name)
	data, err := io.ReadAll(io.LimitReader(os.Stdin, agentSetMaxPatchBytes+1))
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read patch: %v\n", err)
		return 1
	}
	if len(data) > agentSetMaxPatchBytes {
		fmt.Fprintln(os.Stderr, "commandem: the patch is over 1 MiB; nothing was changed.")
		return 2
	}
	patch, err := parseAgentSetPatch(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v.\n", err)
		return 2
	}
	fields := make([]string, 0, len(patch))
	for k := range patch {
		fields = append(fields, k)
	}
	sort.Strings(fields)
	result := agentSetResult{Slug: slug, Fields: fields}

	store := agentdef.OpenProject(hit.WorkingDir)
	if _, lerr := store.LoadProject(slug); lerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", lerr)
		return 1
	}
	def, changed, perr := store.PatchPreview(slug, patch)
	if perr != nil {
		result.Error = plainPatchError(perr)
	} else {
		verdict := evaluateAgentDefinition(hit, slug, def)
		result.Valid = verdict.Valid
		result.OutcomeCheck, result.NextStep, result.Gate = verdict.OutcomeCheck, verdict.NextStep, verdict.Gate
		result.Changed = changed
		if !verdict.Valid && verdict.Gate != nil {
			result.Error = fmt.Sprintf("outcome check %s: %s", verdict.Gate.Path, verdict.Gate.Error)
		}
		// Apply only a result the preview judged valid, through the writer.
		if apply && verdict.Valid && changed {
			if werr := store.PatchProject(slug, patch); werr != nil {
				result.Valid = false
				result.Error = plainPatchError(werr)
			} else {
				result.Applied = true
				result.RecompileNeeded = true
			}
		}
	}

	if asJSON {
		if c := emitJSON(map[string]any{"set": result}); c != 0 {
			return c
		}
	} else {
		switch {
		case !result.Valid:
			fmt.Printf("%s: not saved: %s\n", slug, result.Error)
		case result.Applied:
			fmt.Printf("%s: saved %d field(s). Run `commandem agents %s --compile %s --apply` to refresh its generated files.\n", slug, len(fields), hit.Name, slug)
		case !result.Changed:
			fmt.Printf("%s: no change.\n", slug)
		default:
			fmt.Printf("%s: valid; %d field(s) would change (dry run; use --apply to save).\n", slug, len(fields))
		}
	}
	if !result.Valid {
		return 1
	}
	return 0
}
