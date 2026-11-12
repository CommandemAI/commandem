import json,sys
for l in open(sys.argv[1]):
    r=json.loads(l)
    b=r['body']
    if not isinstance(b,dict) or 'input' not in b: print(r['method'],r['path']); continue
    print("REQ",r['path'],"keys:",sorted(b.keys()))
    ins=b.get('instructions') or ''
    print(" instructions len",len(ins),"has-persona:",[t for t in sys.argv[2:] if t in ins])
    for i,it in enumerate(b['input']):
        s=json.dumps(it)
        print("  input[%d] role=%s type=%s len=%d persona=%s"%(i,it.get('role'),it.get('type'),len(s),[t for t in sys.argv[2:] if t in s]), s[:110] if it.get('role')!='user' or True else '')
    print(" tools:",[ (t.get('name') or t.get('type')) for t in b.get('tools',[])])
