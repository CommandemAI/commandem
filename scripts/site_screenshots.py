"""Content-address only already-public fixture screenshots, never the repo tree.

Source HTML keeps its human-readable file-preview URLs. The built site uses a
byte-derived filename alias, without depending on an edge cache's query key.
Allowlisted original filenames remain published for existing full-size links/bookmarks.
Retired originals can remain local archives without entering the built site.
"""
from collections import Counter
from hashlib import sha256
from html.parser import HTMLParser
from pathlib import Path
import posixpath
import re
import shutil
from urllib.parse import unquote, urlsplit

# Existing assets were published by the old gallery/shots copy glob.
# November 5 component additions are a local reviewed draft; deployment still
# requires owner approval. The explicit list never expands by tree glob.
# A new screenshot needs an explicit publication review, not a new glob hit.
# "03-detail.png" was removed here (Mission m-914cd4b5, 2026-10-21): it was
# never linked from any gallery/*.html page (confirmed by grep across
# gallery/, docs/, scripts/ and README.md) and its only Snapshot.swift render
# path showed a permanent "Connecting... (resolving the commandem binary)"
# state with no source capture in this repo to regenerate it from -- see
# docs/website-media-status.md's prior disclosure of the same defect.
# November 11: Usage, Launch and Debrief real-data originals are retired from
# publication. Their local archive bytes stay; source HTML must not reference them.
# November 19: the project-overview capture is retired too (real fleet names and
# token totals; no page linked it). 32-feed (real repo names) and
# 44-experiments-current (real study ids and spend) are retired the same way.
SCREENSHOTS = (
    "cw-overview.png", "cw-overview.webp", "cw-plan.png", "cw-plan.webp",
    "cw-chat.png", "cw-chat.webp", "cw-bridge.png", "cw-bridge.webp",
    "cw-review.png", "cw-review.webp",
    "cw-overview-expanded.png", "cw-overview-expanded.webp", "cw-plan-expanded.png", "cw-plan-expanded.webp",
    "cw-chat-expanded.png", "cw-chat-expanded.webp", "cw-bridge-expanded.png", "cw-bridge-expanded.webp",
    "cw-review-expanded.png", "cw-review-expanded.webp",
    "cw-chat-dual.png", "cw-chat-dual.webp", "cw-chat-dual-expanded.png", "cw-chat-dual-expanded.webp", "cw-overview-dual.png", "cw-overview-dual.webp", "cw-overview-dual-expanded.png", "cw-overview-dual-expanded.webp", "cw-plan-dual.png", "cw-plan-dual.webp", "cw-plan-dual-expanded.png", "cw-plan-dual-expanded.webp", "cw-state-needs.png", "cw-state-needs.webp", "cw-state-active.png", "cw-state-active.webp", "cw-state-codex.png", "cw-state-codex.webp", "cw-state-antigravity.png", "cw-state-antigravity.webp", "cw-state-notifications.png", "cw-state-notifications.webp", "cw-state-palette.png", "cw-state-palette.webp", "cw-state-profile.png", "cw-state-profile.webp",
    "crop-chat.png", "crop-chat.webp", "crop-chat-approval.png", "crop-chat-approval.webp", "crop-plan-board.png", "crop-plan-board.webp",
    "crop-review.png", "crop-review.webp",
    "20261105-seven-button-bar.png", "20261105-seven-button-bar.webp",
    "01-command-center-current.png", "01-command-center-current.webp",
    "01-overview.png", "01-overview.webp",
    "20-session-graph.png", "20-session-graph.webp",
    "23-plan-current.png", "23-plan-current.webp",
    "23-roadmap-board.png", "23-roadmap-board.webp",
    "24-peer-review.png", "24-peer-review.webp",
    "44-context-current.png", "44-context-current.webp",
    "44-replay-current.png", "44-replay-current.webp",
    "60-monitor-current.png", "60-monitor-current.webp",
)
PREFIXES = ("./shots/", "shots/", "/shots/")
ATTRIBUTES = {"a": {"href"}, "img": {"src", "srcset"}, "source": {"srcset"}}
ATTRIBUTE_RE = re.compile(r'''\s+([^\s=/>]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+))''')
ALIAS_RE = re.compile(r"(.+)\.([0-9a-f]{16})(\.(?:png|webp))\Z")


def original_name(name):
    if name in SCREENSHOTS:
        return name
    alias = ALIAS_RE.fullmatch(name)
    if alias:
        original = alias[1] + alias[3]
        if original in SCREENSHOTS:
            return original
    return None


def source_path(root, name):
    if name not in SCREENSHOTS:
        raise ValueError("unreviewed screenshot: " + name)
    folder = root / "gallery/shots"
    path = folder / name
    if folder.is_symlink() or path.is_symlink() or not path.is_file():
        raise ValueError("missing or linked reviewed screenshot: " + name)
    return path


def screenshot_urls(root):
    urls = {}
    for name in SCREENSHOTS:
        digest = sha256(source_path(root, name).read_bytes()).hexdigest()[:16]
        file = Path(name)
        urls[name] = "./shots/" + file.stem + "." + digest + file.suffix
    return urls


def screenshot_reference(url):
    """Recognize only local shots URLs; remote URLs are not ours to rewrite."""
    parsed = urlsplit(url)
    if parsed.scheme or parsed.netloc:
        return None
    normalized = posixpath.normpath(unquote(parsed.path))
    if not normalized.startswith(("shots/", "/shots/")):
        return None
    name = normalized.split("/", 2)[-1] if normalized.startswith("/") else normalized[6:]
    prefix = next((prefix for prefix in PREFIXES if parsed.path == prefix + name), None)
    original = original_name(name)
    if prefix is None or original is None:
        raise ValueError("unreviewed screenshot URL: " + url)
    return original, prefix, name, parsed.query, parsed.fragment


def version_url(url, urls):
    ref = screenshot_reference(url)
    if ref is None:
        return url
    original, prefix, name, query, fragment = ref
    if query or fragment or name != original:
        # Do not erase a source error or silently turn an old alias into a new
        # one. The verifier rejects stale aliases and unsupported URL suffixes.
        return url
    return prefix + urls[original].removeprefix("./shots/")


def each_url(value, srcset=False):
    if srcset:
        return [item.strip().split()[0] for item in value.split(",") if item.strip()]
    return [value]


class ScreenshotReferences(HTMLParser):
    def __init__(self, html, urls=None):
        super().__init__()
        self.urls = urls
        self.refs = []
        self.edits = []
        self.line_offsets = [0]
        # Match HTMLParser's newline accounting, not str.splitlines()'s wider
        # Unicode/CR-only separator set, so edits keep their original offsets.
        self.line_offsets.extend(match.end() for match in re.finditer("\n", html))
        self.feed(html)

    def handle_starttag(self, tag, attrs):
        allowed = ATTRIBUTES.get(tag, set())
        for key, value in attrs:
            if key in allowed and value is not None:
                self.refs.extend(each_url(value, key == "srcset"))
        if self.urls is None or not allowed:
            return
        raw = self.get_starttag_text()
        edits = []
        for match in ATTRIBUTE_RE.finditer(raw):
            key = match[1].lower()
            if key not in allowed:
                continue
            group = next(i for i in (2, 3, 4) if match[i] is not None)
            value = match[group]
            if key == "srcset":
                # Preserve whitespace, density/width descriptors and other
                # candidates exactly. Only the candidate URL token changes.
                new = re.sub(r"(^|,)\s*([^\s,]+)", lambda candidate: candidate[0].replace(
                    candidate[2], version_url(candidate[2], self.urls), 1), value)
            else:
                new = version_url(value, self.urls)
            if new != value:
                edits.append((match.start(group), match.end(group), new))
        for start, end, new in reversed(edits):
            raw = raw[:start] + new + raw[end:]
        if edits:
            line, column = self.getpos()
            start = self.line_offsets[line - 1] + column
            self.edits.append((start, start + len(self.get_starttag_text()), raw))

    handle_startendtag = handle_starttag


def version_screenshots(root, html, urls=None):
    parser = ScreenshotReferences(html, screenshot_urls(root) if urls is None else urls)
    for start, end, new in reversed(parser.edits):
        html = html[:start] + new + html[end:]
    return html


def copy_screenshots(root, urls):
    """Publish only the legacy allowlist and its current content aliases."""
    if urls != screenshot_urls(root):
        raise ValueError("screenshot aliases differ from reviewed source identity")
    folder = root / "dist/shots"
    if folder.is_symlink():
        raise ValueError("built screenshots directory must not be a symlink")
    folder.mkdir(exist_ok=True)
    expected = set(SCREENSHOTS) | {url.removeprefix("./shots/") for url in urls.values()}
    for path in folder.iterdir():
        if path.is_symlink() or not path.is_file() or original_name(path.name) is None:
            raise ValueError("unreviewed built screenshot: " + path.name)
    # Delete only generated aliases for reviewed stems. Never recursively
    # clean dist or delete an unknown output to hide a publication error.
    for path in folder.iterdir():
        if path.name not in expected:
            path.unlink()
    for name in SCREENSHOTS:
        source = source_path(root, name)
        shutil.copy2(source, folder / name)
        shutil.copy2(source, folder / urls[name].removeprefix("./shots/"))


def screenshot_errors(root, public_pages):
    errors = []
    try:
        urls = screenshot_urls(root)
    except (OSError, ValueError) as exc:
        return [str(exc)]
    expected = set(SCREENSHOTS) | {url.removeprefix("./shots/") for url in urls.values()}
    folder = root / "dist/shots"
    if folder.is_symlink():
        return ["built screenshots directory must not be a symlink"]
    actual = {path.name for path in folder.iterdir()} if folder.is_dir() else set()
    for name in sorted(expected - actual):
        errors.append("missing built screenshot: " + name)
    for name in sorted(actual - expected):
        errors.append("unreviewed or stale built screenshot: " + name)
    for name in sorted(actual & expected):
        path = folder / name
        if path.is_symlink() or not path.is_file() or path.read_bytes() != source_path(root, original_name(name)).read_bytes():
            errors.append("built screenshot differs from reviewed source: " + name)
    for name in public_pages:
        page = root / "dist" / name
        if not page.is_file():
            continue
        actual_refs = []
        for url in ScreenshotReferences(page.read_text()).refs:
            try:
                ref = screenshot_reference(url)
                if ref is not None:
                    actual_refs.append(url)
                    original, prefix, _, query, fragment = ref
                    expected_url = prefix + urls[original].removeprefix("./shots/")
                    if url != expected_url or query or fragment:
                        errors.append(name + ": stale or unversioned screenshot URL: " + url)
            except ValueError as exc:
                errors.append(name + ": " + str(exc))
        source = root / "gallery" / name
        if not source.is_file():
            errors.append("missing screenshot-reference source page: " + name)
            continue
        expected_refs = []
        for url in ScreenshotReferences(source.read_text()).refs:
            try:
                if screenshot_reference(url) is not None:
                    expected_refs.append(version_url(url, urls))
            except ValueError as exc:
                errors.append(name + ": " + str(exc))
        if Counter(actual_refs) != Counter(expected_refs):
            errors.append(name + ": built screenshot references differ from reviewed source")
    return errors
