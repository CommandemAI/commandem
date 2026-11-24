#!/usr/bin/env python3
"""Release-notes preparation and post-generation checks for make-appcast.sh.

  appcast_check.py notes ARCHIVES CHANGELOG STRICT
      For each Commandem-<version>-b<build>-macos-<arch>.zip in ARCHIVES, write
      <zip>.md next to it with the CHANGELOG text under the version's heading,
      section "Release notes for the update prompt". STRICT=1 refuses a version
      with no such text.
  appcast_check.py check ARCHIVES PREFIX STRICT
      Assert appcast.xml has, for each such zip, exactly one item whose
      sparkle:shortVersionString, sparkle:version, enclosure url (PREFIX + file
      name, exact), length and sparkle:edSignature match the zip, and (STRICT=1)
      whose description carries the release notes. Never reads a private key.
Exit 0 ok; otherwise a "make-appcast: ..." message on stderr and exit 1.
"""
import pathlib
import re
import sys
import urllib.parse
import xml.etree.ElementTree as ET

SPARKLE = "{http://www.andymatuschak.org/xml-namespaces/sparkle}"
ZIP = re.compile(r"Commandem-(?P<version>[0-9][0-9A-Za-z.\-]*)-b(?P<build>[0-9]+)-macos-(?P<arch>arm64|universal)\.zip")
NOTES_HEADING = "### Release notes for the update prompt"


def die(message):
    sys.exit("make-appcast: " + message)


def release_zips(archives):
    out = []
    for path in sorted(pathlib.Path(archives).glob("Commandem-*-macos-*.zip")):
        match = ZIP.fullmatch(path.name)
        if match:
            out.append((path, match))
    return out


def release_notes(changelog, version):
    """Text under '### Release notes for the update prompt' in the version's section, or ''."""
    try:
        text = pathlib.Path(changelog).read_text()
    except OSError:
        return ""
    lines, inside, notes, capture = text.splitlines(), False, [], False
    for line in lines:
        if line.startswith("## "):
            if inside:
                break
            inside = line.startswith("## [" + version + "]")
            continue
        if not inside:
            continue
        if line.startswith("### "):
            capture = line.strip() == NOTES_HEADING
            continue
        if capture:
            notes.append(line)
    return "\n".join(notes).strip()


def prepare_notes(archives, changelog, strict):
    for path, match in release_zips(archives):
        notes = release_notes(changelog, match["version"])
        if not notes:
            if strict:
                die("no '%s' text for version %s in %s; add it before generating the appcast."
                    % (NOTES_HEADING[4:], match["version"], changelog))
            continue
        path.with_suffix(".md").write_text(notes + "\n")


def check(archives, prefix, strict):
    try:
        root = ET.parse(pathlib.Path(archives) / "appcast.xml").getroot()
    except (OSError, ET.ParseError) as error:
        die("cannot read appcast.xml: " + str(error))
    items = {}
    for item in root.iter("item"):
        enclosure = item.find("enclosure")
        if enclosure is None:
            continue
        name = pathlib.PurePosixPath(urllib.parse.unquote(urllib.parse.urlsplit(enclosure.get("url", "")).path)).name
        items.setdefault(name, []).append((item, enclosure))
    for path, match in release_zips(archives):
        name, found = path.name, items.get(path.name, [])
        if len(found) != 1:
            die("%s: expected exactly one appcast item, found %d" % (name, len(found)))
        item, enclosure = found[0]
        short = (item.findtext(SPARKLE + "shortVersionString") or enclosure.get(SPARKLE + "shortVersionString") or "").strip()
        build = (item.findtext(SPARKLE + "version") or enclosure.get(SPARKLE + "version") or "").strip()
        if short != match["version"]:
            die("%s: item version '%s' is not %s" % (name, short, match["version"]))
        if build != match["build"]:
            die("%s: item build number '%s' is not %s" % (name, build, match["build"]))
        want_url = prefix + urllib.parse.quote(name)
        if enclosure.get("url") != want_url:
            die("%s: enclosure URL '%s' is not the exact per-tag URL '%s'" % (name, enclosure.get("url"), want_url))
        if enclosure.get("length") != str(path.stat().st_size):
            die("%s: enclosure length '%s' is not the zip size %d" % (name, enclosure.get("length"), path.stat().st_size))
        if not (enclosure.get(SPARKLE + "edSignature") or "").strip():
            die("%s: no sparkle:edSignature (the Keychain key did not sign it)" % name)
        if strict:
            notes_first = release_notes_first_line(archives, path)
            if notes_first not in (item.findtext("description") or ""):
                die("%s: the release notes for %s are not embedded in the item description" % (name, match["version"]))


def release_notes_first_line(archives, zip_path):
    notes = zip_path.with_suffix(".md")
    text = notes.read_text().strip() if notes.is_file() else ""
    return text.splitlines()[0] if text else "\0missing"


if __name__ == "__main__":
    mode = sys.argv[1] if len(sys.argv) > 1 else ""
    if mode == "notes" and len(sys.argv) == 5:
        prepare_notes(sys.argv[2], sys.argv[3], sys.argv[4] == "1")
    elif mode == "check" and len(sys.argv) == 5:
        check(sys.argv[2], sys.argv[3], sys.argv[4] == "1")
    else:
        die("usage: appcast_check.py notes ARCHIVES CHANGELOG STRICT | check ARCHIVES PREFIX STRICT")
