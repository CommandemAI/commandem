"""Coverage of declared surfaces, not certification of runtime capabilities."""
from html.parser import HTMLParser
import json
from pathlib import Path
import re
from reference_inventory import inventory, coverage_errors
from reference_quality import quality_errors


def unique_object(pairs):
    out = {}
    for key, value in pairs:
        if key in out:
            raise ValueError("duplicate reference key: " + key)
        out[key] = value
    return out


class Targets(HTMLParser):
    def __init__(self):
        super().__init__()
        self.ids, self.links, self.duplicates = set(), set(), set()

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        if values.get("id"):
            if values["id"] in self.ids:
                self.duplicates.add(values["id"])
            self.ids.add(values["id"])
        if tag == "a" and values.get("href"):
            self.links.add(values["href"].removeprefix("./"))


def reference_errors(root: Path):
    errors = quality_errors(root / "gallery")
    try:
        folder = root / "gallery"
        coverage = json.loads((folder / "reference-coverage.json").read_text(), object_pairs_hook=unique_object)
        if set(coverage) != {"schema", "reviewed", "source", "surfaces"} or type(coverage["schema"]) is not int or coverage["schema"] != 1:
            raise ValueError("invalid reference coverage schema")
        review = json.loads((folder / "docs-review.json").read_text(), object_pairs_hook=unique_object)
        if any(coverage[field] != review[field] for field in ("reviewed", "source")):
            errors.append("reference review differs from handbook source/date")
        errors.extend(coverage_errors(inventory(root), coverage))
        index = Targets()
        index.feed((folder / "reference.html").read_text())
        parsed = {}
        for entry in coverage["surfaces"].values():
            if set(entry) != {"evidence", "target"}:
                raise ValueError("unexpected surface coverage fields")
            target = entry["target"]
            if not re.fullmatch(r"reference[-a-z]*\.html#[a-z][a-z0-9-]*", target):
                # Never read an unvalidated path, even when coverage already
                # reported it as malformed.
                continue
            if target not in index.links:
                errors.append("reference search index omits: " + target)
            page, anchor = target.split("#")
            if page not in parsed:
                parsed[page] = Targets()
                parsed[page].feed((folder / page).read_text())
            if anchor not in parsed[page].ids:
                errors.append("reference target missing: " + target)
        cli = json.loads((folder / "reference-cli.json").read_text(), object_pairs_hook=unique_object)
        if cli.get("schema_version") != 1 or not cli.get("verbs"):
            raise ValueError("invalid CLI reference contract")
        cli_targets = Targets()
        cli_targets.feed((folder / "reference-cli.html").read_text())
        names = set()
        for verb in cli["verbs"]:
            name = verb["name"]
            if name in names:
                raise ValueError("duplicate CLI verb")
            names.add(name)
            target = "reference-cli.html#command-" + name
            if "command-" + name not in cli_targets.ids or target not in index.links:
                errors.append("CLI reference target missing: " + name)
        if {i.removeprefix("command-") for i in cli_targets.ids if i.startswith("command-")} != names:
            errors.append("CLI page differs from reviewed command set")
        for page, parser in list(parsed.items()) + [("reference.html", index), ("reference-cli.html", cli_targets)]:
            if parser.duplicates:
                errors.append("duplicate reference anchors: " + page)
        return errors
    except (OSError, ValueError, TypeError, KeyError, AttributeError) as exc:
        return errors + ["invalid reference evidence: " + str(exc)]
