#!/usr/bin/env python3
"""Bounded lexical dispatch audit; this is not Swift type/data-flow analysis.

Detects direct run-creating argv literals, same-function argv builders, the
Gate argv builder, and the three typed dispatch entry points. It cannot prove
coverage of arbitrary aliases, wrappers, runtime argv, or native interaction.
--specimen-red inserts a new chat-context bypass into the SAME zero-issues
gate; a successful calibration exits 1 and names that new file.
"""
from __future__ import annotations

import argparse
import pathlib
import re
import sys
import unittest


CALL = re.compile(r"\b(?:CommandemExec\.(?:capture|captureRaw)|CommandemDispatch\.(?:enqueue|handoff|homeWidgetAction|chatAction|open|runJob))\s*\(")
RUN_ARRAY = re.compile(r'\[\s*"(?:enqueue|handoff|nudge)"\s*(?:,|\])')
FUNCTION = re.compile(r'\bfunc\s+([A-Za-z_][A-Za-z_0-9]*)\s*\(')
KNOWN = {
    "GuidedAppTestDriverSlice.swift": "harness expected argv: synthetic guided-creation observation",
}


def without_comments(source: str) -> str:
    # Preserve string contents/offsets; remove only comments outside strings.
    out = list(source)
    i = 0
    while i < len(source):
        if source.startswith('"""', i):
            end = source.find('"""', i + 3)
            i = len(source) if end < 0 else end + 3
        elif source[i] == '"':
            i += 1
            while i < len(source):
                if source[i] == "\\":
                    i += 2
                elif source[i] == '"':
                    i += 1
                    break
                else:
                    i += 1
        elif source.startswith("//", i):
            end = source.find("\n", i)
            end = len(source) if end < 0 else end
            out[i:end] = " " * (end - i)
            i = end
        elif source.startswith("/*", i):
            depth, start = 1, i
            i += 2
            while i < len(source) and depth:
                if source.startswith("/*", i):
                    depth += 1
                    i += 2
                elif source.startswith("*/", i):
                    depth -= 1
                    i += 2
                else:
                    i += 1
            out[start:i] = ["\n" if c == "\n" else " " for c in source[start:i]]
        else:
            i += 1
    return "".join(out)


def balanced_end(source: str, start: int, left: str, right: str) -> int:
    depth, i = 0, start
    while i < len(source):
        if source.startswith('"""', i):
            end = source.find('"""', i + 3)
            i = len(source) if end < 0 else end + 3
            continue
        if source[i] == '"':
            i += 1
            while i < len(source):
                if source[i] == "\\":
                    i += 2
                elif source[i] == '"':
                    i += 1
                    break
                else:
                    i += 1
            continue
        if source[i] == left:
            depth += 1
        elif source[i] == right:
            depth -= 1
            if depth == 0:
                return i + 1
        i += 1
    raise ValueError("unclosed source delimiter")


def enclosing_function(source: str, offset: int) -> str:
    for match in reversed(list(FUNCTION.finditer(source, 0, offset))):
        brace = source.find("{", match.end(), offset)
        if brace >= 0 and balanced_end(source, brace, "{", "}") > offset:
            return source[match.start():balanced_end(source, brace, "{", "}")]
    return ""


def inside_declaration(source: str, pattern: str, offset: int) -> bool:
    for declaration in reversed(list(re.finditer(pattern, source[:offset]))):
        if balanced_end(source, declaration.end() - 1, "{", "}") > offset:
            return True
    return False


def active_braces(source: str, offset: int) -> list[int]:
    stack, i = [], 0
    while i < offset:
        if source.startswith('"""', i):
            end = source.find('"""', i + 3)
            i = offset if end < 0 else end + 3
        elif source[i] == '"':
            i += 1
            while i < offset:
                if source[i] == "\\":
                    i += 2
                elif source[i] == '"':
                    i += 1
                    break
                else:
                    i += 1
        else:
            if source[i] == "{":
                stack.append(i)
            elif source[i] == "}" and stack:
                stack.pop()
            i += 1
    return stack


def issues_for(name: str, original: str) -> list[str]:
    source = without_comments(original)
    problems = []
    for match in CALL.finditer(source):
        call = source[match.start():balanced_end(source, match.end() - 1, "(", ")")]
        typed = match.group().startswith("CommandemDispatch.")
        scope = enclosing_function(source, match.start())
        composer = (name == "ChatComposerClusters.swift" and inside_declaration(
            source, r"\bstruct\s+ComposerCommandMenu\b[^{]*\{", match.start()))
        optional_chat = bool(re.match(r"CommandemDispatch\.(?:open|runJob)\s*\(", call))
        creating = ((typed and (not optional_chat or composer))
                    or bool(RUN_ARRAY.search(call)) or "CommandemGate.dispatchArgs(" in call)
        if (name == "CommandemGate.swift" and re.match(r"func\s+dispatch\s*\(", scope)
                and re.search(r"(?<![\w.])dispatchArgs\s*\(", call)):
            creating = True
        palette = (name == "CommandemWindow.swift" and inside_declaration(
            source, r"\bvar\s+customPaletteCommands\s*:[^{]+\{", match.start()))
        private_demo = (name == "PrivateDemoView.swift" and inside_declaration(
            source, r"\bclass\s+PrivateDemoViewStore\b[^{]*\{", match.start()))
        if palette or private_demo or composer:
            creating = True
        # Reviewed forwarding surfaces whose argv is intentionally supplied by
        # their callers. Their child boundary still needs explicit environment.
        if name == "HomeCommandCenter.swift" and re.match(r"func\s+queueTask\b", scope):
            creating = True
        if name == "GuidedNewDialog.swift" and re.match(r"func\s+runStep\b", scope):
            creating = True
        if not creating:
            # Deliberately narrow local flow: only an argv variable passed as
            # the unlabeled second argument and assigned a literal in this func.
            variable = re.search(r"commandemPath\s*:[^,]+,\s*([A-Za-z_][A-Za-z_0-9]*)\s*[,)]", call)
            if variable:
                creating = bool(re.search(r"\b(?:var|let)\s+" + re.escape(variable[1])
                                         + r"\s*(?::[^=\n]+)?=\s*" + RUN_ARRAY.pattern, scope))
        if not creating or name in KNOWN:
            continue
        marker = "privacyMode:" if typed else "environment:"
        if marker not in call:
            line = source.count("\n", 0, match.start()) + 1
            problems.append(f"{name}:{line}: run-creating call lacks explicit {marker}")
        elif (palette or private_demo) and not re.search(
                r"environment:\s*CommandemDispatchPrivacy\.environment\s*\(\s*privacyMode:\s*\.standard\s*\)", call):
            line = source.count("\n", 0, match.start()) + 1
            problems.append(f"{name}:{line}: global child must use explicit Standard environment")
        elif composer and typed:
            mode = re.search(r"privacyMode:\s*([A-Za-z_][A-Za-z_0-9]*)\s*[,)]", call)
            blocks = active_braces(source, match.start())
            block_start = blocks[-1] if blocks else 0
            capture_end = match.start()
            if re.search(r"\bTask\s*$", source[max(0, block_start - 20):block_start]):
                capture_end = block_start
                block_start = blocks[-2] if len(blocks) > 1 else 0
            captures = re.findall(
                r"\blet\s+([A-Za-z_][A-Za-z_0-9]*)\s*=\s*CommandemDispatchPrivacy\.capture\s*\("
                r"\s*project:\s*project\s*,\s*registryPreferenceKey:\s*chat\.registryPreferenceKey\s*\)",
                source[block_start:capture_end])
            if not mode or mode[1] not in captures:
                line = source.count("\n", 0, match.start()) + 1
                problems.append(f"{name}:{line}: Composer child must pass an exact-registry mode captured before launch")
    return problems


def audit(sources: dict[str, str]) -> list[str]:
    problems = [issue for name, source in sorted(sources.items()) for issue in issues_for(name, source)]
    # The native fixture calls these exact seams, so require the real owner
    # action to call them too. A test-only clone cannot satisfy this condition.
    for name, owner, method in [("RoadmapBoardView.swift", "RoadmapBoardView", "queueMission"),
                                ("HomeCommandCenter.swift", "HomeCommandBar", "queueTask"),
                                ("CommandemGate.swift", "CommandemGate", "dispatch"),
                                ("ChatComposerClusters.swift", "CommandemDispatch", "chatAction")]:
        if name not in sources:
            continue
        source = without_comments(sources[name])
        calls = list(re.finditer(r"\b(?:Self|" + owner + r")\." + method + r"\s*\(", source))
        if not calls:
            problems.append(f"{name}: owner action does not call tested {owner}.{method} seam")
        for match in calls:
            call = source[match.start():balanced_end(source, match.end() - 1, "(", ")")]
            if "privacyMode:" not in call:
                problems.append(f"{name}: owner call to {owner}.{method} lacks explicit privacyMode:")
    if "CommandemDispatch.swift" in sources:
        source = without_comments(sources["CommandemDispatch.swift"])
        for method in ("enqueue", "handoff", "homeWidgetAction", "chatAction", "open", "runJob"):
            declaration = re.search(r"\bfunc\s+" + method + r"\s*\(", source)
            if not declaration:
                problems.append(f"CommandemDispatch.swift: missing {method} production entry point")
                continue
            brace = source.find("{", declaration.end())
            body = source[brace:balanced_end(source, brace, "{", "}")]
            if not re.search(r"environment:\s*CommandemDispatchPrivacy\.environment\s*\(\s*privacyMode:\s*privacyMode\s*\)", body):
                problems.append(f"CommandemDispatch.swift: {method} does not forward its captured mode to child environment")
    if "CommandemExec.swift" in sources and not re.search(
            r"(?:\b\w+\.environment\s*=|\benvironment:)\s*environment\s*\?\?\s*"
            r"CommandemDispatchPrivacy\.environment\s*\(\s*privacyMode:\s*\.standard\s*\)",
            without_comments(sources["CommandemExec.swift"])):
        problems.append("CommandemExec.swift: nil capture environment must resolve to explicit Standard")
    return problems


BYPASS = '''
struct NewChatContextBypass {
  func send(commandemPath: String?, origin: CommandemChat) async {
    _ = await CommandemExec.capture(commandemPath: commandemPath, ["enqueue", "synthetic", "task"])
  }
}
'''


class ScannerControls(unittest.TestCase):
    def test_new_chat_context_bypass_is_detected_by_normal_gate(self):
        problems = audit({"NewChatContextBypass.swift": BYPASS})
        self.assertEqual(len(problems), 1)
        self.assertIn("NewChatContextBypass.swift", problems[0])
        self.assertIn("environment:", problems[0])

    def test_guarded_actual_call_is_healthy_opposite(self):
        guarded = BYPASS.replace('["enqueue", "synthetic", "task"])',
            '["enqueue", "synthetic", "task"], environment: CommandemDispatchPrivacy.environment(privacyMode: mode))')
        self.assertEqual(audit({"NewChatContextBypass.swift": guarded}), [])

    def test_local_argv_builder_bypass_is_detected(self):
        source = 'func send() async { var a = ["enqueue"]; a += ["p", "t"]; _ = await CommandemExec.capture(commandemPath: path, a) }'
        self.assertEqual(len(audit({"AnotherChatContext.swift": source})), 1)

    def test_typed_handoff_requires_explicit_mode(self):
        source = 'func send() { CommandemDispatch.handoff(commandemPath: path, from: "p", to: "q", task: "t") }'
        self.assertEqual(len(audit({"AnotherChatContext.swift": source})), 1)
        self.assertEqual(audit({"AnotherChatContext.swift": source.replace('task: "t")', 'task: "t", privacyMode: mode)')}), [])

    def test_read_only_capture_and_commented_specimen_are_not_dispatches(self):
        source = '// ' + BYPASS.replace("\n", "\n// ") + '\nfunc read() async { _ = await CommandemExec.capture(commandemPath: path, ["status", "--json"]) }'
        self.assertEqual(audit({"Read.swift": source}), [])

    def test_global_guided_and_legacy_stuck_panel_are_not_exempt(self):
        guided = 'func runStep(_ label: String, _ args: [String]) async { _ = await CommandemExec.capture(commandemPath: path, args) }'
        self.assertEqual(len(issues_for("GuidedNewDialog.swift", guided)), 1)
        self.assertEqual(len(issues_for("HomeStuckSessionsPanel.swift", BYPASS)), 1)

    def test_owner_must_call_the_same_seam_tested_by_native_fixture(self):
        self.assertTrue(audit({"RoadmapBoardView.swift": "struct RoadmapBoardView {}"}))
        source = 'func queue() async { await Self.queueMission(commandemPath: path, mission: mission, privacyMode: .standard) }'
        self.assertEqual(audit({"RoadmapBoardView.swift": source}), [])

    def test_unqualified_gate_builder_requires_environment_in_exact_dispatch_seam(self):
        source = 'static func dispatch(commandemPath: String?, privacyMode: PrivacyMode) async { _ = await CommandemExec.capture(commandemPath: path, dispatchArgs(for: mission, contract: contract, route: route)) }'
        self.assertEqual(len(issues_for("CommandemGate.swift", source)), 1)
        guarded = source.replace('route: route))', 'route: route), environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))')
        self.assertEqual(issues_for("CommandemGate.swift", guarded), [])

    def test_global_custom_palette_requires_explicit_standard_opposites(self):
        source = 'private var customPaletteCommands: [PaletteCommand] { return [PaletteCommand { Task { _ = await CommandemExec.capture(commandemPath: path, args) } }] }'
        self.assertEqual(len(issues_for("CommandemWindow.swift", source)), 1)
        guarded = source.replace('path, args)', 'path, args, environment: CommandemDispatchPrivacy.environment(privacyMode: .standard))')
        self.assertEqual(issues_for("CommandemWindow.swift", guarded), [])
        self.assertEqual(len(issues_for("CommandemWindow.swift", guarded.replace('.standard', '.strict'))), 1)
        self.assertEqual(issues_for("CommandemWindow.swift", source.replace('customPaletteCommands', 'unrelatedReadCommands')), [])

    def test_private_demo_default_capture_is_product_global_standard_not_exception(self):
        source = 'final class PrivateDemoViewStore { init() { self.capture = capture ?? { args in await CommandemExec.capture(commandemPath: config.cli.path, args, timeout: 5) } } }'
        self.assertEqual(len(issues_for("PrivateDemoView.swift", source)), 1)
        guarded = source.replace('timeout: 5)', 'timeout: 5, environment: CommandemDispatchPrivacy.environment(privacyMode: .standard))')
        self.assertEqual(issues_for("PrivateDemoView.swift", guarded), [])
        self.assertEqual(len(issues_for("PrivateDemoView.swift", guarded.replace('.standard', '.strict'))), 1)

    def test_composer_arbitrary_capture_cannot_hide_behind_runtime_argv(self):
        source = 'struct ComposerCommandMenu { func menuItems() { let args = defaults; Task { _ = await CommandemExec.capture(commandemPath: path, args) } } }'
        self.assertEqual(len(issues_for("ChatComposerClusters.swift", source)), 1)

    def test_composer_action_open_and_run_require_exact_registry_capture_before_launch(self):
        for method in ("chatAction", "open", "runJob"):
            arguments = 'arguments: args' if method == "chatAction" else 'project: project'
            call = 'CommandemDispatch.' + method + '(commandemPath: path, ' + arguments + ', privacyMode: mode)'
            capture = 'let mode = CommandemDispatchPrivacy.capture(project: project, registryPreferenceKey: chat.registryPreferenceKey); '
            source = 'struct ComposerCommandMenu { func menuItems() { ' + capture + call + ' } }'
            self.assertEqual(issues_for("ChatComposerClusters.swift", source), [])
            self.assertEqual(len(issues_for("ChatComposerClusters.swift", source.replace(capture, ''))), 1)
            self.assertEqual(len(issues_for("ChatComposerClusters.swift", source.replace('privacyMode: mode', 'privacyMode: .standard'))), 1)
            self.assertEqual(len(issues_for("ChatComposerClusters.swift", source.replace('chat.registryPreferenceKey', 'project'))), 1)

    def test_composer_capture_must_be_in_same_action_and_before_task(self):
        capture = 'let mode = CommandemDispatchPrivacy.capture(project: project, registryPreferenceKey: chat.registryPreferenceKey); '
        call = 'CommandemDispatch.chatAction(commandemPath: path, arguments: args, privacyMode: mode)'
        same = 'struct ComposerCommandMenu { func menuItems() { action { ' + capture + 'Task { ' + call + ' } } } }'
        self.assertEqual(issues_for("ChatComposerClusters.swift", same), [])
        late = 'struct ComposerCommandMenu { func menuItems() { action { Task { ' + capture + call + ' } } } }'
        self.assertEqual(len(issues_for("ChatComposerClusters.swift", late)), 1)
        neighbor = 'struct ComposerCommandMenu { func menuItems() { action { ' + capture + ' }; action { Task { ' + call + ' } } } }'
        self.assertEqual(len(issues_for("ChatComposerClusters.swift", neighbor)), 1)

    def test_default_capture_standard_boundary_has_healthy_and_missing_opposites(self):
        source = 'p.environment = environment ?? CommandemDispatchPrivacy.environment(privacyMode: .standard)'
        self.assertEqual(audit({"CommandemExec.swift": source}), [])
        self.assertEqual(len(audit({"CommandemExec.swift": 'if let environment { p.environment = environment }'})), 1)
        # Same boundary after the CaptureChild.run refactor: the fallback is an argument.
        argument = 'try CaptureChild.run(binary: binary, environment: environment ?? CommandemDispatchPrivacy.environment(privacyMode: .standard), timeout: timeout)'
        self.assertEqual(audit({"CommandemExec.swift": argument}), [])
        self.assertEqual(len(audit({"CommandemExec.swift": argument.replace('.standard', '.strict')})), 1)
        self.assertEqual(len(audit({"CommandemExec.swift": 'try CaptureChild.run(binary: binary, environment: environment, timeout: timeout)'})), 1)

    def test_known_exceptions_are_named_not_a_blanket_test_or_private_exemption(self):
        self.assertEqual(len(issues_for("PrivateDemoView.swift", BYPASS)), 1)
        self.assertEqual(issues_for("GuidedAppTestDriverSlice.swift", BYPASS), [])
        self.assertEqual(len(issues_for("SomeOtherPrivateView.swift", BYPASS)), 1)
        self.assertEqual(len(issues_for("SomeOtherTestDriver.swift", BYPASS)), 1)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source-root", type=pathlib.Path)
    parser.add_argument("--self-test", action="store_true")
    parser.add_argument("--specimen-red", action="store_true")
    args = parser.parse_args()
    if args.self_test:
        result = unittest.TextTestRunner(verbosity=2).run(unittest.defaultTestLoader.loadTestsFromTestCase(ScannerControls))
        return 0 if result.wasSuccessful() else 1
    root = args.source_root or pathlib.Path(__file__).resolve().parents[2] / "Sources" / "CommandemMenuBar"
    sources = {path.name: path.read_text() for path in root.rglob("*.swift")}
    if not sources:
        parser.error("source root contains no Swift sources")
    for name, reason in KNOWN.items():
        if name not in sources:
            parser.error(f"known exception source missing: {name}")
        print(f"CLASSIFICATION {name}: {reason}")
    print("CLASSIFICATION PrivateDemoView.swift: supported product global launch, explicit Standard required")
    print("CLASSIFICATION GuidedNewDialog.swift: live global guided runStep, explicit Standard required")
    print("CLASSIFICATION HomeStuckSessionsPanel.swift: carried legacy nudge, explicit Standard required")
    if args.specimen_red:
        sources["NewChatContextBypass.swift"] = BYPASS
    problems = audit(sources)
    for problem in problems:
        print("REFUSED " + problem, file=sys.stderr)
    print(f"bounded dispatch audit: {len(problems)} issue(s); arbitrary wrappers/aliases remain outside this lexical claim")
    return 1 if problems else 0


if __name__ == "__main__":
    raise SystemExit(main())
