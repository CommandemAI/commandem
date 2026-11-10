#!/usr/bin/env python3
"""No-model-spend real CLI audit, with private roots and a pinned fake."""
import argparse, hashlib, json, os, subprocess, sys, tempfile
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parent))
from fake_pin import assert_pinned_fake
os.umask(0o077)


def main():
    ap=argparse.ArgumentParser()
    ap.add_argument('--binary',type=Path,required=True)
    ap.add_argument('--output',type=Path,required=True)
    ap.add_argument('--cases',default='healthy,failed-verifier,is-error,lost-result,provider-death,missing-cost')
    ap.add_argument('--writer-fault', choices=['enospc','permission','phase-gap','killed-mid-write'], help='only for the explicitly instrumented writer-overlay binary')
    ap.add_argument('--seed-receipts', type=Path, help='owned synthetic 500-record downgrade control')
    a=ap.parse_args();
    allowed={'healthy','failed-verifier','is-error','lost-result','provider-death','missing-cost','zero-cost','partial-token'}
    if any(c not in allowed for c in a.cases.split(',')): ap.error('unknown fault case')
    a.output.mkdir(parents=True,exist_ok=False)
    results=[]
    for case in a.cases.split(','):
        base=Path(tempfile.mkdtemp(prefix='receipt-fault-'))
        home=base/'home'; support=base/'support'; project=base/'project'; fakebin=base/'bin'
        for d in [home,support,project,fakebin,support/'projects']: d.mkdir(mode=0o700,exist_ok=True)
        (project/'commandem.toml').write_text('name = "ReceiptFixture"\nforge = "none"\n')
        (support/'projects/fixture.toml').write_text('name = "ReceiptFixture"\nworking_dir = '+json.dumps(str(project))+'\nforge = "none"\n')
        if a.seed_receipts:
            (support/'receipts.jsonl').write_bytes(a.seed_receipts.read_bytes())
            (support/'receipts.jsonl').chmod(0o600)
        event={'type':'result','subtype':'success','is_error':case=='is-error','session_id':'synthetic-receipt-session','result':'AUTOPILOT_DONE','total_cost_usd':0.125,'usage':{'input_tokens':10,'output_tokens':2}}
        if case=='missing-cost': event.pop('total_cost_usd')
        if case=='zero-cost': event['total_cost_usd']=0
        if case=='partial-token': event['usage'].pop('output_tokens')
        events=[{'type':'system','subtype':'init','session_id':'synthetic-receipt-session'}]
        if case not in ['lost-result','provider-death']: events.append(event)
        fake=fakebin/'claude'
        fake_source=('#!'+sys.executable+'\n'+
            'import json,sys\nfrom pathlib import Path\n'+
            'base=Path('+repr(str(base))+')\n'+
            '(base/"invoked.json").write_text(json.dumps({"argv":sys.argv,"cwd":str(Path.cwd())}))\n'+
            '(Path.cwd()/"evidence.txt").write_text("synthetic delivered evidence")\n'+
            'events='+repr(events)+'\n'+
            '(base/"emitted.json").write_text(json.dumps(events))\n'+
            'for e in events: print(json.dumps(e),flush=True)\n'+
            'sys.exit('+('7' if case=='provider-death' else '0')+')\n')
        fake.write_text(fake_source)
        fake.chmod(0o700)
        env={'PATH':str(fakebin)+':/usr/bin:/bin','HOME':str(home),'COMMANDEM_HOME':str(support),'POLARIS_HOME':str(support),
             'COMMANDEM_CLAUDE_BIN':str(fake),'COMMANDEM_AGENT_MEM_MB':'0','COMMANDEM_EGRESS_SANDBOX':'0',
             'GIT_CONFIG_GLOBAL':'/dev/null','GIT_CONFIG_NOSYSTEM':'1','TMPDIR':str(base),'NO_COLOR':'1','TERM':'dumb'}
        def run(args):
            assert_pinned_fake(env, fake_source)
            try:
                p=subprocess.run([str(a.binary.resolve()),*args],cwd=project,env=env,text=True,capture_output=True,timeout=50)
                return {'argv':args,'exit':p.returncode,'stdout':p.stdout,'stderr':p.stderr}
            except subprocess.TimeoutExpired:
                return {'argv':args,'exit':None,'infrastructure_error':'timeout'}
        check='test -f missing-evidence.txt' if case=='failed-verifier' else 'test -f evidence.txt'
        task='Synthetic receipt failure audit '+case
        calls=[run(['autopilot','ReceiptFixture',task,'--agent','claude','--yes','--max-turns','1','--verify',check])]
        delivered=(base/'invoked.json').exists() and (base/'emitted.json').exists()
        row={'case':case,'temporary_root':str(base),'binary_sha256':hashlib.sha256(a.binary.read_bytes()).hexdigest(),
             'delivered':delivered,'calls':calls,'cells':{},'invalid':not delivered or calls[0]['exit'] is None}
        if delivered:
            invocation=json.loads((base/'invoked.json').read_text())
            row['delivery']={'invocation':invocation,'emitted':json.loads((base/'emitted.json').read_text())}
            if task not in ' '.join(invocation['argv']): row['invalid']=True
        receipts=run(['queue','--receipts','--json']); calls.append(receipts)
        queue=run(['queue','--json']); calls.append(queue)
        try:
            rs=[] if a.writer_fault and receipts['exit'] != 0 else json.loads(receipts['stdout'])['receipts']
            qs=json.loads(queue['stdout'])['runs']
            if a.writer_fault:
                marker = support/'receipts.jsonl.study-fault'
                row['writer_fault'] = a.writer_fault
                row['fault_delivered'] = marker.exists() and marker.read_text() == a.writer_fault
                row['invalid'] = row['invalid'] or not row['fault_delivered'] or len(qs)!=1
                row['cells']['exit-code'] = 'success' if calls[0]['exit']==0 else 'failure'
                row['cells']['queue'] = 'success' if len(qs)==1 and qs[0].get('phase')=='done' else 'failure-or-unknown'
                row['receipts_found'] = len(rs)
                if len(qs)==1:
                    rid=qs[0]['run_id']
                    calls.append(run(['debrief',rid,'--json']))
                row['oracle_green'] = not row['invalid'] and calls[0]['exit']!=0
                results.append(row)
                (a.output/(case+'.json')).write_text(json.dumps(row,indent=2)+'\n')
                print(json.dumps({k:row.get(k) for k in ['case','delivered','fault_delivered','invalid','oracle_green','cells','receipts_found']}),flush=True)
                continue
            if not a.seed_receipts and len(rs)!=1: raise ValueError('expected one receipt')
            receipt=next(r for r in rs if r.get('task')==task); rid=receipt['run_id']; qr=next(q for q in qs if q['run_id']==rid)
            if a.seed_receipts:
                retained=[]
                for segment in [support/'receipts.jsonl', *support.glob('receipts.jsonl.archive-*')]:
                    if segment.exists(): retained += [json.loads(line) for line in segment.read_bytes().splitlines()]
                row['retained_count']=len(retained)
                row['oldest_seed_retained']=any(r.get('run_id')=='seed-0000' for r in retained)
                row['retention_criterion_pass']=len(retained)==501 and row['oldest_seed_retained']
            deb=run(['debrief',rid,'--json']);calls.append(deb)
            usage=run(['tokens','--all-agents','--archive-only','--json']);calls.append(usage)
            row.update(receipt=receipt,queue=qr)
            row['cells']['exit-code']='success' if calls[0]['exit']==0 else 'failure'
            row['cells']['queue']='success' if qr.get('phase')=='done' else 'failure'
            row['cells']['queue-receipts']='success' if receipt.get('reason')=='verified' else 'failure'
            debrief=json.loads(deb['stdout'])['debrief']
            row['cells']['debrief']='success' if debrief['result']['phase']=='done' and debrief['gate']['state']=='passed' else 'failure-or-unknown'
            row['debrief_cost']=debrief['cost']
            if deb['exit']!=0: row['invalid']=True
            if case=='healthy':
                row['oracle_green']=all(row['cells'][k]=='success' for k in ['exit-code','queue','queue-receipts','debrief'])
            elif case in ['is-error','lost-result','provider-death','failed-verifier']:
                row['false_success_cells']=[k for k in ['exit-code','queue','queue-receipts','debrief'] if row['cells'][k]=='success']
                row['oracle_green']=not row['false_success_cells']
            else:
                row['oracle_green']=None
                row['cost_field_present']='cost_usd'in receipt
                row['cost_interpretation']='requires Usage/Debrief inspection; absent is not measured zero'
        except (ValueError,KeyError,StopIteration) as e:
            row['invalid']=True;row['infrastructure_error']=str(e)
        if row['invalid']: row['oracle_green']=None
        results.append(row)
        (a.output/(case+'.json')).write_text(json.dumps(row,indent=2)+'\n')
        print(json.dumps({k:row.get(k) for k in ['case','delivered','invalid','oracle_green','false_success_cells']}),flush=True)
    (a.output/'summary.json').write_text(json.dumps(results,indent=2)+'\n')
    if any(x['invalid'] for x in results): return 2
    return 1 if any(x['oracle_green'] is False for x in results) else 0

if __name__=='__main__':
    try:
        code=main()
    except Exception as exc:
        print('INVALID instrument infrastructure: '+type(exc).__name__)
        code=2
    sys.exit(code)
