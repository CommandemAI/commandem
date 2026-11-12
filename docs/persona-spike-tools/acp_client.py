import sys,json,time,subprocess,threading,queue,os
args=sys.argv[1].split(); steps=json.loads(sys.argv[2])
env=dict(os.environ,**({"HOME":os.environ["ACP_HOME"]} if "ACP_HOME" in os.environ else {}),GEMINI_CLI_HOME="/tmp/persona-spike/gh",GEMINI_API_KEY="fake-key",GOOGLE_GEMINI_BASE_URL="http://127.0.0.1:18702",HTTPS_PROXY="http://127.0.0.1:9",HTTP_PROXY="http://127.0.0.1:9",ALL_PROXY="http://127.0.0.1:9",NO_PROXY="127.0.0.1,localhost",GEMINI_CLI_NO_RELAUNCH="true")
p=subprocess.Popen([os.environ.get("ACP_BIN","gemini"),*([] if os.environ.get("ACP_BIN") else ["--acp","--skip-trust"]),*args],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,cwd="/tmp/persona-spike/gwork",text=True,bufsize=1,env=env)
q=queue.Queue(); threading.Thread(target=lambda:[q.put(l) for l in p.stdout],daemon=True).start()
def send(m): p.stdin.write(json.dumps(m)+"\n"); p.stdin.flush()
nid=0
def rpc(method,params,t=30):
    global nid; nid+=1; i=nid; send({"jsonrpc":"2.0","id":i,"method":method,"params":params}); end=time.time()+t; notes=[]
    while time.time()<end:
        try: l=q.get(timeout=1)
        except queue.Empty: continue
        m=json.loads(l)
        if m.get("id")==i and "method" not in m: return m,notes
        if "method" in m and "id" in m:
            notes.append(("REQ",m["method"],json.dumps(m.get("params"))[:200])); send({"jsonrpc":"2.0","id":m["id"],"result":{"outcome":{"outcome":"cancelled"}}})
        else: notes.append((m.get("method"),))
    return None,notes
SIDV=[None]
for method,params in steps:
    params=json.loads(json.dumps(params).replace("$SID",SIDV[0] or ""))
    r,notes=rpc(method,params)
    if r and isinstance(r.get("result"),dict) and r["result"].get("sessionId"): SIDV[0]=r["result"]["sessionId"]
    print(method,"->",json.dumps(r)[:int(os.environ.get("W","700"))] if r else None)
    reqs=[n for n in notes if n[0]=="REQ"]
    if reqs: print("  server->client requests:",reqs)
p.terminate()
