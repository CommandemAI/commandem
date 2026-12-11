"""The LIVE variant of the site, built in a temp dir without flipping the flag.

scripts/site_content.py PUBLIC_RELEASE_LIVE stays False until release day. This
test renders every page with the launch markers resolved as LIVE (the same
functions scripts/build-gallery.py uses) into a temporary directory and checks
what a flip would publish, so `make site-verify` sees the LIVE state while the
committed flag is untouched. It passes whichever way the committed flag is set.
"""
import json
from pathlib import Path
import re
import shutil
import tempfile
import unittest

import site_content as content

ROOT = Path(__file__).resolve().parents[1]
DIGEST = "a" * 64
GOOD_API = json.dumps({"prerelease": False, "draft": False, "assets": [
    {"name": "Commandem-1.0.0-beta.2-b11350-macos-arm64.dmg"},
    {"name": "Commandem-1.0.0-beta.2-b11350-macos-arm64.zip"},
    {"name": "SHA256SUMS.txt"}]}).encode()


def good_fetch(url):
    return (200, GOOD_API) if url == content.RELEASE_API_URL else (200, b"")


def render_live(root, out, pages):
    """What build-gallery.py writes for a LIVE build, minus assets and minification."""
    for name in pages:
        html = content.apply_launch_state((root / "gallery" / name).read_text(), live=True)
        for token, value in content.PUBLIC_SITE_TOKENS.items():
            html = html.replace(token, value)
        (out / name).write_text(content.clean_links(html))


class LiveVariantTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="cm-live-")
        self.addCleanup(self.tmp.cleanup)
        self.out = Path(self.tmp.name) / "dist"
        self.out.mkdir()
        self.pages = content.pages(ROOT)
        render_live(ROOT, self.out, self.pages)

    def text(self, name):
        return (self.out / name).read_text()

    def test_live_pages_have_no_launch_markers_or_prelaunch_copy(self):
        for name in self.pages:
            html = self.text(name)
            self.assertNotIn("<!--LAUNCH", html, name)
            self.assertNotIn("Public beta coming", html, name)
        self.assertIn("Download the beta for Mac (Apple silicon)", self.text("index.html"))

    def test_live_pages_resolve_every_public_token(self):
        for name in self.pages:
            html = self.text(name)
            for token in content.PUBLIC_SITE_TOKENS:
                self.assertNotIn(token, html, name)
            # Only the release-day digest placeholders and the build-time data
            # tokens (replaced by build-gallery.py, not by a flip) may remain.
            left = set(re.findall(r"__[A-Z0-9_]+__", html)) - {
                "__RELEASE_SHA256_DESKTOP__", "__RELEASE_SHA256_CLI__", "__STOREFRONT_JSON__", "__REGISTRY_URL__"}
            self.assertFalse(left, "%s leaves %s" % (name, sorted(left)))

    def test_live_download_links_point_into_the_public_repo(self):
        home = self.text("index.html")
        self.assertIn(content.PUBLIC_SITE_TOKENS["__DOWNLOAD_URL__"], home)
        self.assertIn(content.PUBLIC_REPO_URL, home)

    def test_live_internal_links_resolve_to_built_pages(self):
        routes = {content.clean_route(n) for n in self.pages} | {"/journal", "/discord"}
        for name in self.pages:
            for href in re.findall(r'href="(/[a-z0-9-]*)(?:#[^"]*)?"', self.text(name)):
                if href == "/" or href in routes:
                    continue
                self.assertTrue((ROOT / "gallery" / href.lstrip("/")).exists()
                                or (ROOT / "gallery" / (href.lstrip("/") + ".html")).exists()
                                or href in ("/shots", "/papers"), "%s links to missing %s" % (name, href))

    def gallery_copy(self):
        root = Path(self.tmp.name) / "root"
        (root / "gallery").mkdir(parents=True)
        for src in (ROOT / "gallery").glob("*.html"):
            shutil.copy(src, root / "gallery" / src.name)
        shutil.copy(ROOT / "gallery/journal.json", root / "gallery/journal.json")
        return root

    def test_live_gate_is_red_while_digest_placeholders_remain(self):
        # the gate must refuse the flip while any digest placeholder remains;
        # the release filled them (2026-12-10), so plant one back to keep this red
        root = self.gallery_copy()
        page = root / "gallery" / "releases.html"
        page.write_text(page.read_text() + "\n__RELEASE_SHA256_DESKTOP__\n")
        with self.assertRaises(ValueError) as caught:
            content.live_gate(root, good_fetch)
        self.assertIn("SHA-256 placeholder", str(caught.exception))

    def test_live_gate_goes_green_once_digests_are_in_and_red_without_the_zip(self):
        root = self.gallery_copy()
        for page in (root / "gallery").glob("*.html"):
            page.write_text(page.read_text().replace("__RELEASE_SHA256_DESKTOP__", DIGEST)
                            .replace("__RELEASE_SHA256_CLI__", DIGEST))
        content.live_gate(root, good_fetch)  # does not raise
        with self.assertRaises(ValueError):
            content.live_gate(root, lambda url: (404, b""))


if __name__ == "__main__":
    unittest.main()
