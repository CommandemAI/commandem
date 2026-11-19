"""Website bypass landmarks; browser focus/a11y are separate runtime checks."""
from collections import Counter
from html.parser import HTMLParser
from pathlib import Path
import os,re,unittest
ROOT=Path(os.environ.get('COMMANDEM_WEBSITE_TEST_ROOT',Path(__file__).resolve().parent.parent))
# gallery.html was retired to a bare redirect on 2026-10-21 (docs/design-marketplace-preview.md);
# it keeps no navigation, so the bypass contract covers the five live pages.
PAGES=('index','storefront','playground','privacy','security')
class Structure(HTMLParser):
 def __init__(self,text):
  super().__init__();self.elements=[];self.feed(text)
 def handle_starttag(self,tag,attrs):self.elements.append((tag,dict(attrs)))
def skip_errors(text):
 nodes=Structure(text).elements;ids=Counter(a['id'] for _,a in nodes if 'id' in a);links=[(i,a) for i,(t,a) in enumerate(nodes) if t=='a' and a.get('class','').split()==['site-skip']]
 out=[]
 if len(links)!=1:return ['exactly one skip link required']
 i,a=links[0]
 if a.get('href')!='#main':out.append('wrong target')
 if any(t in ('a','button','input','select','textarea','summary') for t,_ in nodes[:i]):out.append('skip link is not first keyboard control')
 mains=[a for t,a in nodes if t=='main']
 if len(mains)!=1 or mains[0].get('id')!='main' or mains[0].get('tabindex')!='-1':out.append('one focusable main landmark required')
 if ids.get('main')!=1:out.append('target missing or duplicated')
 return out
class Website697SkipTests(unittest.TestCase):
 def test_actual_five_pages_have_first_bypass_to_focusable_main(self):
  for page in PAGES:
   with self.subTest(page=page):self.assertEqual(skip_errors((ROOT/'gallery'/f'{page}.html').read_text()),[])
 def test_static_checker_has_discriminating_controls(self):
  healthy='<body><a class="site-skip" href="#main">Skip to content</a><nav><a href="/">Home</a></nav><main id="main" tabindex="-1"><h1>Fixture</h1></main></body>'
  self.assertEqual(skip_errors(healthy),[])
  mutations={
   'missing skip':healthy.replace('<a class="site-skip" href="#main">Skip to content</a>',''),
   'wrong target':healthy.replace('href="#main"','href="#grid"'),
   'late skip':healthy.replace('<body>','<body><a href="/wrong">Before bypass</a>'),
   'duplicate target':healthy.replace('</body>','<div id="main"></div></body>'),
   'not programmatically focusable':healthy.replace(' tabindex="-1"',''),
   'nested landmarks':healthy.replace('</main>','<main></main></main>')}
  for name,changed in mutations.items():
   with self.subTest(control=name):self.assertTrue(skip_errors(changed))
 def test_storefront_catalog_identity_and_live_region_survive(self):
  # The 2026-10-21 storefront rebuild replaced the single #grid with a #sections
  # container (per-kind sections); the live-region contract moved with it.
  nodes=Structure((ROOT/'gallery'/'storefront.html').read_text()).elements;region=[(t,a) for t,a in nodes if a.get('id')=='sections'];self.assertEqual(len(region),1);self.assertEqual(region[0][0],'div');self.assertEqual(region[0][1].get('aria-live'),'polite')
 def test_skip_focus_rule_reveals_bypass_without_changing_other_skip_class(self):
  css=(ROOT/'gallery/site.css').read_text();self.assertRegex(css,r'\.site-skip\s*\{[^}]*position:fixed');self.assertRegex(css,r'\.site-skip:focus\s*\{[^}]*transform:none')
if __name__=='__main__':unittest.main()
