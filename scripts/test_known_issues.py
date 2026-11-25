#!/usr/bin/env python3
"""Checks for docs/known-issues.json and its two generated views. Fictional-free: reads the repo only."""
import json
from pathlib import Path
import re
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
            "em-dash": lambda es: es[0].update(symptom="a — b"),
        }
        for name, fn in cases.items():
            with self.subTest(name):
                self.assertTrue(mutate(fn), f"checker missed: {name}")


if __name__ == "__main__":
    unittest.main()
