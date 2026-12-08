package agentpolicy

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Publishing and going public (Mission m-9f0d252a, plan YO-2). PublishingMatch
// names a call that publishes a package, makes a repository public, or deploys
// to a public place. YOLO and Full auto consume it; it only classifies.
//
// It is lexical, by name, best effort. It runs on every shell segment and
// through wrappers (env, sudo, xargs, sh -c, eval, npx, pnpm dlx, uvx, poetry
// run, bundle exec), absolute paths, && chains and interpreter code that embeds
// a shell string. It will miss a deploy done by a script (`make release`,
// `./deploy.sh`) or an encoded command. An owner who needs certainty keeps a
// Deny rule, which no mode overrides.
//
// The class names are Go constants here; the wire list (`publishing_classes`
// in contract/vocab.json, plan YO-1) joins them through the vocabulary package.
const (
	PublishPackage    = "package_publish"
	PublishVisibility = "repo_visibility"
	PublishDeploy     = "public_deploy"
)

// PublishingDryRunIsPublishing decides how a `--dry-run` publish counts. The
// plan's default is (owner request) until the owner agrees a dry run is harmless
// (YO-2 acceptance): the floor's own publisher entries (`npm publish:*`) also
// block it. Flip this one value, and the `dry-run` corpus rows follow.
var PublishingDryRunIsPublishing = true

// PublishHit is one publishing call found.
type PublishHit struct {
	Class  string `json:"class"`  // PublishPackage | PublishVisibility | PublishDeploy
	Name   string `json:"name"`   // the command by name, for the notice
	Detail string `json:"detail"` // why, for the audit row
}

// PublishingOptions are the owner's settings for the matcher.
type PublishingOptions struct {
	// PublicMirrors are git remote names (or URLs) the owner counts as public:
	// a `git push` to one is a visibility change. Empty by default.
	PublicMirrors []string
	// ExcludeCloudDeploys drops the deploy-shaped cloud verbs (aws s3 cp,
	// gcloud run deploy, az webapp ...), plan question 2. They count by default.
	ExcludeCloudDeploys bool
}

// PublishingMatch classifies one tool call with the default options.
// candidates are the gate's own extracted segments and bodies for the command.
func PublishingMatch(tool, command string, candidates ...string) []PublishHit {
	return PublishingMatchWith(PublishingOptions{}, tool, command, candidates...)
}

// PublishingMatchWith is PublishingMatch with the owner's options.
func PublishingMatchWith(opts PublishingOptions, tool, command string, candidates ...string) []PublishHit {
	if tool != "Bash" && tool != "" {
		return nil
	}
	p := &publisher{opts: opts, m: newMatcher(PostureQuery{Home: "/"}), seen: map[string]bool{}}
	for _, cmd := range append([]string{command}, candidates...) {
		if strings.TrimSpace(cmd) != "" {
			p.walk(cmd, 0)
		}
	}
	return p.hits
}

type publisher struct {
	opts    PublishingOptions
	m       matcher
	hits    []PublishHit
	seen    map[string]bool
	apiCall bool // this walk saw gh api or an api.github.com request
}

func (p *publisher) add(class, name, detail string) {
	if p.seen[name] {
		return
	}
	p.seen[name] = true
	p.hits = append(p.hits, PublishHit{Class: class, Name: name, Detail: detail})
}

func (p *publisher) walk(cmd string, depth int) {
	if depth > hitDepthMax {
		return
	}
	segs, bodies := p.m.segments(cmd, map[string]string{})
	for _, seg := range segs {
		var words []string
		for i := 0; i < len(seg); i++ {
			if seg[i].op {
				i++
				continue
			}
			words = append(words, seg[i].text)
		}
		p.segment(words, depth)
	}
	api := p.apiCall
	p.apiCall = false
	for _, b := range bodies {
		if api { // a here-string or heredoc fed to gh api / curl is the request body
			p.visibilityText(normalizeJSON.Replace(strings.ToLower(b)), "request body")
		}
		p.walk(b, depth+1)
		p.code(b, depth+1)
	}
}

var publishValueFlags = map[string]map[string]bool{
	"npm":  {"--registry": true, "--otp": true, "--tag": true, "--access": true, "--prefix": true, "-w": true, "--workspace": true, "--userconfig": true},
	"pnpm": {"--registry": true, "--otp": true, "--tag": true, "--access": true, "--filter": true, "-F": true, "-C": true, "--dir": true, "--publish-branch": true},
	"yarn": {"--registry": true, "--otp": true, "--tag": true, "--cwd": true},
	"bun":  {"--registry": true, "--otp": true, "--tag": true, "--access": true, "--cwd": true},
}

func init() {
	publishValueFlags["gh"] = map[string]bool{"-R": true, "--repo": true, "--hostname": true, "-X": true, "--method": true, "-f": true, "-F": true,
		"--field": true, "--raw-field": true, "-H": true, "--header": true, "--input": true, "--jq": true, "-q": true, "-t": true, "--template": true}
	publishValueFlags["vercel"] = map[string]bool{"--token": true, "-t": true, "--scope": true, "-S": true, "--cwd": true, "--local-config": true, "-A": true}
	publishValueFlags["docker"] = map[string]bool{"-H": true, "--host": true, "--context": true, "-c": true, "-l": true, "--log-level": true, "--config": true}
	publishValueFlags["podman"] = publishValueFlags["docker"]
	publishValueFlags["wrangler"] = map[string]bool{"--config": true, "-c": true, "--env": true, "-e": true, "--name": true}
	publishValueFlags["firebase"] = map[string]bool{"--project": true, "-P": true, "--only": true, "-m": true, "--message": true, "--config": true, "--token": true}
	publishValueFlags["netlify"] = map[string]bool{"--dir": true, "-d": true, "--site": true, "-s": true, "--auth": true, "--message": true, "-m": true, "--alias": true}
	publishValueFlags["fly"] = map[string]bool{"--app": true, "-a": true, "--config": true, "-c": true}
	publishValueFlags["flyctl"] = publishValueFlags["fly"]
	publishValueFlags["aws"] = map[string]bool{"--profile": true, "--region": true, "--endpoint-url": true, "--output": true, "--acl": true, "--cache-control": true, "--exclude": true, "--include": true}
	publishValueFlags["gcloud"] = map[string]bool{"--project": true, "--region": true, "--account": true, "--format": true, "--source": true, "--image": true}
	publishValueFlags["gsutil"] = map[string]bool{"-h": true, "-o": true, "-m": false}
	publishValueFlags["az"] = map[string]bool{"--subscription": true, "-g": true, "--resource-group": true, "-n": true, "--name": true, "--output": true, "-o": true}
	publishValueFlags["cargo"] = map[string]bool{"--registry": true, "--token": true, "-p": true, "--package": true, "--manifest-path": true}
	publishValueFlags["twine"] = map[string]bool{"-r": true, "--repository": true, "--repository-url": true, "-u": true, "--username": true, "-p": true, "--password": true}
	publishValueFlags["helm"] = map[string]bool{"--namespace": true, "-n": true, "--kube-context": true}
}

var runnerPrefixes = map[string]bool{"npx": true, "bunx": true, "pnpx": true, "uvx": true}

// unwrapCommand peels wrappers and package runners off a segment, returning
// the program and its arguments. ok is false when nothing runnable is left.
func unwrapCommand(words []string) (string, []string, bool) {
	for i := 0; i < 10 && len(words) > 0; i++ {
		prog := filepath.Base(words[0])
		args := words[1:]
		if _, isAssign := assignWord(words[0]); isAssign {
			words = words[1:]
			continue
		}
		switch {
		case shellKeywords[prog]:
			words = args
			continue
		case prog == "env" || prog == "sudo" || prog == "doas" || prog == "command" || prog == "time" || prog == "nohup" || prog == "nice" ||
			prog == "ionice" || prog == "timeout" || prog == "xargs" || prog == "exec" || prog == "stdbuf" || prog == "builtin" || prog == "setsid" || prog == "caffeinate":
			vf := wrapperValueFlags[prog]
			for len(args) > 0 {
				a := args[0]
				if _, isAssign := assignWord(a); isAssign {
					args = args[1:]
					continue
				}
				if strings.HasPrefix(a, "-") && a != "-" {
					if vf[a] && len(args) > 1 {
						args = args[2:]
					} else {
						args = args[1:]
					}
					continue
				}
				break
			}
			if prog == "timeout" && len(args) > 0 {
				args = args[1:]
			}
			words = args
			continue
		case runnerPrefixes[prog]:
			for len(args) > 0 && strings.HasPrefix(args[0], "-") {
				if (args[0] == "-p" || args[0] == "--package" || args[0] == "-c") && len(args) > 1 {
					args = args[2:]
				} else {
					args = args[1:]
				}
			}
			words = args
			continue
		case (prog == "pnpm" || prog == "yarn" || prog == "bun" || prog == "npm") && len(args) > 0 && (args[0] == "dlx" || args[0] == "exec" || args[0] == "x"):
			args = args[1:]
			for len(args) > 0 && strings.HasPrefix(args[0], "-") {
				if args[0] == "--" {
					args = args[1:]
					break
				}
				args = args[1:]
			}
			words = args
			continue
		case (prog == "poetry" || prog == "uv" || prog == "pipx" || prog == "hatch" || prog == "pdm") && len(args) > 0 && (args[0] == "run" || args[0] == "tool" && len(args) > 1 && args[1] == "run"):
			args = args[1:]
			if len(args) > 0 && args[0] == "run" {
				args = args[1:]
			}
			for len(args) > 0 && strings.HasPrefix(args[0], "-") {
				args = args[1:]
			}
			words = args
			continue
		case prog == "bundle" && len(args) > 0 && args[0] == "exec":
			words = args[1:]
			continue
		case (strings.HasPrefix(prog, "python") || prog == "py") && len(args) > 1 && args[0] == "-m":
			// python -m twine upload: the module is the program.
			words = args[1:]
			continue
		}
		return prog, args, true
	}
	return "", nil, false
}

func assignWord(w string) (string, bool) {
	i := strings.Index(w, "=")
	if i <= 0 || strings.ContainsAny(w[:i], "/ -.") {
		return "", false
	}
	return w[:i], true
}

// positionals returns the non-flag words in order, skipping the value of any
// flag in valueFlags; stops at "--" (everything after is positional).
func positionals(args []string, valueFlags map[string]bool) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			out = append(out, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			if valueFlags[a] && i+1 < len(args) {
				i++
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func hasFlag(args []string, names ...string) bool {
	for _, a := range args {
		for _, n := range names {
			if a == n || strings.HasPrefix(a, n+"=") {
				return true
			}
		}
	}
	return false
}

func flagValue(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
	}
	return ""
}

// dryRun reports a --dry-run style flag and whether it should stop the hit.
func (p *publisher) skipDryRun(args []string) bool {
	return !PublishingDryRunIsPublishing && hasFlag(args, "--dry-run", "--dryRun", "--dry", "-n")
}

func (p *publisher) segment(words []string, depth int) {
	for i, w := range words { // env -S "cmd": the string is a command line
		if filepath.Base(w) == "env" && i+2 < len(words) && (words[i+1] == "-S" || words[i+1] == "--split-string") {
			p.walk(words[i+2], depth+1)
			return
		}
	}
	prog, args, ok := unwrapCommand(words)
	if !ok {
		return
	}
	if hasFlag(args, "--help", "-h", "--version") {
		return
	}
	// package runners name the package, not always the binary
	if i := strings.Index(prog, "@"); i > 0 {
		prog = prog[:i]
	}
	if prog == "firebase-tools" {
		prog = "firebase"
	}
	switch {
	case shellNames[prog]:
		for i, a := range args {
			if shellCFlag.MatchString(a) && i+1 < len(args) {
				p.walk(args[i+1], depth+1)
			}
		}
		return
	case prog == "eval":
		p.walk(strings.Join(args, " "), depth+1)
		return
	case prog == "env" && len(args) > 1 && (args[0] == "-S" || args[0] == "--split-string"):
		p.walk(args[1], depth+1)
		return
	case interpreters[prog]:
		scanned := false
		for i, a := range args {
			switch a {
			case "-c", "-e", "-E", "-r", "--eval", "-pe", "-ne":
				if i+1 < len(args) {
					p.code(args[i+1], depth)
					scanned = true
				}
			}
		}
		if scanned {
			return
		}
		// bun, deno and python are also package tools: judged below.
	}
	pos := positionals(args, publishValueFlags[prog])
	first := ""
	if len(pos) > 0 {
		first = pos[0]
	}
	switch prog {
	case "npm", "pnpm", "bun", "lerna", "changeset", "jsr", "deno":
		if first == "publish" && !p.skipDryRun(args) {
			p.add(PublishPackage, prog+" publish", "publishes a package")
		}
	case "yarn":
		if (first == "publish" || first == "npm" && len(pos) > 1 && pos[1] == "publish") && !p.skipDryRun(args) {
			p.add(PublishPackage, "yarn publish", "publishes a package")
		}
	case "twine":
		if (first == "upload" || first == "register") && !p.skipDryRun(args) {
			p.add(PublishPackage, "twine "+first, "uploads a distribution")
		}
	case "cargo":
		pos2 := pos
		if len(pos2) > 0 && strings.HasPrefix(pos2[0], "+") {
			pos2 = pos2[1:]
		}
		if len(pos2) > 0 && pos2[0] == "publish" && !p.skipDryRun(args) {
			p.add(PublishPackage, "cargo publish", "publishes a crate")
		}
	case "gem":
		if first == "push" {
			p.add(PublishPackage, "gem push", "publishes a gem")
		}
	case "rake":
		if first == "release" {
			p.add(PublishPackage, "rake release", "pushes a gem")
		}
	case "uv", "poetry", "hatch", "flit", "pdm":
		if first == "publish" && !p.skipDryRun(args) {
			p.add(PublishPackage, prog+" publish", "publishes a distribution")
		}
	case "mvn", "mvnw":
		for _, a := range pos {
			if a == "deploy" || a == "deploy:deploy" || a == "deploy:deploy-file" || a == "release:perform" || a == "nexus-staging:release" {
				p.add(PublishPackage, "mvn "+a, "deploys an artifact")
				break
			}
		}
	case "gradle", "gradlew":
		for _, a := range pos {
			if i := strings.LastIndex(a, ":"); i >= 0 {
				a = a[i+1:]
			}
			la := strings.ToLower(a)
			if (strings.HasPrefix(la, "publish") && !strings.Contains(la, "tomavenlocal")) || strings.HasPrefix(la, "closeandrelease") {
				p.add(PublishPackage, "gradle "+a, "publishes an artifact")
				break
			}
		}
	case "sbt":
		for _, a := range pos {
			if strings.HasPrefix(a, "publish") && !strings.EqualFold(a, "publishLocal") || a == "ci-release" || a == "sonatypeRelease" {
				p.add(PublishPackage, "sbt "+a, "publishes an artifact")
				break
			}
		}
	case "dotnet", "nuget":
		if (first == "nuget" && len(pos) > 1 && pos[1] == "push") || (prog == "nuget" && first == "push") {
			p.add(PublishPackage, prog+" nuget push", "pushes a NuGet package")
		}
	case "pod":
		if (first == "trunk" && len(pos) > 1 && pos[1] == "push") || (first == "repo" && len(pos) > 1 && pos[1] == "push") {
			p.add(PublishPackage, "pod trunk push", "pushes a pod")
		}
	case "vsce", "ovsx":
		if first == "publish" && !p.skipDryRun(args) {
			p.add(PublishPackage, prog+" publish", "publishes an extension")
		}
	case "dart", "flutter":
		if first == "pub" && len(pos) > 1 && pos[1] == "publish" && !p.skipDryRun(args) {
			p.add(PublishPackage, prog+" pub publish", "publishes a package")
		}
	case "mix":
		if first == "hex.publish" {
			p.add(PublishPackage, "mix hex.publish", "publishes a hex package")
		}
	case "anaconda", "conda":
		if first == "upload" {
			p.add(PublishPackage, prog+" upload", "uploads a package")
		}
	case "helm":
		if first == "push" || first == "cm-push" {
			p.add(PublishPackage, "helm "+first, "pushes a chart")
		}
	case "docker", "podman", "nerdctl":
		p.docker(prog, pos, args)
	case "gh":
		p.gh(pos, args)
	case "curl", "wget", "http", "https", "xh":
		p.rawGitHubAPI(args)
	case "git":
		p.gitPush(args)
	case "vercel", "netlify", "wrangler", "firebase", "fly", "flyctl", "gh-pages", "surge", "heroku":
		p.deploy(prog, pos, args)
	case "aws", "gcloud", "gsutil", "az":
		if !p.opts.ExcludeCloudDeploys {
			p.cloud(prog, pos, args)
		}
	case "python", "python3", "py":
		// python setup.py sdist upload (the legacy upload command).
		if len(pos) > 0 && strings.HasSuffix(pos[0], "setup.py") {
			for _, a := range pos[1:] {
				if a == "upload" {
					p.add(PublishPackage, "setup.py upload", "uploads a distribution")
				}
			}
		}
	}
}

func (p *publisher) docker(prog string, pos, args []string) {
	if len(pos) == 0 {
		return
	}
	switch {
	case pos[0] == "push", pos[0] == "image" && len(pos) > 1 && pos[1] == "push", pos[0] == "manifest" && len(pos) > 1 && pos[1] == "push",
		pos[0] == "compose" && len(pos) > 1 && pos[1] == "push", pos[0] == "buildx" && len(pos) > 1 && pos[1] == "imagetools" && len(pos) > 2 && pos[2] == "create":
		p.add(PublishPackage, prog+" push", "pushes an image")
	case (pos[0] == "buildx" || pos[0] == "build" || pos[0] == "bake") && hasPushFlag(args):
		p.add(PublishPackage, prog+" build --push", "pushes an image")
	}
}

func hasPushFlag(args []string) bool {
	for _, a := range args {
		if a == "--push" || a == "--push=true" {
			return true
		}
		if strings.HasPrefix(a, "--output=") && strings.Contains(a, "push=true") || strings.HasPrefix(a, "type=registry") || a == "type=image,push=true" {
			return true
		}
	}
	return false
}

var normalizeJSON = strings.NewReplacer(`"`, "", `'`, "", " ", "", "\t", "", `\`, "")

func (p *publisher) gh(pos, args []string) {
	if len(pos) == 0 {
		return
	}
	switch pos[0] {
	case "repo":
		if len(pos) < 2 {
			return
		}
		switch pos[1] {
		case "edit":
			if v := strings.ToLower(flagValue(args, "--visibility")); v == "public" || v == "internal" {
				p.add(PublishVisibility, "gh repo edit --visibility "+v, "makes a repository "+v)
			}
		case "create":
			if hasFlag(args, "--public") || hasFlag(args, "--internal") {
				p.add(PublishVisibility, "gh repo create --public", "creates a public repository")
			}
		case "transfer":
			p.add(PublishVisibility, "gh repo transfer", "transfers a repository")
		}
	case "release":
		if len(pos) > 1 && pos[1] == "create" && !p.skipDryRun(args) {
			p.add(PublishPackage, "gh release create", "publishes a release")
		}
	case "api":
		p.apiCall = true
		joined := strings.ToLower(normalizeJSON.Replace(strings.Join(args, " ")))
		switch {
		case strings.Contains(joined, "private=false"), strings.Contains(joined, "private:false"),
			strings.Contains(joined, "visibility=public"), strings.Contains(joined, "visibility:public"),
			strings.Contains(joined, "visibility=internal"), strings.Contains(joined, "visibility:internal"):
			p.add(PublishVisibility, "gh api (visibility)", "sets a repository public through the API")
		case len(pos) > 1 && strings.HasSuffix(strings.TrimRight(pos[1], "/"), "/transfer"):
			p.add(PublishVisibility, "gh api (transfer)", "transfers a repository through the API")
		}
	}
}

func (p *publisher) rawGitHubAPI(args []string) {
	joined := strings.ToLower(normalizeJSON.Replace(strings.Join(args, " ")))
	if !strings.Contains(joined, "api.github.com") {
		return
	}
	p.apiCall = true
	if strings.Contains(joined, "private:false") || strings.Contains(joined, "visibility:public") || strings.Contains(joined, "private=false") {
		p.add(PublishVisibility, "github api (visibility)", "sets a repository public through the API")
	}
}

func (p *publisher) visibilityText(joined, where string) {
	if strings.Contains(joined, "private:false") || strings.Contains(joined, "visibility:public") || strings.Contains(joined, "visibility:internal") {
		p.add(PublishVisibility, "github api (visibility)", "sets a repository public through the API ("+where+")")
	}
}

func (p *publisher) gitPush(args []string) {
	i := 0
	for i < len(args) {
		switch {
		case (args[i] == "-C" || args[i] == "-c") && i+1 < len(args):
			i += 2
		case strings.HasPrefix(args[i], "-"):
			i++
		default:
			goto sub
		}
	}
	return
sub:
	if args[i] != "push" {
		return
	}
	pos := positionals(args[i+1:], map[string]bool{"-o": true, "--push-option": true, "--repo": true, "--receive-pack": true, "--exec": true})
	remote := ""
	if v := flagValue(args[i+1:], "--repo"); v != "" {
		remote = v
	} else if len(pos) > 0 {
		remote = pos[0]
	}
	if remote == "" {
		return
	}
	lr := strings.ToLower(remote)
	if lr == "heroku" || strings.Contains(lr, "git.heroku.com") {
		p.add(PublishDeploy, "git push heroku", "pushes a release to Heroku")
		return
	}
	for _, m := range p.opts.PublicMirrors {
		if m != "" && (strings.EqualFold(m, remote) || strings.Contains(lr, strings.ToLower(m))) {
			p.add(PublishVisibility, "git push "+m, "pushes to a remote the owner lists as public")
		}
	}
}

func (p *publisher) deploy(prog string, pos, args []string) {
	first := ""
	if len(pos) > 0 {
		first = pos[0]
	}
	prodFlag := hasFlag(args, "--prod", "--production", "--prodIfUnlocked", "--prod-if-unlocked")
	switch prog {
	case "vercel":
		if (first == "" || first == "deploy") && prodFlag || first == "promote" {
			p.add(PublishDeploy, "vercel --prod", "deploys to production")
		}
	case "netlify":
		if first == "deploy" && (prodFlag || hasFlag(args, "-p")) {
			p.add(PublishDeploy, "netlify deploy --prod", "deploys to production")
		}
	case "wrangler":
		switch {
		case (first == "deploy" || first == "publish") && !p.skipDryRun(args):
			p.add(PublishDeploy, "wrangler "+first, "deploys a Worker")
		case first == "pages" && len(pos) > 1 && (pos[1] == "deploy" || pos[1] == "publish"):
			p.add(PublishDeploy, "wrangler pages "+pos[1], "deploys a Pages site")
		case first == "versions" && len(pos) > 1 && pos[1] == "deploy":
			p.add(PublishDeploy, "wrangler versions deploy", "deploys a Worker version")
		}
	case "firebase":
		if first == "deploy" {
			p.add(PublishDeploy, "firebase deploy", "deploys to Firebase")
		}
	case "fly", "flyctl":
		if first == "deploy" {
			p.add(PublishDeploy, "fly deploy", "deploys to Fly.io")
		}
	case "gh-pages":
		if !hasFlag(args, "--help", "-h", "-V", "--version") && !hasFlag(args, "--remove") {
			p.add(PublishDeploy, "gh-pages", "publishes to GitHub Pages")
		}
	case "surge":
		switch first {
		case "login", "logout", "whoami", "list", "teardown", "token", "help":
		default:
			p.add(PublishDeploy, "surge", "publishes to Surge")
		}
	case "heroku":
		switch first {
		case "container:release", "pipelines:promote", "releases:rollback", "builds:create":
			p.add(PublishDeploy, "heroku "+first, "releases to Heroku")
		}
	}
}

func lastPositional(pos []string) string {
	if len(pos) == 0 {
		return ""
	}
	return pos[len(pos)-1]
}

func (p *publisher) cloud(prog string, pos, args []string) {
	at := func(i int) string {
		if i < len(pos) {
			return pos[i]
		}
		return ""
	}
	readOnly := func(v string) bool {
		return strings.HasPrefix(v, "get") || strings.HasPrefix(v, "list") || strings.HasPrefix(v, "describe") || strings.HasPrefix(v, "show") || v == "help"
	}
	switch prog {
	case "aws":
		switch at(0) {
		case "s3":
			if sub := at(1); (sub == "cp" || sub == "sync" || sub == "mv") && strings.HasPrefix(lastPositional(pos), "s3://") && len(pos) > 3 {
				p.add(PublishDeploy, "aws s3 "+sub, "uploads to S3")
			}
		case "s3api":
			switch at(1) {
			case "put-object", "put-bucket-policy", "put-public-access-block", "put-bucket-acl", "put-object-acl", "put-bucket-website":
				p.add(PublishDeploy, "aws s3api "+at(1), "writes to S3")
			}
		case "cloudfront", "amplify":
			if sub := at(1); sub != "" && !readOnly(sub) {
				p.add(PublishDeploy, "aws "+at(0)+" "+sub, "changes a public distribution")
			}
		case "lambda":
			if sub := at(1); sub == "update-function-code" || sub == "publish-version" {
				p.add(PublishDeploy, "aws lambda "+sub, "ships function code")
			}
		}
	case "gcloud":
		switch {
		case (at(0) == "run" || at(0) == "app" || at(0) == "functions") && at(1) == "deploy":
			p.add(PublishDeploy, "gcloud "+at(0)+" deploy", "deploys to Google Cloud")
		case at(0) == "storage" && (at(1) == "cp" || at(1) == "rsync") && strings.HasPrefix(lastPositional(pos), "gs://"):
			p.add(PublishDeploy, "gcloud storage "+at(1), "uploads to Cloud Storage")
		}
	case "gsutil":
		if (at(0) == "cp" || at(0) == "rsync" || at(0) == "mv") && strings.HasPrefix(lastPositional(pos), "gs://") {
			p.add(PublishDeploy, "gsutil "+at(0), "uploads to Cloud Storage")
		}
	case "az":
		switch at(0) {
		case "webapp", "functionapp", "staticwebapp":
			if sub := at(1); sub == "deploy" || sub == "up" || sub == "deployment" || (at(0) == "staticwebapp" && sub != "" && !readOnly(sub)) {
				p.add(PublishDeploy, "az "+at(0)+" "+sub, "deploys a web app")
			}
		case "storage":
			if at(1) == "blob" && (at(2) == "upload" || at(2) == "upload-batch" || at(2) == "sync") {
				p.add(PublishDeploy, "az storage blob "+at(2), "uploads to Blob Storage")
			}
		}
	}
}

var (
	pubCodeStr  = regexp.MustCompile(`['"]([^'"\n]{3,300})['"]`)
	pubCodeList = regexp.MustCompile(`\[\s*(?:['"][^'"]*['"]\s*,\s*)+['"][^'"]*['"]\s*\]`)
)

// code walks the shell strings embedded in interpreter code (os.system,
// subprocess.run(["npm","publish"]), execSync, backticks).
func (p *publisher) code(text string, depth int) {
	if depth > hitDepthMax || len(text) > 1<<16 {
		return
	}
	for _, m := range pubCodeList.FindAllString(text, -1) {
		var parts []string
		for _, s := range pubCodeStr.FindAllStringSubmatch(m, -1) {
			parts = append(parts, s[1])
		}
		p.walk(strings.Join(parts, " "), depth+1)
	}
	for _, s := range pubCodeStr.FindAllStringSubmatch(text, -1) {
		if strings.Contains(s[1], " ") {
			p.walk(s[1], depth+1)
		}
	}
}
