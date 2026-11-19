// Package geminimodels reads the model catalog the Gemini CLI itself reports.
//
// The CLI has no `models` command. Its ACP server (`gemini --acp`) returns
// `models.availableModels` (modelId, name, description) and `currentModelId`
// in the `session/new` response, built from the signed-in account and its
// settings (Gemini CLI bundle, buildAvailableModels). Discovery speaks only
// initialize and session/new, never sends a prompt, and kills the process.
// Anything it cannot read is reported as "unavailable" with the reason; no
// list is ever invented or defaulted.
package geminimodels

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxLineBytes = 1 << 20
	maxMessages  = 64
	maxModels    = 256
)

var modelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

// Catalog is the frozen wire shape of `model --agent gemini --json`.
type Catalog struct {
	Agent         string            `json:"agent"`
	CatalogText   string            `json:"catalog_text"`
	Models        []string          `json:"models"`
	ModelLabels   map[string]string `json:"model_labels"`
	CatalogStatus string            `json:"catalog_status"` // available | empty | unavailable
	Current       string            `json:"current_model,omitempty"`
}

// Unavailable is the honest unknown: no list, with the reason.
func Unavailable(reason string) Catalog {
	return Catalog{Agent: "gemini", CatalogText: reason, Models: []string{}, ModelLabels: map[string]string{},
		CatalogStatus: "unavailable"}
}

type rpc struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Discover runs the prepared `gemini --acp` command in dir and returns what
// its session/new reports. The caller owns confinement and environment.
func Discover(ctx context.Context, cmd *exec.Cmd, dir string) Catalog {
	return discover(ctx, cmd, dir)
}

func discover(ctx context.Context, cmd *exec.Cmd, dir string) Catalog {
	if cmd == nil {
		return Unavailable("Gemini could not be started.")
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Unavailable("Gemini could not be started.")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Unavailable("Gemini could not be started.")
	}
	if err := cmd.Start(); err != nil {
		return Unavailable("Gemini could not be started: " + err.Error())
	}
	done := make(chan struct{})
	defer func() {
		close(done)
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()
	go func() {
		select {
		case <-ctx.Done():
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		case <-done:
		}
	}()

	reader := bufio.NewReaderSize(stdout, 64*1024)
	messages := 0
	next := 0
	request := func(method string, params any) (json.RawMessage, string) {
		next++
		id := next
		line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := stdin.Write(append(line, '\n')); err != nil {
			return nil, "Gemini closed before answering."
		}
		for {
			raw, err := readLine(reader)
			if err != nil {
				if ctx.Err() != nil {
					return nil, "Gemini did not answer in time."
				}
				return nil, "Gemini closed before reporting models."
			}
			messages++
			if messages > maxMessages {
				return nil, "Gemini sent too many messages before reporting models."
			}
			var m rpc
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			if m.Method != "" {
				if len(m.ID) > 0 { // a request to us: decline, never hang the peer
					reply, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID,
						"error": map[string]any{"code": -32601, "message": "not supported"}})
					_, _ = stdin.Write(append(reply, '\n'))
				}
				continue
			}
			if string(bytes.TrimSpace(m.ID)) != fmt.Sprint(id) {
				continue
			}
			if m.Error != nil {
				return nil, "Gemini refused " + method + ": " + clip(m.Error.Message)
			}
			return m.Result, ""
		}
	}

	if _, why := request("initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]string{"name": "commandem", "version": "1"},
		"clientCapabilities": map[string]any{
			"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false,
		},
	}); why != "" {
		return Unavailable(why)
	}
	result, why := request("session/new", map[string]any{"cwd": dir, "mcpServers": []any{}})
	if why != "" {
		return Unavailable(why)
	}
	return Parse(result)
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var out []byte
	for {
		part, isPrefix, err := r.ReadLine()
		if err != nil {
			if err == io.EOF && len(out) > 0 {
				return out, nil
			}
			return nil, err
		}
		out = append(out, part...)
		if len(out) > maxLineBytes {
			return nil, fmt.Errorf("line too long")
		}
		if !isPrefix {
			return out, nil
		}
	}
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		s = s[:200]
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// Parse validates a session/new result. A missing, malformed or duplicate
// list is "unavailable"; a well-formed empty list is "empty".
func Parse(result json.RawMessage) Catalog {
	var r struct {
		Models *struct {
			Available []struct {
				ID   string `json:"modelId"`
				Name string `json:"name"`
			} `json:"availableModels"`
			Current string `json:"currentModelId"`
		} `json:"models"`
	}
	if json.Unmarshal(result, &r) != nil || r.Models == nil || r.Models.Available == nil {
		return Unavailable("Gemini did not report a model list for this account.")
	}
	if len(r.Models.Available) > maxModels {
		return Unavailable("Gemini reported too many models to accept.")
	}
	out := Catalog{Agent: "gemini", Models: []string{}, ModelLabels: map[string]string{}}
	var text []string
	seen := map[string]bool{}
	for _, m := range r.Models.Available {
		label := strings.TrimSpace(m.Name)
		if !modelID.MatchString(m.ID) || !utf8.ValidString(label) || len(label) > 256 ||
			strings.ContainsFunc(label, unicode.IsControl) {
			return Unavailable("Gemini reported a model entry in an unrecognized format.")
		}
		if seen[m.ID] {
			return Unavailable("Gemini reported the same model twice.")
		}
		seen[m.ID] = true
		out.Models = append(out.Models, m.ID)
		if label == "" || label == m.ID {
			label = ""
		} else {
			out.ModelLabels[m.ID] = label // a label is only ever the CLI's own, never a copy of the id
		}
		text = append(text, m.ID+"\t"+label)
	}
	if modelID.MatchString(r.Models.Current) {
		out.Current = r.Models.Current
	}
	out.CatalogText = strings.Join(text, "\n")
	out.CatalogStatus = "available"
	if len(out.Models) == 0 {
		out.CatalogStatus = "empty"
		out.CatalogText = "Gemini reported no models for this account."
	}
	return out
}
