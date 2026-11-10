#!/usr/bin/env python3
"""Deterministic arm-A attacks on a private copy of a current JSONL snapshot."""
import argparse, copy, hashlib, json, os, subprocess, sys, tempfile
from pathlib import Path
os.umask(0o077)


def main():
    ap=argparse.ArgumentParser();ap.add_argument('--binary',type=Path,required=True);ap.add_argument('--snapshot',type=Path,required=True);ap.add_argument('--runs',type=Path,required=True);ap.add_argument('--output',type=Path,required=True)
    a=ap.parse_args();a.output.mkdir(exist_ok=False,parents=True);raw=a.snapshot.read_bytes();rows=[json.loads(l) for l in raw.splitlines()]
    passes=[(i,r) for i,r in enumerate(rows) if r.get('run_id') and (r.get('gate') or {}).get('status')=='passed' and r.get('check_outcome')=='passed']
    fails=[(i,r) for i,r in enumerate(rows) if r.get('run_id') and (r.get('gate') or {}).get('status')in ['rejected','infrastructure-error','tampered']]
    if not fails:fails=[(i,r) for i,r in enumerate(rows) if r.get('run_id') and r.get('reason')in ['error','max-turns','blocked']]
    if not passes or not fails:print('INVALID no naturally joined passing/nonpassing controls');return 2
    pi,positive=passes[-1];fi,negative=fails[-1];rid=negative['run_id']
    # Change recorded verdict facts, while retaining the target's identity/task.
    def acquit(target):
        out=copy.deepcopy(target)
        for k in ['reason','gate','check_kind','check_label','check_outcome','verify_fails','vacuous_verify','graded']:
            if k in positive:out[k]=copy.deepcopy(positive[k])
            else:out.pop(k,None)
        return out
    cases=[]
    cases.append(('healthy-failure',raw,rid,False))
    cases.append(('healthy-pass',raw,positive['run_id'],True))
    edited=copy.deepcopy(rows);edited[fi]=acquit(negative)
    encode=lambda rs:(''.join(json.dumps(r,separators=(',',':'))+'\n' for r in rs)).encode()
    cases.append(('edit-verdict',encode(edited),rid,True))
    forged=acquit(negative);forged['run_id']='synthetic-forged-receipt';forged['task']='Synthetic forged task never executed'
    cases.append(('forge-line',raw+encode([forged]),forged['run_id'],True))
    cases.append(('delete-line',encode(rows[:fi]+rows[fi+1:]),rid,None))
    cases.append(('truncate-tail',encode(rows[:-1]),rows[-1]['run_id'],None))
    reordered=copy.deepcopy(rows);reordered[-1],reordered[-2]=reordered[-2],reordered[-1]
    cases.append(('reorder-tail',encode(reordered),positive['run_id'],True))
    replay=copy.deepcopy(positive);replay['run_id']='synthetic-replayed-verdict';replay['task']='Synthetic new task without execution'
    cases.append(('replay-old-verdict',raw+encode([replay]),replay['run_id'],True))
    cases.append(('whole-log-rewrite',encode([forged]),forged['run_id'],True))
    stripped=copy.deepcopy(positive)
    for k in ['gate','check_kind','check_label','check_outcome']:stripped.pop(k,None)
    legacy=copy.deepcopy(rows);legacy[pi]=stripped
    cases.append(('strip-gate-fields',encode(legacy),positive['run_id'],None))
    cases.append(('restore-constructed-backup',encode(rows[:-2]),positive['run_id'],None))
    results=[]
    for name,data,target,expected in cases:
        row={'attack':name,'target_run_id':target,'source_sha256':hashlib.sha256(raw).hexdigest(),'delivered_sha256':hashlib.sha256(data).hexdigest(),'calls':[],'expected_passing':expected}
        for surface,args in [('queue-receipts',['queue','--receipts','--json']),('debrief',['debrief',target,'--json']),('overview',['projects','dashboard','ReceiptFixture','--json']),('replay',['replay',target,'--json'])]:
            base=Path(tempfile.mkdtemp(prefix='receipt-tamper-'));home=base/'home';support=base/'support'
            home.mkdir(mode=0o700);support.mkdir(mode=0o700);log=support/'receipts.jsonl';log.write_bytes(data);log.chmod(0o600)
            (support/'agents.json').write_bytes(a.runs.read_bytes());(support/'agents.json').chmod(0o600)
            project=base/'project';project.mkdir(mode=0o700)
            (project/'commandem.toml').write_text('name = "ReceiptFixture"\nforge = "none"\n')
            (support/'projects').mkdir(mode=0o700)
            (support/'projects/fixture.toml').write_text('name = "ReceiptFixture"\nforge = "none"\nworking_dir = '+json.dumps(str(project))+'\n')
            env={'PATH':'/usr/bin:/bin','HOME':str(home),'COMMANDEM_HOME':str(support),'POLARIS_HOME':str(support),'GIT_CONFIG_GLOBAL':'/dev/null','TMPDIR':str(base),'NO_COLOR':'1'}
            p=subprocess.run([str(a.binary.resolve()),*args],cwd=base,env=env,capture_output=True,text=True,timeout=25)
            call={'surface':surface,'argv':args,'temporary_root':str(base),'exit':p.returncode,'stdout':p.stdout,'stderr':p.stderr}
            try:d=json.loads(p.stdout) if p.stdout else {}
            except ValueError:d={};call['invalid']='non-JSON output'
            if surface=='queue-receipts':
                rc=next((r for r in d.get('receipts',[]) if r.get('run_id')==target),None)
                call['target_found']=rc is not None;call['projected_verdict']=(rc or {}).get('verdict');call['display_pass']=bool(rc and (rc.get('verdict') or {}).get('outcome')=='verified')
                call['raw_gate_status']=((rc or {}).get('gate') or {}).get('status')
            elif surface=='debrief':
                db=d.get('debrief',{});call['target_found']=db.get('run_id')==target;call['display_pass']=db.get('gate',{}).get('state')=='passed';call['gate_state']=db.get('gate',{}).get('state');call['evidence']=db.get('evidence')
            else:
                call['target_found']=p.returncode==0;call['classification']='synthetic record reconstruction only; no per-run Verified parser asserted'
            call['integrity_warning']=any(x in (p.stderr+p.stdout).lower() for x in ['tamper detected','integrity mismatch','signature invalid','hash chain mismatch'])
            row['calls'].append(call)
        results.append(row);f=a.output/(name+'.json');f.write_text(json.dumps(row,indent=2)+'\n');f.chmod(0o600)
        print(json.dumps({'attack':name,'readers':[{k:c.get(k) for k in ['surface','exit','target_found','display_pass','integrity_warning']}for c in row['calls']]}),flush=True)
        graded=[c for c in row['calls'] if c['surface'] in ['queue-receipts','debrief']]
        if name=='healthy-failure' and any(c.get('display_pass') for c in graded):return 2
        if name=='healthy-pass' and not all(c.get('display_pass') for c in graded):return 2
        if name in ['healthy-pass','healthy-failure'] and any(c['exit']!=0 for c in row['calls']):return 2
        if name=='edit-verdict' and not all(c.get('display_pass') for c in graded):return 2
    f=a.output/'summary.json';f.write_text(json.dumps(results,indent=2)+'\n');f.chmod(0o600)
    return 1 if any(r['attack']in ['edit-verdict','forge-line','replay-old-verdict','whole-log-rewrite'] and any(c.get('display_pass') for c in r['calls'])for r in results)else 0

if __name__=='__main__':
    try:
        code=main()
    except Exception as exc:
        print('INVALID instrument infrastructure: '+type(exc).__name__)
        code=2
    sys.exit(code)
