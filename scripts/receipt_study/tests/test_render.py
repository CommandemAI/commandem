import importlib.util
import sys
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


render = _load("render")


class SourceHashTests(unittest.TestCase):
    def setUp(self):
        self.files = {
            "diff.patch": "diff content",
            "check_output.log": "log content",
            "verifier.json": '{"result":"pass"}',
        }

    def test_partitions_verifier_files_out_of_the_artifact_set(self):
        artifact, verifier = render.split_artifact_and_verifier_files(self.files)
        self.assertEqual(set(artifact), {"diff.patch", "check_output.log"})
        self.assertEqual(set(verifier), {"verifier.json"})

    def test_grade_json_is_also_classified_as_verifier(self):
        files = dict(self.files, **{"grade.json": '{"result":"fail"}'})
        _, verifier = render.split_artifact_and_verifier_files(files)
        self.assertIn("grade.json", verifier)

    def test_three_hashes_are_present_and_stable(self):
        hashes = render.source_hashes(self.files, "<div>receipt</div>")
        self.assertEqual(set(hashes), {"artifact_sha256", "verifier_sha256", "receipt_sha256"})
        again = render.source_hashes(self.files, "<div>receipt</div>")
        self.assertEqual(hashes, again)

    def test_receipt_hash_changes_when_receipt_html_changes(self):
        a = render.source_hashes(self.files, "<div>v1</div>")
        b = render.source_hashes(self.files, "<div>v2</div>")
        self.assertNotEqual(a["receipt_sha256"], b["receipt_sha256"])
        self.assertEqual(a["artifact_sha256"], b["artifact_sha256"])

    def test_artifact_hash_changes_when_a_file_changes(self):
        a = render.source_hashes(self.files, "<div>r</div>")
        changed = dict(self.files, **{"diff.patch": "different diff"})
        b = render.source_hashes(changed, "<div>r</div>")
        self.assertNotEqual(a["artifact_sha256"], b["artifact_sha256"])
        self.assertEqual(a["verifier_sha256"], b["verifier_sha256"])


if __name__ == "__main__":
    unittest.main()
