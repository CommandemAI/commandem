package agents

// PersonaArgsForTest exposes personaArgs to cmd/commandem's persona tests.
func PersonaArgsForTest(p *ChatPersona) []string { return personaArgs(p) }
