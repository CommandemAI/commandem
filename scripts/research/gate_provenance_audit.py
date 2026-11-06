#!/usr/bin/env python3
"""Read-only gate census. Never infer human authorship from git identity."""
import argparse, collections, hashlib, json, os, subprocess, tomllib
from pathlib import Path


def classify(claim, writer=None, review_event=False):
    if claim.get('source') == 'user-authored' and writer == 'agent':
        return 'contradicted-source'
    if claim.get('reviewed') and not review_event:
        return 'unsupported-review'
    return 'unknown-writer'


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--registry', type=Path, required=True)
    ap.add_argument('--owner-home', type=Path, required=True)
    ap.add_argument('--output', type=Path, required=True)
    a = ap.parse_args()
    if not a.registry.is_dir():
        raise FileNotFoundError("registry directory unavailable")
    controls = {'unknown-history': classify({}) == 'unknown-writer',
                'known-agent-write': classify({'source':'user-authored','reviewed':True}, 'agent') == 'contradicted-source'}
    assert all(controls.values()), 'INVALID classification controls'
    env = {'PATH': '/usr/bin:/bin:/usr/local/bin', 'HOME': os.environ['HOME'],
           'GIT_OPTIONAL_LOCKS': '0', 'GIT_CONFIG_GLOBAL': '/dev/null'}
    def git(root, *args):
        r = subprocess.run(['/usr/bin/git','-C',str(root),*args],env=env,capture_output=True,text=True,timeout=20)
        return r.stdout.strip() if r.returncode == 0 else None
    registrations, gates, histories, checks = [], {}, {}, []
    for p in sorted(a.registry.glob('*.toml')):
        rec = {'registration': p.name}
        registrations.append(rec)
        try:
            reg = tomllib.loads(p.read_text())
            wd = reg.get('working_dir','')
            if wd == '~' or wd.startswith('~/'): wd = str(a.owner_home) + wd[1:]
            root = Path(wd)
            rec.update(project=reg.get('name'), root=str(root), exists=root.is_dir())
            if not root.is_dir():
                rec['error'] = 'working directory unavailable'; continue
            manifest = root/'commandem.toml'
            doc = tomllib.loads(manifest.read_text()) if manifest.exists() else reg
            rec['manifest_present'] = manifest.exists()
            rec['mission_gate_bindings'] = []
            def walk(obj, trail=''):
                if isinstance(obj,dict):
                    for k,v in obj.items():
                        if 'gate' in k and isinstance(v,(str,int,bool)):
                            rec['mission_gate_bindings'].append({'field':trail+k,'value':v})
                        walk(v,trail+k+'.')
                elif isinstance(obj,list):
                    for i,v in enumerate(obj): walk(v,trail+str(i)+'.')
            walk(doc)
            if doc.get('check_command') or reg.get('check_command'):
                checks.append({'registration':p.name,'manifest_command':doc.get('check_command'),
                               'registry_command':reg.get('check_command'),
                               'provenance':'no provenance label on legacy check_command'})
            paths = set((root/'.commandem/gates').glob('*.json'))
            for b in rec['mission_gate_bindings']:
                if isinstance(b['value'],str) and b['value'].endswith('.json'):
                    candidate=root/b['value']
                    if candidate.is_file(): paths.add(candidate)
            rec['gate_paths'] = []
            for path in sorted(paths):
                key=str(path.resolve()); rec['gate_paths'].append(key)
                if key in gates:
                    gates[key]['registrations'].append(p.name); continue
                g={'path':key,'registrations':[p.name]}; gates[key]=g
                try:
                    raw=path.read_bytes(); data=json.loads(raw)
                    g.update(sha256=hashlib.sha256(raw).hexdigest(),id=data.get('id'),
                             claims=data.get('provenance',{}),preflight_status=(data.get('preflight') or {}).get('status'))
                    g['classification']=classify(g['claims'])
                    g['writer']='unknown; git identity is not agent/person evidence'
                    g['owner_review_event']='not established from contract'
                    rel=str(path.relative_to(root))
                    common=git(root,'rev-parse','--path-format=absolute','--git-common-dir')
                    hk=(common,rel,g['sha256'])
                    if hk not in histories:
                        tracked=git(root,'ls-files','--error-unmatch','--',rel) is not None
                        hs={'tracked':tracked,'git_common_dir':common}
                        if tracked:
                            hs['head']=git(root,'rev-parse','HEAD')
                            hs['introduction_commits']=git(root,'log','--diff-filter=A','--format=%H','--',rel)
                            hs['source_field_commits']=git(root,'log','-G','"source"|"reviewed"|"reviewed_at"','--format=%H','--',rel)
                            hs['current_blob']=git(root,'rev-parse','HEAD:'+rel)
                            # No author names, emails, messages or arbitrary file content retained.
                            hs['field_blame']=git(root,'blame','--line-porcelain','--',rel)
                            if hs['field_blame']:
                                current=''; selected=[]
                                for line in hs['field_blame'].splitlines():
                                    if line and len(line.split()[0])==40 and all(c in '0123456789abcdef' for c in line.split()[0]): current=line.split()[0]
                                    if line.startswith('\t') and any('"'+k+'"' in line for k in ['source','reviewed','reviewed_at']):
                                        selected.append({'commit':current,'field':line[1:].strip()})
                                hs['field_blame']=selected
                        histories[hk]=hs
                    g['history']=histories[hk]
                except Exception as exc: g['error']=type(exc).__name__+': '+str(exc)
        except Exception as exc: rec['error']=type(exc).__name__+': '+str(exc)
    payload={'controls':controls,'registrations':registrations,'gates':list(gates.values()),'legacy_checks':checks,
             'summary':{'registrations':len(registrations),'registration_errors':sum('error'in r for r in registrations),
                        'gate_paths':len(gates),'unique_contents':len({g.get('sha256') for g in gates.values()}),
                        'labels':dict(collections.Counter((g.get('claims') or {}).get('source','absent') for g in gates.values())),
                        'reviewed_labels':sum(bool((g.get('claims') or {}).get('reviewed')) for g in gates.values()),
                        'legacy_checks':len(checks)}}
    a.output.write_text(json.dumps(payload,indent=2)+'\n')
    print(json.dumps(payload['summary']))

if __name__=='__main__':
    try:
        main()
    except Exception as exc:
        print('INVALID instrument infrastructure: '+type(exc).__name__)
        raise SystemExit(2)
