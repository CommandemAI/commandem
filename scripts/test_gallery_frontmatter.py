"""The gallery's `.md` frontmatter parser (build-gallery.py), tested without
importing the whole side-effecting script (it reads dist/recipes.json and
writes files at module scope). Instead this pulls just the needed top-level
defs/assigns out of its AST and execs them in isolation -- the same
technique test_verify_site.py's test_workspace_recipe_category_matches_
existing_starter_families already uses for `category`, generalized here to
the frontmatter parser (which needs a couple of module-level regexes plus a
helper alongside it).

F4 (docs/design-agent-builder.md section 9, D1 table): recipes accept a
`--- YAML ---` frontmatter block alongside the existing `+++ TOML +++`.
Python has no stdlib YAML and this repo's tooling has no dependency-install
step, so the YAML side here is a DELIBERATELY NARROW subset (see the long
comment at the top of build-gallery.py for why that is the safer choice over
either requiring PyYAML or refusing YAML for community recipes outright).
"""
import ast
from pathlib import Path
import re
import tomllib
import unittest

_GALLERY_SOURCE = Path(__file__).with_name("build-gallery.py").read_text()
_GALLERY_NAMES = (
    "FM_RE", "YAML_FM_RE", "DESC_RE", "_YAML_SCALAR_AMBIGUOUS", "_YAML_NUMERIC",
    "_yaml_scalar", "_parse_yaml_frontmatter", "category", "parse_recipe_md",
)


def _load_gallery(*names):
    tree = ast.parse(_GALLERY_SOURCE)
    wanted = set(names)
    selected = []
    for node in tree.body:
        target_names = set()
        if isinstance(node, ast.FunctionDef):
            target_names = {node.name}
        elif isinstance(node, ast.Assign):
            target_names = {t.id for t in node.targets if isinstance(t, ast.Name)}
        if target_names & wanted:
            selected.append(node)
    missing = wanted - {n for node in selected for n in (
        [node.name] if isinstance(node, ast.FunctionDef)
        else [t.id for t in node.targets if isinstance(t, ast.Name)]
    )}
    if missing:
        raise AssertionError("build-gallery.py no longer defines: %s" % sorted(missing))
    namespace = {"re": re, "tomllib": tomllib}
    # A distinct synthetic filename (never a real path) keeps a later
    # traceback formatter from trying to map line numbers back onto the
    # real build-gallery.py on disk, which they do not correspond to.
    exec(compile(ast.Module(body=selected, type_ignores=[]), "<build-gallery-frontmatter>", "exec"), namespace)
    return namespace


class GalleryFrontmatterTests(unittest.TestCase):
    def setUp(self):
        ns = _load_gallery(*_GALLERY_NAMES)
        self.parse_recipe_md = ns["parse_recipe_md"]

    def test_yaml_and_toml_frontmatter_produce_the_same_facets(self):
        toml_raw = ('+++\ntags = ["a", "b"]\nstack = "go"\nlevel = "advanced"\n+++\n'
                     '<!-- desc here -->\nBody {{project}}.\n')
        yaml_raw = ('---\ntags: [a, b]\nstack: go\nlevel: advanced\n---\n'
                     '<!-- desc here -->\nBody {{project}}.\n')
        t = self.parse_recipe_md("x", toml_raw)
        y = self.parse_recipe_md("x", yaml_raw)
        self.assertEqual(t["tags"], y["tags"])
        self.assertEqual(t["stack"], y["stack"])
        self.assertEqual(t["level"], y["level"])
        self.assertEqual(t["description"], y["description"])
        self.assertEqual(t["template"], y["template"])
        self.assertNotIn("---", y["template"])

    def test_yaml_block_sequence_tags_also_parse(self):
        raw = "---\ntags:\n  - a\n  - b\nstack: go\n---\nBody.\n"
        r = self.parse_recipe_md("x", raw)
        self.assertEqual(r["tags"], ["a", "b"])
        self.assertEqual(r["stack"], "go")

    def test_absent_frontmatter_is_back_compatible(self):
        r = self.parse_recipe_md("x", "<!-- d -->\nBody.\n")
        self.assertEqual(r.get("description"), "d")
        self.assertNotIn("tags", r)
        self.assertNotIn("stack", r)

    def test_malformed_yaml_is_non_fatal_and_still_stripped(self):
        # An unterminated flow sequence: the narrow parser cannot make sense
        # of it, but the delimiter SPAN is still found and stripped (the
        # structural safety net this module's docstring describes), so the
        # block never leaks into the rendered template.
        raw = "---\ntags: [a, b\n---\nBody.\n"
        r = self.parse_recipe_md("x", raw)
        self.assertNotIn("tags", r)
        self.assertNotIn("---", r["template"])
        self.assertTrue(r["template"].startswith("Body"))

    def test_bare_no_is_not_silently_read_as_the_string_no(self):
        # Mirrors the Go side's Norway-problem refusal: a bare `no` must not
        # become the literal facet value "no".
        raw = "---\nstack: no\n---\nBody.\n"
        r = self.parse_recipe_md("x", raw)
        self.assertNotIn("stack", r)

    def test_quoted_no_is_accepted_as_the_literal_string(self):
        raw = '---\nstack: "no"\n---\nBody.\n'
        r = self.parse_recipe_md("x", raw)
        self.assertEqual(r["stack"], "no")

    def test_a_document_opening_with_one_unmatched_dash_line_is_not_misparsed(self):
        # The markdown-horizontal-rule collision this format inherits from
        # Jekyll/Hugo: a single leading `---` with no matching closing line
        # must not swallow the rest of the document as "frontmatter".
        raw = "---\n\n# A heading\n\nSome prose that never repeats the rule.\n"
        r = self.parse_recipe_md("x", raw)
        self.assertNotIn("tags", r)
        self.assertIn("A heading", r["template"])

    def test_title_facet_parses_from_both_encodings(self):
        # The storefront preview's human-title field (docs/design-marketplace-
        # preview.md): a community recipe's `title` facet must parse the same
        # way as every other facet, in either frontmatter encoding.
        toml_raw = '+++\ntitle = "My Nice Title"\ntags = ["a"]\n+++\nBody.\n'
        yaml_raw = "---\ntitle: My Nice Title\ntags: [a]\n---\nBody.\n"
        t = self.parse_recipe_md("x", toml_raw)
        y = self.parse_recipe_md("x", yaml_raw)
        self.assertEqual(t["title"], "My Nice Title")
        self.assertEqual(y["title"], "My Nice Title")

    def test_absent_title_is_not_set(self):
        r = self.parse_recipe_md("x", "+++\ntags = [\"a\"]\n+++\nBody.\n")
        self.assertNotIn("title", r)

    def test_toml_is_tried_before_yaml_and_each_delimiter_is_exclusive(self):
        # A +++ document is never misrouted into the YAML branch (and the
        # reverse): the two regexes are mutually exclusive at \A, same as
        # the Go side's Peel.
        raw = "+++\nstack = \"go\"\n+++\nBody.\n"
        r = self.parse_recipe_md("x", raw)
        self.assertEqual(r["stack"], "go")

    def test_example_plugin_install_is_a_working_command(self):
        # Example plugins are not in the registry: `plugins install <name>`
        # 404s. The emitted command must be the README's copy + chmod.
        cmd = _load_gallery("example_plugin_install")["example_plugin_install"]("commandem-push-branch")
        self.assertNotIn("plugins install", cmd)
        self.assertEqual(
            cmd,
            "cp examples/plugins/commandem-push-branch ~/.config/commandem/plugins/commandem-push-branch"
            " && chmod +x ~/.config/commandem/plugins/commandem-push-branch",
        )
        self.assertTrue((Path(__file__).parent.parent / "examples" / "plugins" / "commandem-push-branch").is_file())


if __name__ == "__main__":
    unittest.main()
