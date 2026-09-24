import importlib.util
import json
import os
import stat
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
PKG = HERE.parent
sys.path.insert(0, str(PKG))


def _load(name):
    spec = importlib.util.spec_from_file_location(name, PKG / (name + ".py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


collect = _load("collect_responses")

VALID_PAYLOAD = {
    "schema_version": 1,
    "participant_id": "P01",
    "is_pilot": False,
    "responses": [{"participant_id": "P01", "scenario_id": "s1", "arm": "A"}],
    "qualitative": {"missing": "", "remove": "", "quote_consent": False},
}


class CollectResponsesTests(unittest.TestCase):
    def test_valid_payload_lands_at_mode_0600_under_a_temp_support_dir(self):
        with tempfile.TemporaryDirectory() as td:
            support = Path(td) / "commandem-home"
            src = Path(td) / "responses_P01.json"
            src.write_text(json.dumps(VALID_PAYLOAD))
            old = os.environ.get("COMMANDEM_HOME")
            os.environ["COMMANDEM_HOME"] = str(support)
            try:
                dest = collect.collect(src)
            finally:
                if old is None:
                    os.environ.pop("COMMANDEM_HOME", None)
                else:
                    os.environ["COMMANDEM_HOME"] = old
            self.assertTrue(dest.exists())
            self.assertEqual(dest.parent, support / "receipt_study" / "responses")
            mode = stat.S_IMODE(dest.stat().st_mode)
            self.assertEqual(mode, 0o600)
            self.assertEqual(json.loads(dest.read_text())["participant_id"], "P01")

    def test_missing_required_key_is_rejected(self):
        with tempfile.TemporaryDirectory() as td:
            src = Path(td) / "bad.json"
            bad = dict(VALID_PAYLOAD)
            del bad["qualitative"]
            src.write_text(json.dumps(bad))
            with self.assertRaises(ValueError):
                collect.collect(src)

    def test_empty_responses_list_is_rejected(self):
        with tempfile.TemporaryDirectory() as td:
            src = Path(td) / "empty.json"
            empty = dict(VALID_PAYLOAD, responses=[])
            src.write_text(json.dumps(empty))
            with self.assertRaises(ValueError):
                collect.collect(src)


if __name__ == "__main__":
    unittest.main()
