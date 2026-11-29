from pathlib import Path
import os
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).with_name('vm-guest-audio.sh')

class GuestAudioTests(unittest.TestCase):
    def run_guest(self, settings, guest=True):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            probe = root / 'osascript'
            log = root / 'calls'
            probe.write_text('#!/bin/bash\nprintf "%s\\n" "$@" >> "$AUDIO_CALLS"\nprintf "%s\\n" "$AUDIO_SETTINGS"\n')
            probe.chmod(0o700)
            env = dict(os.environ, PATH=str(root)+':'+os.environ['PATH'],
                       AUDIO_CALLS=str(log), AUDIO_SETTINGS=settings)
            env.pop('COMMANDEM_IN_VM', None)
            if guest:
                env['COMMANDEM_IN_VM'] = '1'
            result = subprocess.run(['bash', str(SCRIPT)], env=env, text=True, capture_output=True)
            return result, log.read_text() if log.exists() else ''

    def test_guest_mutes_and_reads_back(self):
        result, calls = self.run_guest('output volume:0, input volume:50, alert volume:0, output muted:true')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('set volume output volume 0', calls)
        self.assertIn('set volume with output muted', calls)
        self.assertIn('get volume settings', calls)
        self.assertIn('output_volume=0 output_muted=true', result.stdout)

    def test_guest_refuses_failed_readback(self):
        for settings in ['output volume:50, output muted:true', 'output volume:0, output muted:false', '']:
            result, _ = self.run_guest(settings)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('guest audio mute verification failed', result.stderr)

    def test_host_refused_without_touching_audio(self):
        result, calls = self.run_guest('', guest=False)
        self.assertEqual(result.returncode, 64)
        self.assertEqual(calls, '')

    def test_every_vm_run_mutes_before_test_command(self):
        source = SCRIPT.with_name('vm-run.sh').read_text()
        mute = source.index('vssh \'env COMMANDEM_IN_VM=1 bash ~/commandem-vm/run/repo/scripts/vm-guest-audio.sh\'')
        run = source.index('"$envstr $quoted"')
        self.assertLess(mute, run)

if __name__ == '__main__':
    unittest.main()
