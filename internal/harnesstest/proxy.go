package harnesstest

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
)

// Proxy is the recording reverse proxy in front of the real model server
// (SPEC 4.3). It logs every request and response body and injects temperature
// and seed into chat requests (the product sends neither, SPEC U18) and
// nothing else.
type Proxy struct {
	URL string // base URL including /v1

	ln     net.Listener
	srv    *http.Server
	target *url.URL
	mu     sync.Mutex
	reqs   []Request
	sent   [][]byte
	log    io.Writer
	seed   int64
	inject bool
}

// NewProxy starts a proxy to target (the real server's base URL including /v1).
// log, when non-nil, receives one NDJSON line per exchange. With inject false
// the request passes unchanged (the one extra L1 run that settles SPEC U19).
func NewProxy(target string, seed int64, inject bool, log io.Writer) (*Proxy, error) {
	u, err := url.Parse(strings.TrimRight(target, "/"))
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &Proxy{ln: ln, target: u, log: log, seed: seed, inject: inject}
	p.URL = "http://" + ln.Addr().String() + "/v1"
	p.srv = &http.Server{Handler: http.HandlerFunc(p.handle)}
	go func() { _ = p.srv.Serve(ln) }()
	return p, nil
}

// Close stops the proxy.
func (p *Proxy) Close() { _ = p.srv.Close() }

// Requests returns the recorded (post-injection) requests.
func (p *Proxy) Requests() []Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Request(nil), p.reqs...)
}

// Sent returns the exact response bodies.
func (p *Proxy) Sent() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][]byte(nil), p.sent...)
}

func (p *Proxy) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	isChat := strings.HasSuffix(r.URL.Path, "/chat/completions")
	var rec Request
	idx := -1
	if isChat {
		if p.inject {
			var m map[string]any
			if json.Unmarshal(body, &m) == nil {
				m["temperature"] = 0
				m["seed"] = p.seed
				if nb, err := json.Marshal(m); err == nil {
					body = nb
				}
			}
		}
		rec = Request{Body: body}
		_ = json.Unmarshal(body, &rec.Parsed)
		rec.Model, _ = rec.Parsed["model"].(string)
		p.mu.Lock()
		rec.N = len(p.reqs) + 1
		p.reqs = append(p.reqs, rec)
		p.sent = append(p.sent, nil)
		idx = len(p.sent) - 1
		p.mu.Unlock()
	}
	up := *p.target
	up.Path = strings.TrimRight(p.target.Path, "/") + strings.TrimPrefix(r.URL.Path, "/v1")
	up.RawQuery = r.URL.RawQuery
	req, err := http.NewRequestWithContext(r.Context(), r.Method, up.String(), bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	req.Header = r.Header.Clone()
	req.ContentLength = int64(len(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	var captured bytes.Buffer
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 32*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			captured.Write(buf[:n])
			_, _ = w.Write(buf[:n])
			if fl != nil {
				fl.Flush()
			}
		}
		if rerr != nil {
			break
		}
	}
	if idx >= 0 {
		p.mu.Lock()
		p.sent[idx] = captured.Bytes()
		p.mu.Unlock()
		if p.log != nil {
			line, _ := json.Marshal(map[string]any{"request": json.RawMessage(rec.Body), "status": resp.StatusCode, "response": captured.String()})
			p.mu.Lock()
			_, _ = p.log.Write(append(line, '\n'))
			p.mu.Unlock()
		}
	}
}

var _ = os.Getenv
