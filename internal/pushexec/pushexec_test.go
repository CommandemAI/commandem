package pushexec

import "testing"

func TestCheckBranch(t *testing.T) {
	for _, ok := range []string{"main", "feature/x-1", "agent/claude-18", "v1.2"} {
		if r := CheckBranch(ok); r != nil {
			t.Errorf("%q refused: %v", ok, r)
		}
	}
	for _, bad := range []string{"", "+main", "main:other", "-f", "--force", "a..b", "a//b", "x/", "x.lock", "HEAD", "a b", "a^", "@{u}", "x/.y"} {
		if r := CheckBranch(bad); r == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestIdentity(t *testing.T) {
	same := [][2]string{
		{"git@github-commandem-deploy:ExampleOrg/example-repo.git", "https://github.com/exampleorg/example-repo"},
		{"ssh://git@github.com/ExampleOrg/example-repo.git", "git@github.com:ExampleOrg/example-repo.git"},
	}
	for _, p := range same {
		a, ra := Identity(p[0])
		b, rb := Identity(p[1])
		if ra != nil || rb != nil || a != b {
			t.Errorf("%q vs %q: %q %q %v %v", p[0], p[1], a, b, ra, rb)
		}
	}
	a, _ := Identity("git@github.com:ExampleOrg/example-repo.git")
	if b, _ := Identity("git@github.com:ExampleOrg/other.git"); a == b {
		t.Error("different repositories share an identity")
	}
	for _, bad := range []string{"", "ext::sh -c id", "-oProxyCommand=x", "http://example.com/a/b", "git://example.com/a/b", "fd::3", "host:"} {
		if _, r := Identity(bad); r == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestCheckRemoteName(t *testing.T) {
	for _, bad := range []string{"", "-x", "a b", "https://x/y", "/tmp/r", "a:b"} {
		if CheckRemoteName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if CheckRemoteName("origin") != nil || CheckRemoteName("up.stream-1") != nil {
		t.Error("plain remote refused")
	}
}
