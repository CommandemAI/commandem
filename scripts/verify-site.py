#!/usr/bin/env python3
"""Verify the built static site before deployment.

This is intentionally dependency-free. It proves the build contains the
release-facing pages and assets, catches local broken links, and protects the
current product vocabulary from regressing to the retired IA.
"""

from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import unquote, urlparse
import sys
from site_content import pages, CONTENT_PAGES, articles, feed, sitemap, clean_routes
from site_styles import version_stylesheets, stylesheet_errors, version_scripts, script_errors
from site_screenshots import version_screenshots, screenshot_errors
from verify_reference import reference_errors as feature_reference_errors
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parent.parent
DIST = ROOT / "dist"
REQUIRED = {
    "index.html", "gallery.html", "playground.html", "storefront.html",
    "privacy.html", "security.html", "docs.html", "404.html", "_redirects", "_headers",
    "sitemap.xml", "robots.txt", "manifest.webmanifest",
}
REQUIRED.update(pages(ROOT))
REQUIRED.update(("content.css", "content.js", "site.css", "site.js", "feed.xml"))
REQUIRED.add("reference.js")


class References(HTMLParser):
    def __init__(self):
        super().__init__()
        self.refs = []
        self.ids = set()
        self.scripts = []
        self.code_samples = 0
        self.pre_depth = 0

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        if tag == "pre":
            self.pre_depth += 1
        if tag == "code" and self.pre_depth:
            self.code_samples += 1
        if tag == "script" and values.get("src"):
            self.scripts.append(values["src"])
        if values.get("id"):
            self.ids.add(values["id"])
        for key in ("href", "src"):
            if key in values:
                self.refs.append(values[key])
        if "srcset" in values:
            self.refs.extend(item.strip().split()[0]
                             for item in values["srcset"].split(","))

    def handle_endtag(self, tag):
        if tag == "pre":
            self.pre_depth = max(0, self.pre_depth - 1)


def parse_headers(text):
    """Cloudflare Pages _headers -> {path-pattern: {Header: value}}. A line with
    no leading whitespace starts a rule; indented lines add headers; # is a
    comment. Later rules for the same pattern merge (last value wins per header),
    matching how the file is authored (one block per pattern)."""
    rules, current = {}, None
    for raw in text.splitlines():
        if not raw.strip() or raw.lstrip().startswith("#"):
            continue
        if raw[:1].isspace():
            if current is not None and ":" in raw:
                key, _, value = raw.strip().partition(":")
                rules.setdefault(current, {})[key.strip()] = value.strip()
        else:
            current = raw.strip()
            rules.setdefault(current, {})
    return rules


def cache_freshness_errors(text):
    """Clean-route HTML freshness + anti-contradiction contract. This is the
    check that would have caught the original mismatch: a clean URL (/privacy)
    matched only /* and carried no max-age, so HTML freshness was undefined. It
    also guards the trap that makes the naive fix wrong -- Cloudflare CONCATENATES
    every matching rule's Cache-Control, so a max-age on the broad /* glob would
    collide with /shots/*'s max-age."""
    errors = []
    rules = parse_headers(text)
    broad = rules.get("/*", {}).get("Cache-Control", "")
    if "max-age" in broad:
        errors.append("broad /* rule must not set max-age (Cloudflare concatenates "
                      "matching rules; it would collide with /shots/* and clean routes)")
    for route in clean_routes(ROOT):
        cache = rules.get(route, {}).get("Cache-Control", "")
        if "max-age" not in cache or "must-revalidate" not in cache:
            errors.append(f"clean route {route} has no explicit HTML freshness "
                          "(needs max-age + must-revalidate)")
    return errors


def code_copy_errors(root: Path):
    errors = []
    for page in sorted(root.glob("*.html")):
        parser = References()
        parser.feed(page.read_text())
        if parser.code_samples and not any(urlparse(src).path == "./site.js" for src in parser.scripts):
            errors.append(page.name + ": code samples missing shared copy controls")
    return errors


def local_target(page: Path, ref: str, root: Path = DIST):
    parsed = urlparse(ref)
    if parsed.scheme or parsed.netloc:
        return None
    clean = unquote(parsed.path)
    if not clean:
        return page if parsed.fragment else None
    if clean.startswith("/"):
        clean = clean[1:]
        base = root
    else:
        base = page.parent
    target = (base / clean).resolve()
    if clean.endswith("/") or clean == "":
        target /= "index.html"
    return target


def reference_errors(root: Path):
    errors = []
    pages = {}
    for page in sorted(root.glob("*.html")):
        parser = References()
        parser.feed(page.read_text())
        pages[page.resolve()] = parser
    for page, parser in pages.items():
        for ref in parser.refs:
            target = local_target(page, ref, root)
            if target is None:
                continue
            if not target.is_relative_to(root.resolve()) or not target.exists():
                errors.append(f"{page.name}: broken local reference {ref}")
                continue
            fragment = unquote(urlparse(ref).fragment)
            if fragment and target in pages and fragment not in pages[target].ids:
                errors.append(f"{page.name}: missing local fragment {ref}")
    return errors


def main():
    errors = []
    missing = sorted(REQUIRED - {p.name for p in DIST.iterdir()}) if DIST.is_dir() else sorted(REQUIRED)
    if missing:
        errors.append("missing build outputs: " + ", ".join(missing))

    # Both layouts are a contract: file:// preview and the published build.
    errors.extend(reference_errors(ROOT / "gallery"))
    errors.extend(reference_errors(DIST))
    errors.extend(code_copy_errors(ROOT / "gallery"))
    errors.extend(code_copy_errors(DIST))
    errors.extend(feature_reference_errors(ROOT))
    actual_pages = {p.name for p in DIST.glob("*.html")}
    if actual_pages != set(pages(ROOT)):
        errors.append("built HTML differs from explicit reviewed publication inputs")
    errors.extend(stylesheet_errors(ROOT, pages(ROOT)))
    errors.extend(script_errors(ROOT, pages(ROOT)))
    errors.extend(screenshot_errors(ROOT, pages(ROOT)))
    for name in ("feed.xml", "sitemap.xml"):
        expected = feed(ROOT) if name == "feed.xml" else sitemap(ROOT)
        for folder in (ROOT / "gallery", DIST):
            try:
                text = (folder / name).read_text()
                ET.fromstring(text)
                if text != expected:
                    errors.append(f"{folder.name}/{name}: differs from publication metadata")
            except (OSError, ET.ParseError) as exc:
                errors.append(f"invalid {folder.name}/{name}: {exc}")
    journal = (ROOT / "gallery/journal.html").read_text()
    for article in articles(ROOT):
        if f'href="./{article["slug"]}.html"' not in journal:
            errors.append("Journal index missing article: " + article["slug"])
    for slug in CONTENT_PAGES + tuple(a["slug"] for a in articles(ROOT)):
        path = DIST / (slug + ".html")
        text = path.read_text() if path.is_file() else ""
        for required in ('name="description"', 'rel="canonical"', 'name="commandem-content-reviewed"',
                         'name="commandem-content-source"', 'href="#main"', 'id="main"',
                         'href="./docs.html"', 'href="./releases.html"', 'href="./journal.html"'):
            if required not in text:
                errors.append(f"{slug}: missing content/navigation contract {required}")
        if '<h2 id="' not in text or len(text) < 3000:
            errors.append(slug + ": content is a placeholder rather than a structured page")

    homepage = (DIST / "index.html").read_text() if (DIST / "index.html").is_file() else ""
    required_copy = [
        "local-first orchestration layer for coding agents",
        "Local-first · provider-neutral · evidence-backed",
        "Command + proof", "Plan", "Monitor", "Experiments", "Replay",
        "Profiles + privacy",
    ]
    for phrase in required_copy:
        if phrase not in homepage:
            errors.append(f"homepage missing current product language: {phrase}")
    for retired in (
        "Session graph", "No hosted backend, no telemetry",
        "Commandem never sees your code", "local-first command center for",
        "sovereign agentic-orchestration layer",
    ):
        if retired in homepage:
            errors.append(f"homepage contains retired or overbroad claim: {retired}")
    readme = (ROOT / "README.md").read_text()
    if "The local-first orchestration layer for coding agents." not in readme:
        errors.append("README is not aligned to the public product category")
    if "sovereign agentic-orchestration layer" in readme:
        errors.append("README contains the retired primary category")
    manifest = (DIST / "manifest.webmanifest").read_text()
    if "local-first orchestration layer for coding agents" not in manifest:
        errors.append("manifest is not aligned to the public product category")
    if 'rel="canonical"' not in homepage:
        errors.append("homepage has no canonical URL")
    if 'href="./docs.html"' not in homepage:
        errors.append("homepage has no local-preview-compatible Docs entry")
    docs_path = DIST / "docs.html"
    docs = docs_path.read_text() if docs_path.is_file() else ""
    for phrase in ('aria-label="Primary navigation"', 'aria-current="page"',
                   'name="commandem-docs-reviewed"', 'name="commandem-docs-source"',
                   'href="#main"', 'id="main"'):
        if phrase not in docs:
            errors.append(f"Docs missing navigation/freshness contract: {phrase}")
    for category in ("start", "configure", "work", "collaborate", "connect", "recover", "reference"):
        if f'href="#{category}"' not in docs or f'id="{category}"' not in docs:
            errors.append(f"Docs missing task category: {category}")
    if docs_path.is_file() and docs != version_screenshots(ROOT, version_scripts(ROOT, version_stylesheets(ROOT, (ROOT / "gallery" / "docs.html").read_text()))):
        errors.append("Docs source and offline build differ")
    redirects = (DIST / "_redirects").read_text() if (DIST / "_redirects").is_file() else ""
    directives = "\n".join(line for line in redirects.splitlines()
                           if line.strip() and not line.lstrip().startswith("#"))
    if "/*  /404.html  404" not in directives:
        errors.append("unknown routes do not have an explicit 404 contract")
    for redundant in ("/privacy.html", "/security.html", "/playground.html"):
        if redundant in directives:
            errors.append(f"redirect contract overrides Pages clean URLs: {redundant}")
    headers = (DIST / "_headers").read_text() if (DIST / "_headers").is_file() else ""
    for header in ("Content-Security-Policy", "Strict-Transport-Security", "Permissions-Policy"):
        if header not in headers:
            errors.append(f"deployment headers missing {header}")
    if "immutable" in headers:
        errors.append("unversioned site assets must not be cached immutable")
    if "Cache-Control: public, no-transform" not in headers:
        errors.append("reviewed payload preservation missing: hosting must not inject analytics")
    errors.extend(cache_freshness_errors(headers))

    if errors:
        print("site verification failed:", file=sys.stderr)
        for error in errors:
            print("- " + error, file=sys.stderr)
        return 1
    print(f"site verification passed: {len(list(DIST.glob('*.html')))} pages, local references intact")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
