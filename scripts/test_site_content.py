"""Publication controls: drafts, future dates, stable RSS and explicit outputs."""
import json
from pathlib import Path
import tempfile
import unittest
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


if __name__ == "__main__":
    unittest.main()
