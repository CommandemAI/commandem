"""Bounded removal documentation controls; never execute Commandem or Go.

Actual checked-in Go declarations/tests establish the wire names. Actual jq
snippets run only on synthetic temporary JSON, not a saved operations store.
"""
import json
from pathlib import Path
import re
import shutil
import stat
import subprocess
import tempfile
import unittest

from reference_inventory import SOURCES
from reference_quality import Document, scope_for_id
from verify_reference import reference_errors


ROOT = Path(__file__).resolve().parent.parent
ANCHOR = "unused-destination-removal"
PAGES = ("guide-collaboration.html", "reference-collaboration.html")
SOURCE = "internal/collabsync/capability_binding_remove.go"
CLI = "cmd/commandem/collaboration_binding_remove.go"
ENVELOPE = "cmd/commandem/collaboration_sync.go"
SURFACE = "internal/collabsync/surface.go"
E2E = "test/e2e/collaboration_binding_remove_test.go"
PROOF_SOURCES = (SOURCE, CLI, ENVELOPE, SURFACE, E2E)


def tagged_fields(source, name):
    match = re.search(r"type " + name + r" struct \{(.*?)\n\}", source, re.S)
    return set(re.findall(r'json:"([^",]+)', match.group(1))) if match else set()


def removal_source_errors(root):
    source, cli, envelope, surface, e2e = ((root / path).read_text() for path in PROOF_SOURCES)
    checks = {
        "request fields": tagged_fields(source, "CapabilityBindingRemovalRequest") == {"schema_version", "binding_id", "contract_digest"},
        "plan fields": tagged_fields(source, "CapabilityBindingRemovalPlan") == {"schema_version", "request", "binding", "checkpoint", "state_digest", "allowed", "denials", "disclosures", "digest"},
        "result fields": tagged_fields(source, "CapabilityBindingRemovalResult") == {"schema_version", "binding_id", "review_digest", "removed"},
        "preview/apply envelope": 'json:"binding_removal_plan,omitempty"' in envelope and 'json:"binding_removal,omitempty"' in envelope
            and "response.Action, response.BindingRemovalPlan = collabsync.SurfacePreview, &plan" in cli
            and "response.Action, response.BindingRemoval = collabsync.SurfaceApply, &result" in cli,
        "validated stored contract proof": 'json:"contract_digest,omitempty"' in surface
            and "stored.ContractDigest != rawDigest(stored.Contract)" in surface,
        "reviewed digest and locked reread": "subtle.ConstantTimeCompare([]byte(plan.Digest), []byte(approvedDigest))" in source
            and "basestore.Lock(store.path)" in source
            and "current, err = prepareBindingRemovalState(state, proof, plan.Request)" in source
            and "ReviewDigest: plan.Digest, Removed: true" in source,
        "all retained-use categories": all("range state." + category in source for category in (
            "CapabilityReviews", "CapabilityOutbox", "CapabilityInbox", "CapabilityReceipts", "CapabilityConflicts",
            "CapabilityTombstones", "Drafts", "Merges", "Conflicts")),
        "pristine checkpoint": 'checkpoint.PullCursor != "" || checkpoint.PushCursor != ""' in source
            and "!checkpoint.RateLimitedUntil.IsZero()" in source
            and "!checkpoint.UpdatedAt.Equal(binding.UpdatedAt)" in source,
        "real CLI stdin and matching-result controls": all(text in e2e for text in (
            '"--preview-binding-removal", "-", "--json"',
            '"--apply-binding-removal", "-", "--approve-digest", plan.Digest, "--json"',
            "response.Result.BindingID != request.BindingID", "response.Result.ReviewDigest != plan.Digest",
            't.Fatal("replay changed saved artifacts")')),
    }
    return ["Removal source contract changed: " + label for label, valid in checks.items() if not valid]


def guide_samples(root):
    document = Document((root / "gallery" / PAGES[0]).read_text())
    scope = scope_for_id(document, ANCHOR)
    return {} if scope is None else {pre.attrs["data-removal-sample"]: next(pre.walk("code")).text()
        for pre in scope.walk("pre") if "data-removal-sample" in pre.attrs}


def removal_guide_errors(root):
    errors = removal_source_errors(root)
    required = ("configuration", "empty checkpoint", "contract_digest", "state_digest", "binding_removal_plan",
                "binding_removal", "review_digest", "881843f0", "11249a60", "installed",
                "terminal", "reviews", "outbound operations", "inbound events", "receipts", "conflicts",
                "tombstones", "drafts", "merges", "Note conflicts", "touched", "replay", "unconfirmed")
    for page in PAGES:
        document = Document((root / "gallery" / page).read_text())
        scope = scope_for_id(document, ANCHOR)
        text = scope.text() if scope is not None else ""
        if any(phrase not in text for phrase in required):
            errors.append("Removal guide incomplete: " + page)
        if not any(link.attrs.get("href") == "#" + ANCHOR for link in document.root.walk("a")):
            errors.append("Removal guide TOC missing: " + page)
    samples = guide_samples(root)
    if set(samples) != {"catalog", "request", "preview", "plan", "digest", "apply", "receipt"}:
        errors.append("Removal operator samples incomplete")
    if samples:
        errors.extend(catalog_context_errors(samples.get("catalog", "")))
        if "--preview-binding-removal - --json" not in samples.get("preview", "") or "< removal-request.json" not in samples.get("preview", ""):
            errors.append("Removal preview does not use request stdin")
        if '--apply-binding-removal -' not in samples.get("apply", "") or '--approve-digest "$REMOVAL_DIGEST"' not in samples.get("apply", "") or "< removal-plan.json" not in samples.get("apply", ""):
            errors.append("Removal apply does not use approved plan stdin")
        if set(samples) == {"catalog", "request", "preview", "plan", "digest", "apply", "receipt"}:
            errors.extend(sample_contract_errors(samples))
    return errors


def jq_filter(sample):
    match = re.search(r"\bjq\s[^']*'([^']*)'", sample, re.S)
    if not match:
        raise AssertionError("actual documented sample has no single-quoted jq filter")
    return match.group(1)


def catalog_context_errors(sample, failure=None):
    """Run the actual catalog shell with a synthetic function, never the CLI."""
    with tempfile.TemporaryDirectory(prefix="commandem615-review-context-") as temporary:
        root = Path(temporary)
        prior = root / "removal-catalog.json"
        prior.write_text("Original owner review fixture.\n")
        prior.chmod(0o644)
        before = prior.read_bytes()
        marker = root / "synthetic-capture-call"
        shell = 'commandem() { printf captured > "$CAPTURE_MARKER"; printf \'%s\\n\' \'{"synthetic_catalog":true}\'; }\n'
        if failure == "mktemp": shell += "mktemp() { return 71; }\n"
        if failure == "cd": shell += "cd() { return 72; }\n"
        # TMPDIR and marker are isolated task variables passed to this child
        # shell, never substituted into the real operator's environment.
        result = subprocess.run(["bash", "-c", shell + sample], cwd=root,
            env={"PATH": "/usr/bin:/bin", "TMPDIR": str(root), "CAPTURE_MARKER": str(marker)},
            text=True, capture_output=True)
        errors = []
        if prior.read_bytes() != before or stat.S_IMODE(prior.stat().st_mode) != 0o644:
            errors.append("Removal catalog overwrites an existing review")
        if failure:
            if marker.exists(): errors.append("Removal catalog captures after private-context failure")
            if result.returncode == 0: errors.append("Removal catalog hides private-context failure")
        else:
            directories = [path for path in root.iterdir() if path.is_dir()]
            catalogs = [path / "removal-catalog.json" for path in directories if (path / "removal-catalog.json").exists()]
            if result.returncode != 0 or not marker.exists() or len(catalogs) != 1:
                errors.append("Removal catalog does not capture in one fresh review directory")
            elif stat.S_IMODE(catalogs[0].parent.stat().st_mode) != 0o700 or stat.S_IMODE(catalogs[0].stat().st_mode) != 0o600:
                errors.append("Removal catalog review permissions are not private")
        return errors


def sample_contract_errors(samples):
    """Discriminate wire/proof roles using actual documented jq, not markers."""
    contract, digest, state = ("sha256:" + digit * 64 for digit in "123")
    request = {"schema_version": 1, "binding_id": "fixture-unused", "contract_digest": contract}
    plan = {"schema_version": 1, "request": request, "binding": {"id": request["binding_id"]},
            "checkpoint": {"binding_id": "capability:collaboration:fixture-unused"}, "state_digest": state,
            "allowed": True, "denials": [], "disclosures": ["Synthetic documentation fixture only"], "digest": digest}
    catalog = {"schema_version": 1, "action": "contract", "collaboration_sync": {
        "bindings": [{"binding": {"id": request["binding_id"]}, "contract_digest": contract}]}}
    preview = {"schema_version": 1, "action": "preview", "binding_removal_plan": plan}
    receipt = {"schema_version": 1, "action": "apply", "binding_removal": {
        "schema_version": 1, "binding_id": request["binding_id"], "review_digest": digest, "removed": True}}
    errors = []
    with tempfile.TemporaryDirectory(prefix="commandem615-removal-jq-") as temporary:
        plan_path = Path(temporary) / "synthetic-plan.json"
        plan_path.write_text(json.dumps(plan))

        def run(name, value):
            args = ["jq", "-er" if name == "digest" else "-e"]
            if name == "request": args += ["--arg", "id", request["binding_id"]]
            if name == "receipt": args += ["--slurpfile", "plan", str(plan_path)]
            return subprocess.run(args + [jq_filter(samples[name])], input=json.dumps(value), text=True, capture_output=True)

        for name, value, expected in (("request", catalog, request), ("plan", preview, plan)):
            result = run(name, value)
            try: accepted = result.returncode == 0 and json.loads(result.stdout) == expected
            except ValueError: accepted = False
            if not accepted: errors.append("Removal sample extracts wrong " + name)
        result = run("digest", plan)
        if result.returncode != 0 or result.stdout.strip() != digest:
            errors.append("Removal approval sample uses wrong proof role")
        if run("receipt", receipt).returncode != 0:
            errors.append("Removal receipt sample refuses matching result")
        for change in ({"binding_id": "other"}, {"review_digest": contract}, {"removed": False}, {"schema_version": 2}):
            value = {**receipt, "binding_removal": {**receipt["binding_removal"], **change}}
            if run("receipt", value).returncode == 0:
                errors.append("Removal receipt sample accepts mismatched result")
                break
    return errors


class DestinationRemovalGuide615Tests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="commandem615-removal-guide-")
        self.addCleanup(self.temporary.cleanup)
        self.fixture = Path(self.temporary.name)
        for path in tuple(dict.fromkeys(SOURCES + PROOF_SOURCES)):
            target = self.fixture / path
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / path, target)
        gallery = self.fixture / "gallery"
        gallery.mkdir()
        for path in (ROOT / "gallery").glob("*.html"):
            shutil.copyfile(path, gallery / path.name)
        for name in ("reference-coverage.json", "reference-cli.json", "docs-review.json"):
            shutil.copyfile(ROOT / "gallery" / name, gallery / name)
        # Deliberately synthetic, distinct proof roles; never a real saved file.
        self.contract = "sha256:" + "1" * 64
        self.digest = "sha256:" + "2" * 64
        self.state = "sha256:" + "3" * 64
        self.binding = {"binding": {"id": "fixture-unused", "local_project_id": "fixture-project"}, "contract_digest": self.contract}
        self.catalog = {"schema_version": 1, "action": "contract", "collaboration_sync": {"bindings": [self.binding]}}
        self.plan = {"schema_version": 1, "request": {"schema_version": 1, "binding_id": "fixture-unused", "contract_digest": self.contract},
                     "binding": {"id": "fixture-unused"}, "checkpoint": {"binding_id": "capability:collaboration:fixture-unused"},
                     "state_digest": self.state, "allowed": True, "denials": [], "disclosures": ["Synthetic documentation fixture only"], "digest": self.digest}
        self.preview = {"schema_version": 1, "action": "preview", "binding_removal_plan": self.plan}
        self.result = {"schema_version": 1, "action": "apply", "binding_removal": {"schema_version": 1, "binding_id": "fixture-unused", "review_digest": self.digest, "removed": True}}

    def run_jq(self, name, value, *, root=ROOT):
        sample = guide_samples(root)[name]
        command = ["jq", "-er" if name == "digest" else "-e"]
        if name == "request": command += ["--arg", "id", "fixture-unused"]
        if name == "receipt":
            path = self.fixture / "synthetic-plan.json"
            path.write_text(json.dumps(self.plan))
            command += ["--slurpfile", "plan", str(path)]
        return subprocess.run(command + [jq_filter(sample)], input=json.dumps(value), text=True, capture_output=True)

    def replace_once(self, path, before, after):
        target = self.fixture / path
        text = target.read_text()
        self.assertEqual(text.count(before), 1, "control must change one actual declaration/sample")
        target.write_text(text.replace(before, after))

    def test_actual_source_contract_and_existing_cli_controls_support_examples(self):
        self.assertEqual(removal_source_errors(ROOT), [])

    def test_actual_catalog_sample_preserves_existing_review_and_creates_private_context(self):
        self.assertEqual(catalog_context_errors(guide_samples(ROOT)["catalog"]), [])

    def test_old_actual_catalog_sample_is_red_for_existing_0644_review(self):
        old = "umask 077\nBINDING_ID='paste exact saved binding ID'\ncommandem sync collaboration --json > removal-catalog.json"
        self.assertIn("Removal catalog overwrites an existing review", catalog_context_errors(old))

    def test_actual_catalog_sample_refuses_capture_after_directory_failures(self):
        for failure in ("mktemp", "cd"):
            self.assertEqual(catalog_context_errors(guide_samples(ROOT)["catalog"], failure), [])

    def test_actual_catalog_chain_bypass_is_red_for_directory_failure(self):
        sample = guide_samples(ROOT)["catalog"]
        before = '  cd "$REMOVAL_REVIEW_DIR" &&'
        self.assertEqual(sample.count(before), 1, "control must mutate the actual entry guard")
        mutant = sample.replace(before, '  cd "$REMOVAL_REVIEW_DIR";')
        self.assertIn("Removal catalog captures after private-context failure", catalog_context_errors(mutant, "cd"))

    def test_actual_operator_pages_match_source_and_boundaries(self):
        self.assertEqual(removal_guide_errors(ROOT), [])

    def test_actual_reference_still_passes_unchanged_production_verifier(self):
        self.assertEqual(reference_errors(ROOT), [])

    def test_old_real_pages_are_red_even_when_existing_reference_passes(self):
        for page in PAGES:
            old = subprocess.check_output(["git", "show", "9b0cb73e:gallery/" + page], cwd=ROOT, text=True)
            (self.fixture / "gallery" / page).write_text(old)
        self.assertEqual(reference_errors(self.fixture), [])
        self.assertIn("Removal guide incomplete: guide-collaboration.html", removal_guide_errors(self.fixture))
        self.assertIn("Removal operator samples incomplete", removal_guide_errors(self.fixture))

    def test_real_request_tag_change_refuses_source_claim(self):
        self.replace_once(SOURCE, 'ContractDigest string `json:"contract_digest"`', 'ContractDigest string `json:"wrong_contract_proof"`')
        self.assertIn("Removal source contract changed: request fields", removal_source_errors(self.fixture))

    def test_real_envelope_tag_change_refuses_source_claim(self):
        self.replace_once(ENVELOPE, 'json:"binding_removal_plan,omitempty"', 'json:"obsolete_removal_plan,omitempty"')
        self.assertIn("Removal source contract changed: preview/apply envelope", removal_source_errors(self.fixture))

    def test_actual_request_filter_extracts_exact_stored_proof_and_three_fields(self):
        result = self.run_jq("request", self.catalog)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), self.plan["request"])

    def test_actual_request_filter_refuses_duplicate_missing_and_fabricated_proof(self):
        for bindings in ([self.binding, self.binding], [], [{"binding": {"id": "fixture-unused"}}],
                         [{"binding": {"id": "fixture-unused"}, "contract_digest": "invented-proof"}]):
            catalog = {**self.catalog, "collaboration_sync": {"bindings": bindings}}
            self.assertNotEqual(self.run_jq("request", catalog).returncode, 0)

    def test_actual_plan_filter_extracts_only_allowed_preview_plan_not_wrapper(self):
        result = self.run_jq("plan", self.preview)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), self.plan)
        for value in ({**self.preview, "action": "apply"}, {**self.preview, "binding_removal_plan": {**self.plan, "allowed": False}}, self.plan):
            self.assertNotEqual(self.run_jq("plan", value).returncode, 0)

    def test_wrong_actual_envelope_filter_is_red(self):
        self.replace_once("gallery/guide-collaboration.html", ".binding_removal_plan\n", ".binding_removal\n")
        self.assertNotEqual(self.run_jq("plan", self.preview, root=self.fixture).returncode, 0)
        self.assertIn("Removal sample extracts wrong plan", removal_guide_errors(self.fixture))

    def test_actual_approval_filter_uses_review_digest_not_contract_or_state_proof(self):
        result = self.run_jq("digest", self.plan)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout.strip(), self.digest)
        self.assertNotEqual(result.stdout.strip(), self.contract)
        self.assertNotEqual(result.stdout.strip(), self.state)

    def test_wrong_actual_approval_role_is_red(self):
        self.replace_once("gallery/guide-collaboration.html", "'.digest | select(test(", "'.request.contract_digest | select(test(")
        result = self.run_jq("digest", self.plan, root=self.fixture)
        self.assertEqual(result.returncode, 0)
        self.assertNotEqual(result.stdout.strip(), self.digest, "the fixture must discriminate proof roles")
        self.assertIn("Removal approval sample uses wrong proof role", removal_guide_errors(self.fixture))

    def test_wrong_actual_stdin_wrapper_is_red(self):
        self.replace_once("gallery/guide-collaboration.html", "&lt; removal-plan.json &gt; removal-result.json",
                          "&lt; removal-preview.json &gt; removal-result.json")
        self.assertIn("Removal apply does not use approved plan stdin", removal_guide_errors(self.fixture))

    def test_wrong_actual_receipt_proof_role_is_red(self):
        self.replace_once("gallery/guide-collaboration.html", ".binding_removal.review_digest == $plan[0].digest",
                          ".binding_removal.review_digest == $plan[0].request.contract_digest")
        self.assertIn("Removal receipt sample refuses matching result", removal_guide_errors(self.fixture))

    def test_actual_receipt_filter_requires_exact_schema_identity_digest_and_removed(self):
        self.assertEqual(self.run_jq("receipt", self.result).returncode, 0)
        for change in ({"binding_id": "other"}, {"review_digest": self.contract}, {"removed": False}, {"schema_version": 2}):
            result = {**self.result, "binding_removal": {**self.result["binding_removal"], **change}}
            self.assertNotEqual(self.run_jq("receipt", result).returncode, 0)
        self.assertNotEqual(self.run_jq("receipt", self.preview).returncode, 0)

    def test_stdin_examples_have_valid_shell_syntax_without_running_commandem(self):
        samples = guide_samples(ROOT)
        for name, sample in samples.items():
            result = subprocess.run(["bash", "-n"], input=sample, text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, (name, result.stderr))
        self.assertIn("< removal-request.json", samples["preview"])
        self.assertIn("< removal-plan.json", samples["apply"])
        self.assertNotIn("--dry-run", samples["apply"])
        self.assertNotIn("--preview-binding-removal", samples["apply"])


if __name__ == "__main__":
    unittest.main()
