#!/usr/bin/env python3
"""Finite real app/proxy/announce-watcher probe with sealed simulated agents.

No build, real provider, install or owner-app input. Optional captures use only
the owned child window and external capture acknowledgement. Each run seeds
new state and retains failures. The output-root must already be owned/private.
"""
import datetime as dt
import hashlib
import importlib.util
import json
import os
import argparse
import ctypes
import sys
from pathlib import Path
import shutil
import signal
import subprocess
import tempfile
import time

os.umask(0o077)
work=Path(__file__).resolve().parents[1]
parser=argparse.ArgumentParser(description="Run an isolated no-capture Harbor app/watcher simulation using already-built artifacts.")
parser.add_argument("--app-executable", required=True, type=Path)
parser.add_argument("--cli", required=True, type=Path)
parser.add_argument("--output-root", required=True, type=Path)
parser.add_argument("--theme", choices=("light", "dark"))
parser.add_argument("--readiness-only", action="store_true")
parser.add_argument("--layout", choices=("production", "legacy", "ordinary", "inset"), default="production")
args=parser.parse_args()
if args.readiness_only and not args.theme: parser.error("readiness requires a theme")
base=args.output_root
if (not base.is_absolute() or base.resolve(strict=True) != base or not base.is_dir()
        or base.stat().st_uid != os.getuid() or base.stat().st_mode & 0o777 != 0o700):
 raise SystemExit("owned physical private output root required")
def module(name):
 spec=importlib.util.spec_from_file_location(name,work/'scripts'/(name+'.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
seed,launcher,replay,admission=map(module,('demo_workspace','demo_workspace_launch','demo_simulator_replay','demo_simulation'))
parent=Path(tempfile.mkdtemp(prefix='app-simulation-probe-',dir=base)).resolve()
short_parent=Path(tempfile.mkdtemp(prefix='harbor-sim-',dir='/Users/Shared')).resolve()
root=short_parent/'harbor';seed.seed_workspace(root,dt.date.today(),environment={})
launch=launcher.prepare(root,args.app_executable,args.cli)
workspace=root/'projects/harbor-desk'
private=workspace/'.simulation';private.mkdir(mode=0o700)
shutil.copytree(root/'state',private/'state')
(workspace/'.git/info').mkdir(mode=0o700,exist_ok=True)
with (workspace/'.git/info/exclude').open('a') as out:out.write('\n.simulation/\n')
(root/'simulators').mkdir(mode=0o700)
cli=root/'bin/commandem-core'
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def artifact(p):return {'path':str(p.relative_to(root)),'sha256':digest(p)}
operations={'cli':{'path':str(cli),'sha256':digest(cli)},'checks':{n:digest(workspace/n) for n in ('checks.py','harbor.py')}}
inputs=[
 'Please coordinate the two checkout-rule cases with Build and Review. Keep this demonstration offline.',
 "Please wait for Plan's bounded checkout-rule task. Explain what you will check.",
 "Please wait for Build's local check result. Keep production integration unverified."]
initial=[
 'I will ask Build to check the two local cases, then ask Review to describe the limits.',
 "I will check available equipment and an overdue borrower when Plan's note arrives.",
 'I will review the local evidence and distinguish it from production integration.']
final=[
 'Review agrees that the two local cases are covered. The broader checkout flow is still unverified.',
 'The local fixture check passed both tests. I sent the actual result to Review; production integration is unverified.',
 'The two fixture cases passed. I sent Plan the limits of that evidence; this does not verify production integration.']
actions=['announce-plan','check-and-announce-build','announce-review']
providers=['claude','codex','gemini']
app=root/'application/Commandem Demo.app/Contents/MacOS/CommandemDemo'
binding={'schema_version':1,'app':artifact(app),'simulators':{}}
overrides={}
for i,provider in enumerate(providers):
 # Incoming notes rotate Plan -> Build -> Review -> Plan.
 incoming=replay.NOTES[actions[(i-1)%3]][2]
 steps=[{'input':inputs[i],'reply':initial[i]},{'input':incoming,'reply':final[i]}]
 steps[0 if i==0 else 1]['action']=actions[i]
 path=root/'simulators'/provider
 path.write_bytes(replay.source(provider,steps,workspace,operations=operations));path.chmod(0o700)
 binding['simulators'][provider]=artifact(path);overrides['COMMANDEM_'+provider.upper()+'_BIN']=str(path)
packet=json.dumps(binding,sort_keys=True).encode();(root/'SIMULATION.json').write_bytes(packet)
pin=hashlib.sha256(packet).hexdigest()
admission.admit(root,binding,overrides)
wrapper=root/'home/go/bin/commandem'
shutil.copyfile(wrapper,root/'tools/commandem-offline');(root/'tools/commandem-offline').chmod(0o700)
wrapper.write_bytes(admission.cli_source(root,launch['backend_sha256'],pin));wrapper.chmod(0o700)
launch['cli_sha256']=digest(wrapper)
env=launcher.environment(root,launch)
env.update({'COMMANDEM_HOME':str(private/'state'),'COMMANDEM_SUPPORT_DIR':str(private/'state'),
 'COMMANDEM_SEEDED_DEMO_SIMULATION':'1','COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256':pin,
 'COMMANDEM_SEEDED_DEMO_SIMULATION_PROBE':'1',**overrides})
if args.theme:
 (root/'coordination-captures').mkdir(mode=0o700)
 env['COMMANDEM_HARBOR_COORDINATION_CAPTURE']=args.theme
 env['COMMANDEM_HARBOR_LAYOUT_COMPARISON']=args.layout
 if args.readiness_only:env['COMMANDEM_HARBOR_CAPTURE_READINESS']='1'
(parent/'SIMULATION_LAUNCH.json').write_text(json.dumps({'root':str(root),'binding':launch,'simulation_manifest_sha256':pin,'scope':'isolated app/proxy/watcher; local simulators only; optional owned-window capture'},indent=2))
print(parent,flush=True)
print('isolated_root',root,flush=True)
cg=ctypes.CDLL('/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics')
cg.CGMainDisplayID.restype=ctypes.c_uint32
cg.CGDisplayIsAsleep.argtypes=[ctypes.c_uint32];cg.CGDisplayIsAsleep.restype=ctypes.c_uint32
print('display_asleep',bool(cg.CGDisplayIsAsleep(cg.CGMainDisplayID())),flush=True)
shutdown_module=module('harbor_probe_shutdown')
with (parent/'app.log').open('xb') as log:
 argv=[str(app)]
 if args.theme:argv += ["-commandem.appearanceMode",args.theme,"-commandem.toolbarStyle","underline"]
 def receive_owned(p, cancellation):
  deadline=time.monotonic()+300
  if args.theme:
   capture=module('capture_family_media')
   capture.expected_for_theme=lambda theme:tuple('harbor-coordination-'+n+'-'+theme for n in ('plan-before-display','plan','build','review'))
   ordinal,last=1,None
   while p.poll() is None:
    cancellation.check()
    if time.monotonic()>deadline:raise subprocess.TimeoutExpired(argv,300)
    try:
     request=capture.request_image(root/'coordination-captures',p,last,ordinal,deadline,log,args.theme,args.readiness_only)
    except ValueError as error:
     log.write(('CAPTURE_ERROR '+str(error)+'\n').encode());log.flush()
     request=json.loads((root/'coordination-captures/CAPTURE_REQUEST.json').read_text())
     ack={**request,'error':str(error)}
     if args.readiness_only:ack['readiness_only']=True
     (root/'coordination-captures/CAPTURE_ACK.json').write_text(json.dumps(ack))
    if request is not None:last,ordinal=request,ordinal+1
    time.sleep(0.05)
   p.wait(timeout=5)
  else:
   while p.poll() is None:
    cancellation.check()
    left=deadline-time.monotonic()
    if left<=0:raise subprocess.TimeoutExpired(argv,300)
    try:p.wait(timeout=min(0.2,left))
    except subprocess.TimeoutExpired:pass
 outcome=shutdown_module._run_owned_app(
  lambda:subprocess.Popen(argv,cwd=root,env=env,stdin=subprocess.DEVNULL,stdout=log,stderr=subprocess.STDOUT,start_new_session=True),
  receive_owned)
 p,cleanup,cancellation=outcome['child'],outcome['retirement'],outcome['cancellation']
 probe_error=outcome['error']
 rc=cleanup['app_exit']
 (parent/'APP_RETIREMENT.json').write_text(json.dumps(cleanup,indent=2))
 if probe_error:print('PARENT_FAILURE '+probe_error,flush=True)
result=root/'SIMULATION_RESULT.json'
print('app_exit',rc,flush=True)
if result.exists():
 shutil.copyfile(result,parent/'SIMULATION_RESULT.json');(parent/'SIMULATION_RESULT.json').chmod(0o600)
 print(result.read_text(),flush=True)
else:print('No simulation result; app.log retained.',flush=True)
shutdown=shutdown_module.observe_shutdown(root,p.pid if p is not None else None)
(parent/'SHUTDOWN_RESULT.json').write_text(json.dumps(shutdown,indent=2))
cancellation.restore_after_closure(app_closed=cleanup['app_process_closed'],group_clear=shutdown['passed'])
owned=shutdown['remaining']
(parent/'remaining-processes.txt').write_text('\n'.join(json.dumps(row,sort_keys=True) for row in owned))
print('remaining owned rows',len(owned),flush=True)
simulation,simulation_error=None,None
if result.exists():
 try:simulation=json.loads(result.read_text())
 except (OSError,ValueError) as error:simulation_error='actual simulation result could not be read: '+str(error)
focus=shutdown_module._capture_focus(root) if args.theme and not args.readiness_only else None
if focus is not None:
 (parent/'FOCUS_RESULT.json').write_text(json.dumps(focus,indent=2))
 if not focus['passed']:
  probe_error=(probe_error+'; ' if probe_error else '')+'; '.join(focus['errors'])
if probe_error:
 simulation_error=(simulation_error+'; ' if simulation_error else '')+probe_error
verdict=shutdown_module.probe_verdict(rc,simulation,shutdown,simulation_error=simulation_error,cancellation=cancellation)
cleanup['cancellation']=verdict['cancellation']
verdict['app_retirement']=cleanup
verdict['focus']=focus
(parent/'PROBE_RESULT.json').write_text(json.dumps(verdict,indent=2))
if verdict['error']:print('probe_error',verdict['error'],flush=True)
raise SystemExit(0 if verdict['passed'] else 1)
