"""Explicit publication inputs and deterministic feeds; no private-tree globbing."""
from datetime import date, datetime, timezone
from email.utils import format_datetime
import json
from pathlib import Path
import re
from xml.etree import ElementTree as ET

LEGACY_PAGES = ("index", "gallery", "storefront", "playground", "privacy", "security", "docs", "404")
CONTENT_PAGES = (
    "guide-first-project", "guide-accounts", "guide-saved-views", "guide-verified-run",
    "guide-collaboration", "guide-handoff", "releases", "release-notes", "capabilities",
    "troubleshooting", "support", "contribute", "research", "research-codex-pilot",
    "research-scoring-audit", "journal",
    "reference", "reference-workspaces", "reference-project", "reference-planning",
    "reference-context", "reference-profiles", "reference-collaboration", "reference-navigation",
    "reference-settings", "reference-preferences", "reference-cli",
)
ORIGIN = "https://commandem.app"


def articles(root: Path):
    data = json.loads((root / "gallery/journal.json").read_text())
    if data.get("schema") != 1 or data.get("edition") != "pre-release":
        raise ValueError("unreviewed Journal schema or release posture")
    cutoff = date.fromisoformat(data["prepared"])
    out, seen = [], set()
    for article in data["articles"]:
        slug = article["slug"]
        if not re.fullmatch(r"journal-[a-z0-9-]+", slug) or slug in seen:
            raise ValueError("invalid or duplicate Journal slug")
        seen.add(slug)
        if type(article["draft"]) is not bool:
            raise ValueError("Journal draft must be an explicit boolean")
        if article["category"] not in ("Development", "Research", "Release"):
            raise ValueError("unknown Journal category")
        day = date.fromisoformat(article["date"])
        if article["draft"] or day > cutoff:
            continue
        if not article["title"].strip() or not article["description"].strip():
            raise ValueError("missing Journal title or description")
        if not (root / "gallery" / (slug + ".html")).is_file():
            raise ValueError("Journal source page is missing")
        out.append(article)
    return sorted(out, key=lambda a: (a["date"], a["slug"]), reverse=True)


def pages(root: Path):
    return tuple(p + ".html" for p in LEGACY_PAGES + CONTENT_PAGES) + tuple(a["slug"] + ".html" for a in articles(root))


def xml_text(tree):
    ET.indent(tree, space="  ")
    return '<?xml version="1.0" encoding="utf-8"?>\n' + ET.tostring(tree, encoding="unicode") + "\n"


def feed(root: Path):
    rss = ET.Element("rss", version="2.0")
    channel = ET.SubElement(rss, "channel")
    for tag, text in (("title", "Commandem Journal"), ("link", ORIGIN + "/journal"),
                      ("description", "Prepared pre-release development and research articles; not a public release announcement."),
                      ("language", "en")):
        ET.SubElement(channel, tag).text = text
    for article in articles(root):
        item = ET.SubElement(channel, "item")
        url = ORIGIN + "/" + article["slug"]
        for tag, value in (("title", article["title"]), ("link", url),
                           ("description", article["description"]), ("category", article["category"]),
                           ("pubDate", format_datetime(datetime.fromisoformat(article["date"]).replace(tzinfo=timezone.utc)))):
            ET.SubElement(item, tag).text = value
        ET.SubElement(item, "guid", isPermaLink="true").text = url
    return xml_text(rss)


def sitemap(root: Path):
    tree = ET.Element("urlset", xmlns="http://www.sitemaps.org/schemas/sitemap/0.9")
    for name in pages(root):
        if name == "404.html":
            continue
        url = ET.SubElement(tree, "url")
        ET.SubElement(url, "loc").text = ORIGIN + ("/" if name == "index.html" else "/" + name.removesuffix(".html"))
    return xml_text(tree)
