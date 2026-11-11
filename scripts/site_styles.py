"""Version explicitly published styles and controls, preserving file preview."""
from hashlib import sha256
from html.parser import HTMLParser
from urllib.parse import urlparse

STYLES = ("site.css", "content.css", "clickwindow.css")
CONTROL = "site.js"
CONTROLS = (CONTROL, "content.js", "clickwindow-manifest.js", "clickwindow.js")


def style_urls(root):
    return {name: "./" + name + "?v=" + sha256(
        (root / "gallery" / name).read_bytes()).hexdigest()[:16] for name in STYLES}


def version_stylesheets(root, html):
    for name, url in style_urls(root).items():
        html = html.replace('href="./' + name + '"', 'href="' + url + '"')
    return html


def script_url(root, name=CONTROL):
    if name not in CONTROLS:
        raise ValueError("unreviewed shared script: " + name)
    return "./" + name + "?v=" + sha256(
        (root / "gallery" / name).read_bytes()).hexdigest()[:16]


def version_scripts(root, html):
    for name in CONTROLS:
        html = html.replace('src="./' + name + '"', 'src="' + script_url(root, name) + '"')
    return html


def script_errors(root, public_pages):
    errors = []
    for name in CONTROLS:
        actual = root / "dist" / name
        if not actual.is_file() or actual.read_bytes() != (root / "gallery" / name).read_bytes():
            errors.append("built shared script differs from reviewed source: " + name)
    expected = {name: script_url(root, name) for name in CONTROLS}
    for name in public_pages:
        page = root / "dist" / name
        if not page.is_file():
            continue
        links = StylesheetLinks()
        links.feed(page.read_text())
        for url in links.scripts:
            control = urlparse(url).path.rsplit("/", 1)[-1]
            if control in expected and url != expected[control]:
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
