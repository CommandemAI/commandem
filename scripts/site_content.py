"""Explicit publication inputs and deterministic feeds; no private-tree globbing."""
from datetime import date, datetime, timezone
from email.utils import format_datetime
import json
import os
from pathlib import Path
import re
import urllib.error
import urllib.request
from xml.etree import ElementTree as ET

LEGACY_PAGES = ("index", "gallery", "storefront", "playground", "privacy", "terms", "security", "docs", "404")
CONTENT_PAGES = (
    "guide-first-project", "guide-accounts", "guide-saved-views", "guide-verified-run",
    "guide-conversations", "guide-collaboration", "guide-handoff", "releases", "release-notes", "capabilities",
    "troubleshooting", "known-issues", "support", "contribute", "research", "research-codex-pilot",
    "research-scoring-audit", "research-completion-integrity", "journal",
    "reference", "reference-workspaces", "reference-project", "reference-planning",
    "reference-context", "reference-profiles", "reference-collaboration", "reference-navigation",
    "reference-settings", "reference-preferences", "reference-cli",
)
RESEARCH_ASSETS = ("papers/commandem-completion-integrity-2026-10-18.pdf",)
ORIGIN = "https://commandem.ai"
PUBLIC_REPO_URL = "https://github.com/CommandemAI/commandem"
# Launch switch: False until the repository and its releases are public. While
# False the home page shows the pre-launch block and links nowhere into the repo.
PUBLIC_RELEASE_LIVE = False
PUBLIC_SITE_TOKENS = {
    "__REPO_URL__": PUBLIC_REPO_URL,
    "__DOWNLOAD_URL__": PUBLIC_REPO_URL + "/releases/latest",
    "__RELEASES_ATOM_URL__": PUBLIC_REPO_URL + "/releases.atom",
    "__WATCH_URL__": PUBLIC_REPO_URL + "/releases",
    "__DISCUSSIONS_URL__": PUBLIC_REPO_URL + "/discussions",
    "__LICENSE_URL__": PUBLIC_REPO_URL + "/blob/main/LICENSE",
}


RELEASES_DATA = Path(__file__).resolve().parent.parent / "gallery" / "releases.json"
RELEASE_MATRIX_MARKER = "<!--RELEASE-MATRIX-->"
RELEASE_STATUSES = ("Beta", "Preview", "Coming", "Not released")
SHA256_HEX = re.compile(r"[0-9a-f]{64}")


def matrix_errors(data):
    """Problems in the releases data file; an empty list means it is usable."""
    errors = []
    if data.get("schema") != 1:
        errors.append("releases.json: unknown schema")
    ids = set()
    for p in data.get("products", []):
        pid = p.get("id", "?")
        if pid in ids:
            errors.append("releases.json: duplicate product " + pid)
        ids.add(pid)
        for key in ("name", "kind", "status", "status_pre", "version", "version_pre", "platforms", "install", "updates", "limit"):
            if not str(p.get(key, "")).strip():
                errors.append("releases.json: %s is missing %s" % (pid, key))
        if p.get("status") not in RELEASE_STATUSES:
            errors.append("releases.json: %s has an unknown status" % pid)
        art = p.get("artifact")
        if art is not None and not (str(art.get("url", "")).startswith("https://") and SHA256_HEX.fullmatch(str(art.get("sha256", "")))):
            errors.append("releases.json: %s has an artifact without an https URL and a SHA-256" % pid)
    if not data.get("products"):
        errors.append("releases.json: no products")
    return errors


def _inline(text):
    import html as h
    return re.sub(r"`([^`]+)`", r"<code>\1</code>", h.escape(text))


def render_release_matrix(data, live):
    """The product matrix as HTML. A product renders a download link only when
    the page is LIVE and its artifact carries an https URL and a SHA-256; the
    state before approval has no link at all."""
    errors = matrix_errors(data)
    if errors:
        raise ValueError("; ".join(errors))
    cards = []
    for p in data["products"]:
        art = p.get("artifact")
        status = p["status"] if live else p["status_pre"]
        css = status.split(":")[-1].strip().lower().replace(" ", "-")
        if live and art:
            download = '<a href="%s">Download</a> (SHA-256 <code>%s</code>)' % (art["url"], art["sha256"])
        elif live and p["status"] in ("Beta",):
            download = "In the Downloads table above."
        elif live:
            download = "No download is listed for this product."
        else:
            download = "No approved public download is listed yet."
        rows = [("Version", p["version"] if live else p["version_pre"]), ("Platforms", p["platforms"]),
                ("Install", p["install"] if live else p.get("install_pre", p["install"])), ("Updates", p["updates"]), ("Key limit", p["limit"])]
        ref = str(p.get("limit_ref", "")).strip()
        body = "".join("<dt>%s</dt><dd>%s</dd>" % (k, _inline(v) + (' <a href="./known-issues.html#%s">Known issues</a>' % ref if k == "Key limit" and ref else "")) for k, v in rows)
        cards.append('<article class="product" id="product-%s"><header><h3>%s</h3><span class="label status-%s">%s</span></header>'
                     '<p class="kind">%s</p><dl>%s<dt>Download</dt><dd>%s</dd></dl></article>'
                     % (p["id"], _inline(p["name"]), css, _inline(status), _inline(p["kind"]), body, download))
    return '<div class="product-matrix">%s</div>' % "".join(cards)


def expand_release_matrix(html, live):
    if RELEASE_MATRIX_MARKER not in html:
        return html
    data = json.loads(RELEASES_DATA.read_text())
    return html.replace(RELEASE_MATRIX_MARKER, render_release_matrix(data, live))


def apply_launch_state(html, live=None):
    """Render the selected launch variant and remove disabled feature markup."""
    live = PUBLIC_RELEASE_LIVE if live is None else live
    notify = os.environ.get("COMMANDEM_SITE_ACCOUNT_NOTIFY") == "1"
    html = re.sub(r"<!--ACCOUNT-NOTIFY-->(.*?)<!--/ACCOUNT-NOTIFY-->",
                  lambda match: match[1] if notify else "", html, flags=re.S)
    html = expand_release_matrix(html, live)
    keep, drop = ("LIVE", "PRE") if live else ("PRE", "LIVE")
    html = re.sub(r"<!--LAUNCH:%s-->.*?<!--/LAUNCH:%s-->" % (drop, drop), "", html, flags=re.S)
    return html.replace("<!--LAUNCH:%s-->" % keep, "").replace("<!--/LAUNCH:%s-->" % keep, "")


RELEASE_API_URL = "https://api.github.com/repos/CommandemAI/commandem/releases/latest"
# Release-day tokens: the release script replaces each with the real digest. The
# LIVE build refuses while any page still carries it.
SHA256_PLACEHOLDER = "__RELEASE_SHA256_"  # prefix of __RELEASE_SHA256_DESKTOP__ and __RELEASE_SHA256_CLI__


# Desktop archive as scripts/package-app.sh names it. The CLI zip is lowercase
# (commandem-cli-...) and must not satisfy this.
DESKTOP_ZIP = re.compile(r"Commandem-.+-macos-(?:arm64|universal)\.zip")


def fetch_url(url):
    """Default fetcher for the LIVE gate: (status, body bytes). Never used by PRE
    builds or tests; tests inject their own fetcher."""
    request = urllib.request.Request(url, headers={"User-Agent": "commandem-site-build", "Accept": "application/json, text/html"})
    try:
        with urllib.request.urlopen(request, timeout=20) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, b""
    except OSError:
        return 0, b""


def verify_download_target(url, fetch=fetch_url, api_url=RELEASE_API_URL):
    """Refuse a LIVE build unless the Download target resolves to a published,
    regular (not prerelease, not draft) release that carries the Desktop zip
    and its .sha256, named as scripts/package-app.sh writes them.
    `fetch(url)` returns (status, body bytes). Raises ValueError on any failure."""
    status, _ = fetch(url)
    if status != 200:
        raise ValueError("download target %s returned HTTP %s, not 200" % (url, status))
    status, body = fetch(api_url)
    if status != 200:
        raise ValueError("latest-release lookup %s returned HTTP %s, not 200" % (api_url, status))
    try:
        release = json.loads(body)
    except ValueError:
        raise ValueError("latest-release lookup did not return JSON")
    if release.get("prerelease") or release.get("draft"):
        raise ValueError("latest release is a prerelease or draft; publish it as a regular release")
    names = {str(a.get("name", "")) for a in release.get("assets", [])}
    zips = sorted(n for n in names if DESKTOP_ZIP.fullmatch(n))
    if not zips:
        raise ValueError("latest release has no Commandem Desktop zip (Commandem-<version>-b<build>-macos-arm64|universal.zip)")
    if not any(z + ".sha256" in names for z in zips):
        raise ValueError("latest release has no .sha256 file for the Commandem Desktop zip")


def live_gate(root: Path, fetch=fetch_url):
    """Everything that must hold before PUBLIC_RELEASE_LIVE may build."""
    verify_download_target(PUBLIC_SITE_TOKENS["__DOWNLOAD_URL__"], fetch)
    left = [name for name in pages(root)
            if SHA256_PLACEHOLDER in apply_launch_state((root / "gallery" / name).read_text(), live=True)]
    if left:
        raise ValueError("release SHA-256 placeholder still present in: " + ", ".join(left))


def articles(root: Path):
    data = json.loads((root / "gallery/journal.json").read_text())
    edition = data.get("edition")
    if data.get("schema") != 1 or edition not in ("pre-release", "release"):
        raise ValueError("unreviewed Journal schema or release posture")
    cutoff = date.fromisoformat(data["prepared"])
    # The release edition names the release date. Entries up to `prepared` are
    # as before; a "Release" entry dated on or after `released` (the release-day
    # post and later release notes) is also published. Dates after `prepared`
    # in any other category stay held back. Pre-release editions never publish
    # a Release entry past the cutoff.
    released = None
    if edition == "release":
        if not data.get("released"):
            raise ValueError("release edition needs a released date")
        released = date.fromisoformat(data["released"])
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
        release_day = released is not None and article["category"] == "Release" and day >= released
        if article["draft"] or (day > cutoff and not release_day):
            continue
        if not article["title"].strip() or not article["description"].strip():
            raise ValueError("missing Journal title or description")
        if not (root / "gallery" / (slug + ".html")).is_file():
            raise ValueError("Journal source page is missing")
        out.append(article)
    return sorted(out, key=lambda a: (a["date"], a["slug"]), reverse=True)


def pages(root: Path):
    return tuple(p + ".html" for p in LEGACY_PAGES + CONTENT_PAGES) + tuple(a["slug"] + ".html" for a in articles(root))


_INTERNAL_HTML = re.compile(r'(href="|url=)\./([a-z0-9-]+)\.html(?=[#"\s>])')


def clean_links(html):
    """Rewrite internal ./page.html links to root-relative clean paths
    (./security.html -> /security, ./index.html -> /, fragments kept). Applied
    to built pages only; the gallery/ sources keep .html so they open from disk."""
    def sub(m):
        return m.group(1) + ("/" if m.group(2) == "index" else "/" + m.group(2))
    return _INTERNAL_HTML.sub(sub, html)


def clean_route(name):
    """Cloudflare Pages' clean URL for a built page: /privacy from privacy.html,
    / from index.html. The 404 page keeps its own path (the _redirects contract
    serves it on an unknown route, not as a browseable clean URL)."""
    if name == "404.html":
        return None
    return "/" if name == "index.html" else "/" + name.removesuffix(".html")


def clean_routes(root: Path):
    """The browseable clean URLs, in reviewed page order. Shared by the sitemap
    and the clean-route cache headers so the two can never name a different set."""
    seen, routes = set(), []
    for name in pages(root):
        route = clean_route(name)
        if route is not None and route not in seen:
            seen.add(route)
            routes.append(route)
    return routes


# HTML freshness for clean routes. Must stay a single max-age directive per
# path: Cloudflare Pages CONCATENATES every matching _headers rule's
# Cache-Control (verified live -- GET /index.html returned
# "public, no-transform, public, max-age=0, must-revalidate", the /* and /*.html
# rules combined), so adding a max-age to the broad /* glob would collide with
# /shots/*'s own max-age. Clean routes only match /* (the request path has no
# .html), so each gets its OWN rule here; no-transform and the security headers
# are inherited from /*. The value mirrors the authored /*.html policy, so an
# HTML page revalidates identically whether reached by clean route or .html.
CLEAN_ROUTE_CACHE_CONTROL = "public, max-age=0, must-revalidate"


def clean_route_headers(root: Path):
    """Generated Cloudflare Pages _headers rules giving every clean route an
    explicit HTML freshness policy. Appended to the copied gallery/_headers by
    build-gallery.py; derived from the reviewed page list so it never drifts as
    Journal articles are published."""
    lines = [
        "",
        "# Clean-route HTML freshness (generated from the reviewed page list).",
        "# Cloudflare Pages matches _headers on the request path, so a clean URL",
        "# (/privacy, not /privacy.html) only hits /* and would otherwise carry no",
        "# max-age -- browser heuristic caching, undefined freshness. Each route",
        "# below revalidates explicitly; no max-age is added to a broad glob, so no",
        "# path ever carries two conflicting max-age directives.",
    ]
    for route in clean_routes(root):
        lines.append(route)
        lines.append("  Cache-Control: " + CLEAN_ROUTE_CACHE_CONTROL)
    return "\n".join(lines) + "\n"


def xml_text(tree):
    ET.indent(tree, space="  ")
    return '<?xml version="1.0" encoding="utf-8"?>\n' + ET.tostring(tree, encoding="unicode") + "\n"


def feed_description(root: Path):
    data = json.loads((root / "gallery/journal.json").read_text())
    if data.get("edition") == "release":
        return "Commandem development and research articles and release notes."
    return "Prepared pre-release development and research articles; not a public release announcement."


def feed(root: Path):
    rss = ET.Element("rss", version="2.0")
    channel = ET.SubElement(rss, "channel")
    for tag, text in (("title", "Commandem Journal"), ("link", ORIGIN + "/journal"),
                      ("description", feed_description(root)),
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
    for route in clean_routes(root):
        if route == "/gallery":
            continue  # a redirect to /storefront, not a page to index
        url = ET.SubElement(tree, "url")
        ET.SubElement(url, "loc").text = ORIGIN + route
    return xml_text(tree)


# Cloudflare Web Analytics beacon (public token by design). Added once per built
# page by scripts/build-gallery.py; verify-site.py requires exactly one.
BEACON_TAG = ('<script defer src="https://static.cloudflareinsights.com/beacon.min.js" '
              'data-cf-beacon=\'{"token": "65e4961597884f8fb1b66fbbc665255a"}\'></script>')
