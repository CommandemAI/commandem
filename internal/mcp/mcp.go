// Package mcp is the transport half of commandem's Model Context Protocol
// server: the JSON-RPC 2.0 wire types, the protocol result shapes, protocol
// negotiation, and the stdio Serve loop. It owns NO commandem capability -- the
// concrete tools + prompts (which reach registry/monitor/memory/... ) are passed
// in as Handlers, so the protocol framing lives here and the tool bodies stay
// thin adapters in cmd. Extracted from cmd/commandem/mcp.go (a ~950-LOC verb
// file that embedded a full JSON-RPC server), mirroring internal/roadmap.
//
// No external MCP SDK: the protocol is a thin JSON-RPC layer against
// encoding/json.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// ----- JSON-RPC 2.0 wire types -----------------------------------------

type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"` // number, string, or null
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ----- MCP protocol types ----------------------------------------------

type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Capabilities struct {
	Tools     *struct{} `json:"tools,omitempty"`
	Prompts   *struct{} `json:"prompts,omitempty"`
	Resources *struct{} `json:"resources,omitempty"`
}

// LatestProtocolVersion is the newest MCP revision this server implements.
// When a client requests a version we don't support, the spec (2025-06-18,
// "Version Negotiation") says the server SHOULD answer the LATEST version it
// supports. It used to answer the OLDEST (2024-11-05), which a client that had
// dropped 2024-11-05 would then refuse (MCP audit, 2026-10-13).
const LatestProtocolVersion = "2025-06-18"

// DefaultProtocolVersion is the stable name callers already use for the
// fallback answer; it is the latest supported version.
const DefaultProtocolVersion = LatestProtocolVersion

// supportedProtocols are the MCP revisions this server is compatible with; we
// echo the client's requested version when it's one of these. 2025-03-26 is
// deliberately ABSENT: that revision REQUIRES receiving JSON-RPC batches, which
// this server does not implement (2025-06-18 removed batching), so a
// 2025-03-26 client is answered the latest version instead.
var supportedProtocols = map[string]bool{
	"2024-11-05": true,
	"2025-06-18": true,
}

// NegotiateProtocol echoes the client's requested protocolVersion when it's one
// commandem supports, else returns the latest supported version.
func NegotiateProtocol(rawParams json.RawMessage) string {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(rawParams, &p) == nil && supportedProtocols[p.ProtocolVersion] {
		return p.ProtocolVersion
	}
	return DefaultProtocolVersion
}

type InitializeResult struct {
	ProtocolVersion string       `json:"protocolVersion"`
	Capabilities    Capabilities `json:"capabilities"`
	ServerInfo      ServerInfo   `json:"serverInfo"`
}

type ToolDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema any    `json:"inputSchema"`
}

type ToolsListResult struct {
	Tools []ToolDef `json:"tools"`
}

type TextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type ToolResult struct {
	Content []TextContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type ToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ----- MCP prompts primitive -------------------------------------------

type PromptArg struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type PromptDef struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Arguments   []PromptArg `json:"arguments,omitempty"`
}

type PromptsListResult struct {
	Prompts []PromptDef `json:"prompts"`
}

type PromptMessage struct {
	Role    string      `json:"role"`
	Content TextContent `json:"content"`
}

type PromptGetResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
}

type PromptGetParams struct {
	Name      string            `json:"name"`
	Arguments map[string]string `json:"arguments"`
}

// ----- MCP resources primitive -----------------------------------------

// ResourceDef is one entry in resources/list: a stable commandem:// URI plus
// human-facing metadata. MimeType is optional (defaults to text on read).
type ResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type ResourcesListResult struct {
	Resources []ResourceDef `json:"resources"`
}

// ResourceContents is one blob returned by resources/read. Text is used for
// text resources (commandem's are all JSON text); URI echoes the read target.
type ResourceContents struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
}

type ResourceReadResult struct {
	Contents []ResourceContents `json:"contents"`
}

type ResourceReadParams struct {
	URI string `json:"uri"`
}

// TextResult wraps plain text as a successful tool result.
func TextResult(text string) ToolResult {
	return ToolResult{Content: []TextContent{{Type: "text", Text: text}}}
}

// ErrorResult wraps a message as a tool result flagged isError.
func ErrorResult(msg string) ToolResult {
	return ToolResult{Content: []TextContent{{Type: "text", Text: msg}}, IsError: true}
}

// Handlers supplies the concrete capability surface to Serve. The framing
// (parse, route, encode) is this package's; the tool/prompt bodies are the
// caller's (they reach commandem's internal packages).
type Handlers struct {
	Name, Version string
	ListTools     func() []ToolDef
	ListPrompts   func() []PromptDef
	CallTool      func(ctx context.Context, name string, args json.RawMessage) ToolResult
	// AllowTool gates tools/call BEFORE CallTool runs. A name it reports false
	// for is refused with a JSON-RPC -32601 (method not found) instead of ever
	// reaching CallTool -- the transport-level half of a server-side tool
	// allowlist (Agent Builder T4): the refusal happens at the protocol
	// boundary, not inside a tool body that a future change could forget to
	// check. nil (every Handlers literal before this field existed) means
	// unrestricted, so the gate is strictly additive.
	AllowTool func(name string) bool
	GetPrompt func(name string, args map[string]string) (PromptGetResult, *RPCError)
	// ListResources / ReadResource back the resources primitive. Both are
	// optional: when either is nil the resources capability is not advertised
	// and resources/list + resources/read return method-not-found, so the
	// primitive folds in additively.
	ListResources func() []ResourceDef
	ReadResource  func(uri string) (ResourceReadResult, *RPCError)
}

// MaxLineBytes bounds one request line. A longer line is answered -32600 and
// skipped, and the server keeps serving. It used to be a bufio.Scanner cap
// whose ErrTooLong ENDED the server, losing every later request (MCP audit,
// 2026-10-13).
var MaxLineBytes = 1024 * 1024

// readLine returns the next newline-terminated line without the newline. A
// line longer than max is consumed to its end and reported tooLong with no
// bytes retained, so an oversized request costs bounded memory.
func readLine(r *bufio.Reader, max int) (line []byte, tooLong bool, err error) {
	for {
		chunk, isPrefix, rerr := r.ReadLine()
		if rerr != nil {
			if len(line) > 0 || tooLong {
				return line, tooLong, nil
			}
			return nil, false, rerr
		}
		if !tooLong {
			if len(line)+len(chunk) > max {
				tooLong = true
				line = nil
			} else {
				line = append(line, chunk...)
			}
		}
		if !isPrefix {
			return line, tooLong, nil
		}
	}
}

// Serve runs the stdio JSON-RPC loop: one request per line on in, one response
// per line on out, until in is exhausted. Notifications (no id) are ack'd
// silently. A malformed or oversized line is answered with an error and the
// loop continues; a panicking handler is answered -32603 instead of taking the
// server down. Returns a read/write error, else nil at EOF.
func Serve(ctx context.Context, in io.Reader, out io.Writer, h Handlers) error {
	reader := bufio.NewReaderSize(in, 64*1024)
	enc := json.NewEncoder(out)

	for {
		line, tooLong, rerr := readLine(reader, MaxLineBytes)
		if rerr != nil {
			if rerr == io.EOF {
				return nil
			}
			return fmt.Errorf("mcp read: %w", rerr)
		}
		var resp *Response
		switch {
		case tooLong:
			resp = &Response{JSONRPC: "2.0", ID: json.RawMessage("null"),
				Error: &RPCError{Code: -32600, Message: fmt.Sprintf("invalid request: line exceeds %d bytes", MaxLineBytes)}}
		case len(bytes.TrimSpace(line)) == 0:
			continue
		default:
			resp = handleLine(ctx, line, h)
		}
		if resp == nil {
			continue
		}
		if err := enc.Encode(resp); err != nil {
			return fmt.Errorf("mcp write: %w", err)
		}
	}
}

// HandleRequest decodes and dispatches ONE JSON-RPC message and returns its
// response (nil for a notification, which takes none). It is the single-shot
// entry point a request/response transport (Streamable HTTP) calls per POST;
// the stdio Serve loop reaches the same code through handleLine, so the
// protocol logic is written once. An empty body is a parse error, never a
// panic.
func HandleRequest(ctx context.Context, body []byte, h Handlers) *Response {
	if len(bytes.TrimSpace(body)) == 0 {
		return &Response{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &RPCError{Code: -32700, Message: "parse error"}}
	}
	return handleLine(ctx, body, h)
}

// IsSupportedProtocol reports whether v is an MCP revision this server speaks
// (used to validate the MCP-Protocol-Version header on later HTTP requests).
func IsSupportedProtocol(v string) bool { return supportedProtocols[v] }

// handleLine decodes and dispatches one request line. nil means no response
// (a notification).
func handleLine(ctx context.Context, line []byte, h Handlers) *Response {
	trimmed := bytes.TrimSpace(line)
	if trimmed[0] == '[' && json.Valid(trimmed) {
		// Batches are not supported (2025-06-18 removed them and 2025-03-26 is
		// no longer negotiated). A well-formed array is an Invalid Request, not
		// a parse error.
		return &Response{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &RPCError{Code: -32600, Message: "invalid request: JSON-RPC batches are not supported"}}
	}
	var req Request
	if err := json.Unmarshal(trimmed, &req); err != nil {
		return &Response{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &RPCError{Code: -32700, Message: "parse error"}}
	}
	// Notifications have no id and need no response.
	if req.ID == nil || string(req.ID) == "" {
		return nil
	}
	resp := &Response{JSONRPC: "2.0", ID: req.ID}
	func() {
		defer func() {
			if r := recover(); r != nil {
				resp.Result = nil
				// The panic value can carry paths or request data: log it
				// locally, give the caller (possibly remote) nothing to read.
				fmt.Fprintf(os.Stderr, "commandem: mcp handler panic on %q: %v\n", req.Method, r)
				resp.Error = &RPCError{Code: -32603, Message: "internal error"}
			}
		}()
		dispatch(ctx, req, h, resp)
	}()
	return resp
}

// dispatch routes one request to its handler, filling resp.
func dispatch(ctx context.Context, req Request, h Handlers, resp *Response) {
	hasResources := h.ListResources != nil && h.ReadResource != nil
	switch req.Method {
	case "initialize":
		caps := Capabilities{Tools: &struct{}{}, Prompts: &struct{}{}}
		if hasResources {
			caps.Resources = &struct{}{}
		}
		resp.Result = InitializeResult{
			ProtocolVersion: NegotiateProtocol(req.Params),
			Capabilities:    caps,
			ServerInfo:      ServerInfo{Name: h.Name, Version: h.Version},
		}
	case "ping":
		// The spec says the receiver MUST answer promptly with an empty result.
		resp.Result = struct{}{}
	case "tools/list":
		resp.Result = ToolsListResult{Tools: h.ListTools()}
	case "prompts/list":
		resp.Result = PromptsListResult{Prompts: h.ListPrompts()}
	case "resources/list":
		if !hasResources {
			resp.Error = &RPCError{Code: -32601, Message: "method not found: resources/list"}
		} else {
			resp.Result = ResourcesListResult{Resources: h.ListResources()}
		}
	case "resources/read":
		if !hasResources {
			resp.Error = &RPCError{Code: -32601, Message: "method not found: resources/read"}
		} else {
			var params ResourceReadParams
			if err := json.Unmarshal(req.Params, &params); err != nil {
				resp.Error = &RPCError{Code: -32602, Message: fmt.Sprintf("invalid params: %v", err)}
			} else if result, rerr := h.ReadResource(params.URI); rerr != nil {
				resp.Error = rerr
			} else {
				resp.Result = result
			}
		}
	case "prompts/get":
		var params PromptGetParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: fmt.Sprintf("invalid params: %v", err)}
		} else if result, rerr := h.GetPrompt(params.Name, params.Arguments); rerr != nil {
			resp.Error = rerr
		} else {
			resp.Result = result
		}
	case "tools/call":
		var params ToolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &RPCError{Code: -32602, Message: fmt.Sprintf("invalid params: %v", err)}
		} else if h.AllowTool != nil && !h.AllowTool(params.Name) {
			resp.Error = &RPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", params.Name)}
		} else {
			resp.Result = h.CallTool(ctx, params.Name, params.Arguments)
		}
	case "":
		resp.Error = &RPCError{Code: -32600, Message: "invalid request: missing method"}
	default:
		resp.Error = &RPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
}
