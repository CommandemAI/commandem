import json,sys
keys=sys.argv[1:]
for l in open('/tmp/persona-spike/grec.jsonl'):
    r=json.loads(l); b=r.get('body') or {}
    if 'streamGenerateContent' not in r['path']: continue
    si=json.dumps(b.get('systemInstruction')); c=json.dumps(b.get('contents'))
    print("REQ systemInstruction len",len(si),"contents parts",len(b.get('contents',[])))
    for k in keys: print("  ",k,"in systemInstruction:",k in si,"| in contents:",k in c)
    tn=[]
    for t in b.get('tools',[]):
        for fd in t.get('functionDeclarations',[]): tn.append(fd['name'])
    print("  tools:",tn)
