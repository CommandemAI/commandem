#!/usr/bin/env python3
"""Render docs/known-issues.json into its two public views.

docs/known-issues.json is the single source of truth (schema_version 1,
additive). This script writes:
  - the generated block inside docs/known-limitations.md (between the
    known-issues:begin/end markers), and
  - gallery/known-issues.html, the site page "Known issues and limitations".

`known_issues.py --write` regenerates both; `--check` exits 1 if either is
stale. `make gallery` runs --write first so the site build always carries the
current list. Stdlib only.
"""
import html
import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
DATA = ROOT / "docs" / "known-issues.json"
MD = ROOT / "docs" / "known-limitations.md"
PAGE = ROOT / "gallery" / "known-issues.html"
TEMPLATE = ROOT / "gallery" / "troubleshooting.html"
BEGIN = "<!-- known-issues:begin (generated from docs/known-issues.json by scripts/known_issues.py; do not edit by hand) -->"
END = "<!-- known-issues:end -->"
KIND_ORDER = {"known issue": 0, "limitation": 1}
SEV_ORDER = {"high": 0, "medium": 1, "low": 2}
AREA_ORDER = ["chat", "terminal", "design", "dashboards", "loadouts", "squadrons", "agents",
              "accounts", "server", "sdk", "phone", "web", "windows", "cli", "install/updates", "privacy"]
TITLE = "Known issues and limitations"
LEDE = ("Where Commandem 1.0.0-beta.1 does not yet do what you would expect, and what to do instead. "
        "One list, kept current as problems are found and fixed.")


def load():
    return json.loads(DATA.read_text(encoding="utf-8"))


def area_key(area):
    head = area.split("/")[0]
    return (AREA_ORDER.index(head) if head in AREA_ORDER else len(AREA_ORDER), area)


def grouped(entries):
    """Known issues first, then limitations; within a kind, by area then severity."""
    out = {}
    for e in sorted(entries, key=lambda e: (KIND_ORDER[e["kind"]], area_key(e["area"]),
                                            SEV_ORDER[e["severity"]], e["id"])):
        out.setdefault(e["kind"], {}).setdefault(e["area"], []).append(e)
    return out


def meta_line(e):
    bits = [e["severity"] + " severity", ", ".join(e["platforms"]), "status: " + e["status"]]
    if e.get("fix_ref"):
        bits.append("fix: " + e["fix_ref"])
    bits.append("since " + e["since"])
    if e.get("verification") != "reproduced":
        bits.append(e["verification"])
    return "; ".join(bits)


def render_md(data):
    lines = [BEGIN, "",
             "## Known issues and limitations (1.0.0-beta.1)", "",
             f"Generated from `docs/known-issues.json` ({len(data['entries'])} entries, as of {data['as_of']}). "
             "A **known issue** is a bug with a fix pending. A **limitation** is by design or a platform limit. "
             "The same list is published on the site as \"Known issues and limitations\". "
             "Entries marked \"reported, not reproduced\" have not been reproduced by us.", ""]
    for kind, title in (("known issue", "Known issues"), ("limitation", "Limitations")):
        groups = grouped(data["entries"]).get(kind, {})
        lines += [f"### {title}", ""]
        for area, items in groups.items():
            lines += [f"#### {area}", ""]
            for e in items:
                lines += [f"- **{e['id']}: {e['title']}** ({meta_line(e)})",
                          f"  - Symptom: {e['symptom']}",
                          f"  - Workaround: {e['workaround']}"]
                if e.get("mission"):
                    lines.append(f"  - Mission: {e['mission']}")
            lines.append("")
    lines += [END]
    return "\n".join(lines)


def splice_md(text, block):
    if BEGIN in text and END in text:
        a, b = text.index(BEGIN), text.index(END) + len(END)
        return text[:a] + block + text[b:]
    # first insertion: after the intro paragraph, before the first "## " section
    i = text.index("\n## ")
    return text[:i + 1] + block + "\n" + text[i:]


def e(s):
    return html.escape(s, quote=True)


def render_entry(x, tag=""):
    """One scannable entry: summary, three short bullets, the long text collapsed."""
    b = x.get("brief") or {}
    happens = b.get("happens") or x["symptom"]
    workaround = b.get("workaround") or x["workaround"]
    status = b.get("status") or x["status"].capitalize() + "."
    summary = f'<p class="ki-sum">{e(b["summary"])}</p>' if b.get("summary") else ""
    fix = f"; fix: {e(x['fix_ref'])}" if x.get("fix_ref") else ""
    full = x.get("details")
    if full is None and b:
        full = f'{x["symptom"]} {x["workaround"]}'
    more = f'<p>{e(full)}</p>' if full else ""
    return (f'<section class="ki" id="{x["id"].lower()}"><h4>{x["id"]}: {e(x["title"])}{tag}</h4>{summary}'
            f'<ul class="ki-list"><li><strong>What happens.</strong> {e(happens)}</li>'
            f'<li><strong>Workaround.</strong> {e(workaround)}</li>'
            f'<li><strong>Status.</strong> {e(status)}</li></ul>'
            f'<details class="ki-more"><summary>Details</summary>'
            f'<p class="ki-meta">{e(x["severity"])} severity; {e(", ".join(x["platforms"]))}; '
            f'status: {e(x["status"])}{fix}; since {e(x["since"])}</p>{more}</details></section>')


def render_main(data):
    n_issue = sum(1 for x in data["entries"] if x["kind"] == "known issue")
    n_lim = len(data["entries"]) - n_issue
    g = grouped(data["entries"])
    parts = [f'<h2 id="summary">At a glance</h2><p>{n_issue} known issues and {n_lim} limitations. '
             'A <strong>known issue</strong> is a bug with a fix pending. A <strong>limitation</strong> is by design or a platform limit. '
             'Entries marked <em>reported, not reproduced</em> have not been reproduced by us. '
             'Support levels per agent are on the <a href="./capabilities.html">capabilities</a> page.</p>']
    toc = [("summary", "At a glance")]
    for kind, title in (("known issue", "Known issues"), ("limitation", "Limitations")):
        sid = "known-issues" if kind == "known issue" else "limitations"
        toc.append((sid, title))
        parts.append(f'<h2 id="{sid}">{title}</h2>')
        for area, items in g.get(kind, {}).items():
            parts.append(f'<h3>{e(area)}</h3>')
            for x in items:
                v = "" if x.get("verification") == "reproduced" else f' <span class="tag">{e(x["verification"])}</span>'
                fix = f"; fix: {e(x['fix_ref'])}" if x.get("fix_ref") else ""
                parts.append(render_entry(x, v))
    parts.append('<p>When one of these is fixed it is marked fixed here and named in the release notes. '
                 'See also <a href="./troubleshooting.html">troubleshooting</a> and <a href="./support.html">support</a>.</p>')
    return "".join(parts), toc


STYLE = ('<style>.ki{border:1px solid var(--line,#8884);border-radius:8px;padding:.6rem 1rem;margin:.8rem 0}'
         '.ki h4{margin:.2rem 0}.ki-sum{margin:.3rem 0;font-weight:600}.ki-list{margin:.4rem 0;padding-left:1.2rem}.ki-list li{margin:.15rem 0}.ki-more{margin:.4rem 0}.ki-more summary{cursor:pointer}.ki-meta{opacity:.75;font-size:.9em;margin:.2rem 0}'
         '.tag{font-size:.75em;border:1px solid currentColor;border-radius:4px;padding:0 .35em;margin-left:.4em;white-space:nowrap}</style>')


def render_page(data):
    t = TEMPLATE.read_text(encoding="utf-8")
    head_end = t.index("<main")
    foot = t.index("<footer")
    head = t[:head_end]
    desc = LEDE
    head = re.sub(r"<title>.*?</title>", f"<title>{TITLE} · Commandem</title>", head)
    head = re.sub(r'(<meta name="description" content=")[^"]*"', rf'\g<1>{e(desc)}"', head)
    head = re.sub(r'(<meta property="og:description" content=")[^"]*"', rf'\g<1>{e(desc)}"', head)
    head = re.sub(r'(<meta property="og:title" content=")[^"]*"', rf'\g<1>{TITLE}"', head)
    head = head.replace("https://commandem.ai/troubleshooting", "https://commandem.ai/known-issues")
    head = re.sub(r'(<meta name="commandem-content-reviewed" content=")[^"]*"', rf'\g<1>{data["as_of"]}"', head)
    head = head.replace("</head>", STYLE + "</head>") if "</head>" in head else head
    body, toc = render_main(data)
    nav = "".join(f'<a href="#{i}">{e(l)}</a>' for i, l in toc)
    main = ('<main id="main" tabindex="-1"><p class="breadcrumb"><a href="./index.html">Home</a> / '
            f'<a href="./docs.html">Docs</a> / {TITLE}</p>'
            f'<header><p class="kicker">Release 1.0.0-beta.1</p><h1>{TITLE}</h1><p class="lede">{e(LEDE)}</p>'
            f'<p class="review">Reviewed {data["as_of"]}. Generated from one list; the same entries appear in the repository docs.</p></header>'
            f'<div class="layout"><article class="prose">{body}</article>'
            f'<aside class="toc"><details open><summary>On this page</summary><nav aria-label="On this page">{nav}</nav></details></aside></div></main>\n')
    return head + main + t[foot:]


def main(argv):
    data = load()
    outputs = {MD: splice_md(MD.read_text(encoding="utf-8"), render_md(data)),
               PAGE: render_page(data)}
    stale = [str(p.relative_to(ROOT)) for p, text in outputs.items()
             if not p.exists() or p.read_text(encoding="utf-8") != text]
    if "--write" in argv:
        for p, text in outputs.items():
            p.write_text(text, encoding="utf-8")
        print("known-issues: wrote", ", ".join(str(p.relative_to(ROOT)) for p in outputs))
        return 0
    if stale:
        print("known-issues: stale, run scripts/known_issues.py --write:", ", ".join(stale), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
