package tokens

import "github.com/CommandemAI/commandem/internal/sources/claude"

func claudeEncodePath(p string) string { return claude.EncodePath(p) }
