import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import evidence_copy  # noqa: E402


def write(path, data=b"x"):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as f:
        f.write(data)


class EvidenceCopyTests(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp(prefix="evcopy.")
        self.src = os.path.join(self.d, "run")
        self.dst = os.path.join(self.d, "saved")
        write(os.path.join(self.src, "report.md"), b"proof")
        write(os.path.join(self.src, "logs", "run.log"), b"log")

    def tree(self):
        out = []
        for root, dirs, files in os.walk(self.dst):
            out += [os.path.join(root, n) for n in dirs + files]
        return out

    def test_build_products_never_saved(self):
        bad = ["SourcePackages/repositories/a/pack", ".build/debug/x", "DerivedData/Build/y",
               "ios/Pods/Pods.xcodeproj/p", "web/node_modules/m/i.js", "android/.gradle/c",
               "Foo.app/Contents/MacOS/Foo", "Foo.xcarchive/Info.plist"]
        for b in bad:
            write(os.path.join(self.src, b))
        evidence_copy.copy_evidence(self.src, self.dst)
        names = {n for p in self.tree() for n in p.split(os.sep)}
        for forbidden in ["SourcePackages", ".build", "DerivedData", "Pods", "node_modules", ".gradle", "Foo.app", "Foo.xcarchive"]:
            self.assertNotIn(forbidden, names)
        self.assertTrue(os.path.exists(os.path.join(self.dst, "report.md")))
        self.assertTrue(os.path.exists(os.path.join(self.dst, "logs", "run.log")))
        note = open(os.path.join(self.dst, evidence_copy.NOTE)).read()
        self.assertIn("SourcePackages", note)

    def test_cap_is_visible(self):
        write(os.path.join(self.src, "big.bin"), b"y" * 2048)
        total, _, capped = evidence_copy.copy_evidence(self.src, self.dst, 1024)
        self.assertIn("big.bin", capped)
        self.assertFalse(os.path.exists(os.path.join(self.dst, "big.bin")))
        self.assertIn("big.bin", open(os.path.join(self.dst, evidence_copy.NOTE)).read())

    def test_xctest_bundle_excluded_without_losing_proof_or_history(self):
        bundle = "tests/CommandemTests.xctest"
        binary = bundle + "/Contents/MacOS/CommandemTests"
        write(os.path.join(self.src, binary), b"compiled-test" * 1024)
        proof = {
            "report.md": b"proof",
            "logs/run.log": b"log",
            "tests/results.xcresult/Info.plist": b"test results",
            "tests/CommandemTests.xctest.log": b"test log",
            "tests/fixture.xctest": b"regular file, not a bundle",
        }
        for name, data in proof.items():
            write(os.path.join(self.src, name), data)
        historical = "previous/CommandemTests.xctest/Contents/MacOS/CommandemTests"
        write(os.path.join(self.dst, historical), b"historical evidence")

        total, skipped, capped = evidence_copy.copy_evidence(
            self.src, self.dst, max_bytes=sum(map(len, proof.values())))

        self.assertEqual(skipped, [bundle])
        self.assertEqual(capped, [])
        self.assertEqual(total, sum(map(len, proof.values())))
        self.assertFalse(os.path.exists(os.path.join(self.dst, bundle)))
        for name, data in proof.items():
            with open(os.path.join(self.dst, name), "rb") as f:
                self.assertEqual(f.read(), data)
        with open(os.path.join(self.dst, evidence_copy.NOTE)) as f:
            self.assertIn(bundle, f.read())
        with open(os.path.join(self.src, binary), "rb") as f:
            self.assertEqual(f.read(), b"compiled-test" * 1024)
        with open(os.path.join(self.dst, historical), "rb") as f:
            self.assertEqual(f.read(), b"historical evidence")

    def test_clean_run_has_no_note(self):
        evidence_copy.copy_evidence(self.src, self.dst)
        self.assertFalse(os.path.exists(os.path.join(self.dst, evidence_copy.NOTE)))


if __name__ == "__main__":
    unittest.main()
