import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import play_screenshots as ps

XML = '''<hierarchy><node text="" content-desc="Chat" clickable="true" class="android.widget.Button" bounds="[900,100][1000,200]"/>
<node text="Approvals" content-desc="" clickable="true" class="x" bounds="[300,1800][500,1900]"/>
<node text="" content-desc="" clickable="true" class="x" bounds="[0,400][1080,560]"/>
<node text="" content-desc="" clickable="true" class="x" bounds="[0,100][1080,200]"/></hierarchy>'''


class PlanTest(unittest.TestCase):
    def test_dry_run_plan_needs_no_emulator(self):
        a = ps.parse_args(["--sets", "phone", "--dry-run", "--out", "/tmp/x"])
        steps = "\n".join(ps.plan(a))
        self.assertIn("cmdshot-phone 1080x1920", steps)
        self.assertIn("01-chat-dark.png", steps)
        self.assertIn("08-roadmap-light.png", steps)
        self.assertIn("-no-window -no-audio -no-boot-anim", steps)
        import contextlib, io
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(ps.main(["--sets", "phone", "--dry-run", "--out", "/tmp/x"]), 0)

    def test_set_resolutions_are_exact_play_ratios(self):
        want = {"phone": (9, 16), "tablet-7": (9, 16), "tablet-10": (16, 9), "foldable-unfolded-1x1": (1, 1),
                "foldable-unfolded-4x3": (4, 3), "foldable-folded-10x16": (10, 16)}
        for name, (rw, rh) in want.items():
            _, w, h, _ = ps.SETS[name]
            self.assertEqual(w * rh, h * rw, name)

    def test_unknown_set_is_refused(self):
        with self.assertRaises(SystemExit):
            ps.parse_args(["--sets", "watch"])


class SelectorTest(unittest.TestCase):
    def test_find_by_desc_and_text_not_coordinates(self):
        ns = ps.parse_nodes(XML)
        self.assertEqual(ps.center(ps.find_node(ns, desc="Chat")["bounds"]), (950, 150))
        self.assertEqual(ps.center(ps.find_node(ns, text="approvals")["bounds"]), (400, 1850))
        self.assertIsNone(ps.find_node(ns, text="Roadmap"))

    def test_first_list_row_skips_the_app_bar(self):
        ns = ps.parse_nodes(XML)
        row = ps.first_list_row(ns, 1920)
        self.assertEqual(row["bounds"], (0, 400, 1080, 560))

    def test_project_rows_use_content_description(self):
        xml = '<hierarchy><node text="" content-desc="aurora-api. 2 failing" clickable="false" class="x" bounds="[0,538][1080,737]"/>' \
              '<node text="" content-desc="Open roadmap" clickable="true" class="x" bounds="[566,276][692,402]"/></hierarchy>'
        rows = ps.project_rows(ps.parse_nodes(xml), 1080, 1920)
        self.assertEqual([r["desc"] for r in rows], ["aurora-api. 2 failing"])

    def test_avd_wants_pin_resolution(self):
        w = ps.avd_config_wants("tablet-10")
        self.assertEqual((w["hw.lcd.width"], w["hw.lcd.height"]), ("2560", "1440"))


if __name__ == "__main__":
    unittest.main()
