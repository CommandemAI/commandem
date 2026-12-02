"""Read explicit UI registries, never runtime preferences or account state.

Narrow extraction is deliberately fail-closed on unsupported enum syntax.
This inventories documented surfaces, not every possible runtime behavior.
"""
import json
from pathlib import Path
import re

UI = "menubar/Sources/CommandemMenuBar/"
REGISTRIES = {
    "project": (UI + "CommandemWindow.swift", "Tab"),
    "settings": (UI + "SettingsWindow.swift", "SettingsSection"),
    "workspace": (UI + "ProductLanguage.swift", "ProductWorkspace"),
    "sidebar": (UI + "SidebarActivity.swift", "SidebarActivityDestination"),
    "shortcut": (UI + "KeyBindings.swift", "KBAction"),
    "conversation-style": (UI + "ChatStylePreset.swift", "ChatStylePreset"),
}
CONTROL_FILES = tuple(UI + name + ".swift" for name in (
    "SettingsWindow", "SettingsAppearanceTextPersistence", "ChatLimitResumeSettings", "SettingsAutosaveStatus",
    "AutoContinueSettings", "LimitSettings", "LimitRuleEditor", "MicSettings",
    "SpeechPlaybackSettings", "BackupExportSettings", "PairingSettings",
    "NotificationPreferences", "ProviderProfileSettings", "RolesSettings",
    "CapBrokerSettings", "PolicySettingsPane", "DirectivesSettingsPane",
    "DependenciesSettingsPane", "DesktopGestureSettings", "ProjectNewsRegion",
))
SOURCES = tuple(dict.fromkeys([v[0] for v in REGISTRIES.values()] + list(CONTROL_FILES) + [UI + "HomeWidget.swift", UI + "PaletteCommandTable.swift"]))


def enum_cases(text, name):
    clean = re.sub(r"//[^\n]*", "", text)
    match = re.search(r"\benum " + re.escape(name) + r"\s*:[^{]+\{", clean)
    if not match:
        raise ValueError("missing enumerated feature registry: " + name)
    header = re.split(r"\b(?:var|func|static|struct)\b", clean[match.end():], maxsplit=1)[0]
    result = []
    for declaration in re.finditer(r"\bcase\s+(.+?)(?=\bcase\b|\}|$)", header, re.S):
        for value in declaration.group(1).strip().split(","):
            m = re.fullmatch(r'\s*([A-Za-z][A-Za-z0-9]*)\s*(?:=\s*"[^"]*")?\s*', value)
            if not m:
                raise ValueError("unsupported registry case syntax: " + name)
            result.append(m.group(1))
    if not result or len(result) != len(set(result)):
        raise ValueError("empty/duplicate feature registry: " + name)
    return result


def inventory(root: Path):
    out = {}
    for kind, (path, enum) in REGISTRIES.items():
        for name in enum_cases((root / path).read_text(), enum):
            out[kind + ":" + name] = {"kind": kind, "key": name, "source": path}
    widgets = re.findall(r'HomeWidget\(id: "([a-z0-9]+)", title: "([^"]+)"', (root / (UI + "HomeWidget.swift")).read_text())
    if not widgets:
        raise ValueError("Home widget registry is missing")
    for key, title in widgets:
        out["widget:" + key] = {"kind": "widget", "key": key, "title": title, "source": UI + "HomeWidget.swift"}
    # Static palette entries complement typed workspace destinations. Dynamic
    # saved-view names and interpolated provider/account values are excluded.
    # Palette rows live in PaletteCommandTable (title literal + frozen command);
    # a few one-off rows may still be declared inline in the window.
    for source, pattern in ((UI + "CommandemWindow.swift", r'PaletteCommand\(title: "([^"\n]+)"\)'),
                            (UI + "PaletteCommandTable.swift", r'PaletteRow\(title: "([^"\n]+)"')):
        for title in re.findall(pattern, (root / source).read_text()):
            if "\\(" not in title:
                out["palette:" + title] = {"kind": "palette", "key": title, "source": source}
    for path in CONTROL_FILES:
        text = (root / path).read_text()
        # Static labels only; dynamic model/account strings are never exported.
        for typ, label in re.findall(r'\b(Toggle|Picker|TextField|SecureField|Button)\(\s*"((?:\\.|[^"\\])*)"', text):
            if not label.strip() or "\\(" in label:
                continue
            label = label.replace('\\"','"')
            key = "control:" + Path(path).stem + ":" + typ + ":" + label
            out[key] = {"kind": "control", "key": label, "type": typ, "source": path}
        for key, variable, default in re.findall(r'@AppStorage\(([^\n]+?)\)\s*(?:private\s+)?var\s+(\w+)\s*=\s*([^\n]+)', text):
            default = default.split("//",1)[0].strip()
            entry = "preference:" + Path(path).stem + ":" + variable
            value = {"kind": "preference", "key": variable, "storage": key,
                     "initializer": default, "source": path}
            if entry in out and out[entry] != value:
                raise ValueError("duplicate stored preference: " + entry)
            out[entry] = value
    return dict(sorted(out.items()))


def coverage_errors(current, reviewed):
    errors = []
    expected = reviewed.get("surfaces", {})
    for key in sorted(set(current) - set(expected)):
        errors.append("undocumented app surface: " + key)
    for key in sorted(set(expected) - set(current)):
        errors.append("removed app surface still documented: " + key)
    for key in sorted(set(expected) & set(current)):
        if expected[key].get("evidence") != current[key]:
            errors.append("app surface evidence changed: " + key)
        if not re.fullmatch(r"reference[-a-z]*\.html#[a-z][a-z0-9-]*", expected[key].get("target", "")):
            errors.append("invalid documentation target: " + key)
    return errors


if __name__ == "__main__":
    root = Path(__file__).resolve().parent.parent
    print(json.dumps(inventory(root), indent=2, ensure_ascii=False))
