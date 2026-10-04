"""Version explicitly published styles and controls, preserving file preview."""
from hashlib import sha256
from html.parser import HTMLParser
from urllib.parse import urlparse

STYLES = ("site.css", "content.css")
CONTROL = "site.js"


def style_urls(root):
    return {name: "./" + name + "?v=" + sha256(
        (root / "gallery" / name).read_bytes()).hexdigest()[:16] for name in STYLES}


def version_stylesheets(root, html):
    for name, url in style_urls(root).items():
        html = html.replace('href="./' + name + '"', 'href="' + url + '"')
    return html


def script_url(root):
    return "./" + CONTROL + "?v=" + sha256(
        (root / "gallery" / CONTROL).read_bytes()).hexdigest()[:16]


def version_scripts(root, html):
    return html.replace('src="./' + CONTROL + '"', 'src="' + script_url(root) + '"')


def script_errors(root, public_pages):
    errors = []
    actual = root / "dist" / CONTROL
    if not actual.is_file() or actual.read_bytes() != (root / "gallery" / CONTROL).read_bytes():
        errors.append("built shared script differs from reviewed source: " + CONTROL)
    expected = script_url(root)
    for name in public_pages:
        page = root / "dist" / name
        if not page.is_file():
            continue
        links = StylesheetLinks()
        links.feed(page.read_text())
        for url in links.scripts:
            if urlparse(url).path.endswith("/" + CONTROL) and url != expected:
                errors.append(name + ": stale or unreviewed shared script URL")
    return errors


class StylesheetLinks(HTMLParser):
    def __init__(self):
        super().__init__()
        self.urls = []
        self.scripts = []

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if tag == "link" and "stylesheet" in attrs.get("rel", "").split():
            self.urls.append(attrs.get("href", ""))
        if tag == "script" and "src" in attrs:
            self.scripts.append(attrs["src"])


def stylesheet_errors(root, public_pages):
    errors = []
    urls = style_urls(root)
    for name in STYLES:
        actual = root / "dist" / name
        if not actual.is_file() or actual.read_bytes() != (root / "gallery" / name).read_bytes():
            errors.append("built stylesheet differs from reviewed source: " + name)
    for name in public_pages:
        page = root / "dist" / name
        if not page.is_file():
            continue  # The publication checker reports missing pages separately.
        links = StylesheetLinks()
        links.feed(page.read_text())
        if not links.urls or any(url not in urls.values() for url in links.urls):
            errors.append(name + ": missing, stale or unreviewed stylesheet URL")
    return errors
