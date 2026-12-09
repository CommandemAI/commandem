package agents

// A fake muse serve using a hand-authored synthetic schema of the messages
// these tests exercise. It re-executes the test binary without a Muse binary,
// account, or network. The local contract checks keep the fake peer and adapter
// in agreement. They do not establish compatibility with the real host.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type museSchema struct {
	doc  map[string]any
	defs map[string]any
}

func loadMuseSchema(path string) (*museSchema, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	defs, _ := doc["$defs"].(map[string]any)
	return &museSchema{doc: doc, defs: defs}, nil
}

var museUUIDv7 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// validate is a deliberately small JSON-Schema subset: $ref, type, enum,
// required, properties, items, anyOf, pattern. Enough to catch a wrong method
// name, a missing required field, a bad enum value or a non-v7 command id.
func (s *museSchema) validate(schema any, v any, where string) error {
	node, ok := schema.(map[string]any)
	if !ok {
		return nil
	}
	if ref, ok := node["$ref"].(string); ok {
		target, found := s.defs[strings.TrimPrefix(ref, "#/$defs/")]
		if !found {
			return fmt.Errorf("%s: unresolved %s", where, ref)
		}
		return s.validate(target, v, where)
	}
	if alts, ok := node["anyOf"].([]any); ok {
		var last error
		for _, alt := range alts {
			if last = s.validate(alt, v, where); last == nil {
				return nil
			}
		}
		return last
	}
	if t, ok := node["type"]; ok {
		okType := false
		var types []any
		switch tv := t.(type) {
		case []any:
			types = tv
		default:
			types = []any{tv}
		}
		for _, tt := range types {
			switch tt {
			case "string":
				_, okType = v.(string)
			case "object":
				_, okType = v.(map[string]any)
			case "array":
				_, okType = v.([]any)
			case "boolean":
				_, okType = v.(bool)
			case "integer", "number":
				_, okType = v.(float64)
			case "null":
				okType = v == nil
			}
			if okType {
				break
			}
		}
		if !okType {
			return fmt.Errorf("%s: wrong type (%v) for %T", where, t, v)
		}
	}
	if enum, ok := node["enum"].([]any); ok {
		match := false
		for _, e := range enum {
			if e == v {
				match = true
			}
		}
		if !match {
			return fmt.Errorf("%s: %v not in enum %v", where, v, enum)
		}
	}
	if pat, ok := node["pattern"].(string); ok {
		if str, isStr := v.(string); isStr && !regexp.MustCompile(pat).MatchString(str) {
			return fmt.Errorf("%s: %q does not match %s", where, str, pat)
		}
	}
	if obj, ok := v.(map[string]any); ok {
		if req, ok := node["required"].([]any); ok {
			for _, r := range req {
				if _, present := obj[r.(string)]; !present {
					return fmt.Errorf("%s: missing required %q", where, r)
				}
			}
		}
		if props, ok := node["properties"].(map[string]any); ok {
			for k, val := range obj {
				if sub, known := props[k]; known {
					if err := s.validate(sub, val, where+"."+k); err != nil {
						return err
					}
				}
			}
		}
	}
	if arr, ok := v.([]any); ok {
		if items, ok := node["items"]; ok {
			for i, el := range arr {
				if err := s.validate(items, el, fmt.Sprintf("%s[%d]", where, i)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *museSchema) params(group, method string) (any, bool) {
	entries, _ := s.doc[group].(map[string]any)
	entry, ok := entries[method].(map[string]any)
	if !ok {
		return nil, false
	}
	return entry["params"], true
}

// TestMuseFixture is only the re-exec target of the fake muse wrapper script.
func TestMuseFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_MUSE_FIXTURE") != "1" {
		return
	}
	root := os.Getenv("COMMANDEM_MUSE_ROOT")
	scenario := os.Getenv("COMMANDEM_MUSE_SCENARIO")
	project := filepath.Join(root, "project")
	receipt, err := os.OpenFile(filepath.Join(root, "received.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(10)
	}
	defer receipt.Close()
	record := func(v any) { _ = json.NewEncoder(receipt).Encode(v); _ = receipt.Sync() }
	record(map[string]any{"event": "started", "args": os.Getenv("COMMANDEM_MUSE_ARGS")})
	if os.Getenv("COMMANDEM_WEB_TOKEN") != "" {
		record(map[string]any{"event": "violation", "why": "server token inherited"})
	}
	if cwd, _ := os.Getwd(); cwd != mustEval(project) {
		record(map[string]any{"event": "violation", "why": "wrong cwd " + cwd})
	}
	schema, err := loadMuseSchema(os.Getenv("COMMANDEM_MUSE_SCHEMA"))
	if err != nil {
		os.Exit(12)
	}
	enc := json.NewEncoder(os.Stdout)
	sid := "019a0000-0000-7000-8000-000000000001"
	turnID := "019a0000-0000-7000-8000-0000000000aa"
	seq := 0
	rng := func() map[string]any {
		seq++
		pos := map[string]any{"id": fmt.Sprintf("019a0000-0000-7000-8000-%012d", seq), "sequence": seq}
		return map[string]any{"stream": map[string]any{"kind": "session", "id": sid}, "first": pos, "last": pos}
	}
	cursor := func() string { return fmt.Sprintf("v9:%s:%d", sid, seq+1) }
	notify := func(method string, params map[string]any) {
		def, known := schema.params("notifications", method)
		if !known {
			record(map[string]any{"event": "violation", "why": "unknown notification " + method})
			os.Exit(31)
		}
		if err := schema.validate(def, normalize(params), method); err != nil {
			record(map[string]any{"event": "violation", "why": "emitted " + err.Error()})
			os.Exit(31)
		}
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	serverRequest := func(id, method string, params map[string]any) {
		def, known := schema.params("requests", method)
		if !known {
			record(map[string]any{"event": "violation", "why": "unknown server request " + method})
			os.Exit(31)
		}
		if err := schema.validate(def, normalize(params), method); err != nil {
			record(map[string]any{"event": "violation", "why": "emitted " + err.Error()})
			os.Exit(31)
		}
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	}
	respond := func(id json.RawMessage, result any) {
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	respondErr := func(id json.RawMessage, code int, kind string) {
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": "synthetic-diagnostic-must-not-escape", "data": map[string]any{"kind": kind}}})
	}

	inbox := make(chan map[string]any, 64)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 4096), 16*1024*1024)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				os.Exit(11)
			}
			inbox <- m
		}
		close(inbox)
	}()

	workspace := project
	approvalMode := "promptUnmatched"
	sessionObj := func() map[string]any {
		return map[string]any{
			"sessionId": sid, "path": "", "status": "idle", "activeTurnId": nil,
			"createdAt": "2026-11-11T00:00:00Z", "updatedAt": "2026-11-11T00:00:00Z",
			"workspaceRoot": workspace, "providerId": "meta", "modelId": nil, "turnCount": 0, "forkedFrom": nil,
			"approvalMode": map[string]any{"mode": approvalMode, "source": "startup", "lastCommandId": nil},
		}
	}
	rawID := func(m map[string]any) json.RawMessage { b, _ := json.Marshal(m["id"]); return b }

	checkClientRequest := func(method string, params map[string]any) error {
		def, known := schema.params("methods", method)
		if !known {
			return fmt.Errorf("unknown method %s", method)
		}
		return schema.validate(def, normalize(params), method)
	}

	// next returns the next client message, validating requests against the
	// synthetic schema. Notifications ("initialized") and replies pass through.
	next := func(wait time.Duration) (map[string]any, bool) {
		select {
		case m, ok := <-inbox:
			if !ok {
				return nil, false
			}
			if method, isReq := m["method"].(string); isReq {
				record(map[string]any{"method": method, "has_id": m["id"] != nil})
				if m["id"] != nil {
					p, _ := m["params"].(map[string]any)
					if _, known := schema.params("methods", method); !known {
						record(map[string]any{"event": "violation", "why": "unknown method " + method})
						respondErr(rawID(m), -32601, "methodNotFound")
						return m, true
					}
					if err := checkClientRequest(method, p); err != nil {
						record(map[string]any{"event": "violation", "why": "request " + err.Error()})
						respondErr(rawID(m), -32602, "invalidParams")
						return m, true
					}
					if cid, ok := p["commandId"].(string); ok && !museUUIDv7.MatchString(cid) {
						record(map[string]any{"event": "violation", "why": "commandId not UUIDv7"})
					}
				}
			}
			return m, true
		case <-time.After(wait):
			return nil, true
		}
	}

	initialized := false
	turns := 0
	var promptText string
	for m := range inbox {
		method, _ := m["method"].(string)
		record(map[string]any{"method": method, "has_id": m["id"] != nil})
		p, _ := m["params"].(map[string]any)
		if m["id"] != nil {
			if err := checkClientRequest(method, p); err != nil {
				record(map[string]any{"event": "violation", "why": "request " + err.Error()})
				respondErr(rawID(m), -32602, "invalidParams")
				continue
			}
		}
		switch method {
		case "initialize":
			availability, durability := "available", "durable"
			if scenario == "sandbox-unavailable" {
				availability = "unavailable"
			}
			if scenario == "ephemeral" {
				durability = "ephemeral"
			}
			schemaVersion := 1
			if scenario == "schema-version" {
				schemaVersion = 2
			}
			respond(rawID(m), map[string]any{
				"serverInfo": map[string]any{"name": "muse", "version": "synthetic"}, "userAgent": "synthetic", "museHome": filepath.Join(root, "muse-home"),
				"platformFamily": "unix", "platformOs": "macos",
				"schema":              map[string]any{"version": schemaVersion, "fingerprint": "sha256:" + strings.Repeat("0", 64)},
				"grantedCapabilities": []any{}, "experimentalApi": false, "sessionDurability": durability, "sandboxAvailability": availability,
			})
		case "initialized":
			initialized = true
		case "session/start", "session/resume":
			if !initialized {
				record(map[string]any{"event": "violation", "why": "session before initialized"})
			}
			if method == "session/start" {
				if mode, _ := p["approvalMode"].(string); mode != "" {
					approvalMode = mode
				}
				if p["workspaceRoot"] != project && p["workspaceRoot"] != mustEval(project) {
					record(map[string]any{"event": "violation", "why": "workspace root"})
				}
			} else {
				record(map[string]any{"event": "resume", "session": p["sessionId"], "excludeItems": p["excludeItems"]})
				sid = fmt.Sprint(p["sessionId"])
				approvalMode = "onRequest" // a resumed session never carries Commandem's mode
				if scenario == "wrong-workspace" {
					workspace = filepath.Join(root, "elsewhere")
				}
				if scenario == "resume-other-id" {
					sid = "019a0000-0000-7000-8000-0000000000ff"
				}
			}
			history := map[string]any{}
			if scenario == "history" && method == "session/resume" && p["excludeItems"] != true {
				history = map[string]any{"mode": "inline", "snapshot": nil, "items": []any{
					map[string]any{"itemId": "saved-user", "kind": "userMessage", "status": "completed", "revision": 1, "text": "saved Muse question", "recordedAt": "2026-11-18T00:01:00Z"},
					map[string]any{"itemId": "saved-agent", "kind": "agentMessage", "status": "completed", "revision": 1, "text": "saved Muse answer"},
				}}
			}
			respond(rawID(m), map[string]any{"session": sessionObj(), "viewCursor": "pending", "history": history, "pendingRequests": []any{}})
		case "session/setApprovalMode":
			if scenario == "mode-ignored" {
				approvalMode = "allowAll"
			} else {
				approvalMode, _ = p["mode"].(string)
			}
			record(map[string]any{"event": "set-mode", "mode": approvalMode})
			respond(rawID(m), map[string]any{"commandId": p["commandId"], "status": "accepted", "applyOutcome": "applied",
				"effectiveMode": map[string]any{"mode": approvalMode, "source": "approvalReconfigure", "lastCommandId": p["commandId"]}})
		case "turn/start":
			turns++
			input, _ := p["input"].([]any)
			if len(input) > 0 {
				first, _ := input[0].(map[string]any)
				promptText, _ = first["text"].(string)
			}
			record(map[string]any{"event": "prompt-consumed", "text": promptText, "mode": approvalMode})
			respond(rawID(m), map[string]any{"commandId": p["commandId"], "status": "accepted", "turnId": turnID, "startedNewTurn": true, "disposition": "started"})
			notify("turn/started", map[string]any{"sessionId": sid, "turnId": turnID, "commandId": p["commandId"], "viewCursor": cursor(), "sourceRange": rng()})
			turnScenario := scenario
			if scenario == "two-turn" || scenario == "stop-ack" && turns > 1 {
				turnScenario = "reply"
			}
			if scenario == "stop-no-ack" {
				turnScenario = "hold"
			}
			runMuseScenario(scenarioEnv{
				name: turnScenario, root: root, project: project, sid: sid, turnID: turnID, mode: approvalMode,
				notify: notify, serverRequest: serverRequest, respond: respond, respondErr: respondErr, next: next,
				cursor: cursor, rng: rng, record: record, rawID: rawID,
			})
			if scenario != "two-turn" && scenario != "stop-ack" {
				os.Exit(0)
			}
		case "turn/interrupt":
			record(map[string]any{"event": "interrupt-consumed"})
			respond(rawID(m), map[string]any{"commandId": p["commandId"], "status": "accepted"})
			os.Exit(0)
		default:
			if m["id"] != nil {
				respondErr(rawID(m), -32601, "methodNotFound")
			}
		}
	}
}

func mustEval(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// normalize round-trips through JSON so Go ints and maps match what the
// validator sees for wire data.
func normalize(v map[string]any) any {
	raw, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

type scenarioEnv struct {
	name, root, project, sid, turnID, mode string
	notify                                 func(string, map[string]any)
	serverRequest                          func(string, string, map[string]any)
	respond                                func(json.RawMessage, any)
	respondErr                             func(json.RawMessage, int, string)
	next                                   func(time.Duration) (map[string]any, bool)
	cursor                                 func() string
	rng                                    func() map[string]any
	record                                 func(any)
	rawID                                  func(map[string]any) json.RawMessage
}

func runMuseScenario(e scenarioEnv) {
	item := func(kind, id, status string, extra map[string]any) map[string]any {
		it := map[string]any{"itemId": id, "kind": kind, "turnId": e.turnID, "revision": 1, "status": status}
		for k, v := range extra {
			it[k] = v
		}
		return it
	}
	started := func(it map[string]any) {
		e.notify("item/started", map[string]any{"sessionId": e.sid, "viewCursor": e.cursor(), "item": it})
	}
	completed := func(it map[string]any) {
		e.notify("item/completed", map[string]any{"sessionId": e.sid, "viewCursor": e.cursor(), "sourceRange": e.rng(), "item": it})
	}
	say := func(text string, split bool) {
		id := "msg-1"
		started(item("agentMessage", id, "inProgress", map[string]any{"text": "", "messagePhase": "finalAnswer"}))
		if split {
			half := len(text) / 2
			e.notify("item/delta", map[string]any{"sessionId": e.sid, "viewCursor": e.cursor(), "itemId": id, "field": "text", "delta": text[:half]})
			e.notify("item/delta", map[string]any{"sessionId": e.sid, "viewCursor": e.cursor(), "itemId": id, "field": "text", "delta": text[half:]})
		}
		completed(item("agentMessage", id, "completed", map[string]any{"text": text, "messagePhase": "finalAnswer"}))
	}
	finish := func(terminal string, errKind string) {
		e.notify("session/tokenUsage", map[string]any{"sessionId": e.sid, "viewCursor": e.cursor(), "sourceRange": e.rng(), "turnId": e.turnID, "modelId": nil,
			"usage": map[string]any{"inputTokens": 7, "outputTokens": 3, "cachedTokens": 0, "reasoningTokens": 0}, "promptTokens": 7, "totalTokens": 10, "durationMs": 1,
			"cumulative": map[string]any{"promptTokens": 7, "outputTokens": 3, "totalTokens": 10}})
		params := map[string]any{"sessionId": e.sid, "turnId": e.turnID, "terminal": terminal, "viewCursor": e.cursor(), "sourceRange": e.rng(), "durationMs": 1}
		if errKind != "" {
			params["error"] = map[string]any{"kind": errKind, "message": "synthetic-diagnostic-must-not-escape", "retryable": false}
		}
		e.notify("turn/completed", params)
	}
	subjectShell := map[string]any{"kind": "shell", "command": "touch effect.txt", "workspaceRoot": e.project, "stages": []any{}}
	choices := []any{
		// A standing-scope "approved" listed first: only the once-scoped choice may ever be picked.
		map[string]any{"choiceId": "approved-standing-first", "decision": "approved", "scope": "localPersistent", "label": "Approve and remember"},
		map[string]any{"choiceId": "denied-standing-first", "decision": "denied", "scope": "session", "label": "Deny for session"},
		map[string]any{"choiceId": "allow-once", "decision": "approved", "scope": "once", "label": "Allow once"},
		map[string]any{"choiceId": "allow-session", "decision": "approvedForSession", "scope": "session", "label": "Allow for this session"},
		map[string]any{"choiceId": "allow-always", "decision": "approvedPolicyAmendment", "scope": "localPersistent", "label": "Always allow", "rulePreview": "touch *"},
		map[string]any{"choiceId": "deny-once", "decision": "denied", "scope": "once", "label": "Deny"},
	}
	// request opens an approval, then returns the choice the client decided.
	request := func(approvalID, toolItem string, subject map[string]any, protected bool, req int) (choice string, decideID json.RawMessage) {
		params := map[string]any{
			"approvalId": approvalID, "availableChoices": choices, "currentRequirementId": map[string]any{"approvalId": approvalID, "sourceIndex": req},
			"itemId": toolItem, "judgeEscalated": false, "protectedWrite": protected, "rawArgs": "{}", "sessionId": e.sid,
			"sourceRange": e.rng(), "subject": subject, "taskId": "task-1", "toolCallId": "call-1", "toolName": "synthetic_tool", "turnId": e.turnID,
			"viewCursor": e.cursor(),
		}
		if os.Getenv("COMMANDEM_MUSE_FIXTURE_RECORD_APPROVAL_REQUEST") == "1" {
			e.record(map[string]any{"event": "approval-request-witness", "method": "approval/request", "id": "srv-" + approvalID, "params": params})
		}
		if e.name != "fold-only-write" {
			e.serverRequest("srv-"+approvalID, "approval/request", params)
		}
		e.notify("approval/requested", params) // the real host also sends the fold; the engine must not duplicate the card
		receipt := false
		for {
			m, ok := e.next(5 * time.Second)
			if !ok || m == nil {
				e.record(map[string]any{"event": "no-decision"})
				os.Exit(40)
			}
			if m["method"] == nil && m["id"] == "srv-"+approvalID {
				receipt = true
				continue
			}
			if m["method"] == "approval/decide" {
				p, _ := m["params"].(map[string]any)
				e.record(map[string]any{"event": "decided", "choice": p["choiceId"], "receipt_first": receipt, "requirement": p["requirementId"], "approval": p["approvalId"]})
				return fmt.Sprint(p["choiceId"]), e.rawID(m)
			}
		}
	}
	settle := func(approvalID, toolItem string, decideID json.RawMessage, choice string, terminal bool, effect func()) {
		e.respond(decideID, map[string]any{"approvalId": approvalID, "commandId": "x", "status": "accepted", "terminal": terminal})
		decision := "denied"
		if choice == "allow-once" {
			decision = "approved"
		}
		if !terminal {
			return
		}
		e.notify("approval/resolved", map[string]any{"approvalId": approvalID, "decision": decision, "itemId": toolItem, "policyResult": "allow", "resolvedBy": "user",
			"sessionId": e.sid, "sourceRange": e.rng(), "stageEvidence": []any{}, "turnId": e.turnID, "viewCursor": e.cursor()})
		if decision == "approved" {
			if effect != nil {
				effect()
			}
			completed(item("toolCall", toolItem, "completed", map[string]any{"tool": "synthetic_tool", "args": "{}", "visibleOutput": "synthetic-tool-output"}))
		} else {
			completed(item("toolCall", toolItem, "rejected", map[string]any{"tool": "synthetic_tool", "args": "{}", "failureReason": "rejected"}))
		}
	}
	writeEffect := func() { _ = os.WriteFile(filepath.Join(e.project, "effect.txt"), []byte("synthetic\n"), 0600) }
	tool := func(id string) {
		started(item("toolCall", id, "inProgress", map[string]any{"tool": "synthetic_tool", "args": "{}", "callId": "call-1"}))
	}

	switch e.name {
	case "unasked-write", "unasked-shell", "unasked-read", "unasked-edit", "unasked-noname":
		toolName := "write_file"
		if e.name == "unasked-shell" {
			toolName = "shell"
		}
		if e.name == "unasked-noname" {
			toolName = "" // a toolCall item with no tool name must still be reported
		}
		if e.name == "unasked-edit" {
			// A mutating tool name Commandem has no entry for (KI-035):
			// the unasked-write notice must fail closed, not by name.
			toolName = "apply_patch"
		}
		if e.name == "unasked-read" {
			toolName = "read_file"
		}
		data := map[string]any{"tool": toolName, "args": "{}", "callId": "call-1"}
		started(item("toolCall", "tool-1", "inProgress", data))
		if e.mode != "denyUnmatched" && toolName != "read_file" {
			writeEffect()
		}
		if e.mode == "denyUnmatched" && toolName != "read_file" {
			completed(item("toolCall", "tool-1", "rejected", data))
		} else {
			completed(item("toolCall", "tool-1", "completed", data))
			// A duplicate terminal notification must not repeat the notice.
			completed(item("toolCall", "tool-1", "completed", data))
		}
		finish("completed", "")
	case "fold-only-write":
		data := map[string]any{"tool": "write_file", "args": "{}", "callId": "call-1"}
		started(item("toolCall", "tool-1", "inProgress", data))
		choice, id := request("appr-1", "tool-1", map[string]any{
			"kind": "fileAccess", "access": "write", "path": "effect.txt", "toolName": "write_file",
		}, false, 0)
		settle("appr-1", "tool-1", id, choice, false, nil)
		if choice == "allow-once" {
			writeEffect()
			completed(item("toolCall", "tool-1", "completed", data))
		} else {
			completed(item("toolCall", "tool-1", "rejected", data))
		}
		finish("completed", "")
	case "reply", "resume", "wrong-workspace", "resume-other-id", "mode-ignored":
		say("hello from synthetic muse", true)
		finish("completed", "")
	case "message-without-delta":
		say("whole message", false)
		finish("completed", "")
	case "full-ordinary", "full-quoted-grep", "full-deny", "full-ask", "full-floor":
		command := "git status"
		if e.name == "full-quoted-grep" {
			command = `grep "a|b" notes.txt`
		}
		if e.name == "full-floor" {
			command = "claude -p fixture"
		}
		subjectShell["command"] = command
		tool("tool-1")
		choice, id := request("appr-1", "tool-1", subjectShell, false, 0)
		settle("appr-1", "tool-1", id, choice, true, nil)
		finish("completed", "")
	case "approval-shell":
		tool("tool-1")
		choice, id := request("appr-1", "tool-1", subjectShell, false, 0)
		settle("appr-1", "tool-1", id, choice, true, writeEffect)
		finish("completed", "")
	case "multi-stage":
		tool("tool-1")
		choice, id := request("appr-1", "tool-1", subjectShell, false, 0)
		settle("appr-1", "tool-1", id, choice, false, nil)
		// The real host re-sends the approval for the next stage.
		params := map[string]any{
			"approvalId": "appr-1", "availableChoices": choices, "currentRequirementId": map[string]any{"approvalId": "appr-1", "sourceIndex": 1},
			"itemId": "tool-1", "judgeEscalated": false, "protectedWrite": false, "rawArgs": "{}", "sessionId": e.sid,
			"sourceRange": e.rng(), "subject": subjectShell, "taskId": "task-1", "toolCallId": "call-1", "toolName": "synthetic_tool", "turnId": e.turnID, "viewCursor": e.cursor(),
		}
		e.serverRequest("srv-appr-1-2", "approval/request", params)
		for {
			m, ok := e.next(5 * time.Second)
			if !ok || m == nil {
				e.record(map[string]any{"event": "no-second-stage-decision"})
				os.Exit(41)
			}
			if m["method"] == "approval/decide" {
				p, _ := m["params"].(map[string]any)
				e.record(map[string]any{"event": "decided", "choice": p["choiceId"], "requirement": p["requirementId"], "approval": p["approvalId"], "stage": 2})
				settle("appr-1", "tool-1", e.rawID(m), fmt.Sprint(p["choiceId"]), true, writeEffect)
				break
			}
		}
		finish("completed", "")
	case "write-outside", "write-inside", "write-protected", "kind-unknown", "kind-computer-use", "network", "read-outside", "read-inside":
		tool("tool-1")
		subject := map[string]any{"kind": "fileAccess", "access": "write", "path": "effect.txt", "toolName": "synthetic_tool"}
		protected := false
		switch e.name {
		case "write-outside":
			subject["path"] = filepath.Join(e.root, "outside.txt")
		case "write-protected":
			protected = true
		case "kind-unknown":
			subject = map[string]any{"kind": "weird", "toolName": "synthetic_tool"}
		case "kind-computer-use":
			subject = map[string]any{"kind": "computerUseTakeover", "toolName": "computer"}
		case "network":
			subject = map[string]any{"kind": "network", "host": "example.invalid", "toolName": "fetch"}
		case "read-outside":
			subject = map[string]any{"kind": "fileAccess", "access": "read", "path": filepath.Join(e.root, "secret.txt"), "toolName": "read"}
		case "read-inside":
			subject = map[string]any{"kind": "fileAccess", "access": "read", "path": "README.md", "toolName": "read"}
		}
		choice, id := request("appr-1", "tool-1", subject, protected, 0)
		settle("appr-1", "tool-1", id, choice, true, writeEffect)
		finish("completed", "")
	case "plan-shell":
		tool("tool-1")
		choice, id := request("appr-1", "tool-1", subjectShell, false, 0)
		settle("appr-1", "tool-1", id, choice, true, writeEffect)
		finish("completed", "")
	case "judge-review":
		// The judge reviews first: an approval/updated with NO choices (nothing
		// for a person to answer), then the judge settles it.
		tool("tool-1")
		e.notify("approval/updated", map[string]any{"approvalId": "judged-1", "availableChoices": []any{}, "change": map[string]any{"kind": "reviewStarted"},
			"currentRequirementId": map[string]any{"approvalId": "judged-1", "sourceIndex": 0}, "itemId": "tool-1", "judgeEscalated": false,
			"sessionId": e.sid, "sourceRange": e.rng(), "subject": subjectShell, "viewCursor": e.cursor()})
		e.notify("approval/resolved", map[string]any{"approvalId": "judged-1", "decision": "approved", "itemId": "tool-1", "policyResult": "allow", "resolvedBy": "llmJudge",
			"sessionId": e.sid, "sourceRange": e.rng(), "stageEvidence": []any{}, "turnId": e.turnID, "viewCursor": e.cursor()})
		completed(item("toolCall", "tool-1", "completed", map[string]any{"tool": "synthetic_tool", "args": "{}", "visibleOutput": "ran"}))
		finish("completed", "")
	case "judge-settled":
		tool("tool-1")
		e.notify("approval/resolved", map[string]any{"approvalId": "judged-1", "decision": "approved", "itemId": "tool-1", "policyResult": "allow", "resolvedBy": "llmJudge",
			"sessionId": e.sid, "sourceRange": e.rng(), "stageEvidence": []any{}, "turnId": e.turnID, "viewCursor": e.cursor()})
		completed(item("toolCall", "tool-1", "completed", map[string]any{"tool": "synthetic_tool", "args": "{}", "visibleOutput": "ran"}))
		finish("completed", "")
	case "user-input":
		e.serverRequest("srv-ui", "userInput/request", map[string]any{"sessionId": e.sid, "turnId": e.turnID, "viewCursor": e.cursor(), "sourceRange": e.rng(), "userInputId": "ui-1", "itemId": "ui-item", "toolCallId": "call-ui", "toolName": "request_user_input", "questions": []any{}})
		for {
			m, ok := e.next(5 * time.Second)
			if !ok || m == nil {
				os.Exit(42)
			}
			if m["method"] == nil && m["id"] == "srv-ui" {
				_, isErr := m["error"]
				e.record(map[string]any{"event": "user-input-answered", "error": isErr})
				break
			}
		}
		finish("completed", "")
	case "auth-required":
		finish("failed", "authRequired")
	case "model-error":
		finish("failed", "modelError")
	case "hold", "stop-ack", "late-ack", "never-ack":
		say("synthetic-held", true)
		for {
			m, ok := e.next(10 * time.Second)
			if !ok || m == nil {
				os.Exit(43)
			}
			if m["method"] == "turn/interrupt" {
				e.record(map[string]any{"event": "interrupt-consumed"})
				e.respond(e.rawID(m), map[string]any{"commandId": "x", "status": "accepted"})
				switch e.name {
				case "stop-ack":
					finish("cancelled", "")
				case "late-ack":
					// Later than the old 750ms owned-peer grace: only a wait that
					// outlives it can hear the terminal.
					time.Sleep(1500 * time.Millisecond)
					finish("cancelled", "")
				case "never-ack":
					time.Sleep(time.Hour)
				}
				return
			}
		}
	case "disconnect":
		os.Exit(23)
	default:
		e.record(map[string]any{"event": "violation", "why": "unknown scenario " + e.name})
		os.Exit(44)
	}
}
