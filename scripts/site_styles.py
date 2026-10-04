"""Version only the two explicitly published stylesheets, preserving file preview."""
from hashlib import sha256
from html.parser import HTMLParser

STYLES = ("site.css", "content.css")


def style_urls(root):
    return {name: "./" + name + "?v=" + sha256(
        (root / "gallery" / name).read_bytes()).hexdigest()[:16] for name in STYLES}


def version_stylesheets(root, html):
    for name, url in style_urls(root).items():
        html = html.replace('href="./' + name + '"', 'href="' + url + '"')
    return html


class StylesheetLinks(HTMLParser):
    def __init__(self):
        super().__init__()
        self.urls = []

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if tag == "link" and "stylesheet" in attrs.get("rel", "").split():
            self.urls.append(attrs.get("href", ""))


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
