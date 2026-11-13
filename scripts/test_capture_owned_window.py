import importlib.util
from pathlib import Path
import unittest
s = importlib.util.spec_from_file_location("capture_owned_window", Path(__file__).with_name("capture_owned_window.py"))
m = importlib.util.module_from_spec(s); s.loader.exec_module(m)
class OwnershipTests(unittest.TestCase):
    def row(self):
        return {"kCGWindowNumber": 7, "kCGWindowOwnerPID": 12, "kCGWindowIsOnscreen": True,
                "kCGWindowAlpha": 1, "kCGWindowBounds": {"X": 30, "Y": 40, "Width": 1500, "Height": 900}}
    def testExactOwnedVisibleWindow(self):
        self.assertEqual(m.owned_window([self.row()], 12, 7)["Height"], 900)
    def testWrongOwnerHiddenAndTransparentRefuse(self):
        for key,value in [("kCGWindowOwnerPID", 13), ("kCGWindowIsOnscreen", False), ("kCGWindowAlpha", 0)]:
            row=self.row(); row[key]=value
            with self.assertRaises(ValueError): m.owned_window([row], 12, 7)
    def testAmbiguousOrAbsentWindowRefuses(self):
        for rows in ([], [self.row(),self.row()]):
            with self.assertRaises(ValueError): m.owned_window(rows, 12, 7)
    def testInvalidBoundsRefuse(self):
        for value in (0, -1, float('nan'), float('inf')):
            row=self.row(); row['kCGWindowBounds']['Width']=value
            with self.assertRaises(ValueError): m.owned_window([row], 12, 7)
if __name__ == '__main__': unittest.main()
