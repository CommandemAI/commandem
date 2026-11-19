package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestWebMobileSteeringRoute(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", `{}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("correction route = %d; want validation 400, body=%s", w.Code, w.Body.String())
	}
}

func steeringChannel(t *testing.T, provider string) (*webServer, *webChatControl, *io.PipeReader) {
	t.Helper()
	s := newTestWebServer(t)
	ctx, cancel := context.WithCancel(t.Context())
	pr, pw := io.Pipe()
	c := newWebChatControl(ctx, s, "test-web-token", provider, pw)
	c.observe(map[string]any{"event": "hello", "capabilities": []any{"steer"}})
	mobileChatControls.Lock()
	mobileChatControls.entries["unit-channel"] = c
	mobileChatControls.Unlock()
	t.Cleanup(func() {
		cancel()
		c.close()
		_ = pr.Close()
		mobileChatControls.Lock()
		delete(mobileChatControls.entries, "unit-channel")
		mobileChatControls.Unlock()
	})
	return s, c, pr
}

func TestWebMobileSteeringIdentityAndBounds(t *testing.T) {
	s, c, pr := steeringChannel(t, "codex")
	lines := make(chan string, 2)
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	good := `{"key":"unit-channel","id":"correction","text":"OVERRIDE"}`
	for i := 0; i < 2; i++ {
		if w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", good); w.Code != 202 {
			t.Fatalf("submit=%d %s", w.Code, w.Body.String())
		}
	}
	select {
	case line := <-lines:
		if line != `{"id":"correction","text":"OVERRIDE","type":"steer"}` {
			t.Fatal(line)
		}
	case <-time.After(time.Second):
		t.Fatal("no input")
	}
	select {
	case line := <-lines:
		t.Fatalf("duplicate input %s", line)
	case <-time.After(30 * time.Millisecond):
	}
	for _, body := range []string{
		`{"key":"unit-channel","id":"correction","text":"different"}`,
		`{"key":"unit-channel","id":"new","text":" "}`,
		`{"key":"unit-channel","id":"new","text":"/compact"}`,
		`{"key":"unit-channel","id":"new","text":"x","confirm_id":"tool"}`,
		`{"key":"unit-channel","id":"new","text":"x"}{}`,
	} {
		w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", body)
		if w.Code == 202 {
			t.Fatalf("accepted %s", body)
		}
	}
	b, _ := json.Marshal(map[string]string{"key": "unit-channel", "id": "new", "text": strings.Repeat("x", webCorrectionBytes+1)})
	if w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", string(b)); w.Code != 400 {
		t.Fatal(w.Code)
	}
	c.owner = [32]byte{}
	if w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", good); w.Code != 404 {
		t.Fatal("foreign credential", w.Code)
	}
}

func TestWebMobileSteeringLifetime(t *testing.T) {
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			s, c, pr := steeringChannel(t, provider)
			go func() { _, _ = io.Copy(io.Discard, pr) }()
			for _, id := range []string{"first", "second"} {
				b, _ := json.Marshal(map[string]string{"key": "unit-channel", "id": id, "text": "plain correction"})
				if w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", string(b)); w.Code != 202 {
					t.Fatal(w.Code)
				}
			}
			c.observe(map[string]any{"event": "accepted_mid_turn", "user_message_id": "foreign"})
			if c.pending != 3 {
				t.Fatal("foreign ack", c.pending)
			}
			if provider == "codex" {
				for i := 0; i < 2; i++ {
					c.observe(map[string]any{"event": "accepted_mid_turn", "user_message_id": "first"})
				}
				c.observe(map[string]any{"event": "steer_failed", "user_message_id": "second"})
			} else {
				c.observe(map[string]any{"event": "accepted_mid_turn", "user_message_id": "first"})
				if c.pending != 3 {
					t.Fatal("Claude premature settlement")
				}
				c.observe(map[string]any{"event": "result"})
				if c.closed {
					t.Fatal("closed before queued inputs")
				}
				c.observe(map[string]any{"event": "inputs_merged", "pending": float64(1)})
			}
			c.observe(map[string]any{"event": "result"})
			if !c.closed || c.pending != 0 {
				t.Fatalf("lifetime %+v", c)
			}
			if w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", `{"key":"unit-channel","id":"late","text":"late"}`); w.Code != 409 {
				t.Fatal(w.Code)
			}
		})
	}
}

func TestWebMobileSteeringCapabilitiesAndGate(t *testing.T) {
	s, c, _ := steeringChannel(t, "codex")
	c.enabled = false
	c.observe(map[string]any{"event": "hello", "capabilities": []any{"interrupt"}})
	if c.enabled {
		t.Fatal("exec/old proxy advertised steering")
	}
	var raw bytes.Buffer
	writer := webChatControlWriter{w: &raw, c: c}
	_, _ = writer.Write([]byte(`{"event":"hello","capabilities":["steer"]}` + "\n"))
	if !strings.Contains(raw.String(), "mobile_steer") {
		t.Fatal(raw.String())
	}
	s.cfg.AllowDispatch = false
	if w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", `{}`); w.Code != 403 {
		t.Fatal(w.Code)
	}
	for _, body := range []string{
		`{"message":"x","steering":true}`,
		`{"message":"x","steering":true,"approve":true,"idempotency_key":"x","agent":"gemini"}`,
		`{"message":"x","steering":true,"approve":true,"idempotency_key":"x","mode":"plan"}`,
	} {
		s.cfg.AllowDispatch = true
		if w := webReq(t, s, "POST", "/api/chat", "test-web-token", body); w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}

func TestWebMobileClaudeLiveCorrection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "mobile-fixture", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(t.TempDir(), "received.jsonl")
	fake := filepath.Join(t.TempDir(), "claude")
	script := `#!/usr/bin/python3
import sys,json,os
if '--version' in sys.argv: print('2.1.50');sys.exit(0)
def emit(x): print(json.dumps(x),flush=True)
emit({'type':'system','subtype':'init','session_id':'fixture-mobile'})
for n,line in enumerate(sys.stdin):
 value=json.loads(line)
 with open(os.environ['MOBILE_FIXTURE_TRACE'],'a') as f: f.write(json.dumps(value)+'\n')
 if n==0: emit({'type':'stream_event','event':{'type':'content_block_delta','delta':{'type':'text_delta','text':'READY'}}})
 else:
  emit({'type':'result','subtype':'success','session_id':'fixture-mobile','result':'first'})
  emit({'type':'assistant','message':{'role':'assistant','content':[{'type':'text','text':'OVERRIDE'}]}})
  emit({'type':'result','subtype':'success','session_id':'fixture-mobile','result':'second'})
`
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	t.Setenv("MOBILE_FIXTURE_TRACE", trace)
	s := newTestWebServer(t)
	srv := httptest.NewServer(s)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/api/chat", strings.NewReader(`{"project":"mobile-fixture","message":"BASELINE","idempotency_key":"live-correction","approve":true,"steering":true}`))
	req.Header.Set("Authorization", "Bearer test-web-token")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	sc := bufio.NewScanner(response.Body)
	var events []map[string]any
	submitted := false
	for sc.Scan() {
		var e map[string]any
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			t.Fatal(sc.Text())
		}
		events = append(events, e)
		if e["event"] == "delta" && !submitted {
			submitted = true
			if w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", `{"key":"live-correction","id":"correction","text":"OVERRIDE"}`); w.Code != 202 {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
	if sc.Err() != nil {
		t.Fatal(sc.Err())
	}
	results, delivered := 0, 0
	for _, e := range events {
		if e["event"] == "result" {
			results++
		}
		if e["event"] == "input_delivered" && e["user_message_id"] == "correction" {
			delivered++
		}
	}
	if results != 2 || delivered != 1 {
		t.Fatalf("results=%d delivered=%d events=%v", results, delivered, events)
	}
	raw, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("commandem_id")) || bytes.Contains(raw, []byte("commandem_input")) {
		t.Fatal("local metadata leaked")
	}
	if !bytes.Contains(raw, []byte("BASELINE")) || !bytes.Contains(raw, []byte("OVERRIDE")) {
		t.Fatal("treatment not delivered")
	}
	if len(bytes.Split(bytes.TrimSpace(raw), []byte("\n"))) != 2 {
		t.Fatal("duplicate provider input")
	}
}

func TestWebMobileCodexLiveCorrection(t *testing.T) {
	for _, scenario := range []string{"accept", "reject", "wrong-ack"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			repo := t.TempDir()
			if _, err := registry.Register(registry.ProjectConfig{Name: "mobile-codex", WorkingDir: repo}); err != nil {
				t.Fatal(err)
			}
			trace := filepath.Join(t.TempDir(), "rpc.jsonl")
			fake := filepath.Join(t.TempDir(), "codex")
			script := `#!/usr/bin/python3
import sys,json,os
if '--version' in sys.argv: print('codex-cli 0.160.0');sys.exit(0)
def emit(x): print(json.dumps(x),flush=True)
def note(method,params): emit({'method':method,'params':params})
def complete(text):
 note('item/completed',{'threadId':'mobile-thread','turnId':'active','item':{'type':'agentMessage','id':'answer','text':text}})
 note('turn/completed',{'threadId':'mobile-thread','turn':{'id':'active','status':'completed'}})
for line in sys.stdin:
 r=json.loads(line)
 with open(os.environ['MOBILE_FIXTURE_TRACE'],'a') as f:f.write(json.dumps(r)+'\n')
 m=r.get('method');p=r.get('params',{})
 def answer(v):emit({'id':r['id'],'result':v})
 if m=='initialize':answer({'userAgent':'pinned-mobile-fixture'})
 elif m=='initialized':pass
 elif m in ('thread/start','thread/resume'):answer({'thread':{'id':'mobile-thread'}})
 elif m=='turn/start':
  answer({'turn':{'id':'active'}})
  text=p['input'][0]['text']
  if text=='BASELINE':note('item/agentMessage/delta',{'threadId':'mobile-thread','turnId':'active','itemId':'answer','delta':'READY'})
  else:complete(text)
 elif m=='turn/steer':
  if p.get('threadId')!='mobile-thread' or p.get('expectedTurnId')!='active' or p.get('clientUserMessageId')!='correction' or p['input'][0]['text']!='OVERRIDE':sys.exit(9)
  scenario=os.environ['MOBILE_CODEX_SCENARIO']
  if scenario=='reject':emit({'id':r['id'],'error':{'code':-32600,'message':'rejected'}})
  else:answer({'turnId':'foreign' if scenario=='wrong-ack' else 'active'})
  complete('BASELINE' if scenario!='accept' else 'OVERRIDE')
 else:sys.exit(10)
`
			if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CODEX_BIN", fake)
			t.Setenv("MOBILE_FIXTURE_TRACE", trace)
			t.Setenv("MOBILE_CODEX_SCENARIO", scenario)
			s := newTestWebServer(t)
			srv := httptest.NewServer(s)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/api/chat", strings.NewReader(`{"project":"mobile-codex","agent":"codex","message":"BASELINE","idempotency_key":"codex-live","approve":true,"steering":true}`))
			req.Header.Set("Authorization", "Bearer test-web-token")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			sc := bufio.NewScanner(resp.Body)
			submitted := false
			results, accepted, held, queued, started := 0, 0, 0, 0, 0
			for sc.Scan() {
				var e map[string]any
				if json.Unmarshal(sc.Bytes(), &e) != nil {
					t.Fatal(sc.Text())
				}
				if e["event"] == "delta" && !submitted {
					submitted = true
					if w := webReq(t, s, "POST", "/api/chat/steer", "test-web-token", `{"key":"codex-live","id":"correction","text":"OVERRIDE"}`); w.Code != 202 {
						t.Fatal(w.Code, w.Body.String())
					}
				}
				switch e["event"] {
				case "result":
					results++
				case "accepted_mid_turn":
					accepted++
					if e["user_message_id"] != "correction" || e["turn_id"] != "active" {
						t.Fatal(e)
					}
				case "steer_failed":
					held++
				case "steer_queued":
					queued++
				case "input_started":
					started++
				case "error":
					if scenario != "wrong-ack" {
						t.Fatal(e)
					}
				}
			}
			if sc.Err() != nil {
				t.Fatal(sc.Err())
			}
			wantResults := 1
			if scenario == "wrong-ack" {
				wantResults = 0
			}
			if scenario == "reject" {
				wantResults = 2
			}
			if results != wantResults {
				t.Fatalf("results=%d want=%d", results, wantResults)
			}
			if scenario == "accept" && (accepted != 1 || held != 0 || started != 0) {
				t.Fatalf("accepted=%d held=%d started=%d", accepted, held, started)
			}
			if scenario == "reject" && (accepted != 0 || queued != 1 || started != 1) {
				t.Fatalf("accepted=%d queued=%d started=%d", accepted, queued, started)
			}
			if scenario == "wrong-ack" && (accepted != 0 || held != 1 || started != 0) {
				t.Fatalf("accepted=%d held=%d started=%d", accepted, held, started)
			}
			raw, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Count(raw, []byte(`"method": "turn/steer"`)) != 1 {
				t.Fatal("missing or duplicate treatment", string(raw))
			}
		})
	}
}
