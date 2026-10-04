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


if __name__ == "__main__":
    unittest.main()
