#!/usr/bin/env python3
"""Tests for plan_layout_check.py: a good layout passes, each measured defect fails, a non-Plan dump is invalid."""
import os, subprocess, sys, tempfile, unittest
HERE = os.path.dirname(os.path.abspath(__file__))
GOOD = """WINDOW 0,30,1024,680
[AXWindow] id=main title=Commandem frame=0,30,1024,680
 [AXToolbar] id= title= frame=0,30,1024,40
    [AXTextField] id=plan.header.search title= frame=357,90,95,16
    [AXStaticText] id= title= desc= val=Resources frame=333,120,73,13
    [AXButton] id=operation.preview title= frame=869,650,135,24
"""
def run(text):
    with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False) as f:
        f.write(text)
    try:
        return subprocess.run([sys.executable, "-I", os.path.join(HERE, "plan_layout_check.py"), f.name], capture_output=True, text=True).returncode
    finally:
        os.unlink(f.name)
class T(unittest.TestCase):
    def test_good(self): self.assertEqual(run(GOOD), 0)
    def test_header_above_toolbar(self): self.assertEqual(run(GOOD.replace("357,90,", "357,8,")), 1)
    def test_strip_in_toolbar_band(self): self.assertEqual(run(GOOD.replace("333,120,", "333,46,")), 1)
    def test_footer_below_window(self): self.assertEqual(run(GOOD.replace("869,650,", "869,809,")), 1)
    def test_not_plan(self): self.assertEqual(run(GOOD.replace("id=plan.header.search", "id=other")), 2)
if __name__ == "__main__":
    unittest.main()
