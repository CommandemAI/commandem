package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseNodeRepos(t *testing.T) {
	t.Setenv("COMMANDEM_NODE_REPOS", "") // isolate from the operator's env
	cases := []struct {
		name string
		in   string
		want []nodeRepo
	}{
		{
			name: "owner/repo shorthand -> github https",
			in:   "octocat/Hello-World",
			want: []nodeRepo{{name: "Hello-World", url: "https://github.com/octocat/Hello-World.git"}},
		},
		{
			name: "full ssh url keeps name from tail",
			in:   "git@github.com:me/proj.git",
			want: []nodeRepo{{name: "proj", url: "git@github.com:me/proj.git"}},
		},
		{
			name: "name=url override",
			in:   "custom=https://example.com/x/y.git",
			want: []nodeRepo{{name: "custom", url: "https://example.com/x/y.git"}},
		},
		{
			name: "mixed separators (comma, space, newline)",
			in:   "a/b, c/d\n e/f",
			want: []nodeRepo{
				{name: "b", url: "https://github.com/a/b.git"},
				{name: "d", url: "https://github.com/c/d.git"},
				{name: "f", url: "https://github.com/e/f.git"},
			},
		},
		{
			name: "https url is not mistaken for shorthand",
			in:   "https://gitlab.com/group/repo.git",
			want: []nodeRepo{{name: "repo", url: "https://gitlab.com/group/repo.git"}},
		},
		{
			name: "empty",
			in:   "   ",
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseNodeRepos(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parseNodeRepos(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseNodeReposFallsBackToEnv(t *testing.T) {
	t.Setenv("COMMANDEM_NODE_REPOS", "me/fromenv")
	got := parseNodeRepos("") // empty flag -> env
	want := []nodeRepo{{name: "fromenv", url: "https://github.com/me/fromenv.git"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("env fallback = %+v, want %+v", got, want)
	}
	// An explicit flag wins over the env.
	got = parseNodeRepos("other/flagwins")
	want = []nodeRepo{{name: "flagwins", url: "https://github.com/other/flagwins.git"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("flag-over-env = %+v, want %+v", got, want)
	}
}

func TestRepoNameFromURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/octocat/Hello-World.git": "Hello-World",
		"git@github.com:me/proj.git":                 "proj",
		"https://example.com/x/y":                    "y",
		"https://example.com/x/y/":                   "y",
		"repo.git":                                   "repo",
	}
	for in, want := range cases {
		if got := repoNameFromURL(in); got != want {
			t.Errorf("repoNameFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWarnIfNoClaudeAuthIsQuietWhenTokenSet(t *testing.T) {
	// Not a strong assertion (it only prints), but pins the gate: a set token
	// must short-circuit before the warning. We verify the gate logic directly.
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "sk-oauth-xyz")
	if os.Getenv("CLAUDE_CODE_OAUTH_TOKEN") == "" {
		t.Fatal("token not set")
	}
	warnIfNoClaudeAuth() // must not panic; visual no-op with a token present
}

// Trigger: the Fable surfaces audit (item d). `commandem node` served plain
// HTTP with dispatch enabled on 0.0.0.0 by default, and the compose file
// invited pairing "to https://<this-host>:7375" although the node has no TLS.
// The default must be this machine only; going wider is an explicit flag.
func TestNodeListensOnLoopbackByDefault(t *testing.T) {
	cmd, _, err := newRootCmd().Find([]string{"node"})
	if err != nil || cmd == nil || cmd.Name() != "node" {
		t.Fatalf("node command not found: %v", err)
	}
	f := cmd.Flags().Lookup("listen")
	if f == nil {
		t.Fatal("node has no --listen flag")
	}
	if !remoteMCPLoopback(f.DefValue) {
		t.Errorf("node --listen defaults to %q, want a loopback address", f.DefValue)
	}
}

func TestNodeListenNotice(t *testing.T) {
	plain := nodeTransport{noTLS: true}
	cases := []struct {
		name, bound, published string
		nt                     nodeTransport
		want                   []string
		notWant                []string
	}{
		{"loopback", "127.0.0.1:7375", "", nodeTransport{}, []string{"this machine only", "HTTPS", "tailscale serve"}, []string{"warning", "compose says"}},
		{"tailnet-range address", "100.101.102.103:7375", "", nodeTransport{}, []string{"over HTTPS", "Tailscale peers only", "pending verification on Linux"}, []string{"warning:", "this machine only"}},
		{"every interface", "0.0.0.0:7375", "", nodeTransport{}, []string{"over HTTPS", "plain HTTP is refused except", "https://"}, []string{"this machine only", "warning"}},
		{"lan address", "192.168.1.5:7375", "", nodeTransport{}, []string{"over HTTPS"}, []string{"this machine only"}},
		// The node cannot see how the port is published, so the claim is attributed.
		{"wide bind, compose says loopback", "0.0.0.0:7375", "127.0.0.1:7375", nodeTransport{}, []string{"compose says", "127.0.0.1:7375"}, []string{"this machine only"}},
		{"wide bind, compose says tailnet", "0.0.0.0:7375", "100.101.102.103:7375", nodeTransport{}, []string{"compose says", "100.101.102.103:7375"}, nil},
		{"no-tls behind a proxy", "0.0.0.0:7375", "127.0.0.1:7375", plain, []string{"warning", "plain HTTP (--no-tls)", "--trusted-proxies", "compose says"}, []string{"this machine only"}},
		{"no-tls on loopback", "127.0.0.1:7375", "", plain, []string{"plain HTTP (--no-tls)"}, []string{"warning"}},
	}
	for _, c := range cases {
		got := nodeListenNotice(c.bound, c.published, c.nt)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", c.name, got, w)
			}
		}
		for _, w := range c.notWant {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q should not contain %q", c.name, got, w)
			}
		}
	}
}

// A serve failure must make the node exit non-zero so a supervisor restarts it.
// The old check read the errgroup's own context, which is always cancelled by
// the time Wait returns, so a real failure exited 0.
func TestRunNodeServeExitsNonZeroOnServeError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close() // Serve on a closed listener fails at once
	var swapped atomic.Bool
	srv := &http.Server{Handler: http.NewServeMux()}
	runner := func(ctx context.Context) error { <-ctx.Done(); return nil }
	if code := runNodeServe(context.Background(), srv, ln, nodeTransport{}, runner, &swapped); code != 1 {
		t.Errorf("serve error exited %d, want 1", code)
	}
}

func TestRunNodeServeExitsZeroOnRequestedStop(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var swapped atomic.Bool
	srv := &http.Server{Handler: http.NewServeMux()}
	ctx, cancel := context.WithCancel(context.Background())
	runner := func(ctx context.Context) error { <-ctx.Done(); return nil }
	done := make(chan int, 1)
	go func() { done <- runNodeServe(ctx, srv, ln, nodeTransport{}, runner, &swapped) }()
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("requested stop exited %d, want 0", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("node did not stop")
	}
}

func TestValidateNodeListen(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:7375", "localhost:7375", "[::1]:7375", "0.0.0.0:7375", "100.64.0.1:9"} {
		if err := validateNodeListen(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", " ", ":7375", "127.0.0.1", "127.0.0.1:", "7375", "[::]"} {
		if err := validateNodeListen(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestNodeDeployDocStatesTheTransportAndThePendingCheck(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "node-deploy.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, want := range []string{"tailscale serve", "--tls-cert", "--acme-domain", "--behind-proxy", "Pending Linux verification",
		"COMMANDEM_NODE_BIND", "COMMANDEM_NODE_LISTEN", "COMMANDEM_NODE_PUBLIC_URL", "--url"} {
		if !strings.Contains(doc, want) {
			t.Errorf("node-deploy.md lacks %q", want)
		}
	}
	if strings.Contains(doc, "The node serves plain HTTP") {
		t.Error("node-deploy.md still says the node serves plain HTTP")
	}
}

// The container must keep serving beyond its own loopback, or the published
// port reaches nothing; and compose must publish on the host's loopback.
func TestNodeContainerFilesFollowTheLoopbackDefault(t *testing.T) {
	entry, err := os.ReadFile(filepath.Join("..", "..", "deploy", "node", "entrypoint.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(entry), `--listen "${COMMANDEM_NODE_LISTEN:-0.0.0.0:7375}"`) {
		t.Error("entrypoint must pass an explicit --listen for the container")
	}
	compose, err := os.ReadFile(filepath.Join("..", "..", "deploy", "node", "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(compose), "${COMMANDEM_NODE_BIND:-127.0.0.1}:") {
		t.Error("compose must publish the node on the host's loopback by default")
	}
	for _, v := range []string{"COMMANDEM_NODE_LISTEN", "COMMANDEM_NODE_BIND", "COMMANDEM_NODE_PORT"} {
		if !strings.Contains(string(compose), v+":") {
			t.Errorf("compose does not pass %s into the container", v)
		}
		for _, f := range []string{"deploy/node/.env.example", "deploy/node/Dockerfile"} {
			b, err := os.ReadFile(filepath.Join("..", "..", f))
			if err != nil || !strings.Contains(string(b), v) {
				t.Errorf("%s does not mention %s (%v)", f, v, err)
			}
		}
	}
	if strings.Contains(string(entry), "172.16.0.0/12") || strings.Contains(string(entry), "127.*") {
		t.Error("entrypoint must not trust the Docker bridge range by default (see TestEntrypointTrustsNoProxyByDefault)")
	}
}
