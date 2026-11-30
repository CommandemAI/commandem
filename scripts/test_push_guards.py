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
    def _mission_repo(self, d):
        p=pathlib.Path(d); run('git','init','-q',cwd=d)
        (p/'commandem.toml').write_text('name="fixture"\n')
        md=p/'.commandem/roadmap/missions'; md.mkdir(parents=True)
        for m in ('m-aaaa1111','m-bbbb2222'):
            (md/(m+'.toml')).write_text('id="%s"\n' % m)
        return p
    def _msg_rc(self, p, text):
        msg=p/'msg'; msg.write_text(text)
        return run('bash',str(HOOKS/'commit-msg'),str(msg),cwd=str(p))
    def test_staged_mission_file_needs_its_trailer(self):
        with tempfile.TemporaryDirectory() as d:
            p=self._mission_repo(d)
            run('git','add','.commandem/roadmap/missions/m-aaaa1111.toml',cwd=d)
            r=self._msg_rc(p,'docs(roadmap): edit a Mission\n')
            self.assertNotEqual(r.returncode,0,'no trailer must be refused')
            self.assertIn('m-aaaa1111',r.stderr)
            r=self._msg_rc(p,'docs(roadmap): edit a Mission\n\nMission: m-aaaa1111\n')
            self.assertEqual(r.returncode,0,r.stderr)
            r=self._msg_rc(p,'docs(roadmap): edit a Mission\n\nMission-ID: m-aaaa1111\n')
            self.assertEqual(r.returncode,0,r.stderr)
    def test_two_staged_missions_need_both_trailers(self):
        with tempfile.TemporaryDirectory() as d:
            p=self._mission_repo(d)
            run('git','add','.commandem',cwd=d)
            r=self._msg_rc(p,'docs(roadmap): edit two\n\nMission: m-aaaa1111\n')
            self.assertNotEqual(r.returncode,0,'one of two named must be refused')
            self.assertIn('m-bbbb2222',r.stderr)
            r=self._msg_rc(p,'docs(roadmap): edit two\n\nMission: m-aaaa1111\nMission: m-bbbb2222\n')
            self.assertEqual(r.returncode,0,r.stderr)
    def test_empty_mission_trailer_refused(self):
        with tempfile.TemporaryDirectory() as d:
            p=self._mission_repo(d)
            r=self._msg_rc(p,'docs(x): note\n\nMission: \n')
            self.assertNotEqual(r.returncode,0,'empty Mission: must be refused')
            r=self._msg_rc(p,'docs(x): note\n\nMission:\n')
            self.assertNotEqual(r.returncode,0,'bare Mission: must be refused')
    def test_no_mission_files_unaffected(self):
        with tempfile.TemporaryDirectory() as d:
            p=self._mission_repo(d)
            (p/'README').write_text('x\n'); run('git','add','README',cwd=d)
            r=self._msg_rc(p,'docs(readme): touch readme\n')
            self.assertEqual(r.returncode,0,r.stderr)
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
