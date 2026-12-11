"""Publication controls: drafts, future dates, stable RSS and explicit outputs."""
import json
from pathlib import Path
import tempfile
import re
import unittest
from unittest.mock import patch
from xml.etree import ElementTree as ET
import site_content as content


class ContentTests(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.TemporaryDirectory()
        self.addCleanup(self.folder.cleanup)
        self.root = Path(self.folder.name)
        (self.root / "gallery").mkdir()
        self.article = {"slug": "journal-example", "title": "Checks & limits",
                        "description": "Not <all> outcomes", "category": "Research",
                        "date": "2026-10-04", "draft": False}
        self.data = {"schema": 1, "edition": "pre-release", "prepared": "2026-10-04",
                     "articles": [self.article]}
        (self.root / "gallery/journal-example.html").write_text("fixture")
        self.save()

    def save(self):
        (self.root / "gallery/journal.json").write_text(json.dumps(self.data))

    def test_feed_is_deterministic_escaped_and_has_stable_identity(self):
        text = content.feed(self.root)
        self.assertEqual(text, content.feed(self.root))
        item = ET.fromstring(text).find("channel/item")
        self.assertEqual(item.findtext("title"), "Checks & limits")
        self.assertEqual(item.findtext("description"), "Not <all> outcomes")
        self.assertEqual(item.findtext("guid"), content.ORIGIN + "/journal-example")
        self.assertIn("journal-example.html", content.pages(self.root))
        self.article["title"] = "Corrected title"
        self.save()
        self.assertEqual(ET.fromstring(content.feed(self.root)).findtext("channel/item/guid"), item.findtext("guid"))

    def test_draft_and_future_article_never_enter_output_or_feed(self):
        for change in ({"draft": True}, {"date": "2026-10-05"}):
            old = dict(self.article)
            self.article.update(change)
            self.save()
            self.assertNotIn("journal-example.html", content.pages(self.root))
            self.assertEqual(ET.fromstring(content.feed(self.root)).findall("channel/item"), [])
            self.article.update(old)

    def release_edition(self, **extra):
        self.data.update(edition="release", released="2026-11-27", prepared="2026-11-21")
        self.data.update(extra)
        self.article.update(category="Release", date="2026-11-27", slug="journal-example")
        self.save()

    def test_release_edition_publishes_the_release_day_entry(self):
        # the release-day entry is dated after `prepared`; the old cutoff dropped it
        self.release_edition()
        self.assertIn("journal-example.html", content.pages(self.root))
        item = ET.fromstring(content.feed(self.root)).find("channel/item")
        self.assertIsNotNone(item)
        self.assertNotIn("not a public release announcement",
                         ET.fromstring(content.feed(self.root)).findtext("channel/description"))
        self.article["date"] = "2026-12-02"  # a later release-notes post also counts
        self.save()
        self.assertIn("journal-example.html", content.pages(self.root))

    def test_release_edition_still_holds_back_early_release_and_other_future_entries(self):
        self.release_edition()
        self.article["date"] = "2026-11-26"  # a Release entry before the release date and after prepared
        self.save()
        self.assertNotIn("journal-example.html", content.pages(self.root))
        self.article.update(date="2026-11-30", category="Development")  # other categories keep the cutoff
        self.save()
        self.assertNotIn("journal-example.html", content.pages(self.root))

    def test_release_edition_needs_a_release_date_and_pre_release_never_publishes_future_release_entries(self):
        self.release_edition()
        del self.data["released"]
        self.save()
        with self.assertRaises(ValueError):
            content.articles(self.root)
        self.data.update(edition="pre-release")
        self.article.update(category="Release", date="2026-11-27")
        self.save()
        self.assertNotIn("journal-example.html", content.pages(self.root))
        self.data["edition"] = "bogus"
        self.save()
        with self.assertRaises(ValueError):
            content.articles(self.root)

    def test_invalid_duplicate_and_missing_page_refused(self):
        for key, value in (("slug", "../private"), ("draft", "false"),
                           ("category", "Unreviewed"), ("title", "")):
            old = self.article[key]
            self.article[key] = value
            self.save()
            with self.assertRaises(ValueError):
                content.articles(self.root)
            self.article[key] = old
        self.data["articles"].append(dict(self.article))
        self.save()
        with self.assertRaises(ValueError):
            content.articles(self.root)
        self.data["articles"].pop()
        self.save()
        (self.root / "gallery/journal-example.html").unlink()
        with self.assertRaises(ValueError):
            content.articles(self.root)

    def test_sitemap_only_explicit_pages_not_arbitrary_html(self):
        (self.root / "gallery/private-notes.html").write_text("not publication input")
        text = content.sitemap(self.root)
        self.assertNotIn("private-notes", text)
        self.assertNotIn("/404", text)
        self.assertIn("/guide-first-project", text)

    def test_clean_routes_cover_index_and_articles_but_not_404(self):
        routes = content.clean_routes(self.root)
        self.assertIn("/", routes)                      # homepage, not /index
        self.assertIn("/privacy", routes)
        self.assertIn("/journal-example", routes)       # a dynamic article
        self.assertNotIn("/404", routes)                # error page is not browseable
        self.assertNotIn("/index", routes)
        self.assertEqual(len(routes), len(set(routes)))  # no duplicate rule paths
        # The headers and the sitemap name the exact same set -- one source.
        self.assertEqual(set(routes), {content.clean_route(n) for n in content.pages(self.root)} - {None})

    def test_clean_route_headers_give_every_page_revalidating_freshness(self):
        text = content.clean_route_headers(self.root)
        for route in content.clean_routes(self.root):
            self.assertIn(route + "\n", text)
        # Every freshness rule revalidates and carries exactly one max-age.
        for line in text.splitlines():
            if line.strip().startswith("Cache-Control:"):
                self.assertIn("must-revalidate", line)
                self.assertEqual(line.count("max-age"), 1)
        # A newly published article must inherit a freshness rule, never ship bare.
        self.assertIn("/journal-example\n", text)

    def test_clean_route_headers_add_no_max_age_to_a_broad_glob(self):
        # The trap the design note warns about: a max-age on /* or /shots/*
        # would concatenate into a contradictory Cache-Control. The generated
        # block must only ever name concrete clean routes -- so inspect the RULE
        # lines (unindented, non-comment), not the explanatory comments.
        rule_lines = [ln for ln in content.clean_route_headers(self.root).splitlines()
                      if ln and not ln[0].isspace() and not ln.lstrip().startswith("#")]
        self.assertTrue(rule_lines)
        for line in rule_lines:
            self.assertNotIn("*", line)        # no glob
            self.assertFalse(line.startswith("/shots"))
            self.assertTrue(line.startswith("/"))


class LaunchSectionTests(unittest.TestCase):
    ROOT = Path(__file__).resolve().parent.parent

    def test_home_page_download_section_is_built_from_one_repo_constant(self):
        html = (self.ROOT / "gallery/index.html").read_text()
        for token, url in content.PUBLIC_SITE_TOKENS.items():
            if token == "__REPO_URL__":
                self.assertEqual(url, content.PUBLIC_REPO_URL)
                continue
            self.assertIn(token, html)
            self.assertTrue(url.startswith(content.PUBLIC_REPO_URL + "/"))
        for label in ("Download the beta for Mac (Apple silicon)", "Release feed", "Watch releases on GitHub",
                      "Join the discussion", "hello@commandem.ai"):
            self.assertIn(label, html)
        self.assertTrue(content.PUBLIC_SITE_TOKENS["__RELEASES_ATOM_URL__"].endswith("/releases.atom"))
        with patch.dict("os.environ", {"COMMANDEM_SITE_ACCOUNT_NOTIFY": "0"}):
            for live in (False, True):
                self.assertNotIn("<form", content.apply_launch_state(html, live=live))

    def test_launch_switch_both_states(self):
        html = (self.ROOT / "gallery/index.html").read_text()
        pre = content.apply_launch_state(html, live=False)
        self.assertIn("Public release coming soon", pre)
        self.assertIn("Private beta for invited Mac testers now. Open-source release coming soon.", pre)
        self.assertIn("Free and open source at public release", pre)
        self.assertIn("Apache-2.0 (source release coming soon)", pre)
        self.assertNotIn("early December", pre)
        self.assertNotIn("Apache-2.0 licensed", pre)
        self.assertIn("Free Agentic Orchestrator</title>", pre)
        self.assertNotIn("Open-Source Agentic", pre)
        self.assertNotIn("next week", pre)
        self.assertIn("Join the Discord", pre)
        self.assertIn("https://commandem.ai/discord", pre)
        self.assertNotIn("Follow @CommandemAI on X", pre)
        for tok in content.PUBLIC_SITE_TOKENS:
            self.assertNotIn(tok, pre)
        for label in ("Download for Mac", "Release feed", "Watch releases", "Join the discussion"):
            self.assertNotIn(label, pre)
        self.assertNotIn("<!--LAUNCH", pre)
        live = content.apply_launch_state(html, live=True)
        for token in content.PUBLIC_SITE_TOKENS:
            if token == "__REPO_URL__":
                continue  # used by the research source note, not the home page
            self.assertIn(token, live)
        self.assertIn("Download the beta for Mac (Apple silicon)", live)
        self.assertNotIn("Public beta coming", live)
        hero = live[live.index('<section class="hero">'):live.index('id="app-window"')]
        final = live[live.index('<section class="final">'):live.index("</main>")]
        # LIVE keeps beta wording and the license; Discord is the nav button, the pre-launch closing call and the footer icon.
        self.assertNotIn("Join the Discord", hero)
        self.assertNotIn("Join the Discord", final)
        self.assertIn("Join the Discord</a>", pre[pre.index('<section class="final">'):pre.index("</main>")])
        self.assertNotIn("Join the Discord", pre[pre.index('<section class="hero">'):pre.index('id="app-window"')])
        for part in (hero, final):
            self.assertIn("beta", part.lower())
            self.assertIn("Apache-2.0 licensed", part)
        self.assertIn("public beta", hero.lower())
        self.assertNotIn('class="btn ghost" href="__RELEASES_ATOM_URL__"', final)
        self.assertIn("Download the beta", live[:live.index("<main")])
        self.assertNotIn("<!--LAUNCH", live)

    def test_prelaunch_pages_never_link_into_the_repo(self):
        # Explicitly the PRE variant, so this stays green when the flag flips on
        # release day; the LIVE variant is covered by test_site_live_variant.py.
        for name in content.pages(self.ROOT):
            html = content.apply_launch_state((self.ROOT / "gallery" / name).read_text(), live=False)
            for tok in content.PUBLIC_SITE_TOKENS:
                self.assertNotIn(tok, html, name)
            self.assertNotIn("github.com/CommandemAI/commandem", html, name)

    def test_guess_redirects_precede_the_404_catch_all(self):
        rules = [ln.split() for ln in (self.ROOT / "gallery/_redirects").read_text().splitlines()
                 if ln.strip() and not ln.lstrip().startswith("#")]
        order = [r[0] for r in rules]
        self.assertIn(["/download", "/releases", "301"], rules)
        self.assertIn(["/guides", "/docs", "301"], rules)
        self.assertEqual(order[-1], "/*")
        self.assertLess(order.index("/download"), order.index("/*"))

    def test_capability_matrix_states_the_gemini_approval_limit(self):
        html = (self.ROOT / "gallery/capabilities.html").read_text()
        row = re.search(r"<tr><th scope=\"row\">Owner Ask and Deny rules enforced</th>(.*?)</tr>", html).group(1)
        self.assertIn("Limited; can skip your Ask and Deny rules", row)
        self.assertEqual(row.count("<td>"), 5)
        self.assertNotIn("best effort", row)
        self.assertNotIn("<td>Unknown</td>", row)
        self.assertIn("not yet verified against a real model", row)

    def test_user_facing_text_has_no_retired_label_em_dash_or_british_spelling(self):
        british = re.compile(r"\b(colour|behaviour|centre|licence|organis\w*|optimis(?:e|es|ed|ing|ation)|favourite|cancelled|grey|recognis\w*)\b", re.I)
        problems = []
        for name in content.pages(self.ROOT):
            html = (self.ROOT / "gallery" / name).read_text()
            html = html.replace("transcriptColourRaw", "")  # a frozen source identifier
            html = re.sub(r"<script.*?</script>|<style.*?</style>", "", html, flags=re.S)
            text = re.sub(r"<code>.*?</code>|(?:href|id)=\"[^\"]*\"|commandem swarm", "", html, flags=re.S)  # the verb and anchors keep their names
            if "\u2014" in text:
                problems.append((name, "em-dash"))
            if re.search(r"\bswarms?\b", text, re.I):
                problems.append((name, "Swarm label"))
            if british.search(text):
                problems.append((name, british.search(text).group(0)))
        self.assertEqual(problems, [])

    def test_support_page_sends_help_to_the_support_address(self):
        html = (content.RELEASES_DATA.parent / "support.html").read_text()
        self.assertIn('mailto:support@commandem.ai">support@commandem.ai</a> for help', html)
        self.assertNotIn("hello@commandem.ai", html)

    def test_sitemap_omits_the_gallery_redirect(self):
        locs = re.findall(r"<loc>(.*?)</loc>", content.sitemap(self.ROOT))
        self.assertNotIn("https://commandem.ai/gallery", locs)
        self.assertIn("https://commandem.ai/storefront", locs)

    def test_security_txt_is_complete(self):
        text = (self.ROOT / "gallery/.well-known/security.txt").read_text()
        self.assertIn("Contact: mailto:security@commandem.ai", text)
        self.assertIn("Canonical: https://commandem.ai/.well-known/security.txt", text)
        self.assertRegex(text, r"Expires: 20\d\d-\d\d-\d\dT")

    def test_legal_pages_carry_open_graph_tags(self):
        for name in ("docs", "privacy", "security"):
            html = (self.ROOT / "gallery" / (name + ".html")).read_text()
            for tag in ("og:type", "og:title", "og:description", "og:url", "og:image", "twitter:card"):
                self.assertIn(tag, html, name)

    def test_every_page_is_launch_ready_when_switched_on(self):
        """Rendering all pages with live=True must leave no pre-launch sentence
        and no leftover marker; the switch has to cover the whole site."""
        banned = ("Private builds", "No approved public download", "No public release is announced",
                  "No public installer", "public release in preparation", "Public release is in preparation",
                  "repository decision", "Pre-release", "pre-release build", "Public beta coming",
                  "not a public release announcement", "not a packaged release")
        problems = []
        for name in content.pages(self.ROOT):
            html = content.apply_launch_state((self.ROOT / "gallery" / name).read_text(), live=True)
            html = re.sub(r"<meta [^>]*>", "", html)  # internal edition stamps, not visible copy
            for phrase in banned:
                if phrase.lower() in html.lower():
                    problems.append((name, phrase))
            if "LAUNCH:" in html:
                problems.append((name, "LAUNCH marker"))
        self.assertEqual(problems, [])

    def test_pre_launch_text_does_not_contradict_itself(self):
        for name in content.pages(self.ROOT):
            html = content.apply_launch_state((self.ROOT / "gallery" / name).read_text(), live=False)
            if "Public release coming soon" in html:
                self.assertNotIn("repository decision", html, name)

    def test_research_source_note_follows_launch_state(self):
        html = (self.ROOT / "gallery/research-completion-integrity.html").read_text()
        pre = content.apply_launch_state(html, live=False)
        live = content.apply_launch_state(html, live=True)
        self.assertIn("private until the public release", pre)
        self.assertNotIn("is public", pre)
        self.assertIn("__REPO_URL__", live)
        self.assertNotIn("private until", live)
        self.assertNotIn("github.com/Scarcrux/commandem", html)

    def test_headers_pin_hsts_six_months_without_preload(self):
        text = (self.ROOT / "gallery/_headers").read_text()
        self.assertIn("Strict-Transport-Security: max-age=15552000; includeSubDomains\n", text)
        self.assertNotIn("preload", text)

    def test_csp_allows_cloudflare_web_analytics_hosts(self):
        text = (self.ROOT / "gallery/_headers").read_text()
        self.assertRegex(text, r"script-src [^;]*https://static\.cloudflareinsights\.com")
        self.assertRegex(text, r"connect-src [^;]*https://cloudflareinsights\.com")

    def test_privacy_discloses_site_analytics_and_index_scopes_telemetry_to_app(self):
        priv = (self.ROOT / "gallery/privacy.html").read_text()
        self.assertIn("Cloudflare Web Analytics", priv)
        self.assertIn("cookieless", priv)
        self.assertIn("No telemetry in the app", (self.ROOT / "gallery/index.html").read_text())

    def test_no_commandem_app_links_outside_registry(self):
        import re, subprocess
        out = subprocess.run(["git", "ls-files", "gallery", "README.md", "SECURITY.md", "CONTRIBUTING.md",
                              "CODE_OF_CONDUCT.md", ".github"], cwd=self.ROOT, capture_output=True, text=True).stdout.split()
        bad = [f for f in out if re.search(r"(?<![\w.-])commandem\.app(?![\w-])", (self.ROOT / f).read_text(errors="ignore"))]
        self.assertEqual(bad, [])


class FooterSocialLinkTests(unittest.TestCase):
    """Only active accounts show; SOCIAL_LINKS in site_content.py is the one list."""

    def pages_with_footer(self):
        gallery = Path(__file__).resolve().parent.parent / "gallery"
        return [(p, p.read_text()) for p in sorted(gallery.glob("*.html")) if "<footer" in p.read_text()]

    def community(self, html, live):
        rendered = content.apply_launch_state(html, live=live)
        footer = rendered[rendered.index("<footer"):rendered.index("</footer>")]
        self.assertIn('<p class="footer-community"><span class="sr-only">Community: </span>', footer)
        return footer.split('<p class="footer-community">')[1]

    def test_pre_footer_shows_reddit_and_discord(self):
        pages = self.pages_with_footer()
        self.assertGreater(len(pages), 30)
        for page, html in pages:
            self.assertIn(content.SOCIAL_MARKER, html, page.name)
            community = self.community(html, False)
            self.assertEqual(re.findall(r'aria-label="([A-Za-z]+)"', community), ["Reddit", "Discord"], page.name)
            self.assertIn('href="https://commandem.ai/discord"', community, page.name)
            self.assertNotIn("<script", community, page.name)

    def test_live_footer_adds_github_only(self):
        for page, html in self.pages_with_footer():
            community = self.community(html, True)
            self.assertEqual(re.findall(r'aria-label="([A-Za-z]+)"', community), ["Reddit", "GitHub", "Discord"], page.name)
            self.assertIn('href="%s"' % content.PUBLIC_REPO_URL, community, page.name)

    def test_inactive_accounts_appear_nowhere_in_the_built_pages(self):
        for page, html in self.pages_with_footer():
            for live in (False, True):
                rendered = content.apply_launch_state(html, live=live)
                for host in ("x.com/", "bsky.app", "linkedin.com", "youtube.com", "tiktok.com"):
                    self.assertNotIn(host, rendered, "%s (live=%s) links %s" % (page.name, live, host))

    def test_turning_an_account_on_is_one_list_edit(self):
        original = list(content.SOCIAL_LINKS)
        try:
            content.SOCIAL_LINKS[0] = ("X", "https://x.com/CommandemAI", True, False, content.SOCIAL_LINKS[0][4])
            self.assertIn('aria-label="X"', content.render_social(False))
        finally:
            content.SOCIAL_LINKS[:] = original


class ScreenshotViewerHookTests(unittest.TestCase):
    ANCHOR = re.compile(r'<a\b[^>]*\bhref="(?:\./|/)?shots/[^"]*"[^>]*>')

    def test_every_screenshot_link_carries_the_viewer_hook_and_page_loads_the_script(self):
        gallery = Path(__file__).resolve().parent.parent / "gallery"
        total = 0
        for page in sorted(gallery.glob("*.html")):
            text = page.read_text()
            anchors = self.ANCHOR.findall(text)
            if not anchors:
                continue
            for anchor in anchors:
                total += 1
                self.assertIn("data-shot-viewer", anchor, "%s: %s" % (page.name, anchor))
            self.assertIn('src="./site.js"', text, "%s has screenshot links but no site.js" % page.name)
        self.assertGreater(total, 10)

    def test_built_dist_ships_the_viewer_on_those_pages(self):
        dist = Path(__file__).resolve().parent.parent / "dist"
        if not (dist / "site.js").exists():
            self.skipTest("dist not built")
        self.assertIn("createViewer", (dist / "site.js").read_text())
        for page in dist.glob("*.html"):
            text = page.read_text()
            if self.ANCHOR.search(text):
                self.assertIn("data-shot-viewer", text, page.name)
                self.assertRegex(text, r'src="\./site\.js[^"]*"', page.name)

    def test_built_dist_has_no_internal_html_links(self):
        dist = Path(__file__).resolve().parent.parent / "dist"
        if not (dist / "index.html").exists():
            self.skipTest("dist not built")
        bad = re.compile(r'(?:href="|url=)\./[a-z0-9-]+\.html[#"\s>]')
        for page in dist.glob("*.html"):
            self.assertIsNone(bad.search(page.read_text()), page.name)
        for page in dist.glob("*.html"):
            for target in re.findall(r'href="(/[a-z0-9-]*)(?:#[^"]*)?"', page.read_text()):
                name = "index" if target == "/" else target[1:]
                self.assertTrue((dist / (name + ".html")).is_file() or (dist / name / "index.html").is_file(), page.name + " -> " + target)

    def test_clean_links_rewrites_pages_and_keeps_assets(self):
        out = content.clean_links('<a href="./docs.html#install">x</a><a href="./index.html">h</a>'
                                  '<meta content="0; url=./storefront.html"><img src="./shots/a.png"><a href="./site.js">')
        self.assertIn('href="/docs#install"', out)
        self.assertIn('href="/"', out)
        self.assertIn('url=/storefront"', out)
        self.assertIn('./shots/a.png', out)
        self.assertIn('href="./site.js"', out)


class LiveGateTests(unittest.TestCase):
    ROOT = Path(__file__).resolve().parent.parent
    ASSETS = ("Commandem-1.0.0-beta.2-b11350-macos-arm64.dmg", "Commandem-1.0.0-beta.2-b11350-macos-arm64.zip",
              "SHA256SUMS.txt", "appcast.xml")
    RELEASE = {"prerelease": False, "draft": False, "assets": [{"name": n} for n in ASSETS]}

    @classmethod
    def fetcher(cls, download=200, api=200, release=None):
        body = json.dumps(cls.RELEASE if release is None else release).encode()
        def fetch(url):
            return (api, body) if url == content.RELEASE_API_URL else (download, b"")
        return fetch

    def test_good_release_passes(self):
        content.verify_download_target(content.PUBLIC_SITE_TOKENS["__DOWNLOAD_URL__"], self.fetcher())

    def test_failing_fetchers_refuse(self):
        url = content.PUBLIC_SITE_TOKENS["__DOWNLOAD_URL__"]
        bad = (self.fetcher(download=404), lambda u: (0, b""), self.fetcher(api=404),
               self.fetcher(release=dict(self.RELEASE, prerelease=True)),
               self.fetcher(release=dict(self.RELEASE, draft=True)),
               self.fetcher(release={"prerelease": False, "assets": [{"name": "notes.txt"}]}),
               self.fetcher(release={"prerelease": False, "assets": [{"name": "Commandem-1.0.0-beta.2.dmg"}]}),
               # only the lowercase CLI zip: must not pass as the Desktop app
               self.fetcher(release={"prerelease": False, "assets": [{"name": "commandem-cli-1.0.0-beta.1-darwin-arm64.zip"},
                                                                    {"name": "SHA256SUMS.txt"}]}),
               # the zip (updater archive) alone is not the download
               self.fetcher(release={"prerelease": False, "assets": [{"name": n} for n in (self.ASSETS[1], self.ASSETS[2])]}),
               # the disk image without any checksum source
               self.fetcher(release={"prerelease": False, "assets": [{"name": n} for n in (self.ASSETS[0], self.ASSETS[1])]}),
               # the disk image and checksums without the updater archive
               self.fetcher(release={"prerelease": False, "assets": [{"name": n} for n in (self.ASSETS[0], self.ASSETS[2])]}))
        for fetch in bad:
            with self.assertRaises(ValueError):
                content.verify_download_target(url, fetch)

    def test_per_artifact_checksum_file_also_passes(self):
        names = ("Commandem-1.0.0-beta.2-b11350-macos-arm64.dmg", "Commandem-1.0.0-beta.2-b11350-macos-arm64.dmg.sha256",
                 "Commandem-1.0.0-beta.2-b11350-macos-arm64.zip")
        content.verify_download_target(content.PUBLIC_SITE_TOKENS["__DOWNLOAD_URL__"],
                                       self.fetcher(release={"prerelease": False, "assets": [{"name": n} for n in names]}))

    def test_live_gate_passes_once_release_checksums_are_filled(self):
        # v1.0.0-beta.2 is published (2026-12-11); the checksums are filled,
        # so the gate no longer finds a placeholder.
        content.live_gate(self.ROOT, self.fetcher())

    def test_live_release_entry_has_the_required_facts(self):
        for name in ("releases.html", "release-notes.html"):
            live = content.apply_launch_state((self.ROOT / "gallery" / name).read_text(), live=True)
            for needle in ("1.0.0-beta.2", "December 2026", "macOS 14", "Apple silicon", "notarized",
                           "b38255ad99ad569e93bdc637479134ff6138cd4759cec5c37006f20d5956b504",
                           "dbdeecde66c1694b314f80d021671590f318ae1052599438c53deefc36227583", "Commandem Desktop (disk image)",
                           "Updater archive (ZIP)", "In-app updates use it", "SHA256SUMS.txt",
                           "Commandem CLI", "Apache-2.0 licensed", "Gemini", "Ask and Deny", "Plan mode is unavailable",
                           "loopback", "Workflow SDK", "Grok", "experimental", "Copilot, OpenCode and Cursor"):
                self.assertIn(needle, live, (name, needle))
            pre = content.apply_launch_state((self.ROOT / "gallery" / name).read_text(), live=False)
            self.assertNotIn("1.0.0-beta.2", pre, name)

    def test_release_matrix_lists_every_product_and_never_links_an_unapproved_file(self):
        data = json.loads(content.RELEASES_DATA.read_text())
        self.assertEqual(content.matrix_errors(data), [])
        names = [p["name"] for p in data["products"]]
        for needle in ("Commandem for Mac", "Commandem CLI", "Commandem Server", "Workflow SDK for Go",
                       "Commandem for iOS", "Commandem for Android", "Web client", "Windows remote preview"):
            self.assertIn(needle, names)
        for live in (False, True):
            html = content.render_release_matrix(data, live)
            for name in names:
                self.assertIn(name, html)
            # The only link a card may carry is the Known issues cross-reference.
            import re
            bare = re.sub(r'<a href="\./known-issues\.html#ki-\d+">Known issues</a>', "", html)
            self.assertEqual(html.count("known-issues.html#ki-"), len(data["products"]))
            self.assertNotIn("<a ", bare, "no product has an approved artifact")
            self.assertNotIn("download=", html)
        # Without an approved artifact the page shows no link; with one, only live pages and only with a SHA-256.
        approved = json.loads(json.dumps(data))
        approved["products"][0]["artifact"] = {"url": "https://example.invalid/a.zip", "sha256": "c" * 64}
        self.assertIn("https://example.invalid/a.zip", content.render_release_matrix(approved, True))
        self.assertNotIn("https://example.invalid/a.zip", content.render_release_matrix(approved, False))
        for bad in ({"url": "https://example.invalid/a.zip"}, {"url": "https://example.invalid/a.zip", "sha256": "zz"},
                    {"url": "http://example.invalid/a.zip", "sha256": "c" * 64}, {"sha256": "c" * 64}):
            broken = json.loads(json.dumps(data))
            broken["products"][1]["artifact"] = bad
            with self.assertRaises(ValueError):
                content.render_release_matrix(broken, True)

    def test_release_page_has_a_roadmap_section_in_both_states(self):
        raw = (self.ROOT / "gallery/releases.html").read_text()
        for live in (False, True):
            html = content.apply_launch_state(raw, live=live)
            self.assertIn('<h2 id="roadmap">Roadmap</h2>', html)
            self.assertIn('href="#roadmap"', html)
            section = html.split('id="roadmap"', 1)[1].split("<h2", 1)[0]
            self.assertNotIn("\u2014", section)
            self.assertIn("a plan, not a commitment", section)

    def test_release_page_expands_the_matrix_in_both_states(self):
        raw = (self.ROOT / "gallery/releases.html").read_text()
        self.assertIn(content.RELEASE_MATRIX_MARKER, raw)
        for live in (False, True):
            html = content.apply_launch_state(raw, live=live)
            self.assertNotIn(content.RELEASE_MATRIX_MARKER, html)
            self.assertIn('id="product-server"', html)
            self.assertIn("Preview", html)

    def test_live_gate_accepts_a_page_set_with_digests_filled(self):
        import shutil, tempfile
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            shutil.copytree(self.ROOT / "gallery", root / "gallery", ignore=shutil.ignore_patterns("shots"))
            for f in (root / "gallery").glob("*.html"):
                text = f.read_text().replace("__RELEASE_SHA256_DESKTOP__", "a" * 64).replace("__RELEASE_SHA256_CLI__", "b" * 64)
                f.write_text(text)
            content.live_gate(root, self.fetcher())

    def test_live_gate_refuses_when_download_is_404(self):
        with self.assertRaises(ValueError):
            content.live_gate(self.ROOT, self.fetcher(download=404))

    def test_pre_render_never_carries_the_placeholder(self):
        for name in content.pages(self.ROOT):
            html = content.apply_launch_state((self.ROOT / "gallery" / name).read_text(), live=False)
            self.assertNotIn(content.SHA256_PLACEHOLDER, html, name)


class AccountNotifySiteTest(unittest.TestCase):
    def test_both_templates_require_the_flag(self):
        gallery = Path(__file__).resolve().parent.parent / "gallery"
        for name, marker in [
            ("index.html", 'action="/account-notify/subscribe"'),
            ("privacy.html", 'id="account-notify"'),
        ]:
            with self.subTest(name=name):
                template = (gallery / name).read_text()
                with patch.dict("os.environ", {"COMMANDEM_SITE_ACCOUNT_NOTIFY": "0"}):
                    self.assertNotIn(marker, content.apply_launch_state(template))
                with patch.dict("os.environ", {"COMMANDEM_SITE_ACCOUNT_NOTIFY": "1"}):
                    enabled = content.apply_launch_state(template)
                    self.assertIn(marker, enabled)
                    self.assertNotIn("<!--ACCOUNT-NOTIFY", enabled)


if __name__ == "__main__":
    unittest.main()


class BoxedLegendPaddingTests(unittest.TestCase):
    def test_storefront_kind_legend_is_padded_inside_its_border(self):
        html = (Path(__file__).resolve().parent.parent / "gallery" / "storefront.html").read_text()
        rule = re.search(r"\.kindsplit \{([^}]*)\}", html).group(1)
        self.assertRegex(rule, r"padding:\s*\d+px \d+px")

    def test_pages_hold_no_em_dashes_in_prose(self):
        for page in sorted((Path(__file__).resolve().parent.parent / "gallery").glob("guide-*.html")):
            self.assertNotIn("\u2014", page.read_text(), page.name)
            self.assertNotIn("&mdash;", page.read_text(), page.name)
