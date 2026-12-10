#!/usr/bin/env python3
"""Checks for docs/known-issues.json and its two generated views. Fictional-free: reads the repo only."""
import json
from pathlib import Path
import re
import subprocess
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import known_issues as ki
import release_public as rp

KINDS = {"known issue", "limitation"}
SEVERITIES = {"high", "medium", "low"}
VERIFIED = {"reproduced", "reported, not reproduced"}
AREAS = {"chat", "terminal", "design", "dashboards", "loadouts", "squadrons", "server", "sdk",
         "accounts", "phone", "web", "windows", "cli", "install/updates", "privacy"}
PROVIDERS = {"claude", "codex", "gemini", "antigravity", "grok", "acp", "local", "copilot"}
FIELDS = ("id", "title", "area", "kind", "severity", "affected_versions", "platforms", "symptom",
          "workaround", "status", "fix_ref", "since", "verification")
# Words that must never appear in a public list, on top of the export scanner's patterns.
PRIVATE_WORDS = ["cardem", "capstone", "mids-", "max 20x", "/users/", "@berkeley", "gmail.com", "$"]


def entries_of(data):
    return data["entries"]


def problems(data, page_text, md_text):
    """Return a list of human-readable problems; empty means the list is sound."""
    out = []
    if data.get("schema_version") != 1:
        out.append("schema_version must be 1")
    seen = set()
    for e in entries_of(data):
        i = e.get("id", "?")
        if not re.fullmatch(r"KI-\d{3,}", i):
            out.append(f"{i}: id must look like KI-001")
        if i in seen:
            out.append(f"{i}: duplicate id")
        seen.add(i)
        for f in FIELDS:
            if f not in e or e[f] in ("", [], None):
                out.append(f"{i}: missing {f}")
        if e.get("kind") not in KINDS:
            out.append(f"{i}: bad kind")
        if e.get("severity") not in SEVERITIES:
            out.append(f"{i}: bad severity")
        if e.get("verification") not in VERIFIED:
            out.append(f"{i}: bad verification")
        area = str(e.get("area", ""))
        head, _, sub = area.partition("/")
        if not (area in AREAS or (head == "agents" and sub in PROVIDERS)):
            out.append(f"{i}: unknown area {area}")
        if not re.fullmatch(r"\d{4}-\d\d-\d\d", str(e.get("since", ""))):
            out.append(f"{i}: since must be a date")
        if not (e.get("status") in ("open", "fix in progress") or str(e.get("status")).startswith("fixed in ")):
            out.append(f"{i}: bad status {e.get('status')}")
        for c in str(e.get("title", "")) + str(e.get("symptom", "")) + str(e.get("workaround", "")):
            if c == "—":
                out.append(f"{i}: em-dash in user-facing text")
                break
        blob = json.dumps(e, ensure_ascii=False)
        findings, _ = rp.inspect([("known-issues/" + i, blob.encode(), None)], PRIVATE_WORDS)
        if findings:
            out.append(f"{i}: private-term scan hit {findings}")
        brief = e.get("brief") or {}
        if brief:
            for f in ("summary", "happens", "workaround", "status"):
                if not brief.get(f):
                    out.append(f"{i}: brief is missing {f}")
        short = [brief.get(f) or e.get(g, "") for f, g in (("happens", "symptom"), ("workaround", "workaround"))]
        for text in list(brief.values()) + short:
            if len(str(text).split()) > 25:
                out.append(f"{i}: a visible line is over 25 words (add a brief): {str(text)[:40]}")
        if f'id="{i.lower()}"' not in page_text:
            out.append(f"{i}: missing from the site page")
        if f"**{i}:" not in md_text:
            out.append(f"{i}: missing from docs/known-limitations.md")
    return out


class KnownIssuesTest(unittest.TestCase):
    def setUp(self):
        self.data = ki.load()
        self.page = ki.PAGE.read_text(encoding="utf-8")
        self.md = ki.MD.read_text(encoding="utf-8")

    def test_list_is_sound(self):
        self.assertEqual(problems(self.data, self.page, self.md), [])

    def test_views_are_not_stale(self):
        self.assertEqual(ki.main([]), 0, "run scripts/known_issues.py --write")

    def test_known_issues_listed_before_limitations(self):
        self.assertLess(self.md.index("### Known issues"), self.md.index("### Limitations"))
        self.assertLess(self.page.index('id="known-issues"'), self.page.index('id="limitations"'))

    # The checks above must be able to fail: each mutation below has to be caught.
    def test_checker_catches_each_defect(self):
        def mutate(fn):
            d = json.loads(json.dumps(self.data))
            fn(d["entries"])
            return problems(d, self.page, self.md)
        cases = {
            "duplicate id": lambda es: es[1].update(id=es[0]["id"]),
            "missing workaround": lambda es: es[0].update(workaround=""),
            "missing symptom": lambda es: es[0].pop("symptom"),
            "bad kind": lambda es: es[0].update(kind="bug"),
            "private term": lambda es: es[0].update(title="Works with Cardem"),
            "secret": lambda es: es[0].update(symptom="key sk-ant-" + "a" * 20),
            "not in page": lambda es: es.append(dict(es[0], id="KI-999")),
            "wall of text": lambda es: es[0].pop("brief", None) or es[0].update(symptom="word " * 40),
            "long brief line": lambda es: es[0]["brief"].update(happens="word " * 40),
            "em-dash": lambda es: es[0].update(symptom="a — b"),
        }
        for name, fn in cases.items():
            with self.subTest(name):
                self.assertTrue(mutate(fn), f"checker missed: {name}")



def source_claim_problems(ref36, symptom36, drops_provider_text, ref37, status37, recheck_on_main, cited_on_main):
    """False sentences about KI-036 and KI-037, checked against what the source does."""
    out = []
    if drops_provider_text and "keeps the provider's message" in ref36:
        out.append("KI-036 says the provider message is kept, but grokRequestError replaces it")
    if drops_provider_text and "does not recognize these as limits" in symptom36:
        out.append("KI-036 says limits are not recognized, but grokRequestError classifies them")
    if recheck_on_main and ("not yet on main" in ref37 or "not landed" in ref37):
        out.append("KI-037 says the recheck wording is not on main, but the presentation source has it")
    if recheck_on_main and not str(status37).startswith("fixed"):
        out.append("KI-037 status is not fixed, but the recheck wording is on main")
    if recheck_on_main and not cited_on_main:
        out.append("KI-037 cites no commit that is on main")
    return out


def _repo_root():
    return Path(__file__).resolve().parents[1]


def _ancestor(root, sha):
    found = subprocess.run(
        ["git", "-C", str(root), "merge-base", "--is-ancestor", sha, "HEAD"],
        capture_output=True,
    )
    return found.returncode == 0


class SourceClaimTest(unittest.TestCase):
    def test_fix_claims_match_source(self):
        root = _repo_root()
        data = json.loads((root / "docs" / "known-issues.json").read_text(encoding="utf-8"))
        by_id = {entry["id"]: entry for entry in data["entries"]}
        grok = (root / "internal" / "agents" / "grokacp.go").read_text(encoding="utf-8")
        drops = 'quota.Detail = "Grok Build usage limit reached' in grok
        presentation = (root / "menubar" / "Sources" / "CommandemMenuBar" / "ChatUsageLimitPresentation.swift").read_text(encoding="utf-8")
        recheck = "never worded as a reset" in presentation and "Checking again at" in presentation
        ref37 = by_id["KI-037"]["fix_ref"]
        cited = [sha for sha in re.findall(r"\b[0-9a-f]{7,40}\b", ref37) if _ancestor(root, sha)]
        got = source_claim_problems(
            by_id["KI-036"]["fix_ref"],
            by_id["KI-036"]["symptom"],
            drops,
            ref37,
            by_id["KI-037"]["status"],
            recheck,
            bool(cited),
        )
        self.assertEqual(got, [])

    def test_claim_checker_rejects_the_false_sentences(self):
        # A gate that only accepts the current file proves nothing: the same
        # function must still fire when the false sentences are put back.
        false = source_claim_problems(
            "the adapter keeps the provider's message",
            "Commandem does not recognize these as limits",
            True,
            "8c4a5a1f9 is not yet on main",
            "fix in progress",
            True,
            False,
        )
        self.assertIn("KI-036 says the provider message is kept, but grokRequestError replaces it", false)
        self.assertIn("KI-036 says limits are not recognized, but grokRequestError classifies them", false)
        self.assertIn("KI-037 says the recheck wording is not on main, but the presentation source has it", false)
        self.assertIn("KI-037 status is not fixed, but the recheck wording is on main", false)
        self.assertIn("KI-037 cites no commit that is on main", false)
        self.assertEqual(source_claim_problems(
            "the provider's own message is replaced, not kept",
            "Commandem recognizes the shape and shows a generic limit line",
            True,
            "25d0584f6 on main",
            "fixed in 1.0.0-beta.1",
            True,
            True,
        ), [])


if __name__ == "__main__":
    unittest.main()
