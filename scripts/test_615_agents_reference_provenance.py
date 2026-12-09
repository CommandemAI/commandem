"""Bounded source/prose controls for Mission 615's Agents provenance repair.

These checks inspect checked-in declarations, not runtime definitions or
provider state. Production reference verification remains unchanged.
"""
import json
from pathlib import Path
import re
import shutil
import tempfile
import unittest

from reference_inventory import SOURCES
from reference_quality import Document, index_row, normalized, scope_for_id
from verify_reference import reference_errors


ROOT = Path(__file__).resolve().parent.parent
AGENTS_SOURCE = "cmd/commandem/agents.go"
COPY_SOURCE = "menubar/Sources/CommandemMenuBar/AgentPersonaSettings.swift"
TARGET = "reference-cli.html#command-agents"
OWNED = ("reference-settings.html", "reference-cli.html", "reference.html")


def go_function(text, name):
    match = re.search(r"(?ms)^func " + re.escape(name) + r"\b.*?(?=^func |\Z)", text)
    return match.group(0) if match else ""


def source_provenance_errors(root):
    """Check the actual paths and read/write split behind the authored claims."""
    source = (root / AGENTS_SOURCE).read_text()
    native = (root / COPY_SOURCE).read_text()
    checks = {
        "listing includes the read-only set": 'listAgentFiles(p.WorkingDir)' in go_function(source, "cmdAgents"),
        "editable definitions use the claude directory":
            'filepath.Join(workingDir, ".claude", "agents")' in go_function(source, "loadAgentFiles"),
        "read-only definitions use the github agent suffix":
            'filepath.Join(workingDir, ".github", "agents")' in go_function(source, "loadGitHubAgentFiles")
            and 'strings.HasSuffix(e.Name(), ".agent.md")' in go_function(source, "loadGitHubAgentFiles")
            and 'af.Source, af.ReadOnly = "github", true' in go_function(source, "loadGitHubAgentFiles"),
        "same-name editable definitions take listing precedence":
            'taken[strings.ToLower(a.Name)] = true' in go_function(source, "listAgentFiles")
            and 'if !taken[strings.ToLower(a.Name)]' in go_function(source, "listAgentFiles"),
        "show reads both sets":
            'findAgentFileForRead(hit.WorkingDir, rawName)' in go_function(source, "showAgentInstructions")
            and 'loadGitHubAgentFiles(workingDir)' in go_function(source, "findAgentFileForRead"),
        "edit and delete exclude read-only originals":
            all('findEditableAgentFile(hit.WorkingDir, rawName)' in go_function(source, name)
                for name in ("editAgent", "deleteAgent"))
            and 'findAgentFile(workingDir, name)' in go_function(source, "findEditableAgentFile")
            and 'ro.ReadOnly' in go_function(source, "findEditableAgentFile")
            and '.github' not in go_function(source, "findAgentFile"),
        "rename enumerates only editable originals":
            'loadAgentFiles(hit.WorkingDir)' in go_function(source, "renameAgent")
            and 'loadGitHubAgentFiles' not in go_function(source, "renameAgent"),
        "desktop copy is separate and leaves incompatible overrides blank":
            'Button("Make editable copy")' in native
            and 'suggestedName: agent.isReadOnly ? agent.name : agent.name + "-copy"' in native
            and 'var isVSCode: Bool { isReadOnly && !isShared }' in native
            and 'let fromVSCode = source.isVSCode && template != nil' in native
            and 'modelText = fromVSCode ? "" : (source.model ?? "")' in native
            and 'toolsText = fromVSCode ? "" : source.toolsText' in native
            and 'await loadBody(source)' in native
            and 'await loadBody(source.name)' not in native,
    }
    return ["Agents provenance source changed: " + label for label, valid in checks.items() if not valid]


def owned_scopes(root):
    documents = {page: Document((root / "gallery" / page).read_text()) for page in OWNED}
    return {
        "reference-settings.html#agent-personas": scope_for_id(documents[OWNED[0]], "agent-personas"),
        TARGET: scope_for_id(documents[OWNED[1]], "command-agents"),
        "reference.html#command-agents-row": index_row(documents[OWNED[2]], TARGET),
    }


def agents_provenance_errors(root):
    errors = source_provenance_errors(root)
    requirements = {
        "reference-settings.html#agent-personas": (
            ".claude/agents/*.md", ".github/agents/*.agent.md", "read-only", "Make editable copy",
            "original", "same-name", "model and tools", "left blank", "does not launch an agent",
            "Guardrails", "61d89aeb", "83579f9a", "11249a60", "installed"),
        TARGET: (
            ".claude/agents/*.md", ".github/agents/*.agent.md", "read-only", "--show", "same-name",
            "edit", "delete", "rename", "original", "does not launch an agent", "61d89aeb", "11249a60", "installed"),
        "reference.html#command-agents-row": (
            ".claude/agents/*.md", ".github/agents/*.agent.md", "read-only", "--show", "same-name",
            "61d89aeb", "11249a60", "installed"),
    }
    for target, scope in owned_scopes(root).items():
        paragraphs = [] if scope is None else [node for node in scope.walk("p")
                                              if "data-agents-provenance" in node.attrs]
        text = normalized(" ".join(node.text() for node in paragraphs))
        missing = [phrase for phrase in requirements[target] if phrase not in text]
        if missing:
            errors.append("Agents provenance prose incomplete: " + target)
        if target != "reference-settings.html#agent-personas":
            label = next((node for node in scope.walk() if "data-agents-baseline" in node.attrs), None) if scope else None
            if label is None or "Baseline exported" not in label.text() or "11249a60" not in label.text():
                errors.append("Agents baseline summary unqualified: " + target)
    return errors


class AgentsReferenceProvenance615Tests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="commandem615-agents-reference-")
        self.addCleanup(self.temporary.cleanup)
        self.fixture = Path(self.temporary.name)
        for source in tuple(dict.fromkeys(SOURCES + (AGENTS_SOURCE, COPY_SOURCE))):
            target = self.fixture / source
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / source, target)
        gallery = self.fixture / "gallery"
        gallery.mkdir()
        for source in (ROOT / "gallery").glob("*.html"):
            shutil.copyfile(source, gallery / source.name)
        for name in ("reference-coverage.json", "reference-cli.json", "docs-review.json"):
            shutil.copyfile(ROOT / "gallery" / name, gallery / name)

    def replace_once(self, path, before, after):
        target = self.fixture / path
        text = target.read_text()
        self.assertEqual(text.count(before), 1, "control must change one actual source/prose declaration")
        target.write_text(text.replace(before, after))

    def remove_correction(self, page):
        target = self.fixture / "gallery" / page
        text = target.read_text()
        text, count = re.subn(r'<p\b(?=[^>]*\bdata-agents-provenance\b)[^>]*>.*?</p>', "", text, flags=re.S)
        self.assertGreater(count, 0, "control must remove the actual authored correction")
        target.write_text(text)

    def test_actual_source_mechanisms_support_the_provenance_claims(self):
        self.assertEqual(source_provenance_errors(ROOT), [])

    def test_actual_owned_prose_matches_real_source(self):
        self.assertEqual(agents_provenance_errors(ROOT), [])

    def test_actual_reference_still_passes_unchanged_production_verifier(self):
        self.assertEqual(reference_errors(ROOT), [])

    def test_baseline_first_paragraphs_remain_the_exported_short_contract(self):
        contract = json.loads((ROOT / "gallery/reference-cli.json").read_text())
        expected = next(verb["short"] for verb in contract["verbs"] if verb["name"] == "agents")
        for target, scope in owned_scopes(ROOT).items():
            if target == "reference-settings.html#agent-personas":
                continue
            self.assertEqual(next(scope.walk("p")).text(), expected)

    def test_obsolete_cli_prose_fails_even_with_valid_export_and_inventory(self):
        self.remove_correction("reference-cli.html")
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertEqual(agents_provenance_errors(self.fixture), ["Agents provenance prose incomplete: " + TARGET])

    def test_obsolete_agents_center_prose_fails_even_with_valid_inventory(self):
        self.remove_correction("reference-settings.html")
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertEqual(agents_provenance_errors(self.fixture), [
            "Agents provenance prose incomplete: reference-settings.html#agent-personas"])

    def test_obsolete_search_prose_fails_even_with_valid_export(self):
        self.remove_correction("reference.html")
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertEqual(agents_provenance_errors(self.fixture), [
            "Agents provenance prose incomplete: reference.html#command-agents-row"])

    def test_real_listing_source_change_is_not_hidden_by_citations(self):
        self.replace_once(AGENTS_SOURCE, 'files, err := listAgentFiles(p.WorkingDir)',
                          'files, err := loadAgentFiles(p.WorkingDir)')
        self.assertIn("Agents provenance source changed: listing includes the read-only set",
                      agents_provenance_errors(self.fixture))

    def test_real_read_only_source_change_refuses_the_provenance_claim(self):
        self.replace_once(AGENTS_SOURCE, 'af.Source, af.ReadOnly = "github", true',
                          'af.Source, af.ReadOnly = "github", false')
        self.assertIn("Agents provenance source changed: read-only definitions use the github agent suffix",
                      agents_provenance_errors(self.fixture))

    def test_real_precedence_source_change_refuses_the_provenance_claim(self):
        self.replace_once(AGENTS_SOURCE, 'if !taken[strings.ToLower(a.Name)]',
                          'if taken[strings.ToLower(a.Name)]')
        self.assertIn("Agents provenance source changed: same-name editable definitions take listing precedence",
                      agents_provenance_errors(self.fixture))

    def test_real_copy_boundary_change_is_not_hidden_by_correct_listing(self):
        self.replace_once(COPY_SOURCE, 'modelText = fromVSCode ? "" : (source.model ?? "")',
                          'modelText = source.model ?? ""')
        self.assertIn("Agents provenance source changed: desktop copy is separate and leaves incompatible overrides blank",
                      agents_provenance_errors(self.fixture))

    def test_false_copy_prose_refuses_even_with_real_source_and_citations(self):
        self.replace_once("gallery/reference-settings.html", 'model and tools overrides are left blank',
                          'model and tools overrides are copied unchanged')
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertEqual(agents_provenance_errors(self.fixture), [
            "Agents provenance prose incomplete: reference-settings.html#agent-personas"])

    def test_baseline_label_removal_is_not_hidden_by_current_correction(self):
        self.replace_once("gallery/reference-cli.html", 'data-agents-baseline', 'data-obsolete-label')
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertEqual(agents_provenance_errors(self.fixture), ["Agents baseline summary unqualified: " + TARGET])


if __name__ == "__main__":
    unittest.main()
