#!/usr/bin/env python3
# Fake OpenAI Responses receiver: records every request body to a jsonl file; replies with a canned SSE turn.
import json, sys, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
LOG = sys.argv[2]
PORT = int(sys.argv[1])
class H(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self,*a): pass
    def _rec(self, body):
        with open(LOG,"a") as f:
            f.write(json.dumps({"method":self.command,"path":self.path,"headers":dict(self.headers),"body":body})+"\n")
    def do_GET(self):
        self._rec(None)
        out=json.dumps({"models":[],"data":[]}).encode()
        self.send_response(200); self.send_header("Content-Type","application/json"); self.send_header("Content-Length",str(len(out))); self.end_headers(); self.wfile.write(out)
    def do_POST(self):
        n=int(self.headers.get("Content-Length") or 0)
        raw=self.rfile.read(n)
        try: body=json.loads(raw)
        except Exception: body=raw.decode("utf8","replace")
        self._rec(body)
        if "responses" not in self.path:
            out=b"{}"; self.send_response(200); self.send_header("Content-Length","2"); self.end_headers(); self.wfile.write(out); return
        rid="resp_%d"%int(time.time()*1000)
        import os
        call=None
        try: call=json.load(open(os.environ.get("FAKE_CALL_FILE","/nonexistent")))
        except Exception: pass
        last=(body.get("input") or [{}])[-1] if isinstance(body,dict) else {}
        if call and last.get("type")!="function_call_output" and not any(i.get("type")=="function_call_output" for i in body.get("input",[])):
            item={"type":"function_call","id":"fc_1","call_id":"call_1","name":call["name"],**({"namespace":call["namespace"]} if "namespace" in call else {}),"arguments":json.dumps(call["args"])}
            evs=[("response.created",{"type":"response.created","response":{"id":rid,"object":"response","status":"in_progress"}}),
              ("response.output_item.done",{"type":"response.output_item.done","output_index":0,"item":item}),
              ("response.completed",{"type":"response.completed","response":{"id":rid,"object":"response","status":"completed","output":[],"usage":{"input_tokens":1,"input_tokens_details":{"cached_tokens":0},"output_tokens":1,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":2}}})]
            data="".join("event: %s\ndata: %s\n\n"%(e,json.dumps(d)) for e,d in evs).encode()
            self.send_response(200); self.send_header("Content-Type","text/event-stream"); self.send_header("Content-Length",str(len(data))); self.end_headers(); self.wfile.write(data); return
        evs=[
         ("response.created",{"type":"response.created","response":{"id":rid,"object":"response","status":"in_progress"}}),
         ("response.output_item.done",{"type":"response.output_item.done","output_index":0,"item":{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"FAKE-OK"}]}}),
         ("response.completed",{"type":"response.completed","response":{"id":rid,"object":"response","status":"completed","output":[],"usage":{"input_tokens":1,"input_tokens_details":{"cached_tokens":0},"output_tokens":1,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":2}}}),
        ]
        data="".join("event: %s\ndata: %s\n\n"%(e,json.dumps(d)) for e,d in evs).encode()
        self.send_response(200); self.send_header("Content-Type","text/event-stream"); self.send_header("Content-Length",str(len(data))); self.end_headers(); self.wfile.write(data)
ThreadingHTTPServer(("127.0.0.1",PORT),H).serve_forever()
