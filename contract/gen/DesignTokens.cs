// GENERATED FILE -- DO NOT EDIT.
// Source: contract/tokens.json
// Regenerate: go generate ./internal/designtokens/... (from the repo root)
// Drift gate: internal/designtokens's TestGeneratedArtifactsInSync

namespace Commandem.DesignTokens
{
    public static class Status
    {
        public static class Standard
        {
            public const string GoodLight = "#34C759";
            public const string GoodDark = "#30D158";
            public const string BadLight = "#FF3B30";
            public const string BadDark = "#FF453A";
            public const string WarnLight = "#FF9500";
            public const string WarnDark = "#FF9F0A";
            public const string InfoLight = "#007AFF";
            public const string InfoDark = "#0A84FF";
        }

        public static class Stoplight
        {
            public const string Good = "#21BA45";
            public const string Bad = "#DB2828";
            public const string Warn = "#FBBD08";
            public const string Info = "#2185D0";
        }

        public static class ColorBlind
        {
            public const string Good = "#0072B2";
            public const string Bad = "#D55E00";
            public const string Warn = "#E69F00";
            public const string Info = "#56B4E9";
        }

    }

    public static class Bucket
    {
        public const string Attention = "warn";
        public const string Active = "info";
        public const string Idle = "neutral";
    }

    public static class Provider
    {
        public const string ClaudeLight = "#9F5034";
        public const string ClaudeDark = "#D89573";
        public const string CodexLight = "#10A37F";
        public const string CodexDark = "#10A37F";
        public const string GeminiLight = "#1BAF7A";
        public const string GeminiDark = "#199E70";
        public const string AntigravityLight = "#537FC4";
        public const string AntigravityDark = "#537FC4";
        public const string CopilotLight = "#8534F3";
        public const string CopilotDark = "#8534F3";
        public const string OtherLight = "#A6A49E";
        public const string OtherDark = "#6B6963";
    }

    public static class ProviderGradient
    {
        public static class Gemini
        {
            public static System.Collections.Generic.IReadOnlyList<string> StopHexes { get; } = System.Array.AsReadOnly(new[] { "#4285F4", "#EA4335", "#FBBC04", "#34A853" });
        }
    }

    public static class Neutral
    {
        public const string Light = "#8E8E93";
        public const string Dark = "#8E8E93";
    }

    public static class Accent
    {
        public const string Blue = "#0A84FF";
        public const string Indigo = "#5E5CE6";
        public const string Purple = "#BF5AF2";
        public const string Pink = "#FF375F";
        public const string Red = "#FF453A";
        public const string Orange = "#FF9F0A";
        public const string Yellow = "#FFD60A";
        public const string Green = "#30D158";
        public const string Teal = "#40C8E0";
        public const string Graphite = "#98989D";
        public const string CbBlue = "#0072B2";
        public const string CbSky = "#56B4E9";
        public const string CbGreen = "#009E73";
        public const string CbVermilion = "#D55E00";
        public const string CbPurple = "#CC79A7";
    }

    public static class Text
    {
        public const string PrimaryLight = "#000000";
        public const string PrimaryDark = "#FFFFFF";
        public const double PrimaryAlpha = 1;
        public const string SecondaryLight = "#000000";
        public const string SecondaryDark = "#FFFFFF";
        public const double SecondaryAlpha = 0.6;
        public const string TertiaryLight = "#000000";
        public const string TertiaryDark = "#FFFFFF";
        public const double TertiaryAlpha = 0.3;
        public const string DisabledLight = "#000000";
        public const string DisabledDark = "#FFFFFF";
        public const double DisabledAlpha = 0.18;
    }
}
