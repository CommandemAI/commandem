package agents

import "testing"

func TestPythonReadOnlyHeredoc(t *testing.T) {
	wrap := func(body string) string { return "python3 << 'PY'\n" + body + "\nPY" }
	for name, tc := range map[string]struct {
		cmd  string
		want bool
	}{
		"read":             {wrap("from pathlib import Path\nprint(Path('/tmp/a').read_text())"), true},
		"open-read":        {wrap("print(open('/tmp/a').read())"), true},
		"open-rb":          {wrap("print(open('/tmp/a', 'rb').read())"), true},
		"unquoted":         {"python3 <<PY\nprint(1)\nPY", true},
		"unquoted-expands": {"python3 <<PY\nprint('$HOME')\nPY", false},
		"open-write":       {wrap("open('/tmp/a','w').write('x')"), false},
		"open-append":      {wrap("f = open('/tmp/a', 'a')"), false},
		"write-text":       {wrap("from pathlib import Path\nPath('/tmp/a').write_text('x')"), false},
		"remove":           {wrap("import os\nos.remove('/tmp/a')"), false},
		"unlink":           {wrap("from pathlib import Path\nPath('/tmp/a').unlink()"), false},
		"subprocess":       {wrap("import subprocess\nsubprocess.run(['ls'])"), false},
		"os-system":        {wrap("import os\nos.system('ls')"), false},
		"socket":           {wrap("import socket"), false},
		"urllib":           {wrap("import urllib.request"), false},
		"requests":         {wrap("import requests"), false},
		"eval":             {wrap("eval('1')"), false},
		"dunder":           {wrap("__import__('os')"), false},
		"multi-import":     {wrap("import re, shutil"), false},
		"trailing-cmd":     {"python3 << 'PY'\nprint(1)\nPY\nrm -rf /tmp/x", false},
		"semicolon":        {"python3 << 'PY'; rm -rf /tmp/x\nprint(1)\nPY", false},
		"no-terminator":    {"python3 << 'PY'\nprint(1)\n", false},
		"plain":            {"ls -la", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := pythonReadOnlyHeredoc(tc.cmd); got != tc.want {
				t.Fatalf("pythonReadOnlyHeredoc = %v, want %v", got, tc.want)
			}
		})
	}
}
