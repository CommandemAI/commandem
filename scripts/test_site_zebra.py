"""Long tables get faint alternating rows in both stylesheet layers."""
from pathlib import Path
import re
import unittest

GALLERY = Path(__file__).resolve().parent.parent / "gallery"
RULE = re.compile(r"main tbody tr:nth-child\(even\)\{background:color-mix\(in srgb,var\(--fg\) ([345])%,transparent\)\}")


class ZebraTests(unittest.TestCase):
    def test_both_layers_stripe_even_body_rows_subtly(self):
        for name in ("site.css", "content.css"):
            self.assertRegex((GALLERY / name).read_text(), RULE, name)


if __name__ == "__main__":
    unittest.main()
