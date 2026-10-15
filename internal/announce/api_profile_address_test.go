package announce

import "testing"

func TestAPIProfileAddressGrammarPreservesExistingBoundaries(t *testing.T) {
	const uuid = "11111111-1111-4111-8111-111111111111"
	for _, prefix := range []string{"codex", "custom-provider:dev_1", "api:fixture", "api:TeamCase", "api:team.v2", "api:9Team.API_-"} {
		if !ValidLaneAddress(prefix + "@" + uuid) {
			t.Errorf("valid API/legacy lane rejected: %q", prefix)
		}
	}
	for _, prefix := range []string{"Codex", "custom.provider", "api:.Team", "api:bad/name", "api:bad name", "api:bad@name"} {
		if ValidLaneAddress(prefix + "@" + uuid) {
			t.Errorf("invalid lane admitted: %q", prefix)
		}
	}
	for _, suffix := range []string{"not-a-uuid", "11111111-1111-4111-8111-11111111111A", uuid + "\n", uuid + " "} {
		if ValidLaneAddress("api:TeamCase.v2@" + suffix) {
			t.Errorf("invalid UUID/trailing bytes admitted")
		}
	}
}
