package watermarkhook

import (
	"bufio"
	"encoding/json"
	"strings"
)

// Post-write payload translation for agents other than Claude. The wire
// shapes below are taken from each vendor's published hook documentation; no
// captured payload backs them yet, so an adapter must not be enabled
// (SupportedAgents) until a real-payload test exists. Every path, whatever
// its source, passes the same admitPath gate as Claude's.

type payloadShape int

const (
	shapeClaude payloadShape = iota
	shapeAntigravity
	shapeGemini
	shapeCodex
)

const maxPatchPaths = 64

type admission struct {
	shape   payloadShape
	tool    string   // tool name delivered to the pinned driver (always a Claude structural tool)
	event   string   // hookEventName echoed in the reply
	targets []string // admitted physical paths
}

// admitPayload recognizes the payload's agent shape and returns the admitted
// target paths. An unknown shape, a non-write tool, a failed tool response or
// an unsafe path yields ErrUnavailable: no scan, no finding.
func admitPayload(root string, raw []byte) (admission, error) {
	var probe struct {
		Event    string          `json:"hook_event_name"`
		Tool     string          `json:"tool_name"`
		ToolCall json.RawMessage `json:"toolCall"`
	}
	if json.Unmarshal(raw, &probe) != nil {
		return admission{}, ErrUnavailable
	}
	switch {
	case len(probe.ToolCall) > 0 && string(probe.ToolCall) != "null":
		return admitAntigravity(root, probe.ToolCall)
	case probe.Event == "AfterTool":
		return admitGemini(root, raw)
	case probe.Event == "PostToolUse" && probe.Tool == "apply_patch":
		return admitCodex(root, raw)
	}
	var p payload
	if json.Unmarshal(raw, &p) != nil {
		return admission{}, ErrUnavailable
	}
	target, err := targetFor(root, p)
	if err != nil {
		return admission{}, err
	}
	return admission{shape: shapeClaude, tool: p.Tool, event: "PostToolUse", targets: []string{target}}, nil
}

// Antigravity PostToolUse: {"toolCall":{"name":"write_to_file","args":{"TargetFile":"..."}}}.
func admitAntigravity(root string, call json.RawMessage) (admission, error) {
	var c struct {
		Name string `json:"name"`
		Args struct {
			TargetFile string `json:"TargetFile"`
		} `json:"args"`
	}
	if json.Unmarshal(call, &c) != nil {
		return admission{}, ErrUnavailable
	}
	switch c.Name {
	case "write_to_file", "replace_file_content", "multi_replace_file_content":
	default:
		return admission{}, ErrUnavailable
	}
	target, err := admitPath(root, c.Args.TargetFile)
	if err != nil {
		return admission{}, err
	}
	return admission{shape: shapeAntigravity, tool: "Write", event: "PostToolUse", targets: []string{target}}, nil
}

// Gemini CLI AfterTool: tool_name write_file|replace, path in tool_input.file_path.
func admitGemini(root string, raw []byte) (admission, error) {
	var p struct {
		Tool  string `json:"tool_name"`
		Input struct {
			FilePath string `json:"file_path"`
		} `json:"tool_input"`
		Response json.RawMessage `json:"tool_response"`
	}
	if json.Unmarshal(raw, &p) != nil || (p.Tool != "write_file" && p.Tool != "replace") {
		return admission{}, ErrUnavailable
	}
	if responseFailed(p.Response, false) {
		return admission{}, ErrUnavailable
	}
	target, err := admitPath(root, p.Input.FilePath)
	if err != nil {
		return admission{}, err
	}
	return admission{shape: shapeGemini, tool: "Write", event: "AfterTool", targets: []string{target}}, nil
}

// Codex PostToolUse apply_patch: the patch text is tool_input.command.
func admitCodex(root string, raw []byte) (admission, error) {
	var p struct {
		Input struct {
			Command string `json:"command"`
		} `json:"tool_input"`
		Response json.RawMessage `json:"tool_response"`
	}
	if json.Unmarshal(raw, &p) != nil || responseFailed(p.Response, false) {
		return admission{}, ErrUnavailable
	}
	paths := patchPaths(p.Input.Command)
	if len(paths) == 0 || len(paths) > maxPatchPaths {
		return admission{}, ErrUnavailable
	}
	adm := admission{shape: shapeCodex, tool: "Write", event: "PostToolUse"}
	for _, path := range paths {
		target, err := admitPath(root, path)
		if err != nil {
			// One unsafe path poisons the whole patch: never scan a subset.
			return admission{}, err
		}
		adm.targets = append(adm.targets, target)
	}
	return adm, nil
}

// patchPaths extracts every "*** Add File:" and "*** Update File:" path (and a
// "*** Move to:" destination, which is where the file now lives) from an
// apply_patch body. Delete lines name files that no longer exist and are skipped.
func patchPaths(patch string) []string {
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(patch))
	sc.Buffer(make([]byte, 0, 64*1024), maxPayload)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		for _, prefix := range []string{"*** Add File: ", "*** Update File: ", "*** Move to: "} {
			if strings.HasPrefix(line, prefix) {
				path := strings.TrimSpace(strings.TrimPrefix(line, prefix))
				if !seen[path] {
					seen[path] = true
					out = append(out, path)
				}
			}
		}
		if len(out) > maxPatchPaths {
			break
		}
	}
	return out
}
