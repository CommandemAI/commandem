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
// The class names are the constants in yolo_vocab.go (PublishPackage,
// PublishRepoVis, PublishPublicSite), pinned against contract/vocab.json.

// PublishHit is one publishing call found.
type PublishHit struct {
	Class  string `json:"class"`  // PublishPackage | PublishRepoVis | PublishPublicSite
	Name   string `json:"name"`   // the command by name, for the notice
	Detail string `json:"detail"` // why, for the audit row
	// Project is the deploy target's project name where the command names one
	// (wrangler pages --project-name). Additive; empty for every other hit.
	Project string `json:"project,omitempty"`
}

// PublishingOptions are the owner's settings for the matcher.
type PublishingOptions struct {
	// IgnoreDryRun makes a `--dry-run` publish not count. The default (false)
	// counts it, pending the owner's agreement that a dry run is harmless
	// (YO-2 acceptance); the floor's own publisher entries block it too.
	IgnoreDryRun bool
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
	opts         PublishingOptions
	m            matcher
	hits         []PublishHit
	seen         map[string]bool
	prog         string
	apiInput     bool
	apiStdinRepo bool
	apiCall      bool // this walk saw gh api or an api.github.com request
}

func (p *publisher) add(class, name, detail string) { p.addProject(class, name, detail, "") }

// addProject keeps one hit per name AND target, so two deploys of different
// projects in one command are never collapsed into the first.
func (p *publisher) addProject(class, name, detail, project string) {
	key := name + "\x00" + project
	if p.seen[key] {
		return
	}
	p.seen[key] = true
	p.hits = append(p.hits, PublishHit{Class: class, Name: name, Detail: detail, Project: project})
}

// SiteDeployOnly reports whether every hit is a `wrangler pages deploy` of a
// project named in allowed (the owner's own Cloudflare Pages sites, compared
// case-insensitively). Any other publishing action (repo visibility, package
// publish, another deploy verb, a pages deploy with no or an unlisted
// --project-name) makes it false, so the whole command keeps stopping.
//
// allowedFn is called only when every hit is a named pages deploy, so a caller
// that never deploys never reads the owner's policy.
func SiteDeployOnly(hits []PublishHit, allowedFn func() []string) bool {
	if len(hits) == 0 {
		return false
	}
	for _, h := range hits {
		if h.Class != PublishPublicSite || !strings.HasPrefix(h.Name, "wrangler pages ") || h.Project == "" {
			return false
		}
	}
	allowed := allowedFn()
	for _, h := range hits {
		ok := false
		for _, a := range allowed {
			if strings.EqualFold(strings.TrimSpace(a), h.Project) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func (p *publisher) walk(cmd string, depth int) {
	if depth > hitDepthMax {
		return
	}
	stripped, docs := splitHeredocs(cmd)
	segs, bodies := p.m.segments(stripped, map[string]string{}) // bodies: here-strings only
	for i, seg := range segs {                                  // echo 'npm publish' | sh: the text is the shell's program
		if stdinShell(seg) {
			for _, prev := range segs[:i] {
				if t := echoText(prev); t != "" {
					p.walk(t, depth+1)
				}
			}
		}
	}
	segsFn := func(t string) [][]word {
		sg, _ := p.m.segments(t, map[string]string{})
		return sg
	}
	runner := false
	for _, seg := range segs {
		for _, w := range seg {
			if codeRunner(w.text) {
				runner = true
			}
		}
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
	if p.apiInput { // gh api --input - fed by a pipe: the request body is another segment
		var all []string
		for _, seg := range segs {
			for _, w := range seg {
				all = append(all, w.text)
			}
		}
		p.visibilityText(normalizeJSON.Replace(strings.ToLower(strings.Join(all, " "))), "piped request body")
	}
	if p.apiStdinRepo { // a repository PATCH whose body is on stdin: unreadable unless a segment or document carries it
		readable := len(bodies) > 0 || len(docs) > 0
		for _, seg := range segs {
			for _, w := range seg {
				if strings.Contains(w.text, "{") {
					readable = true
				}
			}
		}
		if !readable {
			p.add(PublishRepoVis, "gh api --input -", "updates a repository from a request body Commandem cannot read")
		}
	}
	p.apiCall, p.apiInput, p.apiStdinRepo = false, false, false

	// Command substitutions the shell runs, also inside double quotes.
	subs := shellSubs(stripped)
	subs = append(subs, procSubPrograms(stripped, segsFn)...)
	// Heredoc bodies: code when a shell or interpreter receives them (an
	// unquoted one with its escapes applied), a request body when fed to
	// gh api, prose otherwise except the spans an unquoted heredoc runs.
	for _, d := range docs {
		if api {
			p.visibilityText(normalizeJSON.Replace(strings.ToLower(d.text)), "request body")
		}
		switch {
		case docIsCode(d, segsFn) && d.quoted:
			p.walk(d.text, depth+1)
			p.code(d.text, depth+1)
		case docIsCode(d, segsFn):
			u := unescapeHeredoc(d.text)
			p.walk(u, depth+1)
			p.code(u, depth+1)
		case !d.quoted:
			subs = append(subs, cmdSubs(d.text)...)
		}
	}
	for _, sub := range subs {
		p.walk(sub, depth+1)
	}
	for _, b := range bodies {
		if api {
			p.visibilityText(normalizeJSON.Replace(strings.ToLower(b)), "request body")
		}
		if runner {
			p.walk(b, depth+1)
			p.code(b, depth+1)
		}
	}
}

var publishValueFlags = map[string]map[string]bool{
	"npm":  {"--loglevel": true, "--cache": true, "-C": true, "--registry": true, "--otp": true, "--tag": true, "--access": true, "--prefix": true, "-w": true, "--workspace": true, "--userconfig": true},
	"pnpm": {"--loglevel": true, "--registry": true, "--otp": true, "--tag": true, "--access": true, "--filter": true, "-F": true, "-C": true, "--dir": true, "--publish-branch": true},
	"yarn": {"--registry": true, "--otp": true, "--tag": true, "--cwd": true},
	"bun":  {"--registry": true, "--otp": true, "--tag": true, "--access": true, "--cwd": true},
}

func init() {
	publishValueFlags["cdk"] = map[string]bool{"--profile": true, "-c": true, "--context": true, "--app": true, "-a": true, "--role-arn": true, "-r": true, "--output": true, "-o": true, "--toolkit-stack-name": true, "--region": true}
	publishValueFlags["sam"] = map[string]bool{"--profile": true, "--region": true, "--config-file": true, "--config-env": true, "--template-file": true, "-t": true}
	publishValueFlags["serverless"] = map[string]bool{"--stage": true, "-s": true, "--region": true, "-r": true, "--aws-profile": true, "--config": true, "-c": true}
	publishValueFlags["terraform"] = map[string]bool{"--terragrunt-working-dir": true, "--terragrunt-config": true, "--terragrunt-source": true, "--terragrunt-tfpath": true, "--terragrunt-download-dir": true, "--terragrunt-iam-role": true, "-chdir": true}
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
	publishValueFlags["kubectl"] = map[string]bool{"-n": true, "--namespace": true, "--context": true, "--cluster": true, "--user": true, "--kubeconfig": true, "-s": true, "--server": true}
	publishValueFlags["helm"] = map[string]bool{"--namespace": true, "-n": true, "--kube-context": true}
}

var npmKnownCommands = map[string]bool{"run": true, "run-script": true, "help": true, "view": true, "info": true, "install": true, "i": true, "add": true,
	"remove": true, "test": true, "t": true, "exec": true, "x": true, "dlx": true, "pack": true, "ls": true, "list": true, "config": true, "init": true, "link": true,
	"search": true, "cache": true, "audit": true, "update": true, "outdated": true, "why": true, "build": true}

// runnableBins are tools `pnpm <bin>` or `yarn <bin>` run straight from node_modules.
var runnableBins = map[string]bool{"wrangler": true, "vercel": true, "netlify": true, "firebase": true, "fly": true, "flyctl": true, "gh-pages": true,
	"surge": true, "cdk": true, "aws-cdk": true, "serverless": true, "sls": true, "lerna": true, "changeset": true, "vsce": true, "ovsx": true, "twine": true, "firebase-tools": true}

var envRunners = map[string]bool{"op": true, "doppler": true, "infisical": true, "aws-vault": true, "dotenvx": true, "sops": true, "dotenv": true}

var runValueFlags = map[string]bool{"--with": true, "--with-requirements": true, "--python": true, "-p": true, "--directory": true, "--project": true,
	"--extra": true, "--group": true, "--env-file": true, "--from": true, "--spec": true, "-c": true}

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
		case prog == "corepack":
			for len(args) > 0 && strings.HasPrefix(args[0], "-") {
				args = args[1:]
			}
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
		case prog == "commandem" && len(args) > 1 && args[0] == "slot" && args[1] == "run":
			rest := []string(nil)
			for i, a := range args {
				if a == "--" {
					rest = args[i+1:]
					break
				}
			}
			if rest == nil {
				return prog, args, true
			}
			words = rest
			continue
		case envRunners[prog]:
			var rest []string
			for i, a := range args {
				if a == "--" {
					rest = args[i+1:]
					break
				}
			}
			if rest == nil {
				return prog, args, true
			}
			words = rest
			continue
		case prog == "direnv" && len(args) > 2 && args[0] == "exec":
			words = args[2:]
			continue
		case (prog == "pnpm" || prog == "yarn" || prog == "bun" || prog == "npm") && pmRunner(prog, args) != nil:
			words = pmRunner(prog, args)
			continue
		case (prog == "poetry" || prog == "uv" || prog == "pipx" || prog == "hatch" || prog == "pdm") && len(args) > 0 && (args[0] == "run" || args[0] == "tool" && len(args) > 1 && args[1] == "run"):
			args = args[1:]
			if len(args) > 0 && args[0] == "run" {
				args = args[1:]
			}
			for len(args) > 0 && strings.HasPrefix(args[0], "-") {
				if runValueFlags[args[0]] && len(args) > 1 {
					args = args[2:]
				} else {
					args = args[1:]
				}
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

// pmRunner returns the command a package manager runs when it is used as a
// runner (`pnpm --filter x exec cmd`, `yarn run wrangler deploy`, `pnpm
// wrangler deploy`, `npm exec vercel -- --prod`), or nil.
func pmRunner(prog string, args []string) []string {
	vf := publishValueFlags[prog]
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") && args[i] != "--" {
		if vf[args[i]] && i+1 < len(args) {
			i += 2
		} else {
			i++
		}
	}
	a := args[i:]
	if len(a) == 0 {
		return nil
	}
	switch {
	case a[0] == "dlx" || a[0] == "exec" || a[0] == "x":
		a = a[1:]
		for len(a) > 0 && strings.HasPrefix(a[0], "-") {
			if a[0] == "--" {
				a = a[1:]
				break
			}
			if (a[0] == "-p" || a[0] == "--package") && len(a) > 1 {
				a = a[2:]
				continue
			}
			a = a[1:]
		}
		if len(a) == 0 {
			return nil
		}
		return a
	case a[0] == "run" && len(a) > 1 && runnableBins[filepath.Base(a[1])]:
		return a[1:]
	case runnableBins[filepath.Base(a[0])]:
		return a
	}
	return nil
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

// singleFlagValue is flagValue, but "" when the flag appears more than once in
// either spelling: the CLI may take the last or both, so the first value is
// not known to be the target. Fails closed for SiteDeployOnly.
func singleFlagValue(args []string, name string) string {
	n := 0
	for _, a := range args {
		if a == name || strings.HasPrefix(a, name+"=") {
			n++
		}
	}
	if n != 1 {
		return ""
	}
	return flagValue(args, name)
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
	if !p.opts.IgnoreDryRun {
		return false
	}
	names := []string{"--dry-run", "--dryRun", "--dry"}
	if p.prog == "cargo" {
		names = append(names, "-n") // elsewhere -n is not a dry run (gh release create -n is the notes)
	}
	for _, a := range args {
		for _, n := range names {
			if a == n {
				return true
			}
			if v, ok := strings.CutPrefix(a, n+"="); ok {
				return v != "false" && v != "0" && v != "no"
			}
		}
	}
	return false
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
	if hasFlag(args, "--help") || hasFlag(args, "-h") && !publishValueFlags[prog]["-h"] || len(args) == 1 && args[0] == "--version" {
		return
	}
	// package runners name the package, not always the binary
	if i := strings.Index(prog, "@"); i > 0 {
		prog = prog[:i]
	}
	switch prog {
	case "firebase-tools":
		prog = "firebase"
	case "aws-cdk":
		prog = "cdk"
	case "tofu", "terragrunt":
		prog = "terraform"
	case "sls":
		prog = "serverless"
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
	case prog == "awk" || prog == "gawk" || prog == "mawk":
		if prog := awkProgram(args); prog != "" {
			p.code(prog, depth)
		}
		return
	case prog == "find":
		for i, a := range args {
			if (a == "-exec" || a == "-execdir" || a == "-ok" || a == "-okdir") && i+1 < len(args) {
				var cmd []string
				for _, w := range args[i+1:] {
					if w == ";" || w == "+" {
						break
					}
					cmd = append(cmd, w)
				}
				p.segment(cmd, depth+1)
			}
		}
		return
	case prog == "env" && len(args) > 1 && (args[0] == "-S" || args[0] == "--split-string"):
		p.walk(args[1], depth+1)
		return
	case isInterpreter(prog):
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
		if prog == "deno" && len(args) > 1 && args[0] == "eval" {
			p.code(args[1], depth)
			scanned = true
		}
		if scanned {
			return
		}
		// bun, deno and python are also package tools: judged below.
	}
	p.prog = prog
	pos := positionals(args, publishValueFlags[prog])
	first := ""
	if len(pos) > 0 {
		first = pos[0]
	}
	switch prog {
	case "npm", "pnpm", "bun", "lerna", "changeset", "jsr", "deno":
		for i, w := range pos {
			if w == "publish" && !p.skipDryRun(args) {
				p.add(PublishPackage, prog+" publish", "publishes a package")
				break
			}
			if npmKnownCommands[w] || i > 2 {
				break // `npm view publish`, `npm run publish`: not the publish command
			}
		}
	case "yarn":
		for i := 0; i < len(pos); i++ { // yarn workspace pkg npm publish; yarn workspaces foreach -A npm publish
			w := pos[i]
			if w == "workspace" {
				i++ // the next word is the workspace's name, whatever it is called
				continue
			}
			if w == "publish" && !p.skipDryRun(args) {
				p.add(PublishPackage, "yarn publish", "publishes a package")
				break
			}
			if npmKnownCommands[w] || i > 6 {
				break
			}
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
	case "cdk", "sam", "serverless":
		if first == "deploy" {
			p.add(PublishPublicSite, prog+" deploy", "deploys infrastructure or an application")
		}
	case "terraform":
		verb := first
		if (first == "run-all" || first == "run") && len(pos) > 1 { // terragrunt run-all apply
			verb = pos[1]
		}
		if (verb == "apply" || verb == "destroy") && !hasFlag(args, "-help", "--help") {
			p.add(PublishPublicSite, "terraform "+verb, "changes live infrastructure")
		}
	case "kubectl":
		switch first {
		case "apply", "create", "replace", "patch", "delete":
			if !kubectlDryRun(args) {
				p.add(PublishPublicSite, "kubectl "+first, "changes a live cluster")
			}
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

// kubectlDryRun reports --dry-run, --dry-run=client or =server (not =none).
func kubectlDryRun(args []string) bool {
	for _, a := range args {
		if a == "--dry-run" || a == "--dry-run=client" || a == "--dry-run=server" || a == "--dry-run=true" {
			return true
		}
	}
	return false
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

var repoEndpoint = regexp.MustCompile(`^(https://api\.github\.com)?/?repos/[^/]*/[^/]*/?$`)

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
				p.add(PublishRepoVis, "gh repo edit --visibility "+v, "makes a repository "+v)
			} else if v != "private" && hasFlag(args, "--visibility") {
				// A value Commandem cannot read is treated as public (Fable 67.75).
				p.add(PublishRepoVis, "gh repo edit --visibility (from a variable)", "sets a repository's visibility from a value Commandem cannot read")
			}
		case "create":
			if hasFlag(args, "--public") || hasFlag(args, "--internal") {
				p.add(PublishRepoVis, "gh repo create --public", "creates a public repository")
			}
		case "transfer":
			p.add(PublishRepoVis, "gh repo transfer", "transfers a repository")
		}
	case "release":
		if len(pos) > 1 && pos[1] == "create" && !p.skipDryRun(args) {
			p.add(PublishPackage, "gh release create", "publishes a release")
		}
		if len(pos) > 1 && pos[1] == "edit" && strings.EqualFold(flagValue(args, "--draft"), "false") {
			p.add(PublishPackage, "gh release edit --draft=false", "publishes a draft release")
		}
	case "gist":
		if len(pos) > 1 && pos[1] == "create" && (hasFlag(args, "--public") || hasShortFlagWord(args, "-p")) {
			p.add(PublishPublicSite, "gh gist create --public", "publishes a public gist")
		}
	case "api":
		p.apiCall = true
		p.apiInput = p.apiInput || hasFlag(args, "--input")
		if in := flagValue(args, "--input"); in != "" && len(pos) > 1 && repoEndpoint.MatchString(pos[1]) {
			m := strings.ToUpper(flagValue(args, "-X") + flagValue(args, "--method"))
			if m == "PATCH" && in != "-" {
				p.add(PublishRepoVis, "gh api --input "+in, "updates a repository from a body file Commandem cannot read")
			} else if m == "PATCH" {
				p.apiStdinRepo = true
			}
		}
		joined := strings.ToLower(normalizeJSON.Replace(strings.Join(args, " ")))
		for _, a := range args { // a value read from a file or left empty by an unset variable
			la := strings.ToLower(a)
			// A field flag glued to its value (--field=k=v, -fk=v, -Fk=@f)
			// carries the same key (Fable on b020c87ad).
			for _, pre := range []string{"--raw-field=", "--field=", "-f", "-F"} {
				if rest, ok := strings.CutPrefix(a, pre); ok && strings.Contains(rest, "=") {
					la = strings.ToLower(rest)
					break
				}
			}
			vis, isVis := strings.CutPrefix(la, "visibility=")
			priv, isPriv := strings.CutPrefix(la, "private=")
			// Any value that is not a plain literal (a variable, a command
			// substitution, a file) is one Commandem cannot read (Fable 67.75 D).
			if (isVis && vis != "private" && vis != "public" && vis != "internal") ||
				(isPriv && priv != "true" && priv != "false") {
				p.add(PublishRepoVis, "gh api (visibility from a file or variable)", "sets a repository's visibility from a value Commandem cannot read")
			}
		}
		switch {
		case strings.Contains(joined, "private=false"), strings.Contains(joined, "private:false"),
			strings.Contains(joined, "visibility=public"), strings.Contains(joined, "visibility:public"),
			strings.Contains(joined, "visibility=internal"), strings.Contains(joined, "visibility:internal"):
			p.add(PublishRepoVis, "gh api (visibility)", "sets a repository public through the API")
		case len(pos) > 1 && strings.HasSuffix(strings.TrimRight(pos[1], "/"), "/transfer"):
			p.add(PublishRepoVis, "gh api (transfer)", "transfers a repository through the API")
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
		p.add(PublishRepoVis, "github api (visibility)", "sets a repository public through the API")
	}
	// a PATCH of the repository itself with a body read from a file: the method
	// is a token (-X PATCH, --request PATCH) and the URL is the repository
	// endpoint, not a release, pull, issue or dispatch.
	method, endpoint := "", ""
	for i, a := range args {
		switch {
		case (a == "-X" || a == "--request") && i+1 < len(args):
			method = args[i+1]
		case strings.HasPrefix(a, "-X") && len(a) > 2:
			method = a[2:]
		case strings.HasPrefix(a, "--request="):
			method = strings.TrimPrefix(a, "--request=")
		}
		if k := strings.Index(a, "api.github.com/"); k >= 0 && !strings.HasPrefix(a, "-") {
			endpoint = a[k+len("api.github.com/"):]
			if q := strings.IndexAny(endpoint, "?#"); q >= 0 {
				endpoint = endpoint[:q]
			}
		}
	}
	if strings.EqualFold(method, "PATCH") && repoEndpoint.MatchString(endpoint) {
		for _, a := range args {
			if strings.HasPrefix(a, "@") || strings.Contains(a, "=@") {
				p.add(PublishRepoVis, "github api (body from a file)", "updates a repository from a body Commandem cannot read")
			}
		}
	}
}

func (p *publisher) visibilityText(joined, where string) {
	if strings.Contains(joined, "private:false") || strings.Contains(joined, "visibility:public") || strings.Contains(joined, "visibility:internal") {
		p.add(PublishRepoVis, "github api (visibility)", "sets a repository public through the API ("+where+")")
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
		p.add(PublishPublicSite, "git push heroku", "pushes a release to Heroku")
		return
	}
	for _, m := range p.opts.PublicMirrors {
		if m != "" && (strings.EqualFold(m, remote) || strings.Contains(lr, strings.ToLower(m))) {
			p.add(PublishRepoVis, "git push "+m, "pushes to a remote the owner lists as public")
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
		target := strings.ToLower(flagValue(args, "--target"))
		if (first == "" || first == "deploy" || strings.HasPrefix(first, "-")) && (prodFlag || target == "production") || first == "promote" {
			p.add(PublishPublicSite, "vercel --prod", "deploys to production")
		}
	case "netlify":
		if first == "deploy" && (prodFlag || hasFlag(args, "-p")) {
			p.add(PublishPublicSite, "netlify deploy --prod", "deploys to production")
		}
	case "wrangler":
		switch {
		case (first == "deploy" || first == "publish") && !p.skipDryRun(args):
			p.add(PublishPublicSite, "wrangler "+first, "deploys a Worker")
		case first == "pages" && len(pos) > 1 && (pos[1] == "deploy" || pos[1] == "publish"):
			p.addProject(PublishPublicSite, "wrangler pages "+pos[1], "deploys a Pages site", singleFlagValue(args, "--project-name"))
		case first == "versions" && len(pos) > 1 && pos[1] == "deploy":
			p.add(PublishPublicSite, "wrangler versions deploy", "deploys a Worker version")
		}
	case "firebase":
		if first == "deploy" {
			p.add(PublishPublicSite, "firebase deploy", "deploys to Firebase")
		}
	case "fly", "flyctl":
		if first == "deploy" {
			p.add(PublishPublicSite, "fly deploy", "deploys to Fly.io")
		}
	case "gh-pages":
		if !hasFlag(args, "--help", "-h", "-V", "--version") && !hasFlag(args, "--remove") {
			p.add(PublishPublicSite, "gh-pages", "publishes to GitHub Pages")
		}
	case "surge":
		switch first {
		case "login", "logout", "whoami", "list", "teardown", "token", "help":
		default:
			p.add(PublishPublicSite, "surge", "publishes to Surge")
		}
	case "heroku":
		switch first {
		case "container:release", "pipelines:promote", "releases:rollback", "builds:create":
			p.add(PublishPublicSite, "heroku "+first, "releases to Heroku")
		}
	}
}

func hasShortFlagWord(args []string, f string) bool {
	for _, a := range args {
		if a == f {
			return true
		}
	}
	return false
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
		return strings.HasPrefix(v, "get") || strings.HasPrefix(v, "list") || strings.HasPrefix(v, "describe") || strings.HasPrefix(v, "show") || strings.HasPrefix(v, "wait") || v == "help"
	}
	if prog == "gcloud" && len(pos) > 1 && (pos[0] == "beta" || pos[0] == "alpha") {
		pos = pos[1:]
	}
	destIn := func(prefix string, from int) bool { // any operand after the first source is a destination
		for i := from; i < len(pos); i++ {
			if strings.HasPrefix(pos[i], prefix) {
				return true
			}
		}
		return false
	}
	switch prog {
	case "aws":
		switch at(0) {
		case "s3":
			if sub := at(1); (sub == "cp" || sub == "sync" || sub == "mv") && destIn("s3://", 3) {
				p.add(PublishPublicSite, "aws s3 "+sub, "uploads to S3")
			}
		case "s3api":
			switch at(1) {
			case "put-object", "put-bucket-policy", "put-public-access-block", "put-bucket-acl", "put-object-acl", "put-bucket-website":
				p.add(PublishPublicSite, "aws s3api "+at(1), "writes to S3")
			}
		case "cloudfront", "amplify":
			if sub := at(1); sub != "" && !readOnly(sub) {
				p.add(PublishPublicSite, "aws "+at(0)+" "+sub, "changes a public distribution")
			}
		case "lambda":
			if sub := at(1); sub == "update-function-code" || sub == "publish-version" {
				p.add(PublishPublicSite, "aws lambda "+sub, "ships function code")
			}
		}
	case "gcloud":
		switch {
		case (at(0) == "run" || at(0) == "app" || at(0) == "functions") && at(1) == "deploy":
			p.add(PublishPublicSite, "gcloud "+at(0)+" deploy", "deploys to Google Cloud")
		case at(0) == "storage" && (at(1) == "cp" || at(1) == "rsync") && destIn("gs://", 3):
			p.add(PublishPublicSite, "gcloud storage "+at(1), "uploads to Cloud Storage")
		}
	case "gsutil":
		if (at(0) == "cp" || at(0) == "rsync" || at(0) == "mv") && destIn("gs://", 2) {
			p.add(PublishPublicSite, "gsutil "+at(0), "uploads to Cloud Storage")
		}
	case "az":
		switch at(0) {
		case "webapp", "functionapp", "staticwebapp":
			if sub := at(1); sub == "deploy" || sub == "up" || (sub == "deployment" && ((at(2) == "source" && (at(3) == "config-zip" || at(3) == "config" || at(3) == "config-local-git")) || (at(2) == "slot" && at(3) == "swap"))) || (at(0) == "staticwebapp" && sub != "" && !readOnly(sub)) {
				p.add(PublishPublicSite, "az "+at(0)+" "+sub, "deploys a web app")
			}
		case "storage":
			if at(1) == "blob" && (at(2) == "upload" || at(2) == "upload-batch" || at(2) == "sync") {
				p.add(PublishPublicSite, "az storage blob "+at(2), "uploads to Blob Storage")
			}
		}
	}
}

// code walks the shell strings interpreter code hands to an exec call
// (os.system, subprocess.run(["npm","publish"]), execSync, backticks). A string
// that is only mentioned (print("os.system(npm publish)")) is not walked.
func (p *publisher) code(text string, depth int) {
	if depth > hitDepthMax || len(text) > 1<<16 {
		return
	}
	for _, sh := range execShellStrings(text) {
		p.walk(sh, depth+1)
	}
}
