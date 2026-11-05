package tokens

import "github.com/Scarcrux/commandem/internal/sources/claude"

func claudeEncodePath(p string) string { return claude.EncodePath(p) }
