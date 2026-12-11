package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRoadmapMergeDriverRunsWithoutCommandemOnPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX PATH and symlink")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	c := newCLI(t)
	realBin := filepath.Join(c.home, "Commandem tools' %A")
	binary, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(realBin, binary, 0755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(c.home, "commandem")
	if err := os.Symlink(realBin, alias); err != nil {
		t.Fatal(err)
	}

	env := append(baseEnv(c.home), "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1")
	const base = "# >>> commandem roadmap >>>\n[[mission]]\nid = \"m-00000001\"\ntitle = \"Base\"\n"
	const comment = "  [[mission.comment]]\n  text = \"Added comment\"\n"
	const mission = "[[mission]]\nid = \"m-00000002\"\ntitle = \"Added Mission\"\n"
	const end = "# <<< commandem roadmap <<<\n"
	for _, via := range []string{"install", "init", "make hooks", "matching installed CLI"} {
		t.Run(via, func(t *testing.T) {
			repo := t.TempDir()
			runGit := func(args ...string) string {
				t.Helper()
				cmd := exec.Command(git, args...)
				cmd.Dir = repo
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
				return string(out)
			}
			runGit("init", "-q", "-b", "main")
			runGit("config", "user.name", "Fixture")
			runGit("config", "user.email", "fixture@users.noreply.github.com")
			runGit("config", "commit.gpgsign", "false")
			args := []string{"merge-driver", "install", repo}
			installer := alias
			switch via {
			case "init":
				args = []string{"init", repo, "--name", "Fixture"}
			case "make hooks":
				makePath, err := exec.LookPath("make")
				if err != nil {
					t.Skip("make unavailable")
				}
				for _, name := range []string{"Makefile", "scripts/git-hooks/post-commit",
					"scripts/git-hooks/post-merge", "scripts/git-hooks/pre-push",
					"scripts/git-hooks/primary-write-window.sh",
					"scripts/git-hooks/install-merge-guard.sh",
					"scripts/git-hooks/commit-msg", "scripts/git-hooks/prepare-commit-msg"} {
					contents, err := os.ReadFile(filepath.Join("..", "..", name))
					if err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(repo, name)
					if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
						t.Fatal(err)
					}
					writeF(t, path, string(contents))
				}
				writeGoToolchainSelectorStub(t, repo)
				if err := os.Symlink(realBin, filepath.Join(repo, "commandem")); err != nil {
					t.Fatal(err)
				}
				installer = makePath
				args = []string{"-o", "build", "hooks"} // TestMain already built the candidate.
			}
			cmd := exec.Command(installer, args...)
			cmd.Dir = repo
			cmd.Env = env
			if via == "matching installed CLI" {
				stable := filepath.Join(c.home, "go", "bin", "commandem")
				if err := os.MkdirAll(filepath.Dir(stable), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(stable, binary, 0755); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("install via %s: %v\n%s", via, err, out)
			}
			if via == "make hooks" {
				hook := filepath.Join(repo, ".git", "hooks", "pre-merge-commit")
				if info, err := os.Stat(hook); err != nil || info.Mode().Perm()&0100 == 0 {
					t.Fatalf("make hooks did not install an executable pre-merge-commit: %v", err)
				}
				runGit("config", "core.hooksPath", "/dev/null") // Only exercise the merge driver.
				if err := os.Remove(filepath.Join(repo, "commandem")); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Remove(alias); err != nil {
				t.Fatal(err)
			}
			if via == "matching installed CLI" {
				if err := os.Remove(realBin); err != nil {
					t.Fatal(err)
				}
			}
			defer func() {
				if err := os.Symlink(realBin, alias); err != nil {
					t.Error(err)
				}
			}()
			manifest := filepath.Join(repo, "commandem.toml")
			writeF(t, manifest, base+end)
			runGit("add", ".")
			runGit("commit", "-qm", "base")
			runGit("checkout", "-qb", "comments")
			writeF(t, manifest, base+comment+end)
			runGit("commit", "-qam", "append comment")
			runGit("checkout", "-q", "main")
			writeF(t, manifest, base+mission+end)
			runGit("commit", "-qam", "append Mission")
			runGit("merge", "--no-edit", "comments")
			resolved, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(resolved), "<<<<<<<") ||
				!strings.Contains(string(resolved), "Added comment") ||
				!strings.Contains(string(resolved), "Added Mission") {
				t.Fatalf("merged manifest lost an append or kept conflict markers:\n%s", resolved)
			}
		})
	}
}
