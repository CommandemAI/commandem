import os, pathlib, subprocess, tempfile, time, unittest
ROOT = pathlib.Path(__file__).resolve().parents[1]
HOOKS = pathlib.Path(os.environ.get('PUSH_GUARD_HOOKS', ROOT / 'scripts/git-hooks'))
def run(*args, cwd):
    return subprocess.run(args, cwd=cwd, text=True, capture_output=True)
class PushGuards(unittest.TestCase):
    def test_commit_requires_mission(self):
        with tempfile.TemporaryDirectory() as d:
            p=pathlib.Path(d); run('git','init',cwd=d)
            (p/'commandem.toml').write_text('name="fixture"\n')
            msg=p/'msg'; msg.write_text('fix(test): change behavior\n')
            r=run('bash',str(HOOKS/'commit-msg'),str(msg),cwd=d)
            self.assertNotEqual(r.returncode,0,r.stderr)
            msg.write_text('fix(test): change behavior\n\nMission: m-abcdef12\n')
            self.assertEqual(run('bash',str(HOOKS/'commit-msg'),str(msg),cwd=d).returncode,0)
    def test_second_push_waits_through_remote_receive(self):
        with tempfile.TemporaryDirectory() as d:
            p=pathlib.Path(d); repo=p/'repo'; bare=p/'bare'; repo.mkdir()
            run('git','init','--bare',str(bare),cwd=d); run('git','init',cwd=repo)
            run('git','config','user.name','Fixture',cwd=repo); run('git','config','user.email','fixture@users.noreply.github.com',cwd=repo)
            (repo/'file').write_text('fixture'); run('git','add','file',cwd=repo); run('git','commit','-m','fixture',cwd=repo)
            source=(HOOKS/'pre-push').read_text()
            block=source.split('# PUSH SERIALIZATION:')[1].split('# END PUSH SERIALIZATION')[0] if '# PUSH SERIALIZATION:' in source else '\ntrue\n'
            hook=repo/'.git/hooks/pre-push'; hook.write_text('#!/bin/bash\nunset GIT_DIR GIT_WORK_TREE\n# '+block); hook.chmod(0o700)
            started=p/'started'; release=p/'release'
            receive=bare/'hooks/pre-receive'
            receive.write_text('#!/usr/bin/env python3\nimport pathlib,time\npathlib.Path('+repr(str(started))+').touch()\nwhile not pathlib.Path('+repr(str(release))+').exists(): time.sleep(.05)\n')
            receive.chmod(0o700)
            a=subprocess.Popen(['git','push',str(bare),'HEAD:refs/heads/main'],cwd=repo,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
            b=None
            try:
                deadline=time.monotonic()+10
                while not started.exists() and time.monotonic()<deadline: time.sleep(.05)
                self.assertTrue(started.exists(),'first push did not reach receive')
                errors=open(p/'second-errors','w+')
                b=subprocess.Popen(['git','push',str(bare),'HEAD:refs/heads/second'],cwd=repo,stdout=subprocess.PIPE,stderr=errors,text=True)
                deadline=time.monotonic()+5
                while 'waiting for Git push pid' not in (p/'second-errors').read_text() and b.poll() is None and time.monotonic()<deadline: time.sleep(.05)
                # With no lock, second reaches its receive hook. With a lock it announces waiting.
                release.touch()
                ao,ae=a.communicate(timeout=10); bo,_=b.communicate(timeout=10)
                errors.close(); be=(p/'second-errors').read_text()
                self.assertEqual(a.returncode,0,ae)
                self.assertEqual(b.returncode,0,be)
                self.assertIn('waiting for Git push pid',be)
            finally:
                release.touch()
                for proc in (a,b):
                    if proc is not None and proc.poll() is None: proc.kill(); proc.wait()
if __name__=='__main__': unittest.main()
