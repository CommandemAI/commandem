#!/usr/bin/env python3
# Offline-safe app-server driver: talks to codex app-server against the FAKE receiver only.
import json,subprocess,sys,os,time,select
def run(steps, cwd, timeout=40, extra_args=()):
    p=subprocess.Popen(["codex","app-server","--listen","stdio://",*extra_args],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,cwd=cwd,text=True,bufsize=1)
    out=[]; nid=[0]
    def send(m): p.stdin.write(json.dumps(m)+"\n"); p.stdin.flush()
    def rpc(method,params):
        nid[0]+=1; i=nid[0]; send({"id":i,"method":method,"params":params})
        end=time.time()+timeout
        while time.time()<end:
            r,_,_=select.select([p.stdout],[],[],1)
            if not r: continue
            l=p.stdout.readline()
            if not l: break
            m=json.loads(l)
            if m.get("id")==i and "method" not in m: return m
            out.append(m)
            if "id" in m and "method" in m: # server request: decline
                send({"id":m["id"],"error":{"code":-32601,"message":"spike: unsupported"}})
        return None
    res=rpc("initialize",{"clientInfo":{"name":"spike","version":"1"},"capabilities":{"experimentalApi":True}})
    send({"method":"initialized"})
    results=[]
    for method,params in steps(rpc):
        results.append((method,rpc(method,params)))
    # drain until turn/completed
    end=time.time()+15
    while time.time()<end:
        if any(m.get("method")=="turn/completed" for m in out): break
        r,_,_=select.select([p.stdout],[],[],1)
        if r:
            l=p.stdout.readline()
            if not l: break
            m=json.loads(l); out.append(m)
    p.terminate()
    return res,results,out
