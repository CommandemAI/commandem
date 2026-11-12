import sys,json,time,subprocess,threading,queue
pol,sb=sys.argv[1],sys.argv[2]
p=subprocess.Popen(["codex","app-server","--listen","stdio://"],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,cwd="/tmp/persona-spike/work",text=True,bufsize=1)
q=queue.Queue()
threading.Thread(target=lambda:[q.put(l) for l in p.stdout],daemon=True).start()
def send(m): p.stdin.write(json.dumps(m)+"\n"); p.stdin.flush()
seen=[]
def pump(until,t=30):
    end=time.time()+t
    while time.time()<end:
        try: l=q.get(timeout=1)
        except queue.Empty: continue
        m=json.loads(l)
        if "id" in m and "method" in m:
            seen.append(("SERVER_REQUEST",m["method"],json.dumps(m.get("params"))[:160]))
            send({"id":m["id"],"result":{"decision":"decline"}})
        elif m.get("method")=="item/completed" and not seen.append(("RAW",json.dumps(m["params"]["item"])[:240])):
            it=m["params"]["item"]; seen.append(("ITEM",it.get("type"),it.get("status"),str(it.get("aggregatedOutput") or it.get("command") or "")[:90]))
        elif m.get("method")=="turn/completed": seen.append(("turn/completed",))
        if until(m): return m
send({"id":1,"method":"initialize","params":{"clientInfo":{"name":"spike","version":"1"},"capabilities":{"experimentalApi":True}}}); pump(lambda m:m.get("id")==1)
send({"method":"initialized"})
send({"id":2,"method":"thread/start","params":{"cwd":"/tmp/persona-spike/work","approvalPolicy":pol,"approvalsReviewer":"user","sandbox":sb,"config":{"mcp_servers":{"fk":{"command":"python3","args":["/tmp/persona-spike/tools/fake_mcp.py"]}}}}})
r=pump(lambda m:m.get("id")==2); tid=r["result"]["thread"]["id"]
send({"id":3,"method":"turn/start","params":{"threadId":tid,"input":[{"type":"text","text":"go","text_elements":[]}]}})
pump(lambda m:m.get("method")=="turn/completed",40)
for s in seen: print(s)
p.terminate()
