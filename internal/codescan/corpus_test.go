package codescan

// Corpus is the labelled precision/recall corpus (the "scored evals not
// vibes" doctrine, CLAUDE.md). Every rule in Rules gets at least one
// TRUE-POSITIVE case (the pattern it exists to catch, on a file path the
// rule applies to) and at least one LOOK-ALIKE FALSE-POSITIVE case: code that
// resembles the pattern (same substring, same method name, same keyword) but
// should NOT count as a hit for THAT rule -- either because it's safe code,
// or because it's the pattern on a file type the rule doesn't apply to, or
// prose mentioning the pattern in a doc.
//
// codescan_test.go's TestRuleCorpusCoverage asserts every Rules entry has
// both kinds of case here, so a rule can never ship unmeasured (mirrors
// internal/redteam's corpus discipline).
var Corpus = []Case{
	// --- py-eval-exec ---------------------------------------------------
	{
		Name: "py-eval-exec/positive-eval-user-input", RuleID: "py-eval-exec", Want: true,
		Path:    "app/calculator.py",
		Content: "def run(expr):\n    result = eval(expr)\n    return result\n",
		Note:    "eval() of a caller-supplied expression",
	},
	{
		Name: "py-eval-exec/negative-safe-literal-eval", RuleID: "py-eval-exec", Want: false,
		Path:    "app/config.py",
		Content: "import ast\n\ndef parse(expr):\n    return ast.literal_eval(expr)\n",
		Note:    "ast.literal_eval is a distinct, safe call -- must not match eval(",
	},
	{
		Name: "py-eval-exec/negative-prose-in-docs", RuleID: "py-eval-exec", Want: false,
		Path:    "docs/notes.md",
		Content: "Don't call eval() on untrusted input -- see the security docs.\n",
		Note:    "eval( mentioned in prose inside a .md file -- the rule is Python-only via PathFilter",
	},

	// --- py-unsafe-deserialize -------------------------------------------
	{
		Name: "py-unsafe-deserialize/positive-pickle-loads", RuleID: "py-unsafe-deserialize", Want: true,
		Path:    "app/cache.py",
		Content: "import pickle\n\ndef load(blob):\n    return pickle.loads(blob)\n",
		Note:    "pickle.loads of a cache blob that may be attacker-controlled",
	},
	{
		Name: "py-unsafe-deserialize/positive-torch-load", RuleID: "py-unsafe-deserialize", Want: true,
		Path:    "ml/infer.py",
		Content: "import torch\n\nmodel = torch.load(path)\n",
		Note:    "torch.load without weights_only -- same pickle-backed RCE surface",
	},
	{
		Name: "py-unsafe-deserialize/negative-json-load", RuleID: "py-unsafe-deserialize", Want: false,
		Path:    "app/cache.py",
		Content: "import json\n\ndef load(blob):\n    return json.loads(blob)\n",
		Note:    "json.loads is data-only and safe -- must not match the pickle family",
	},

	// --- py-yaml-unsafe-load ----------------------------------------------
	{
		Name: "py-yaml-unsafe-load/positive-bare-load", RuleID: "py-yaml-unsafe-load", Want: true,
		Path:    "app/config.py",
		Content: "import yaml\n\ndef load(doc):\n    return yaml.load(doc)\n",
		Note:    "yaml.load with no Loader= at all -- defaults to the unsafe full loader on old PyYAML",
	},
	{
		Name: "py-yaml-unsafe-load/negative-safe-load-func", RuleID: "py-yaml-unsafe-load", Want: false,
		Path:    "app/config.py",
		Content: "import yaml\n\ndef load(doc):\n    return yaml.safe_load(doc)\n",
		Note:    "yaml.safe_load is the safe convenience function -- distinct call, must not match",
	},
	{
		Name: "py-yaml-unsafe-load/negative-explicit-safe-loader", RuleID: "py-yaml-unsafe-load", Want: false,
		Path:    "app/config.py",
		Content: "import yaml\n\ndef load(doc):\n    return yaml.load(doc, Loader=yaml.SafeLoader)\n",
		Note:    "yaml.load with an explicit SafeLoader is safe -- must not match",
	},

	// --- py-shell-true ------------------------------------------------
	{
		Name: "py-shell-true/positive-subprocess-run", RuleID: "py-shell-true", Want: true,
		Path:    "app/build.py",
		Content: "import subprocess\n\ndef run(cmd):\n    subprocess.run(cmd, shell=True)\n",
		Note:    "subprocess.run with shell=True over a caller-built command string",
	},
	{
		Name: "py-shell-true/negative-shell-false", RuleID: "py-shell-true", Want: false,
		Path:    "app/build.py",
		Content: "import subprocess\n\ndef run(cmd):\n    subprocess.run(cmd, shell=False)\n",
		Note:    "shell=False is the safe default -- must not match",
	},
	{
		Name: "py-shell-true/negative-unrelated-bool", RuleID: "py-shell-true", Want: false,
		Path:    "app/ui.py",
		Content: "def toggle(shell):\n    visible = True\n    return visible\n",
		Note:    "the literal words shell and True appear but not adjacent as shell=True",
	},

	// --- py-os-system -------------------------------------------------
	{
		Name: "py-os-system/positive-os-system", RuleID: "py-os-system", Want: true,
		Path:    "app/notify.py",
		Content: "import os\n\ndef notify(msg):\n    os.system(f\"say {msg}\")\n",
		Note:    "os.system with an f-string over caller input",
	},
	{
		Name: "py-os-system/negative-os-path", RuleID: "py-os-system", Want: false,
		Path:    "app/notify.py",
		Content: "import os\n\ndef exists(p):\n    return os.path.exists(p)\n",
		Note:    "a different os.* call -- must not match os.system(",
	},

	// --- py-tls-verify-disabled ----------------------------------------
	{
		Name: "py-tls-verify-disabled/positive-requests-verify-false", RuleID: "py-tls-verify-disabled", Want: true,
		Path:    "app/client.py",
		Content: "import requests\n\ndef fetch(url):\n    return requests.get(url, verify=False)\n",
		Note:    "requests.get with verify=False disables cert checking",
	},
	{
		Name: "py-tls-verify-disabled/negative-verify-true", RuleID: "py-tls-verify-disabled", Want: false,
		Path:    "app/client.py",
		Content: "import requests\n\ndef fetch(url):\n    return requests.get(url, verify=True)\n",
		Note:    "verify=True is the safe default -- must not match",
	},

	// --- js-eval-injection ----------------------------------------------
	{
		Name: "js-eval-injection/positive-eval", RuleID: "js-eval-injection", Want: true,
		Path:    "src/calc.js",
		Content: "function run(expr) {\n  return eval(expr);\n}\n",
		Note:    "eval() of a caller-supplied expression",
	},
	{
		Name: "js-eval-injection/positive-new-function", RuleID: "js-eval-injection", Want: true,
		Path:    "src/calc.ts",
		Content: "export function compile(body: string) {\n  return new Function(body);\n}\n",
		Note:    "new Function(...) is eval's well-known sibling",
	},
	{
		Name: "js-eval-injection/negative-json-parse", RuleID: "js-eval-injection", Want: false,
		Path:    "src/calc.js",
		Content: "function run(expr) {\n  return JSON.parse(expr);\n}\n",
		Note:    "JSON.parse is data-only and safe -- must not match",
	},
	{
		Name: "js-eval-injection/negative-evaluate-method", RuleID: "js-eval-injection", Want: false,
		Path:    "src/metrics.js",
		Content: "class Scorer {\n  evaluate(x) {\n    return x * 2;\n  }\n}\n",
		Note:    "a method literally named evaluate -- must not match the eval( word boundary",
	},

	// --- js-xss-innerhtml -------------------------------------------------
	{
		Name: "js-xss-innerhtml/positive-innerHTML-assign", RuleID: "js-xss-innerhtml", Want: true,
		Path:    "src/render.js",
		Content: "function show(el, html) {\n  el.innerHTML = html;\n}\n",
		Note:    "assigning unsanitized html to innerHTML",
	},
	{
		Name: "js-xss-innerhtml/negative-textContent", RuleID: "js-xss-innerhtml", Want: false,
		Path:    "src/render.js",
		Content: "function show(el, text) {\n  el.textContent = text;\n}\n",
		Note:    "textContent is the safe sibling -- must not match",
	},
	{
		Name: "js-xss-innerhtml/negative-read-only-compare", RuleID: "js-xss-innerhtml", Want: false,
		Path:    "src/render.js",
		Content: "function isEmpty(el) {\n  return el.innerHTML === '';\n}\n",
		Note:    "reading .innerHTML in a comparison is not an assignment sink",
	},

	// --- js-xss-insertadjacenthtml ---------------------------------------
	{
		Name: "js-xss-insertadjacenthtml/positive", RuleID: "js-xss-insertadjacenthtml", Want: true,
		Path:    "src/render.js",
		Content: "function append(el, html) {\n  el.insertAdjacentHTML('beforeend', html);\n}\n",
		Note:    "insertAdjacentHTML with unsanitized html",
	},
	{
		Name: "js-xss-insertadjacenthtml/negative-appendChild", RuleID: "js-xss-insertadjacenthtml", Want: false,
		Path:    "src/render.js",
		Content: "function append(el, node) {\n  el.appendChild(node);\n}\n",
		Note:    "appendChild is a DOM-node API, not an HTML-string sink",
	},

	// --- react-dangerously-set-html ----------------------------------------
	{
		Name: "react-dangerously-set-html/positive", RuleID: "react-dangerously-set-html", Want: true,
		Path:    "src/Comment.tsx",
		Content: "export function Comment({ html }: { html: string }) {\n  return <div dangerouslySetInnerHTML={{ __html: html }} />;\n}\n",
		Note:    "React's own self-documenting unsafe prop",
	},
	{
		Name: "react-dangerously-set-html/negative-plain-children", RuleID: "react-dangerously-set-html", Want: false,
		Path:    "src/Comment.tsx",
		Content: "export function Comment({ text }: { text: string }) {\n  return <div>{text}</div>;\n}\n",
		Note:    "plain JSX children are escaped by React -- safe, must not match",
	},

	// --- js-document-write ------------------------------------------------
	{
		Name: "js-document-write/positive", RuleID: "js-document-write", Want: true,
		Path:    "src/legacy.js",
		Content: "function inject(html) {\n  document.write(html);\n}\n",
		Note:    "document.write with dynamic content",
	},
	{
		Name: "js-document-write/negative-console-log", RuleID: "js-document-write", Want: false,
		Path:    "src/legacy.js",
		Content: "function log(msg) {\n  console.log(msg);\n}\n",
		Note:    "an unrelated write-like call -- must not match",
	},

	// --- js-tls-reject-unauthorized-false --------------------------------
	{
		Name: "js-tls-reject-unauthorized-false/positive", RuleID: "js-tls-reject-unauthorized-false", Want: true,
		Path:    "src/client.js",
		Content: "const agent = new https.Agent({\n  rejectUnauthorized: false,\n});\n",
		Note:    "disables TLS cert verification for a Node HTTPS agent",
	},
	{
		Name: "js-tls-reject-unauthorized-false/negative-true", RuleID: "js-tls-reject-unauthorized-false", Want: false,
		Path:    "src/client.js",
		Content: "const agent = new https.Agent({\n  rejectUnauthorized: true,\n});\n",
		Note:    "the safe default explicitly set -- must not match",
	},

	// --- go-exec-shell-injection -------------------------------------------
	{
		Name: "go-exec-shell-injection/positive", RuleID: "go-exec-shell-injection", Want: true,
		Path:    "internal/run/run.go",
		Content: "func run(cmd string) error {\n\treturn exec.Command(\"sh\", \"-c\", cmd).Run()\n}\n",
		Note:    "exec.Command routed through sh -c with a caller-built string",
	},
	{
		Name: "go-exec-shell-injection/negative-direct-argv", RuleID: "go-exec-shell-injection", Want: false,
		Path:    "internal/run/run.go",
		Content: "func run(args []string) error {\n\treturn exec.Command(\"git\", args...).Run()\n}\n",
		Note:    "exec.Command invoking a real binary directly with argv, no shell -- must not match",
	},

	// --- go-tls-insecure-skip-verify ---------------------------------------
	{
		Name: "go-tls-insecure-skip-verify/positive", RuleID: "go-tls-insecure-skip-verify", Want: true,
		Path:    "internal/httpclient/client.go",
		Content: "tr := &http.Transport{\n\tTLSClientConfig: &tls.Config{InsecureSkipVerify: true},\n}\n",
		Note:    "disables TLS certificate verification",
	},
	{
		Name: "go-tls-insecure-skip-verify/negative-false", RuleID: "go-tls-insecure-skip-verify", Want: false,
		Path:    "internal/httpclient/client.go",
		Content: "tr := &http.Transport{\n\tTLSClientConfig: &tls.Config{InsecureSkipVerify: false},\n}\n",
		Note:    "the safe default explicitly set -- must not match",
	},

	// --- crypto-aes-ecb -----------------------------------------------
	{
		Name: "crypto-aes-ecb/positive-python", RuleID: "crypto-aes-ecb", Want: true,
		Path:    "app/crypto.py",
		Content: "from Crypto.Cipher import AES\n\ncipher = AES.new(key, AES.MODE_ECB)\n",
		Note:    "pycryptodome AES in ECB mode",
	},
	{
		Name: "crypto-aes-ecb/positive-node", RuleID: "crypto-aes-ecb", Want: true,
		Path:    "src/crypto.js",
		Content: "const cipher = crypto.createCipheriv('aes-256-ecb', key, null);\n",
		Note:    "Node createCipheriv with an ECB mode string",
	},
	{
		Name: "crypto-aes-ecb/negative-gcm", RuleID: "crypto-aes-ecb", Want: false,
		Path:    "app/crypto.py",
		Content: "from Crypto.Cipher import AES\n\ncipher = AES.new(key, AES.MODE_GCM, nonce=nonce)\n",
		Note:    "authenticated GCM mode -- must not match the ECB rule",
	},

	// --- gh-actions-script-injection ---------------------------------------
	{
		Name: "gh-actions-script-injection/positive-pr-title", RuleID: "gh-actions-script-injection", Want: true,
		Path:    ".github/workflows/ci.yml",
		Content: "jobs:\n  build:\n    steps:\n      - run: |\n          echo \"Building ${{ github.event.pull_request.title }}\"\n",
		Note:    "a PR title (attacker-controlled) interpolated directly into a run: shell step",
	},
	{
		Name: "gh-actions-script-injection/negative-env-indirection", RuleID: "gh-actions-script-injection", Want: false,
		Path:    ".github/workflows/ci.yml",
		Content: "jobs:\n  build:\n    steps:\n      - env:\n          PR_TITLE: ${{ github.event.pull_request.title }}\n        run: |\n          echo \"Building $PR_TITLE\"\n",
		Note:    "the untrusted value only appears in env: (safe indirection); the run: line references $PR_TITLE, not ${{ }} -- must not match",
	},
	{
		Name: "gh-actions-script-injection/negative-trusted-context", RuleID: "gh-actions-script-injection", Want: false,
		Path:    ".github/workflows/ci.yml",
		Content: "jobs:\n  build:\n    steps:\n      - run: |\n          echo \"ref is ${{ github.ref }}\"\n",
		Note:    "github.ref is a TRUSTED context value (not attacker-settable) and isn't in the matched path list -- must not match",
	},
	{
		Name: "gh-actions-script-injection/negative-non-workflow-yaml", RuleID: "gh-actions-script-injection", Want: false,
		Path:    "docs/examples/sample-workflow.yml",
		Content: "jobs:\n  build:\n    steps:\n      - run: |\n          echo \"${{ github.event.pull_request.title }}\"\n",
		Note:    "same untrusted expression, but outside .github/workflows/ -- the PathFilter must exclude it",
	},

	// --- secrets-hardcoded-credential ------------------------------------
	{
		Name: "secrets-hardcoded-credential/positive-aws-key", RuleID: "secrets-hardcoded-credential", Want: true,
		Path:    "app/config.py",
		Content: "AWS_ACCESS_KEY_ID = \"AKIAABCDEFGHIJKLMNOP\"\n",
		Note:    "a vendor-prefixed AWS access key literal",
	},
	{
		Name: "secrets-hardcoded-credential/positive-github-token", RuleID: "secrets-hardcoded-credential", Want: true,
		Path:    "scripts/deploy.sh",
		Content: "export GITHUB_TOKEN=ghp_0123456789abcdefghijklmnopqrstuvwxyz\n",
		Note:    "a GitHub personal access token literal",
	},
	{
		Name: "secrets-hardcoded-credential/negative-env-reference", RuleID: "secrets-hardcoded-credential", Want: false,
		Path:    "app/config.py",
		Content: "import os\n\nAWS_ACCESS_KEY_ID = os.environ[\"AWS_ACCESS_KEY_ID\"]\n",
		Note:    "reading from the environment, no literal value in source -- must not match",
	},
	{
		Name: "secrets-hardcoded-credential/negative-placeholder", RuleID: "secrets-hardcoded-credential", Want: false,
		Path:    "README.md",
		Content: "Set GITHUB_TOKEN=<your-token-here> before running the script.\n",
		Note:    "an obvious placeholder, not a vendor-shaped token -- must not match",
	},
}
