#!/usr/bin/env python3
import json,sys,os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
PORT=int(sys.argv[1]); LOG=sys.argv[2]
class H(BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"
    def log_message(self,*a): pass
    def _send(self,code,ctype,data):
        self.send_response(code); self.send_header("Content-Type",ctype); self.send_header("Content-Length",str(len(data))); self.end_headers(); self.wfile.write(data)
    def do_GET(self):
        open(LOG,"a").write(json.dumps({"method":"GET","path":self.path})+"\n"); self._send(200,"application/json",b"{}")
    def do_POST(self):
        n=int(self.headers.get("Content-Length") or 0); raw=self.rfile.read(n)
        try: b=json.loads(raw)
        except Exception: b=None
        open(LOG,"a").write(json.dumps({"method":"POST","path":self.path,"body":b})+"\n")
        resp={"candidates":[{"content":{"role":"model","parts":[{"text":"FAKE-OK"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1,"totalTokenCount":2}}
        call=None
        try: call=json.load(open(os.environ.get("FAKE_GCALL","/nonexistent")))
        except Exception: pass
        if call and b and "functionResponse" not in json.dumps(b.get("contents")) and "streamGenerateContent" in self.path:
            resp={"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":call["name"],"args":call["args"]}}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1,"totalTokenCount":2}}
        if "streamGenerateContent" in self.path:
            self._send(200,"text/event-stream",("data: "+json.dumps(resp)+"\r\n\r\n").encode())
        elif "countTokens" in self.path: self._send(200,"application/json",b'{"totalTokens":1}')
        else: self._send(200,"application/json",json.dumps(resp).encode())
ThreadingHTTPServer(("127.0.0.1",PORT),H).serve_forever()
