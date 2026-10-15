package announce

import "regexp"

// Lane addresses use the existing to/from strings so older watchers cannot
// mistake an exact destination for a provider broadcast. UUIDs identify app
// chat instances, not credentials, provider sessions, or permission grants.
// Keep legacy provider tokens while admitting the case-sensitive profile-name
// suffix already accepted by internal/provider. Validation never normalizes it.
const laneProviderPattern = `(?:[a-z][a-z0-9_:-]*|api:[A-Za-z0-9][A-Za-z0-9_.-]*)`

var laneAddressPattern = regexp.MustCompile(`^` + laneProviderPattern + `@[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidLaneAddress(address string) bool { return laneAddressPattern.MatchString(address) }
