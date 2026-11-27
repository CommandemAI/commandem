package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const fanoutFixtureLoad = "COMMANDEM_X1_FIXTURE_LOAD"

// Override the two fanout load observations in a fixture-only binary.
var fanoutLoadFixture = sync.OnceValues(func() (string, error) {
	return buildCLIFixtureOverlay("fanout-load-fixture", filepath.Join("cmd", "commandem", "squadronfanout.go"), func(source string) (string, error) {
		const observe = "buildslot.LoadAvg()"
		if strings.Count(source, observe) != 2 {
			return "", fmt.Errorf("expected two fanout load observations in squadronfanout.go")
		}
		const pin = `
func fanoutTestLoad() float64 {
	switch os.Getenv("` + fanoutFixtureLoad + `") {
	case "quiet":
		return 0
	case "heavy":
		return squadfanout.MaxLoad + 1
	default:
		return buildslot.LoadAvg()
	}
}
`
		return strings.ReplaceAll(source, observe, "fanoutTestLoad()") + pin, nil
	})
})

func runFanoutWithLoad(t *testing.T, c *cli, load string, env []string, file string) (string, string, int) {
	t.Helper()
	binary, err := fanoutLoadFixture()
	if err != nil {
		t.Fatal(err)
	}
	return c.runEnvBinary(binary, append(env, fanoutFixtureLoad+"="+load), "squadron", "fanout", "alpha", "--slices", file, "--execute", "--json")
}
