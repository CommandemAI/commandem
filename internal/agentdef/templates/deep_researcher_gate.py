# Fixed shipped source. The Go renderer supplies the inert EVIDENCE_PATH literal.
# This reader protects this checker only, not Preflight's earlier fixture read.
import os
import re
import stat
import sys
import unicodedata

MAX_REPORT_BYTES = 1024 * 1024


def refuse(message):
    print("deep-researcher gate: " + message)
    return 1


def relative_parts(path, control):
    if not isinstance(path, str) or not path or len(path.encode("utf-8")) > 4096:
        raise ValueError("invalid path")
    if any(unicodedata.category(c) == "Cc" for c in path) or "\\" in path or ":" in path:
        raise ValueError("invalid path")
    # Only control paths supplied by the evaluator may be absolute. Lexical
    # root alias ambiguity refuses rather than resolving an outside pathname.
    if os.path.isabs(path):
        if not control or any(p in ("", ".", "..") for p in path.split("/")[1:]):
            raise ValueError("invalid control path")
        root = os.getcwd()
        if os.path.commonpath([root, path]) != root:
            raise ValueError("outside root")
        path = os.path.relpath(path, root)
    parts = path.split("/")
    if any(p in ("", ".", "..") for p in parts):
        raise ValueError("invalid path")
    return parts


def read_report(path, control):
    required = ("O_DIRECTORY", "O_NOFOLLOW", "O_NONBLOCK", "O_CLOEXEC")
    if any(not hasattr(os, name) for name in required) or os.open not in os.supports_dir_fd:
        raise NotImplementedError("safe reader unsupported")
    parts = relative_parts(path, control)
    directory_flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW | os.O_CLOEXEC
    current = None
    leaf = None
    try:
        current = os.open(".", directory_flags)
        for part in parts[:-1]:
            previous = current
            current = os.open(part, directory_flags, dir_fd=current)
            os.close(previous)
        leaf = os.open(parts[-1], os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK | os.O_CLOEXEC, dir_fd=current)
        if not stat.S_ISREG(os.fstat(leaf).st_mode):
            raise ValueError("not a regular file")
        data = bytearray()
        while len(data) <= MAX_REPORT_BYTES:
            chunk = os.read(leaf, min(65536, MAX_REPORT_BYTES + 1 - len(data)))
            if not chunk:
                break
            data.extend(chunk)
        if len(data) > MAX_REPORT_BYTES:
            raise ValueError("report exceeds byte bound")
        return data.decode("utf-8")
    finally:
        if leaf is not None:
            os.close(leaf)
        if current is not None:
            os.close(current)


def main():
    mode = os.environ.get("COMMANDEM_GATE_CONTROL", "")
    control = mode in ("negative", "positive")
    if control:
        path = os.environ.get("COMMANDEM_GATE_FIXTURE", "")
        if not path:
            return refuse("control fixture required")
    elif mode in ("", "execution"):
        path = EVIDENCE_PATH
    else:
        return refuse("invalid control mode")
    try:
        text = read_report(path, control)
    except (OSError, UnicodeError, ValueError, TypeError):
        return refuse("report unavailable, unsafe, oversized, or invalid UTF-8")
    except NotImplementedError:
        return refuse("descriptor-relative no-follow reader unsupported")
    parts = re.split(r"(?m)^## ", text)[1:]
    if not parts:
        return refuse("report has no subquestion sections")
    confidence = [p for p in parts if p.strip().lower().startswith("confidence & gaps")]
    subquestions = [p for p in parts if not p.strip().lower().startswith("confidence & gaps")]
    if not confidence:
        return refuse("missing Confidence & gaps")
    if len(subquestions) < 2:
        return refuse("need at least two subquestion sections")
    aggregators = ["wikipedia.org", "medium.com", "reddit.com", "quora.com"]
    url_re = re.compile(r"https?://\S+")
    for section in subquestions:
        urls = url_re.findall(section)
        if not urls:
            return refuse("subquestion section has no citation")
        if any(aggregator in url for url in urls for aggregator in aggregators):
            return refuse("aggregator-looking citation")
    print("deep-researcher gate: structure matched; source truth not checked")
    return 0


if __name__ == "__main__":
    sys.exit(main())
