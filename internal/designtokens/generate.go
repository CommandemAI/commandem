package designtokens

import (
	"fmt"
	"strings"
)

// generatedHeader is prepended (language-commented) to every artifact this
// package emits, so a reader -- or an editor -- never mistakes a generated
// file for a hand-authored one.
const generatedNote = "GENERATED FILE -- DO NOT EDIT.\n" +
	"Source: contract/tokens.json\n" +
	"Regenerate: go generate ./internal/designtokens/... (from the repo root)\n" +
	"Drift gate: internal/designtokens's TestGeneratedArtifactsInSync"

// GenerateSwift emits the single Swift source for the DesignTokens SwiftPM
// product (menubar/Sources/DesignTokens), a real shared library target
// both the menubar and iOS app targets depend on (owner decision: the
// CommandemKit follow-up to Mission 817, replacing the earlier two-copy
// generated-file approach). The target has NO dependencies -- not even
// SwiftUI -- so it exports plain hex STRINGS rather than Color values;
// each consumer builds a Color via its own existing Color(hex:) extension
// (defined once in AppTheme.swift, once in ios/Sources/MobileThemeViews.swift).
// A Color-returning property here would need `import SwiftUI` plus its own
// Color(hex:) extension, which would collide (ambiguous overload) with the
// consumer's own extension of the same type -- so this target stays
// deliberately data-only. It intentionally does NOT define a "standard"
// status case: the Swift apps keep rendering standard status via native
// system colors (.green/.red/.orange/.blue) so the color stays dynamic and
// Accessibility-responsive -- see contract/tokens.json's
// _notes["status.standard"]. All types/members are `public` so the
// importing modules (CommandemMenuBar, the iOS app target) can see them.
func (ts *TokenSet) GenerateSwift() []byte {
	var b strings.Builder
	writeBlockComment(&b, "//", generatedNote)
	b.WriteString("\n// DesignTokens is Commandem's generated cross-medium design-token set,\n")
	b.WriteString("// shared by the menubar and iOS app targets as one SwiftPM product (no\n")
	b.WriteString("// per-target copies) -- see contract/tokens.json for the source of truth.\n")
	b.WriteString("public enum DesignTokens {\n")

	b.WriteString("    public enum Status {\n")
	writeSwiftStatusStyle(&b, "Stoplight", ts.Status.Stoplight)
	writeSwiftStatusStyle(&b, "ColorBlind", ts.Status.ColorBlind)
	b.WriteString("    }\n\n")

	b.WriteString("    public enum Provider {\n")
	for _, name := range ProviderOrder {
		pair := ts.Provider[name]
		b.WriteString(fmt.Sprintf("        public enum %s {\n", csharpCase(name)))
		b.WriteString(fmt.Sprintf("            public static let lightHex = %q\n", pair.Light))
		b.WriteString(fmt.Sprintf("            public static let darkHex = %q\n", pair.Dark))
		b.WriteString("        }\n")
	}
	b.WriteString("    }\n\n")

	if len(ts.ProviderGradient) > 0 {
		b.WriteString("    public enum ProviderGradient {\n")
		for _, name := range ProviderOrder {
			if stops, ok := ts.ProviderGradient[name]; ok {
				b.WriteString(fmt.Sprintf("        public enum %s {\n", csharpCase(name)))
				b.WriteString(fmt.Sprintf("            public static let stopHexes = [%s]\n", quotedHexStops(stops, "")))
				b.WriteString("        }\n")
			}
		}
		b.WriteString("    }\n\n")
	}

	b.WriteString("    public enum Accent {\n")
	for _, name := range AccentOrder {
		b.WriteString(fmt.Sprintf("        public static let %sHex = %q\n", name, ts.Accent[name]))
	}
	b.WriteString("    }\n")

	b.WriteString("}\n")
	return []byte(b.String())
}

func writeSwiftStatusStyle(b *strings.Builder, name string, s StatusStyle) {
	b.WriteString(fmt.Sprintf("        public enum %s {\n", name))
	b.WriteString(fmt.Sprintf("            public static let goodHex = %q\n", s.Good))
	b.WriteString(fmt.Sprintf("            public static let badHex = %q\n", s.Bad))
	b.WriteString(fmt.Sprintf("            public static let warnHex = %q\n", s.Warn))
	b.WriteString(fmt.Sprintf("            public static let infoHex = %q\n", s.Info))
	b.WriteString("        }\n\n")
}

// GenerateCSS emits CSS custom properties for the future web client.
func (ts *TokenSet) GenerateCSS() []byte {
	var b strings.Builder
	writeBlockComment(&b, "/*", generatedNote)
	b.WriteString(" */\n\n:root {\n")

	b.WriteString(fmt.Sprintf("  --cm-status-standard-good-light: #%s;\n", ts.Status.Standard.Good.Light))
	b.WriteString(fmt.Sprintf("  --cm-status-standard-good-dark: #%s;\n", ts.Status.Standard.Good.Dark))
	b.WriteString(fmt.Sprintf("  --cm-status-standard-bad-light: #%s;\n", ts.Status.Standard.Bad.Light))
	b.WriteString(fmt.Sprintf("  --cm-status-standard-bad-dark: #%s;\n", ts.Status.Standard.Bad.Dark))
	b.WriteString(fmt.Sprintf("  --cm-status-standard-warn-light: #%s;\n", ts.Status.Standard.Warn.Light))
	b.WriteString(fmt.Sprintf("  --cm-status-standard-warn-dark: #%s;\n", ts.Status.Standard.Warn.Dark))
	b.WriteString(fmt.Sprintf("  --cm-status-standard-info-light: #%s;\n", ts.Status.Standard.Info.Light))
	b.WriteString(fmt.Sprintf("  --cm-status-standard-info-dark: #%s;\n\n", ts.Status.Standard.Info.Dark))

	writeCSSStatusStyle(&b, "stoplight", ts.Status.Stoplight)
	writeCSSStatusStyle(&b, "colorblind", ts.Status.ColorBlind)

	b.WriteString(fmt.Sprintf("  --cm-neutral-light: #%s;\n", ts.Neutral.Light))
	b.WriteString(fmt.Sprintf("  --cm-neutral-dark: #%s;\n\n", ts.Neutral.Dark))

	for _, name := range ProviderOrder {
		pair := ts.Provider[name]
		b.WriteString(fmt.Sprintf("  --cm-provider-%s-light: #%s;\n", name, pair.Light))
		b.WriteString(fmt.Sprintf("  --cm-provider-%s-dark: #%s;\n", name, pair.Dark))
	}
	b.WriteString("\n")

	for _, name := range ProviderOrder {
		if stops, ok := ts.ProviderGradient[name]; ok {
			for index, hex := range stops {
				b.WriteString(fmt.Sprintf("  --cm-provider-%s-gradient-stop-%d: #%s;\n", name, index, hex))
			}
		}
	}
	if len(ts.ProviderGradient) > 0 {
		b.WriteString("\n")
	}

	for _, name := range AccentOrder {
		b.WriteString(fmt.Sprintf("  --cm-accent-%s: #%s;\n", cssCase(name), ts.Accent[name]))
	}
	b.WriteString("\n")

	for _, name := range TextOrder {
		role := ts.Text[name]
		r, g, bl := hexBytes(role.Light)
		b.WriteString(fmt.Sprintf("  --cm-text-%s-light: rgba(%d, %d, %d, %s);\n", name, r, g, bl, formatAlpha(role.Alpha)))
		r, g, bl = hexBytes(role.Dark)
		b.WriteString(fmt.Sprintf("  --cm-text-%s-dark: rgba(%d, %d, %d, %s);\n", name, r, g, bl, formatAlpha(role.Alpha)))
	}

	b.WriteString("}\n")
	return []byte(b.String())
}

func writeCSSStatusStyle(b *strings.Builder, name string, s StatusStyle) {
	b.WriteString(fmt.Sprintf("  --cm-status-%s-good: #%s;\n", name, s.Good))
	b.WriteString(fmt.Sprintf("  --cm-status-%s-bad: #%s;\n", name, s.Bad))
	b.WriteString(fmt.Sprintf("  --cm-status-%s-warn: #%s;\n", name, s.Warn))
	b.WriteString(fmt.Sprintf("  --cm-status-%s-info: #%s;\n\n", name, s.Info))
}

// cssCase lowercases a camelCase token name for a kebab-friendly CSS
// custom-property suffix (cbBlue -> cbblue; the dash separators around it
// already disambiguate words, so a full kebab split isn't needed).
func cssCase(name string) string {
	return strings.ToLower(name)
}

// GenerateKotlin emits androidx.compose.ui.graphics.Color constants for the
// future Android client. Lands in contract/gen/ (not android/ -- another
// lane owns that tree); see the follow-up note in the final report.
func (ts *TokenSet) GenerateKotlin() []byte {
	var b strings.Builder
	writeBlockComment(&b, "//", generatedNote)
	b.WriteString("\npackage ai.commandem.designtokens\n\n")
	b.WriteString("import androidx.compose.ui.graphics.Color\n\n")
	b.WriteString("object DesignTokens {\n")

	b.WriteString("    object Status {\n")
	b.WriteString("        object Standard {\n")
	writeKotlinColorPair(&b, "            ", "good", ts.Status.Standard.Good)
	writeKotlinColorPair(&b, "            ", "bad", ts.Status.Standard.Bad)
	writeKotlinColorPair(&b, "            ", "warn", ts.Status.Standard.Warn)
	writeKotlinColorPair(&b, "            ", "info", ts.Status.Standard.Info)
	b.WriteString("        }\n")
	writeKotlinStatusStyle(&b, "Stoplight", ts.Status.Stoplight)
	writeKotlinStatusStyle(&b, "ColorBlind", ts.Status.ColorBlind)
	b.WriteString("    }\n\n")

	b.WriteString("    object Bucket {\n")
	for _, name := range BucketOrder {
		b.WriteString(fmt.Sprintf("        const val %s = %q\n", name, ts.Bucket[name]))
	}
	b.WriteString("    }\n\n")

	b.WriteString("    object Provider {\n")
	for _, name := range ProviderOrder {
		writeKotlinColorPair(&b, "        ", name, ts.Provider[name])
	}
	b.WriteString("    }\n\n")

	if len(ts.ProviderGradient) > 0 {
		b.WriteString("    object ProviderGradient {\n")
		for _, name := range ProviderOrder {
			if stops, ok := ts.ProviderGradient[name]; ok {
				b.WriteString(fmt.Sprintf("        object %s {\n", csharpCase(name)))
				b.WriteString(fmt.Sprintf("            val stopHexes = listOf(%s)\n", quotedHexStops(stops, "")))
				b.WriteString("        }\n")
			}
		}
		b.WriteString("    }\n\n")
	}

	b.WriteString("    object Neutral {\n")
	writeKotlinColorPair(&b, "        ", "", ts.Neutral)
	b.WriteString("    }\n\n")

	b.WriteString("    object Accent {\n")
	for _, name := range AccentOrder {
		b.WriteString(fmt.Sprintf("        val %s = Color(%s)\n", name, kotlinARGB(ts.Accent[name])))
	}
	b.WriteString("    }\n\n")

	b.WriteString("    object Text {\n")
	for _, name := range TextOrder {
		role := ts.Text[name]
		b.WriteString(fmt.Sprintf("        val %sLight = Color(%s)\n", name, kotlinARGBAlpha(role.Light, role.Alpha)))
		b.WriteString(fmt.Sprintf("        val %sDark = Color(%s)\n", name, kotlinARGBAlpha(role.Dark, role.Alpha)))
	}
	b.WriteString("    }\n")

	b.WriteString("}\n")
	return []byte(b.String())
}

func writeKotlinStatusStyle(b *strings.Builder, name string, s StatusStyle) {
	b.WriteString(fmt.Sprintf("        object %s {\n", name))
	b.WriteString(fmt.Sprintf("            val good = Color(%s)\n", kotlinARGB(s.Good)))
	b.WriteString(fmt.Sprintf("            val bad = Color(%s)\n", kotlinARGB(s.Bad)))
	b.WriteString(fmt.Sprintf("            val warn = Color(%s)\n", kotlinARGB(s.Warn)))
	b.WriteString(fmt.Sprintf("            val info = Color(%s)\n", kotlinARGB(s.Info)))
	b.WriteString("        }\n")
}

func writeKotlinColorPair(b *strings.Builder, indent, label string, c ColorPair) {
	lightName, darkName := "light", "dark"
	if label != "" {
		lightName, darkName = label+"Light", label+"Dark"
	}
	b.WriteString(fmt.Sprintf("%sval %s = Color(%s)\n", indent, lightName, kotlinARGB(c.Light)))
	b.WriteString(fmt.Sprintf("%sval %s = Color(%s)\n", indent, darkName, kotlinARGB(c.Dark)))
}

// kotlinARGB renders a 6-char hex as a Compose Color 0xFFRRGGBB literal.
func kotlinARGB(hex string) string {
	return fmt.Sprintf("0xFF%s", strings.ToUpper(hex))
}

// kotlinARGBAlpha renders a 6-char hex + alpha as a Compose Color
// 0xAARRGGBB literal.
func kotlinARGBAlpha(hex string, alpha float64) string {
	a := byte(alpha*255 + 0.5)
	return fmt.Sprintf("0x%02X%s", a, strings.ToUpper(hex))
}

// GenerateCSharp emits a static class of hex-string constants for the
// future Windows (WinUI 3) client. Kept stringly-typed (no System.Drawing
// or WinUI Color dependency) since no C# project exists yet to pin a
// toolkit choice against.
func (ts *TokenSet) GenerateCSharp() []byte {
	var b strings.Builder
	writeBlockComment(&b, "//", generatedNote)
	b.WriteString("\nnamespace Commandem.DesignTokens\n{\n")

	b.WriteString("    public static class Status\n    {\n")
	b.WriteString("        public static class Standard\n        {\n")
	writeCSharpColorPair(&b, "            ", "Good", ts.Status.Standard.Good)
	writeCSharpColorPair(&b, "            ", "Bad", ts.Status.Standard.Bad)
	writeCSharpColorPair(&b, "            ", "Warn", ts.Status.Standard.Warn)
	writeCSharpColorPair(&b, "            ", "Info", ts.Status.Standard.Info)
	b.WriteString("        }\n\n")
	writeCSharpStatusStyle(&b, "Stoplight", ts.Status.Stoplight)
	writeCSharpStatusStyle(&b, "ColorBlind", ts.Status.ColorBlind)
	b.WriteString("    }\n\n")

	b.WriteString("    public static class Bucket\n    {\n")
	for _, name := range BucketOrder {
		b.WriteString(fmt.Sprintf("        public const string %s = %q;\n", csharpCase(name), ts.Bucket[name]))
	}
	b.WriteString("    }\n\n")

	b.WriteString("    public static class Provider\n    {\n")
	for _, name := range ProviderOrder {
		writeCSharpColorPair(&b, "        ", csharpCase(name), ts.Provider[name])
	}
	b.WriteString("    }\n\n")

	if len(ts.ProviderGradient) > 0 {
		b.WriteString("    public static class ProviderGradient\n    {\n")
		for _, name := range ProviderOrder {
			if stops, ok := ts.ProviderGradient[name]; ok {
				b.WriteString(fmt.Sprintf("        public static class %s\n        {\n", csharpCase(name)))
				b.WriteString(fmt.Sprintf("            public static System.Collections.Generic.IReadOnlyList<string> StopHexes { get; } = System.Array.AsReadOnly(new[] { %s });\n", quotedHexStops(stops, "#")))
				b.WriteString("        }\n")
			}
		}
		b.WriteString("    }\n\n")
	}

	b.WriteString("    public static class Neutral\n    {\n")
	writeCSharpColorPair(&b, "        ", "", ts.Neutral)
	b.WriteString("    }\n\n")

	b.WriteString("    public static class Accent\n    {\n")
	for _, name := range AccentOrder {
		b.WriteString(fmt.Sprintf("        public const string %s = \"#%s\";\n", csharpCase(name), ts.Accent[name]))
	}
	b.WriteString("    }\n\n")

	b.WriteString("    public static class Text\n    {\n")
	for _, name := range TextOrder {
		role := ts.Text[name]
		cs := csharpCase(name)
		b.WriteString(fmt.Sprintf("        public const string %sLight = \"#%s\";\n", cs, role.Light))
		b.WriteString(fmt.Sprintf("        public const string %sDark = \"#%s\";\n", cs, role.Dark))
		b.WriteString(fmt.Sprintf("        public const double %sAlpha = %s;\n", cs, formatAlpha(role.Alpha)))
	}
	b.WriteString("    }\n")

	b.WriteString("}\n")
	return []byte(b.String())
}

func writeCSharpStatusStyle(b *strings.Builder, name string, s StatusStyle) {
	b.WriteString(fmt.Sprintf("        public static class %s\n        {\n", name))
	b.WriteString(fmt.Sprintf("            public const string Good = \"#%s\";\n", s.Good))
	b.WriteString(fmt.Sprintf("            public const string Bad = \"#%s\";\n", s.Bad))
	b.WriteString(fmt.Sprintf("            public const string Warn = \"#%s\";\n", s.Warn))
	b.WriteString(fmt.Sprintf("            public const string Info = \"#%s\";\n", s.Info))
	b.WriteString("        }\n\n")
}

func writeCSharpColorPair(b *strings.Builder, indent, label string, c ColorPair) {
	lightName, darkName := "Light", "Dark"
	if label != "" {
		lightName, darkName = label+"Light", label+"Dark"
	}
	b.WriteString(fmt.Sprintf("%spublic const string %s = \"#%s\";\n", indent, lightName, c.Light))
	b.WriteString(fmt.Sprintf("%spublic const string %s = \"#%s\";\n", indent, darkName, c.Dark))
}

// quotedHexStops keeps the declared stop order and each output's existing hex
// string convention. It emits data only; consumers choose paint direction.
func quotedHexStops(stops []string, prefix string) string {
	quoted := make([]string, len(stops))
	for index, hex := range stops {
		quoted[index] = fmt.Sprintf("%q", prefix+hex)
	}
	return strings.Join(quoted, ", ")
}

// csharpCase upper-cases the first letter for a C# public-member name
// (accent names are already camelCase; C# convention wants PascalCase).
func csharpCase(name string) string {
	if name == "" {
		return name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// writeBlockComment writes the shared generated-file notice using the
// given per-line comment prefix (e.g. "//" or "/*"; CSS closes its own
// block comment at the call site since "*/" isn't a per-line prefix).
func writeBlockComment(b *strings.Builder, prefix, note string) {
	for _, line := range strings.Split(note, "\n") {
		if prefix == "/*" {
			b.WriteString("/* " + line + "\n")
			prefix = " *" // subsequent lines use the block-comment continuation
			continue
		}
		b.WriteString(prefix + " " + line + "\n")
	}
}
