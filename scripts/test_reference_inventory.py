import copy
import json
from pathlib import Path
import unittest
from unittest.mock import patch
from reference_inventory import inventory, enum_cases, coverage_errors
from verify_reference import reference_errors

ROOT = Path(__file__).resolve().parent.parent


class ReferenceTests(unittest.TestCase):
    def setUp(self):
        self.current = inventory(ROOT)
        self.reviewed = json.loads((ROOT / "gallery/reference-coverage.json").read_text())

    def test_reviewed_declarations_match(self):
        self.assertEqual(coverage_errors(self.current, self.reviewed), [])
        self.assertEqual(reference_errors(ROOT), [])

    def test_real_new_registry_entry_fails_coverage(self):
        original = Path.read_text
        def changed(path, *args, **kwargs):
            text = original(path, *args, **kwargs)
            if path.name == "ProductLanguage.swift":
                text = text.replace("case commandCenter", "case undocumentedFeature\n    case commandCenter", 1)
            return text
        with patch.object(Path, "read_text", changed):
            changed_inventory = inventory(ROOT)
        self.assertIn("workspace:undocumentedFeature", changed_inventory)
        self.assertIn("undocumented app surface: workspace:undocumentedFeature", coverage_errors(changed_inventory, self.reviewed))

    def test_removed_or_changed_feature_refused(self):
        key = next(iter(self.current))
        changed = copy.deepcopy(self.current)
        changed.pop(key)
        self.assertIn("removed app surface still documented: " + key, coverage_errors(changed, self.reviewed))
        changed = copy.deepcopy(self.current)
        changed[key]["key"] += " changed"
        self.assertIn("app surface evidence changed: " + key, coverage_errors(changed, self.reviewed))

    def test_invalid_or_missing_target_refused(self):
        key = next(iter(self.current))
        self.reviewed["surfaces"][key]["target"] = "../../private.html"
        self.assertIn("invalid documentation target: " + key, coverage_errors(self.current, self.reviewed))
        original = Path.read_text
        def changed(path, *args, **kwargs):
            text = original(path, *args, **kwargs)
            if path.name == "reference-coverage.json":
                data = json.loads(text)
                data["surfaces"][key]["target"] = "reference-settings.html#does-not-exist"
                return json.dumps(data)
            return text
        with patch.object(Path, "read_text", changed):
            self.assertTrue(any("target missing" in error for error in reference_errors(ROOT)))

    def test_unsupported_enum_or_duplicates_refused(self):
        for source in ('enum Example: String { case x(Int) }', 'enum Example: String { case x, x }', 'enum Example: String {}'):
            with self.assertRaises(ValueError):
                enum_cases(source, "Example")
        self.assertEqual(enum_cases('enum Example: String { case first, second\n var title: String { "ignored" } }', "Example"), ["first", "second"])

    def test_secret_values_and_dynamic_labels_are_not_inventory_inputs(self):
        serialized = json.dumps(self.current)
        self.assertNotIn("\\(", serialized)
        self.assertTrue(all(v["source"].startswith("menubar/Sources/") for v in self.current.values()))

    def test_duplicate_target_anchors_fail(self):
        original = Path.read_text
        def changed(path, *args, **kwargs):
            text = original(path, *args, **kwargs)
            return text + '<h2 id="chat">duplicate</h2>' if path.name == "reference-project.html" else text
        with patch.object(Path, "read_text", changed):
            self.assertIn("duplicate reference anchors: reference-project.html", reference_errors(ROOT))


if __name__ == "__main__":
    unittest.main()
