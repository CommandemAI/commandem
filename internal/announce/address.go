package announce

import "regexp"

// Lane addresses use the existing to/from strings so older watchers cannot
// mistake an exact destination for a provider broadcast. UUIDs identify app
// chat instances, not credentials, provider sessions, or permission grants.
var laneAddressPattern = regexp.MustCompile(`^[a-z][a-z0-9_:-]*@[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidLaneAddress(address string) bool { return laneAddressPattern.MatchString(address) }
