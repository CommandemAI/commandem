#!/usr/bin/env python3
"""Exercise real receipt readers against isolated, digest-logged fault bytes."""
import argparse, hashlib, json, os, shutil, subprocess, sys, tempfile
from pathlib import Path
os.umask(0o077)


def main():
    ap=argparse.ArgumentParser()
    ap.add_argument('--binary',type=Path,required=True)
    ap.add_argument('--baseline',type=Path,required=True,help='healthy failure_audit.py case JSON')
    ap.add_argument('--output',type=Path,required=True)
    ap.add_argument('--future-store-only',action='store_true',help='real versioned agents store, not an invented receipt schema')
    a=ap.parse_args();a.output.mkdir(parents=True,exist_ok=False)
    seed=json.loads(a.baseline.read_text());src=Path(seed.get('support_snapshot',str(Path(seed['temporary_root'])/'support')));rid=seed['receipt']['run_id']
    original=(src/'receipts.jsonl').read_bytes(); assert rid.encode() in original
    cases=['healthy','torn-tail','corrupt-receipts','oversize-line','missing-receipt','corrupt-run-store','future-clock','stale-check-state']
    if a.future_store_only: cases=['healthy','future-agent-store']
    allrows=[]
    for case in cases:
        base=Path(tempfile.mkdtemp(prefix='reader-fault-'));home=base/'home';home.mkdir(mode=0o700);support=base/'support';shutil.copytree(src,support)
        # Drop registrations: no reader may inspect or execute the live project.
        shutil.rmtree(support/'projects',ignore_errors=True)
        path=support/'receipts.jsonl';before=path.read_bytes();doc=json.loads(before.splitlines()[-1])
        if case=='torn-tail':path.write_bytes(before+b'{"run_id":"torn')
        elif case=='corrupt-receipts':path.write_bytes(b'not-json\n')
        elif case=='oversize-line':path.write_bytes(before+b'X'*(1024*1024+1)+b'\n')
        elif case=='missing-receipt':path.unlink()
        elif case=='corrupt-run-store':(support/'agents.json').write_text('not-json')
        elif case=='future-clock':doc['finished_at']='2099-01-01T00:00:00Z';path.write_text(json.dumps(doc)+'\n')
        elif case=='stale-check-state':doc['check_outcome']='not_run';path.write_text(json.dumps(doc)+'\n')
        elif case=='future-agent-store':
            agent_doc=json.loads((support/'agents.json').read_text())
            assert agent_doc['schema_version']==2
            agent_doc['schema_version']=999
            (support/'agents.json').write_text(json.dumps(agent_doc)+'\n')
        env={'PATH':'/usr/bin:/bin','HOME':str(home),'COMMANDEM_HOME':str(support),'POLARIS_HOME':str(support),'GIT_CONFIG_GLOBAL':'/dev/null','TMPDIR':str(base),'NO_COLOR':'1'}
        row={'case':case,'temporary_root':str(base),'run_id':rid,'receipt_before_sha256':hashlib.sha256(before).hexdigest(),
             'receipt_after_sha256':hashlib.sha256(path.read_bytes()).hexdigest() if path.exists() else None,
             'agents_after_sha256':hashlib.sha256((support/'agents.json').read_bytes()).hexdigest(),'calls':[],'cells':{}}
        for surface,args in [('queue-receipts',['queue','--receipts','--json']),('queue',['queue','--json']),('debrief',['debrief',rid,'--json'])]:
            surface_support=base/('support-'+surface)
            shutil.copytree(support,surface_support)
            surface_env=dict(env,COMMANDEM_HOME=str(surface_support),POLARIS_HOME=str(surface_support))
            p=subprocess.run([str(a.binary.resolve()),*args],env=surface_env,cwd=base,capture_output=True,text=True,timeout=20)
            call={'surface':surface,'argv':args,'exit':p.returncode,'stdout':p.stdout,'stderr':p.stderr};row['calls'].append(call)
            call['agent_input_sha256']=hashlib.sha256((support/'agents.json').read_bytes()).hexdigest()
            call['agent_after_sha256']=hashlib.sha256((surface_support/'agents.json').read_bytes()).hexdigest()
            try:d=json.loads(p.stdout) if p.stdout.strip() else {}
            except ValueError:d={}
            details=(p.stderr+' '+json.dumps(d.get('debrief',{}).get('evidence',{}))+' '+json.dumps(d.get('debrief',{}).get('failure_summary',[]))).lower()
            needles={'torn-tail':['corrupt','torn','invalid json','unreadable'],
                     'corrupt-receipts':['corrupt','invalid json','no receipt','missing receipt','unreadable'],
                     'oversize-line':['scan','too long','read stopped','unreadable'],
                     'missing-receipt':['no receipt','missing receipt','receipt was not'],
                     'corrupt-run-store':['corrupt','invalid','decode','parse'],
                     'future-clock':['future','clock','skew'],
                     'stale-check-state':['conflict','contradict','not run','inconclusive','unknown'],
                     'future-agent-store':['newer','schema','unsupported','future']}
            if case=='healthy':
                good=p.returncode==0 and (surface!='debrief' or d.get('debrief',{}).get('gate',{}).get('state')=='passed')
                row['cells'][surface]='GREEN' if good else 'INVALID healthy control'
            else:
                named=p.returncode!=0 or any(n in details for n in needles[case])
                row['cells'][surface]='flagged' if named else 'false-success-or-silent'
        if case=='healthy' and any(v!='GREEN' for v in row['cells'].values()):
            row['invalid']=True
        allrows.append(row);(a.output/(case+'.json')).write_text(json.dumps(row,indent=2)+'\n')
        print(json.dumps({'case':case,'cells':row['cells']}),flush=True)
    (a.output/'summary.json').write_text(json.dumps(allrows,indent=2)+'\n')
    if allrows[0].get('invalid'):return 2
    return 1 if any('false-success-or-silent'in r['cells'].values() for r in allrows[1:]) else 0

if __name__=='__main__':
    try:
        code=main()
    except Exception as exc:
        print('INVALID instrument infrastructure: '+type(exc).__name__)
        code=2
    sys.exit(code)
