import importlib.util
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('architectures', Path(__file__).with_name('verify-architectures.py'))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class ArchitectureTests(unittest.TestCase):
    def test_nested_intel_helper_is_rejected_even_with_native_main(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            for name in ['main', 'Resources/nested/helper']:
                p = root / name
                p.parent.mkdir(parents=True, exist_ok=True)
                p.write_bytes(bytes.fromhex('cffaedfe'))
            (root / 'data.txt').write_text('ordinary resource')
            def inspect(args, **kwargs):
                arch = 'x86_64' if args[-1].endswith('helper') else 'arm64'
                return subprocess.CompletedProcess(args, 0, stdout=arch)
            with patch.object(module.subprocess, 'run', side_effect=inspect):
                checked, failures = module.audit([root])
            self.assertEqual(checked, 2)
            self.assertEqual(len(failures), 1)
            self.assertIn('nested/helper', failures[0])

    def test_universal_is_native_compatible(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / 'universal'
            path.write_bytes(bytes.fromhex('cafebabe'))
            with patch.object(module.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0, stdout='x86_64 arm64')):
                self.assertEqual(module.audit([path]), (1, []))

    def test_missing_and_empty_inputs_fail_closed(self):
        with tempfile.TemporaryDirectory() as folder:
            self.assertTrue(module.audit([Path(folder) / 'missing'])[1])
            self.assertTrue(module.audit([folder])[1])

    def test_unreadable_macho_does_not_pass(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / 'broken'
            path.write_bytes(bytes.fromhex('cffaedfe'))
            with patch.object(module.subprocess, 'run', return_value=subprocess.CompletedProcess([], 1, stdout='')):
                self.assertTrue(module.audit([path])[1])


if __name__ == '__main__':
    unittest.main()
