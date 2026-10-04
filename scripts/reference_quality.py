"""Authored reference usefulness checks, not a runtime capability certificate.

Read only reviewed public files. Named cross-references are an explicit contract;
ordinary prose containing 'see' is not forbidden or automatically rewritten.
"""
from html.parser import HTMLParser
import json
from pathlib import Path
import re
from urllib.parse import urlparse, unquote


CHAPTERS = (
    "reference-workspaces.html", "reference-project.html",
    "reference-planning.html", "reference-context.html",
    "reference-profiles.html", "reference-collaboration.html",
    "reference-navigation.html", "reference-settings.html",
    "reference-preferences.html", "reference-cli.html",
)
EFFECTS = {"read-only", "writes-local", "starts-agent"}
SEE_ALSO = {
    "assist": ("enqueue", "handoff", "board"),
    "audit": ("review", "eval-codebase"),
    "design": ("enqueue", "conduct", "analyze"),
    "handoff": ("enqueue", "tell", "board"),
    "saturate": ("enqueue", "runner", "usage"),
    "workspace": ("group", "smartgroup"),
    "nudge": ("stalled",),
}
VOID = {"area", "base", "br", "col", "embed", "hr", "img", "input",
        "link", "meta", "param", "source", "track", "wbr"}


class Node:
    def __init__(self, tag, attrs=(), parent=None):
        self.tag, self.attrs, self.parent = tag, dict(attrs), parent
        self.parts = []

    def walk(self, tag=None):
        if tag is None or self.tag == tag:
            yield self
        for part in self.parts:
            if isinstance(part, Node):
                yield from part.walk(tag)

    def text(self):
        return "".join(part.text() if isinstance(part, Node) else part
                       for part in self.parts)


class Document(HTMLParser):
    def __init__(self, text):
        super().__init__(convert_charrefs=True)
        self.root = Node("document")
        self.stack = [self.root]
        self.feed(text)

    def handle_starttag(self, tag, attrs):
        node = Node(tag, attrs, self.stack[-1])
        self.stack[-1].parts.append(node)
        if tag not in VOID:
            self.stack.append(node)

    def handle_startendtag(self, tag, attrs):
        self.handle_starttag(tag, attrs)
        if tag not in VOID:
            self.handle_endtag(tag)

    def handle_endtag(self, tag):
        for index in range(len(self.stack) - 1, 0, -1):
            if self.stack[index].tag == tag:
                del self.stack[index:]
                break

    def handle_data(self, text):
        self.stack[-1].parts.append(text)


def normalized(text):
    return re.sub(r"\s+", " ", text).strip()


def scope_for_id(document, anchor):
    """Use a heading's actual section, not an unrelated matching footer link."""
    node = next((n for n in document.root.walk()
                 if n.attrs.get("id") == anchor), None)
    if node is None:
        return None
    if not re.fullmatch(r"h[1-6]", node.tag):
        return node
    scope = Node("scope")
    rank = int(node.tag[1])
    siblings = node.parent.parts
    for sibling in siblings[siblings.index(node) + 1:]:
        if isinstance(sibling, Node) and re.fullmatch(r"h[1-6]", sibling.tag) and int(sibling.tag[1]) <= rank:
            break
        scope.parts.append(sibling)
    return scope


def index_row(document, target):
    for row in document.root.walk():
        if "data-reference-row" not in row.attrs:
            continue
        first = next(row.walk("a"), None)
        if first is not None and local_ref(first.attrs.get("href", "")) == target:
            return row
    return None


def local_ref(href):
    parsed = urlparse(href)
    if parsed.scheme or parsed.netloc or parsed.query:
        return None
    return unquote(parsed.path).removeprefix("./") + ("#" + unquote(parsed.fragment) if parsed.fragment else "")


def has_named_link(scope, label, target):
    if scope is None:
        return False
    return any(normalized(link.text()).removeprefix("the ") == normalized(label).removeprefix("the ") and
               local_ref(link.attrs.get("href", "")) == target
               for link in scope.walk("a"))


def example_errors(page, document):
    errors = []
    examples = [n for n in document.root.walk()
                if "data-reference-example" in n.attrs]
    minimum = 10 if page == "reference-cli.html" else 2
    if len(examples) < minimum:
        errors.append(f"{page}: requires at least {minimum} worked examples (found {len(examples)})")
    for index, example in enumerate(examples, 1):
        label = f"{page}: example {index}"
        if example.attrs.get("data-example-effect") not in EFFECTS:
            errors.append(label + ": missing or invalid effect classification")
        code = any(normalized(node.text()) for pre in example.walk("pre")
                   for node in pre.walk("code"))
        procedure = any(len(steps := [node for node in ordered.parts if isinstance(node, Node) and node.tag == "li"]) >= 2
                        and all(len(normalized(step.text())) >= 12 for step in steps)
                        for ordered in example.walk("ol"))
        if not code and not procedure:
            errors.append(label + ": requires nonempty pre/code or an ordered UI procedure")
        text = normalized(example.text())
        result = next((match for paragraph in example.walk("p")
                       if (match := re.search(r"\bExpected result\s*:\s*(.+)",
                                              normalized(paragraph.text()), re.I))), None)
        if not result or len(result.group(1)) < 30:
            errors.append(label + ": missing substantive expected result")
        if len(text) < 120:
            errors.append(label + ": example is a placeholder, not a worked explanation")
    return errors


def useful_visual(figure):
    captions = [normalized(node.text()) for node in figure.walk("figcaption")]
    if not any(len(caption) >= 30 for caption in captions):
        return False
    image = any(len(normalized(node.attrs.get("alt", "")).split()) >= 4 and node.attrs.get("src")
                for node in figure.walk("img"))
    ordered = any(len(steps := [n for n in node.parts if isinstance(n, Node) and n.tag == "li"]) >= 2
                  and all(len(normalized(step.text())) >= 20 for step in steps)
                  for tag in ("ol", "ul") for node in figure.walk(tag))
    table = any(len(list(node.walk("th"))) >= 2 and len(list(node.walk("tr"))) >= 3
                and all(normalized(cell.text()) for cell in node.walk("td"))
                for node in figure.walk("table"))
    return bool(image or ordered or table)


def quality_errors(folder: Path):
    errors, documents = [], {}
    for page in CHAPTERS + ("reference.html",):
        try:
            document = Document((folder / page).read_text())
        except OSError as exc:
            errors.append(f"{page}: cannot read authored reference ({exc})")
            continue
        documents[page] = document
        if page in CHAPTERS:
            errors.extend(example_errors(page, document))
        if not any(useful_visual(node) for node in document.root.walk("figure")):
            errors.append(page + ": missing useful captioned visual (image, semantic list or table)")

    for page, anchor, label, target in (
        ("reference-settings.html", "keyboard", "shortcut reference", "reference-navigation.html#shortcuts"),
        ("reference-context.html", "history", "provider capability table", "capabilities.html#matrix"),
    ):
        if page in documents and not has_named_link(scope_for_id(documents[page], anchor), label, target):
            errors.append(f"{page}#{anchor}: named reference '{label}' must link to {target}")
    index = documents.get("reference.html")
    if index is not None and not has_named_link(index_row(index, "reference-settings.html#keyboard"),
                                              "shortcut reference", "reference-navigation.html#shortcuts"):
        errors.append("reference.html: Settings Keyboard named shortcut reference is unlinked or misrouted")
    cli = documents.get("reference-cli.html")
    for verb, references in SEE_ALSO.items():
        for other in references:
            label = "commandem stalled" if verb == "nudge" else other
            target = "reference-cli.html#command-" + other
            if cli is not None and not has_named_link(scope_for_id(cli, "command-" + verb), label, target):
                errors.append(f"reference-cli.html#command-{verb}: named reference '{label}' must link to {target}")
            if index is not None and not has_named_link(index_row(index, "reference-cli.html#command-" + verb), label, target):
                errors.append(f"reference.html: {verb} named reference '{label}' must link to {target}")

    # Markup may enrich the frozen summaries, but their rendered text must not
    # become a second CLI contract or conceal a changed provider capability.
    try:
        contract = json.loads((folder / "reference-cli.json").read_text())
        if contract.get("schema_version") != 1 or not contract.get("verbs"):
            raise ValueError("missing reviewed verb contract")
        for verb in contract["verbs"]:
            name, expected = verb["name"], verb["short"]
            scopes = (("reference-cli.html", scope_for_id(cli, "command-" + name) if cli else None),
                      ("reference.html", index_row(index, "reference-cli.html#command-" + name) if index else None))
            for page, scope in scopes:
                summary = next(scope.walk("p"), None) if scope is not None else None
                if summary is None or summary.text() != expected:
                    errors.append(f"{page}: rendered CLI summary changed for {name}")
    except (OSError, ValueError, TypeError, KeyError) as exc:
        errors.append("reference quality: invalid CLI summary evidence: " + str(exc))
    return errors
