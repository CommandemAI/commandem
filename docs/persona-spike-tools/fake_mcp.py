import sys,json
for l in sys.stdin:
    m=json.loads(l); i=m.get("id"); me=m.get("method")
    if me=="initialize": r={"protocolVersion":m["params"].get("protocolVersion","2025-06-18"),"capabilities":{"tools":{}},"serverInfo":{"name":"fk","version":"1"}}
    elif me=="tools/list": r={"tools":[{"name":n,"description":n,"inputSchema":{"type":"object","properties":{}}} for n in ("tool_a","tool_b")]}
    elif me=="tools/call": r={"content":[{"type":"text","text":"x"}]}
    else: r=None
    if i is not None: sys.stdout.write(json.dumps({"jsonrpc":"2.0","id":i,"result":r if r is not None else {}})+"\n"); sys.stdout.flush()
