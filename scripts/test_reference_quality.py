"""Hermetic RED controls for authored examples, visuals and promised links."""
import json
from pathlib import Path
import tempfile
import unittest

from reference_quality import CHAPTERS, SEE_ALSO, quality_errors


EXAMPLE = '''<section data-reference-example data-example-effect="read-only">
<h3>Inspect an installed command</h3><p>Use the locally installed CLI to inspect
the syntax before acting. This does not start a model or edit project files.</p>
<pre><code>commandem man --help</code></pre><p><strong>Expected result:</strong>
The installed command's help lists available arguments without starting work.</p>
</section>'''
VISUAL = '''<figure><ol role="list" aria-label="Review before acting">
<li><strong>Inspect scope</strong><p>Choose the intended project and source evidence.</p></li>
<li><strong>Review the action</strong><p>Confirm effects before authorizing execution.</p></li>
</ol><figcaption>Scope and action are separate decisions; inspection does not
authorize a provider call or modification.</figcaption></figure>'''


class ReferenceQualityTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.folder = Path(self.directory.name)
        for name in CHAPTERS:
            count = 10 if name == "reference-cli.html" else 2
            self.write(name, '<article>' + EXAMPLE * count + VISUAL + '</article>')
        self.write("reference-settings.html", self.read("reference-settings.html") +
                   '<h2 id="keyboard">Keyboard</h2><p>See <a href="./reference-navigation.html#shortcuts">the shortcut reference</a>.</p>')
        self.write("reference-context.html", self.read("reference-context.html") +
                   '<section><h2 id="history">Provider history</h2><p>Consult the <a href="./capabilities.html#matrix">provider capability table</a>.</p></section>')
        names = set(SEE_ALSO) | {name for targets in SEE_ALSO.values() for name in targets}
        verbs, commands, rows = [], [], []
        for name in sorted(names):
            summary = "Inspect this locally reviewed command."
            prose = summary
            if name in SEE_ALSO:
                if name == "nudge":
                    summary += " See commandem stalled."
                    prose += ' See <a href="./reference-cli.html#command-stalled">commandem stalled</a>.'
                else:
                    summary += " See also: " + ", ".join(SEE_ALSO[name]) + "."
                    prose += " See also: " + ", ".join(
                        '<a href="./reference-cli.html#command-' + target + '">' + target + '</a>'
                        for target in SEE_ALSO[name]) + "."
            verbs.append({"name": name, "short": summary})
            commands.append('<h3 id="command-' + name + '">commandem ' + name + '</h3><p>' + prose + '</p>')
            rows.append('<li data-reference-row data-kind="cli"><a href="./reference-cli.html#command-' + name + '">commandem ' + name + '</a><p>' + prose + '</p></li>')
        self.write("reference-cli.html", self.read("reference-cli.html") + "".join(commands))
        rows.append('<li data-reference-row data-kind="settings"><a href="./reference-settings.html#keyboard">Settings: Keyboard</a><p>See the <a href="./reference-navigation.html#shortcuts">shortcut reference</a>.</p></li>')
        self.write("reference.html", '<article>' + VISUAL + '<ul>' + "".join(rows) + '</ul></article>')
        self.write("reference-cli.json", json.dumps({"schema_version": 1, "verbs": verbs}))

    def read(self, name):
        return (self.folder / name).read_text()

    def write(self, name, text):
        (self.folder / name).write_text(text)

    def errors(self):
        return quality_errors(self.folder)

    def assert_error(self, phrase):
        self.assertTrue(any(phrase in error for error in self.errors()), self.errors())

    def test_valid_chapters_and_frozen_summary_markup_pass(self):
        self.assertEqual(self.errors(), [])

    def test_removed_example_and_cli_minimum_fail(self):
        self.write("reference-project.html", self.read("reference-project.html").replace(EXAMPLE, "", 1))
        self.assert_error("reference-project.html: requires at least 2 worked examples")
        self.write("reference-cli.html", self.read("reference-cli.html").replace(EXAMPLE, "", 1))
        self.assert_error("reference-cli.html: requires at least 10 worked examples")

    def test_missing_or_unknown_effect_fails(self):
        for replacement in ("", 'data-example-effect="harmless"'):
            with self.subTest(replacement=replacement):
                self.write("reference-project.html", (EXAMPLE * 2 + VISUAL).replace('data-example-effect="read-only"', replacement, 1))
                self.assert_error("missing or invalid effect classification")

    def test_inline_code_and_empty_code_are_not_worked_examples(self):
        for replacement in ('<p><code>commandem man --help</code></p>', '<pre><code>  </code></pre>'):
            with self.subTest(replacement=replacement):
                self.write("reference-project.html", (EXAMPLE * 2 + VISUAL).replace('<pre><code>commandem man --help</code></pre>', replacement, 1))
                self.assert_error("requires nonempty pre/code or an ordered UI procedure")

    def test_real_ordered_ui_procedure_passes_without_code(self):
        procedure = '<ol><li>Open the Settings window.</li><li>Select the Notifications category.</li><li>Inspect the effective delivery policy.</li></ol>'
        self.write("reference-project.html", (EXAMPLE * 2 + VISUAL).replace('<pre><code>commandem man --help</code></pre>', procedure))
        self.assertEqual(self.errors(), [])

    def test_expected_result_is_checked_in_paragraph_not_block_join(self):
        # No whitespace between code and result must not create a false RED.
        self.write("reference-project.html", (EXAMPLE * 2 + VISUAL).replace('</pre><p>', '</pre><p>'))
        self.assertEqual(self.errors(), [])
        self.write("reference-project.html", self.read("reference-project.html").replace('Expected result:', 'Later discussion:', 1))
        self.assert_error("missing substantive expected result")

    def test_removed_visual_and_empty_decorative_figure_fail(self):
        for name in ("reference-project.html", "reference.html"):
            original = self.read(name)
            with self.subTest(name=name):
                self.write(name, original.replace(VISUAL, ''))
                self.assert_error(name + ": missing useful captioned visual")
                self.write(name, original.replace(VISUAL, '<figure><img src="./diagram.svg" alt=""><figcaption>Diagram</figcaption></figure>'))
                self.assert_error(name + ": missing useful captioned visual")
                self.write(name, original)

    def test_captioned_image_and_semantic_table_pass(self):
        for visual in (
            '<figure><img src="./diagram.svg" alt="Account identity review before destination delivery"><figcaption>Review the selected account and delivery destination before sending context.</figcaption></figure>',
            '<figure><table><tr><th>State</th><th>Meaning</th></tr><tr><td>Queued</td><td>Waiting for dispatch.</td></tr><tr><td>Recorded</td><td>Available evidence is retained.</td></tr></table><figcaption>These states describe different stages, not an automatic success guarantee.</figcaption></figure>',
        ):
            with self.subTest(visual=visual):
                self.write("reference-project.html", EXAMPLE * 2 + visual)
                self.assertEqual(self.errors(), [])

    def test_misrouting_to_existing_cli_target_fails(self):
        self.write("reference-cli.html", self.read("reference-cli.html").replace('href="./reference-cli.html#command-enqueue">enqueue</a>', 'href="./reference-cli.html#command-board">enqueue</a>', 1))
        self.assert_error("named reference 'enqueue' must link to reference-cli.html#command-enqueue")

    def test_plain_seealso_preserves_summary_but_fails_link_contract(self):
        self.write("reference-cli.html", self.read("reference-cli.html").replace('<a href="./reference-cli.html#command-enqueue">enqueue</a>', 'enqueue', 1))
        self.assert_error("named reference 'enqueue'")
        self.assertFalse(any("rendered CLI summary changed" in error for error in self.errors()))

    def test_index_duplicate_seealso_is_independently_checked(self):
        self.write("reference.html", self.read("reference.html").replace('<a href="./reference-cli.html#command-enqueue">enqueue</a>', 'enqueue', 1))
        self.assert_error("reference.html: assist named reference 'enqueue'")

    def test_settings_and_context_exact_destinations_are_bound(self):
        self.write("reference-settings.html", self.read("reference-settings.html").replace('reference-navigation.html#shortcuts', 'reference-navigation.html#views'))
        self.assert_error("named reference 'shortcut reference' must link")
        self.write("reference-context.html", self.read("reference-context.html").replace('capabilities.html#matrix', 'capabilities.html#overview'))
        self.assert_error("named reference 'provider capability table' must link")

    def test_unrelated_correct_href_cannot_satisfy_a_named_reference(self):
        source = self.read("reference-settings.html").replace('<a href="./reference-navigation.html#shortcuts">the shortcut reference</a>', 'the shortcut reference')
        self.write("reference-settings.html", source + '<h2>Unrelated</h2><a href="./reference-navigation.html#shortcuts">the shortcut reference</a>')
        self.assert_error("named reference 'shortcut reference' must link")

    def test_changed_rendered_summary_fails_without_regenerating_contract(self):
        self.write("reference-cli.html", self.read("reference-cli.html").replace('Inspect this locally reviewed command.', 'This silently starts an agent.', 1))
        self.assert_error("rendered CLI summary changed")

    def test_normal_see_prose_is_not_banned(self):
        self.write("reference-project.html", self.read("reference-project.html") + '<p>Open Monitor to see their agent runs and recent receipts.</p>')
        self.assertEqual(self.errors(), [])


if __name__ == "__main__":
    unittest.main()
