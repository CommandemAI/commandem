package antigravitybin

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// A named Antigravity account runs with HOME replaced by its managed home, and
// macOS looks for the default keychain under that HOME. With none there, agy's
// first credential write raises "Keychain Not Found: A keychain cannot be found
// to store 'antigravity'" (owner, 2026-11-17), whose dialog offers to reset the
// keychain defaults. Each managed home therefore gets a login keychain of its
// own, created by Commandem: separate sign-ins, nothing shared with the real
// keychain, and nothing in it read or copied by Commandem.
//
// Its password is random and lives in a 0600 file beside the account registry,
// OUTSIDE the home the agent can see. That is weaker than a keychain-protected
// secret (anything running as the owner can read the file) and is the same
// protection Commandem gives its other provider state files.

const securityTool = "/usr/bin/security"

func keychainPaths(home string) (keychain, password string) {
	keychain = filepath.Join(home, "Library", "Keychains", "login.keychain-db")
	password = filepath.Join(filepath.Dir(home), "."+filepath.Base(home)+".keychain-pw")
	return
}

// securityObserver, when set by a test, sees every security invocation (the
// HOME it runs under and its arguments) before it runs. Production leaves it
// nil.
var securityObserver func(home string, args []string)

// runSecurity runs the macOS security tool against the managed home only: HOME
// is the account's home, so the tool can never reach the owner's keychain.
func runSecurity(home string, args ...string) error {
	if securityObserver != nil {
		securityObserver(home, args)
	}
	cmd := exec.Command(securityTool, args...)
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ensureKeychain creates the home's login keychain when it is missing and
// unlocks it (best effort) when it exists. Safe to call on every launch.
func ensureKeychain(home string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	if _, err := os.Stat(securityTool); err != nil {
		return nil
	}
	keychain, pwPath := keychainPaths(home)
	// One creator at a time: two chats can open the same account together.
	lock, err := os.OpenFile(pwPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("Antigravity account keychain unavailable: %w", err)
	}
	defer lock.Close()
	for i := 0; ; i++ {
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			break
		} else if i > 100 {
			return errors.New("Antigravity account keychain is busy")
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)

	if info, err := os.Lstat(keychain); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("Antigravity account keychain %s must be a regular file", keychain)
		}
		if pw, err := os.ReadFile(pwPath); err == nil {
			// Best effort: a keychain that stays locked shows a system prompt,
			// but a refused unlock must not block the launch.
			_ = runSecurity(home, "unlock-keychain", "-p", strings.TrimSpace(string(pw)), keychain)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}

	pw, err := os.ReadFile(pwPath)
	password := strings.TrimSpace(string(pw))
	if err != nil || password == "" {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		password = hex.EncodeToString(raw)
		if err := os.WriteFile(pwPath, []byte(password+"\n"), 0o600); err != nil {
			return fmt.Errorf("Antigravity account keychain password unavailable: %w", err)
		}
	}
	for _, dir := range []string{filepath.Join(home, "Library"), filepath.Dir(keychain)} {
		if info, err := os.Lstat(dir); err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return fmt.Errorf("Antigravity account path %s must be a real directory", dir)
			}
		} else if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
	}
	if err := runSecurity(home, "create-keychain", "-p", password, keychain); err != nil {
		_ = os.Remove(keychain)
		return fmt.Errorf("Antigravity account keychain could not be created: %w", err)
	}
	// No lock timeout and no lock on sleep: a locked keychain prompts.
	if err := runSecurity(home, "set-keychain-settings", keychain); err != nil {
		return fmt.Errorf("Antigravity account keychain settings: %w", err)
	}
	return nil
}
