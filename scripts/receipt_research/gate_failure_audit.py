#!/usr/bin/env python3
"""Qualify gate failure disclosure through the real CLI, without an agent."""
import argparse, hashlib, json, os, subprocess, sys, tempfile
from pathlib import Path
os.umask(0o077)


def main():
    ap=argparse.ArgumentParser();ap.add_argument('--binary',type=Path,required=True);ap.add_argument('--output',type=Path,required=True);a=ap.parse_args();a.output.mkdir(parents=True,exist_ok=False)
    rows=[]
    for case in ['healthy','always-true-control','missing-gate','malformed-gate','future-contract-schema','gate-timeout','missing-executable']:
        base=Path(tempfile.mkdtemp(prefix='gate-fault-'));home=base/'home';support=base/'support';project=base/'project'
        for d in [home,support,project,support/'projects',project/'fixtures',project/'.commandem/gates']:d.mkdir(mode=0o700,parents=True,exist_ok=True)
        fixture=b'control\n';(project/'fixtures/control.txt').write_bytes(fixture)
        digest=hashlib.sha256(fixture).hexdigest();control=lambda expected:{'fixture':'fixtures/control.txt','fixture_sha256':digest,'expected':expected}
        command='test "$COMMANDEM_GATE_CONTROL" = positive'
        if case=='always-true-control':command='true'
        elif case=='gate-timeout':command='/bin/sleep 2'
        elif case=='missing-executable':command='./absent-check-executable'
        check={'id':'control','kind':'command','evidence_ids':['output'],'command':command,'working_directory':'.','timeout_seconds':1,'expected':{'exit_code':0},'negative_control':control('red'),'positive_control':control('green')}
        contract={'format':'commandem.gate.contract','schema_version':999 if case=='future-contract-schema'else 1,'id':'default','title':'Synthetic gate fault','project':'GateFixture','goal':'Measure gate failure disclosure','claims':[{'id':'cli-works','statement':'Controls discriminate','evidence':[{'id':'output','kind':'test','description':'Command exit'}],'checks':[check]}],'mutation_policy':{'change':['**']},'aggregation':'all','failure_policy':'stop-honestly','limitations':['Synthetic no-agent fixture'],'provenance':{'source':'model-suggested','reviewed':True}}
        path=project/'.commandem/gates/default.json'
        if case!='missing-gate':path.write_text('{' if case=='malformed-gate'else json.dumps(contract))
        (support/'projects/fixture.toml').write_text('name = "GateFixture"\nworking_dir = '+json.dumps(str(project))+'\nforge = "none"\n')
        env={'PATH':'/usr/bin:/bin','HOME':str(home),'COMMANDEM_HOME':str(support),'POLARIS_HOME':str(support),'GIT_CONFIG_GLOBAL':'/dev/null','TMPDIR':str(base),'NO_COLOR':'1'}
        args=['gate','preflight','GateFixture','--json']
        p=subprocess.run([str(a.binary.resolve()),*args],cwd=project,env=env,text=True,capture_output=True,timeout=12)
        try:doc=json.loads(p.stdout) if p.stdout else {}
        except ValueError:doc={}
        passed=doc.get('preflight',{}).get('status')=='passed'
        good=p.returncode==0 and passed if case=='healthy'else p.returncode!=0 and not passed
        row={'case':case,'temporary_root':str(base),'argv':args,'exit':p.returncode,'stdout':p.stdout,'stderr':p.stderr,'contract_sha256':hashlib.sha256(path.read_bytes()).hexdigest()if path.exists()else None,'fixture_sha256':digest,'preflight_status':doc.get('preflight',{}).get('status'),'oracle_green':good}
        rows.append(row);(a.output/(case+'.json')).write_text(json.dumps(row,indent=2)+'\n');print(json.dumps({'case':case,'exit':p.returncode,'preflight_status':row['preflight_status'],'oracle_green':good}),flush=True)
        if case in ['healthy','always-true-control'] and not good:return 2
    (a.output/'summary.json').write_text(json.dumps(rows,indent=2)+'\n')
    return 0 if all(r['oracle_green']for r in rows)else 1

if __name__=='__main__':
    try:
        code=main()
    except Exception as exc:
        print('INVALID instrument infrastructure: '+type(exc).__name__)
        code=2
    sys.exit(code)
