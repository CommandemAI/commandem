package blastradius

// lsp.go is the minimal Language Server Protocol CLIENT: JSON-RPC 2.0 over
// stdio with the LSP Content-Length header framing (distinct from
// internal/mcp's newline-delimited framing -- same JSON-RPC idea, different
// message boundary, so the framing is fresh here rather than reused). It knows
// exactly the handshake commandem's blast-radius query needs -- initialize,
// initialized, textDocument/didOpen, textDocument/references, and a clean
// shutdown+exit -- and nothing more. A single reader goroutine demuxes
// responses by id and answers any server->client request (registerCapability,
// workDoneProgress/create, ...) with a null result so the server never blocks
// waiting on us.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
)

// rpcError is the JSON-RPC 2.0 error object.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// rpcResponse is the demuxed result/error for one of our outbound requests.
type rpcResponse struct {
	result json.RawMessage
	err    *rpcError
}

// session is the transport-agnostic JSON-RPC core: it reads from r and writes
// to w, so a test can drive it over an in-memory pipe with a fake server and
// the real path drives it over a spawned gopls process's stdio. It owns no
// process lifecycle -- Session (blastradius.go) wraps it with the exec.Cmd.
type session struct {
	w   io.Writer
	wmu sync.Mutex

	idmu    sync.Mutex
	nextID  int
	pending map[int]chan rpcResponse

	closed  chan struct{}
	closeMu sync.Once
	readErr error
}

func newSession(r io.Reader, w io.Writer) *session {
	s := &session{
		w:       w,
		nextID:  1,
		pending: make(map[int]chan rpcResponse),
		closed:  make(chan struct{}),
	}
	go s.readLoop(bufio.NewReader(r))
	return s
}

// readLoop is the single reader: every inbound message is either a response to
// one of our requests (deliver by id), a server->client request (reply null),
// or a notification (ignore). It runs until the reader errors (EOF / killed
// process), then fails every pending call so no caller hangs.
func (s *session) readLoop(r *bufio.Reader) {
	for {
		body, err := readMessage(r)
		if err != nil {
			s.failAll(err)
			return
		}
		var env struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if json.Unmarshal(body, &env) != nil {
			continue // skip a malformed frame rather than tearing the session down
		}
		hasID := len(env.ID) > 0 && string(env.ID) != "null"
		if env.Method != "" {
			// A server->client request needs an answer or the server may block;
			// a notification does not. We implement no server-invoked methods,
			// so a null result is the correct, minimal reply.
			//
			// The reply is written from its OWN goroutine, never inline here --
			// this is load-bearing, not a style choice. writeFrame shares one
			// mutex (wmu) with every client-initiated call() on this session, so
			// if readLoop blocked on the pipe write while ALSO holding up the
			// only reader, an unsolicited server request racing against the
			// client's next call() could deadlock both sides on a write with
			// neither left reading: reproduced via a 10-minute test hang
			// (TestSessionHandshakeAndReferences) whose goroutine dump showed
			// exactly that -- fakeGopls blocked writing a references response
			// while readLoop was blocked writing this very reply, each waiting
			// on the other's read. A real gopls talks over an OS pipe (kernel-
			// buffered, tens of KB), which usually absorbs the race silently;
			// the test's io.Pipe has zero buffer, so it happens deterministically
			// whenever the ordering triggers it -- but the underlying race is
			// real, not a test artifact. Spawning the write keeps readLoop
			// permanently available to read, so the other side's write always
			// finds a reader.
			if hasID {
				reply := map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": nil}
				go func() { _ = s.writeFrame(reply) }()
			}
			continue
		}
		if !hasID {
			continue
		}
		var id int
		if json.Unmarshal(env.ID, &id) != nil {
			continue
		}
		s.idmu.Lock()
		ch := s.pending[id]
		delete(s.pending, id)
		s.idmu.Unlock()
		if ch != nil {
			ch <- rpcResponse{result: env.Result, err: env.Error}
		}
	}
}

func (s *session) failAll(err error) {
	s.idmu.Lock()
	s.readErr = err
	for id, ch := range s.pending {
		ch <- rpcResponse{err: &rpcError{Message: err.Error()}}
		delete(s.pending, id)
	}
	s.idmu.Unlock()
	s.closeMu.Do(func() { close(s.closed) })
}

// call sends a request and waits for its response, bounded by ctx. A ctx
// timeout returns without leaking a reader (the single readLoop keeps running;
// the abandoned pending entry is answered or dropped when the session closes).
func (s *session) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	s.idmu.Lock()
	if s.readErr != nil {
		err := s.readErr
		s.idmu.Unlock()
		return nil, fmt.Errorf("lsp session closed: %w", err)
	}
	id := s.nextID
	s.nextID++
	ch := make(chan rpcResponse, 1)
	s.pending[id] = ch
	s.idmu.Unlock()

	if err := s.writeFrame(request{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
		s.idmu.Lock()
		delete(s.pending, id)
		s.idmu.Unlock()
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return nil, fmt.Errorf("lsp %s: %s", method, r.err.Message)
		}
		return r.result, nil
	}
}

// notify sends a notification (no id, no response expected).
func (s *session) notify(method string, params any) error {
	return s.writeFrame(notification{JSONRPC: "2.0", Method: method, Params: params})
}

type request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// writeFrame marshals payload and writes it with the LSP Content-Length header
// framing. The write mutex keeps concurrent readLoop replies and caller
// requests from interleaving a frame.
func (s *session) writeFrame(payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := fmt.Fprintf(s.w, "Content-Length: %d\r\n\r\n", len(b)); err != nil {
		return err
	}
	_, err = s.w.Write(b)
	return err
}

// readMessage reads one LSP frame: RFC-822-style headers terminated by a blank
// line, then exactly Content-Length bytes of JSON body.
func readMessage(r *bufio.Reader) ([]byte, error) {
	contentLength := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if colon := strings.IndexByte(line, ':'); colon >= 0 {
			key := strings.ToLower(strings.TrimSpace(line[:colon]))
			if key == "content-length" {
				n, err := strconv.Atoi(strings.TrimSpace(line[colon+1:]))
				if err != nil {
					return nil, fmt.Errorf("bad Content-Length %q: %w", line, err)
				}
				contentLength = n
			}
		}
	}
	if contentLength < 0 {
		return nil, fmt.Errorf("lsp frame missing Content-Length header")
	}
	buf := make([]byte, contentLength)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// ----- LSP message shapes we care about --------------------------------

type position struct {
	Line      int `json:"line"`      // 0-based
	Character int `json:"character"` // 0-based UTF-16 offset
}

type lspRange struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type location struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
}
