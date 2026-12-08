#!/usr/bin/env python3
"""Hermetic fixtures for the existing site's local-preview link contract."""
import importlib.util
import ast
import json
from pathlib import Path
import tempfile
import subprocess
import sys
import unittest

# Isolated mode omits the script's directory, where the local fixtures live.
sys.path.insert(0, str(Path(__file__).resolve().parent))

import test_site_content
import test_reference_inventory
import test_reference_quality
import test_site_styles
import test_site_screenshots
import test_gallery_frontmatter


def load_tests(loader, suite, pattern):
    suite.addTests(loader.loadTestsFromModule(test_site_content))
    suite.addTests(loader.loadTestsFromModule(test_reference_inventory))
    suite.addTests(loader.loadTestsFromModule(test_reference_quality))
    suite.addTests(loader.loadTestsFromModule(test_site_styles))
    suite.addTests(loader.loadTestsFromModule(test_site_screenshots))
    suite.addTests(loader.loadTestsFromModule(test_gallery_frontmatter))
    return suite

spec = importlib.util.spec_from_file_location("verify_site", Path(__file__).with_name("verify-site.py"))
verify_site = importlib.util.module_from_spec(spec)
spec.loader.exec_module(verify_site)


class SiteLaunchCTATests(unittest.TestCase):
    pre = '<a class="btn small" href="https://commandem.ai/discord">Join the Discord</a>'
    live = ('<a class="small btn" href="' +
            verify_site.PUBLIC_SITE_TOKENS["__DOWNLOAD_URL__"] + '">Download</a>')

    def test_rejects_mixed_navigation_ctas_in_a_built_page(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "index.html").write_text(f"<nav>{self.pre}</nav>")
            (root / "reference.html").write_text(f"<nav>{self.pre}{self.live}</nav>")
            self.assertEqual(verify_site.launch_cta_errors(root), [
                "reference.html: navigation contains both PRE and LIVE launch buttons",
            ])

    def test_each_built_variant_can_link_to_discord_elsewhere(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "pre.html").write_text(f"<nav>{self.pre}</nav>")
            (root / "live.html").write_text(f"<nav>{self.live}</nav><main>{self.pre}</main>")
            self.assertEqual(verify_site.launch_cta_errors(root), [])

    def test_each_authored_page_renders_separate_launch_variants(self):
        for live in (False, True):
            with self.subTest(live=live), tempfile.TemporaryDirectory() as folder:
                root = Path(folder)
                for name in verify_site.pages(verify_site.ROOT):
                    source = verify_site.ROOT / "gallery" / name
                    built = verify_site.apply_launch_state(source.read_text(), live=live)
                    for token, value in verify_site.PUBLIC_SITE_TOKENS.items():
                        built = built.replace(token, value)
                    (root / name).write_text(built)
                self.assertEqual(verify_site.launch_cta_errors(root), [])


class SiteReferencesTests(unittest.TestCase):
    def test_code_samples_require_shared_controls_not_inline_code(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            page = root / "docs.html"
            page.write_text('<p><code>inline</code></p>')
            self.assertEqual(verify_site.code_copy_errors(root), [])
            page.write_text('<pre>\n<code>sample</code>\n</pre><p><code>inline</code></p>')
            self.assertEqual(verify_site.code_copy_errors(root),
                             ['docs.html: code samples missing shared copy controls'])
            for url in ('./site.js', './site.js?v=fixture'):
                page.write_text('<script defer src="' + url + '"></script><pre><code>sample</code></pre>')
                self.assertEqual(verify_site.code_copy_errors(root), [])
            page.write_text('<script src="https://example.invalid/site.js"></script><pre><code>sample</code></pre>')
            self.assertTrue(verify_site.code_copy_errors(root))

    def test_storefront_description_must_be_sentence_case_with_terminal_punctuation(self):
        # Owner polish review (2026-10-21): a fix that only touches the
        # SOURCE transform (build-gallery.py / storefront.html's JS) is not
        # proof the BUILT output changed -- a stale dist/storefront.json or
        # a renderer reading a different field would pass review and still
        # ship a lowercase, periodless card. Assert the real built artifact.
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "storefront.json").write_text(json.dumps({"artifacts": [
                {"kind": "recipe", "name": "app-api", "description": "a backend API service."},
            ]}))
            errors = verify_site.storefront_errors(root)
            self.assertEqual(len(errors), 1)
            self.assertIn("does not start with an uppercase letter", errors[0])

            (root / "storefront.json").write_text(json.dumps({"artifacts": [
                {"kind": "recipe", "name": "app-api", "description": "A backend API service"},
            ]}))
            errors = verify_site.storefront_errors(root)
            self.assertEqual(len(errors), 1)
            self.assertIn("does not end with sentence punctuation", errors[0])

            (root / "storefront.json").write_text(json.dumps({"artifacts": [
                {"kind": "recipe", "name": "app-api", "description": "A backend API service."},
                {"kind": "plugin", "name": "commandem-push-branch", "description": "Push the current branch to origin."},
                {"kind": "skill", "name": "no-desc"},
            ]}))
            self.assertEqual(verify_site.storefront_errors(root), [])

    def test_storefront_html_must_not_contain_an_em_dash(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "storefront.html").write_text("<p>Preview before you install — 38 items.</p>")
            errors = verify_site.storefront_errors(root)
            self.assertEqual(len(errors), 1)
            self.assertIn("em dash", errors[0])
            (root / "storefront.html").write_text("<p>Preview before you install. 38 items.</p>")
            self.assertEqual(verify_site.storefront_errors(root), [])

    def test_workspace_recipe_category_matches_existing_starter_families(self):
        # Importing the builder would write dist. Execute only its production
        # category function, not a second copy of the classifier.
        source = Path(__file__).with_name("build-gallery.py").read_text()
        category = next(node for node in ast.parse(source).body
                        if isinstance(node, ast.FunctionDef) and node.name == "category")
        namespace = {}
        exec(compile(ast.Module(body=[category], type_ignores=[]), "build-gallery.py", "exec"), namespace)
        for name in ("workspace-documents", "workspace-simple", "workspace-blank",
                     "site-blog", "app-cli", "research-repro"):
            self.assertEqual(namespace["category"](name), "starter")
        for name in ("write-tests", "workspace", "workspaces-documents", "review-diff"):
            self.assertEqual(namespace["category"](name), "analysis")

    def test_shared_browser_controls_have_real_failure_controls(self):
        subprocess.run(["node", str(Path(__file__).with_name("test_site_controls.cjs"))], check=True)
        subprocess.run(["node", str(Path(__file__).with_name("test_reference_search.cjs"))], check=True)

    def test_same_and_cross_page_fragments_are_checked(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "index.html").write_text('<a href="./docs.html#start">Docs</a><a href="#home">Home</a><h1 id="home">Home</h1>')
            (root / "docs.html").write_text('<h1 id="start">Start</h1><a href="./index.html#home">Home</a>')
            self.assertEqual(verify_site.reference_errors(root), [])
            (root / "docs.html").write_text('<h1 id="different">Start</h1>')
            self.assertEqual(verify_site.reference_errors(root), ['index.html: missing local fragment ./docs.html#start'])

    def test_missing_files_and_local_fragments_fail(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "index.html").write_text('<a href="missing.html">Missing</a><a href="#missing">Missing section</a>')
            errors = verify_site.reference_errors(root)
            self.assertIn('index.html: broken local reference missing.html', errors)
            self.assertIn('index.html: missing local fragment #missing', errors)

    def test_root_home_and_encoded_fragment_resolve(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "index.html").write_text('<h1 id="hello-world">Home</h1><a href="/?view=docs#hello%2Dworld">Home</a>')
            self.assertEqual(verify_site.reference_errors(root), [])

    def test_clean_route_needs_a_published_page(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "docs.html").write_text('<h1 id="start">Docs</h1>')
            (root / "index.html").write_text(
                '<a href="./docs#start">Docs</a><a href="./missing">Missing</a>')
            self.assertEqual(verify_site.reference_errors(root), ['index.html: broken local reference ./missing'])

    def test_remote_refs_do_not_contact_the_network(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "index.html").write_text('<a href="https://example.invalid/#unknown">Remote</a><a href="mailto:help@example.invalid">Mail</a>')
            self.assertEqual(verify_site.reference_errors(root), [])

    def test_cache_freshness_accepts_the_real_built_headers(self):
        # The actual generated contract (base rules + appended clean routes)
        # must satisfy its own gate.
        from site_content import clean_route_headers
        base = (verify_site.ROOT / "gallery" / "_headers").read_text()
        built = base + clean_route_headers(verify_site.ROOT)
        self.assertEqual(verify_site.cache_freshness_errors(built), [])

    def test_cache_freshness_catches_the_original_mismatch_and_the_conflict_trap(self):
        # NEGATIVE CONTROLS -- the gate must be seen RED. (1) a clean route with
        # no max-age is the ORIGINAL bug; (2) a max-age on the broad /* glob is
        # the conflicting-policy trap (Cloudflare concatenates matching rules).
        broken = (
            "/*\n"
            "  Cache-Control: public, max-age=3600, no-transform\n"   # conflict trap
            "/shots/*\n"
            "  Cache-Control: public, max-age=3600, must-revalidate\n"
            # deliberately no clean-route rules at all -> every route is bare
        )
        errors = verify_site.cache_freshness_errors(broken)
        self.assertTrue(any("broad /* rule must not set max-age" in e for e in errors))
        self.assertTrue(any("/privacy" in e and "freshness" in e for e in errors))

    def test_parse_headers_ignores_comments_and_groups_by_pattern(self):
        rules = verify_site.parse_headers(
            "# comment\n/*\n  Cache-Control: public, no-transform\n/privacy\n  Cache-Control: public, max-age=0, must-revalidate\n")
        self.assertEqual(rules["/*"]["Cache-Control"], "public, no-transform")
        self.assertIn("max-age=0", rules["/privacy"]["Cache-Control"])


if __name__ == "__main__":
    unittest.main()
